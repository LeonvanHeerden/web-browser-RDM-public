package main

// Addons and addon drafts in the shared file storage (file_storage.go).
//
// The database knows the checksum of every file of an installed addon (addons.files). The object
// in the storage is a ZIP of exactly these files, named in file_objects.content by one checksum
// over all of them. The folder on the disk stays: WRM serves and runs an addon from there, and
// before it does, the folder is compared with the database. If it is another version, incomplete
// or missing, as on a node that did not install the addon, it is fetched again: decrypted,
// unpacked in a new folder with the same checks as an uploaded ZIP, compared file by file and
// put in place in one step. Files that do not match are never served or run.
//
// A draft has no row in the database. A marker file next to its folder says which stored version
// the folder was; without the marker the folder is newer than the storage.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const draftRemovedKeep = 30 * 24 * time.Hour

var (
	addonLocks sync.Map // kind and ref → *sync.Mutex
	addonReady sync.Map // ref → checksum of the folder that was compared with the database
)

func addonFileRef(r addonRef) string { return strconv.Itoa(r.Owner) + "/" + r.ID }

func parseAddonFileRef(ref string) (addonRef, bool) {
	owner, id, ok := strings.Cut(ref, "/")
	n, err := strconv.Atoi(owner)
	return addonRef{Owner: n, ID: id}, ok && err == nil && n >= 0 && addonIDPattern.MatchString(id)
}

// lockAddonFiles keeps an install, an upload and a refresh of the same folder apart.
func lockAddonFiles(kind, ref string) (unlock func()) {
	v, _ := addonLocks.LoadOrStore(kind+"\x00"+ref, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// addonTreeHash is one checksum over the names and checksums of all files.
func addonTreeHash(files map[string]string) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s\x00%s\n", n, files[n])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// localTree returns the checksum of a folder, "" when it does not exist or cannot be read.
func localTree(dir string) string {
	files, err := addonHashTree(dir)
	if err != nil || len(files) == 0 {
		return ""
	}
	return addonTreeHash(files)
}

// packAddon makes the ZIP for the storage from exactly the listed files. Each is compared while
// it is read, so nothing that was changed in the meantime gets into the archive.
func packAddon(dir string, files map[string]string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errNotHere
	}
	defer root.Close()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var total uint64
	for _, n := range names {
		data, err := readAddonFile(root, n)
		if err != nil {
			return nil, fileProblemf("%s cannot be read: %v", n, err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != files[n] {
			return nil, fileProblemf("%s changed after the addon was installed; install the addon again", n)
		}
		if total += uint64(len(data)); total > addonMaxTotal {
			return nil, fileProblemf("the addon is larger than %d MB", addonMaxTotal>>20)
		}
		w, err := zw.Create(n)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func readAddonFile(root *os.Root, name string) ([]byte, error) {
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, addonMaxFile+1))
	if err == nil && len(b) > addonMaxFile {
		err = errors.New("it is larger than 8 MB")
	}
	return b, err
}

// fetchAddon replaces a folder with the stored version. The archive was authenticated while it
// was read; it is still unpacked with every check an uploaded one gets.
func fetchAddon(ctx context.Context, o fileObject, final string) error {
	if o.Size < 0 || uint64(o.Size) > 2*addonMaxTotal {
		return &fileDamagedError{"the archive is too large for an addon"}
	}
	f, err := openStoredFile(ctx, o)
	if err != nil {
		return err
	}
	body, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return err
	}
	return unpackAddon(body, o.Content, final)
}

// unpackAddon replaces the folder final with the files of an archive, if they are the wanted ones.
func unpackAddon(body []byte, want, final string) error {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return &fileDamagedError{"it is not a ZIP archive"}
	}
	if _, err := addonCheckArchive(zr); err != nil {
		return &fileDamagedError{err.Error()}
	}
	parent := filepath.Dir(final)
	if err := os.MkdirAll(parent, 0o750); err != nil { // #nosec G703 -- the folder of an addon id checked against addonIDPattern
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := addonWriteFiles(body, "", tmp); err != nil {
		return err
	}
	if localTree(tmp) != want {
		return &fileDamagedError{"the unpacked files are not the ones that were stored"}
	}
	fileStep("unpacked")
	old := filepath.Join(parent, ".replaced-"+filepath.Base(final))      // no addon id starts with a dot
	os.RemoveAll(old)                                                    // #nosec G703 -- see above
	if err := os.Rename(final, old); err != nil && !os.IsNotExist(err) { // #nosec G703 -- see above
		return fmt.Errorf("the previous version cannot be replaced: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil { // #nosec G703 -- see above
		os.Rename(old, final) // #nosec G703 -- see above
		return err
	}
	os.RemoveAll(old) // #nosec G703 -- see above
	return nil
}

// ─── INSTALLED ADDONS ────────────────────────────────

// addonFilesReady makes sure that the folder of an installed addon holds the installed files,
// and fetches them from the storage or from another node if not. While the files are only on this
// server, it does nothing: then each file is checked when it is served, as before.
func addonFilesReady(ctx context.Context, ref addonRef) error {
	if !fileStorageInUse() && !clusterOn() {
		return nil
	}
	rec, ok, err := loadAddonRef(ref)
	if err != nil || !ok || len(rec.files) == 0 {
		return err
	}
	dir := addonRefDir(ref)
	if v, ok := addonReady.Load(ref); ok && v == addonTreeHash(rec.files) {
		if _, err := os.Stat(dir); err == nil { // #nosec G703 -- addonRefDir checks the id
			return nil
		}
	}
	defer lockAddonFiles(fileKindAddon, addonFileRef(ref))()
	if rec, ok, err = loadAddonRef(ref); err != nil || !ok || len(rec.files) == 0 { // it may have been updated while this waited
		return err
	}
	want := addonTreeHash(rec.files)
	if localTree(dir) != want {
		o, found, err := fileObjectFor(fileKindAddon, addonFileRef(ref))
		if err != nil {
			return err
		}
		if !found || o.Content != want {
			if addonFromNode(ctx, ref, want, dir) {
				addonReady.Store(ref, want)
				return nil
			}
			if !fileStorageOn() {
				return nil
			}
			return &fileUnavailableError{errors.New("this version of the addon is not there yet")}
		}
		if err := fetchAddon(ctx, o, dir); err != nil {
			return err
		}
		log.Printf("file storage: fetched the addon %s %s", logSafe(ref.Key()), logSafe(rec.Version)) // #nosec G706 -- logSafe removes line breaks
	}
	addonReady.Store(ref, want)
	return nil
}

// addonFilesChanged is called after an install and when a served file does not match.
func addonFilesChanged(ref addonRef) {
	addonReady.Delete(ref)
	fileStorageWake()
}

// addonStorageError turns an error of addonFilesReady into one of the addon API.
func addonStorageError(err error) (int, error) {
	log.Printf("addon: %s", logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
	var damaged *fileDamagedError
	if errors.As(err, &damaged) || errors.Is(err, errFileKeyUnreadable) {
		return http.StatusConflict, addonErrf("E_INTEGRITY", "The files of this addon are not on this server and the copy in the file storage was refused")
	}
	return http.StatusServiceUnavailable, addonErrf("E_FILE_STORAGE", "The files of this addon are not on this server and cannot be fetched from the file storage right now")
}

// addonModuleIntact: does the server module still have the checksum it was installed with? Only
// asked while a shared storage is used, where the folder is a copy.
func addonModuleIntact(rec addonRecord, bin []byte) bool {
	if len(rec.files) == 0 || !fileStorageInUse() && !clusterOn() {
		return true
	}
	sum := sha256.Sum256(bin)
	if rec.files[rec.Server.Module] == hex.EncodeToString(sum[:]) {
		return true
	}
	addonReady.Delete(addonRef{Owner: rec.OwnerID, ID: rec.ID})
	return false
}

// addonFile is one addon or draft that has to be stored.
type addonFile struct{ Kind, Ref string }

// addonsToStore lists the addons and drafts whose current version is not in the storage. With a
// storage id, those in another storage are listed as well.
func addonsToStore(storageID int) ([]addonFile, error) {
	stored, err := queryFileObjects(`kind IN (?,?) AND state=?`, fileKindAddon, fileKindDraft, fileStored)
	if err != nil {
		return nil, err
	}
	installed, err := loadAddonRecords(false)
	if err != nil {
		return nil, err
	}
	personal, err := loadPersonalAddonRecords(0, false)
	if err != nil {
		return nil, err
	}
	have := map[addonFile]fileObject{}
	for _, o := range stored {
		have[addonFile{o.Kind, o.Ref}] = o
	}
	missing := func(u addonFile, content string) bool {
		o, ok := have[u]
		return !ok || o.Content != content || (storageID > 0 && o.StorageID != storageID)
	}
	var out []addonFile
	for _, rec := range append(installed, personal...) {
		u := addonFile{fileKindAddon, addonFileRef(addonRef{Owner: rec.OwnerID, ID: rec.ID})}
		if missing(u, addonTreeHash(rec.files)) {
			out = append(out, u)
		}
	}
	newest := map[string]draftVersion{}
	if clusterOn() {
		if newest, err = draftVersions(); err != nil {
			return nil, err
		}
	}
	for _, id := range draftIDs(stored) {
		u := addonFile{fileKindDraft, id}
		content := draftMarker(id)
		if _, err := os.Stat(addonDraftDir(id)); err != nil || draftOutdated(id, newest) {
			content = have[u].Content // written on another node
		}
		if missing(u, content) {
			out = append(out, u)
		}
	}
	return out, nil
}

func (u addonFile) store(ctx context.Context, s Storage) (int64, error) {
	pack := packInstalled
	if u.Kind == fileKindDraft {
		pack = packDraft
	}
	body, content, err := pack(u.Ref)
	if errors.Is(err, errNotHere) {
		return 0, restoreObject(ctx, s, u.Kind, u.Ref)
	}
	if err != nil {
		return 0, err
	}
	if o, found, err := fileObjectFor(u.Kind, u.Ref); err != nil || !found || o.Content != content || o.StorageID != s.ID {
		if _, err := storeFile(ctx, s, fileUpload{Kind: u.Kind, Ref: u.Ref, Content: content,
			Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }}); err != nil {
			return 0, err
		}
	}
	if u.Kind == fileKindDraft {
		markDraft(u.Ref, content)
	}
	return int64(len(body)), nil
}

func packInstalled(fileRef string) ([]byte, string, error) {
	ref, ok := parseAddonFileRef(fileRef)
	if !ok {
		return nil, "", fileProblemf("the addon has no valid id")
	}
	defer lockAddonFiles(fileKindAddon, fileRef)()
	rec, ok, err := loadAddonRef(ref)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errFileCancelled // removed in the meantime
	}
	dir := addonRefDir(ref)
	files := rec.files
	if len(files) == 0 {
		// Installed before WRM recorded checksums: from now on it is the version on this disk.
		var err error
		if files, err = addonHashTree(dir); err != nil || len(files) == 0 {
			return nil, "", errNotHere
		}
		b, err := json.Marshal(files)
		if err != nil {
			return nil, "", err
		}
		if ref.Owner > 0 {
			_, err = db.Exec(`UPDATE addons_personal SET files=? WHERE owner_id=? AND id=? AND files=''`, string(b), ref.Owner, ref.ID)
		} else {
			_, err = db.Exec(`UPDATE addons SET files=? WHERE id=? AND files=''`, string(b), ref.ID)
		}
		if err != nil {
			return nil, "", err
		}
	}
	content := addonTreeHash(files)
	if clusterOn() && localTree(dir) != content { // an older copy: the node where it was installed has the files
		return nil, "", errNotHere
	}
	body, err := packAddon(dir, files)
	return body, content, err
}

// bringAddonBack gives up the object of an addon or draft whose files are on this server.
func bringAddonBack(ctx context.Context, o fileObject) error {
	if o.Kind == fileKindDraft {
		if err := draftReady(ctx, o.Ref); err != nil {
			return err
		}
		if localTree(addonDraftDir(o.Ref)) == "" {
			return fileProblemf("the draft is not on this server and could not be fetched")
		}
		dropDraftMarker(o.Ref)
		return forgetFileObject(o.ID)
	}
	ref, ok := parseAddonFileRef(o.Ref)
	if !ok {
		return fileProblemf("the addon has no valid id")
	}
	if err := addonFilesReady(ctx, ref); err != nil {
		return err
	}
	rec, installed, err := loadAddonRef(ref)
	if err != nil {
		return err
	}
	if installed && localTree(addonRefDir(ref)) != addonTreeHash(rec.files) {
		return fileProblemf("the files on this server are not the installed ones, and the storage has another version; install the addon again")
	}
	return forgetFileObject(o.ID)
}

// forgetRemovedAddons gives up objects of addons that are not installed any more, and forgets
// drafts that were discarded long ago.
func forgetRemovedAddons() {
	stored, err := queryFileObjects(`kind=? AND state=?`, fileKindAddon, fileStored)
	if err != nil {
		log.Printf("file storage: %v", err)
		return
	}
	if len(stored) > 0 {
		installed := map[string]bool{}
		for _, table := range []string{`SELECT 0, id FROM addons`, `SELECT owner_id, id FROM addons_personal`} {
			rows, err := db.Query(table)
			if err != nil {
				return // without the whole list nothing may be given up
			}
			for rows.Next() {
				var r addonRef
				if rows.Scan(&r.Owner, &r.ID) != nil {
					rows.Close()
					return
				}
				installed[addonFileRef(r)] = true
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return
			}
		}
		for _, o := range stored {
			if !installed[o.Ref] {
				if err := forgetFileObject(o.ID); err != nil {
					log.Printf("file storage: %v", err)
				}
			}
		}
	}
	db.Exec(`DELETE FROM file_objects WHERE state=? AND created_at < ?`, fileRemoved, time.Now().UTC().Add(-draftRemovedKeep).Format(time.RFC3339))
}

// ─── DRAFTS ──────────────────────────────────────────

func draftMarkerPath(id string) string { return filepath.Join(addonsDraftsRoot(), ".stored-"+id) }

// draftMarker returns the stored version a draft folder was made from, "" when the folder is
// newer or not here.
func draftMarker(id string) string {
	b, err := os.ReadFile(draftMarkerPath(id)) // #nosec G304 -- ids are checked against addonIDPattern
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writeDraftMarker(id, content string) {
	if err := os.WriteFile(draftMarkerPath(id), []byte(content+"\n"), 0o600); err != nil { // #nosec G703 -- ids are checked against addonIDPattern
		log.Printf("file storage: %v", err)
	}
}

func dropDraftMarker(id string) { os.Remove(draftMarkerPath(id)) }

// draftIDs lists the drafts on this server and those in the storage.
func draftIDs(stored []fileObject) []string {
	seen := map[string]bool{}
	if ents, err := os.ReadDir(addonsDraftsRoot()); err == nil {
		for _, e := range ents {
			if e.IsDir() && addonIDPattern.MatchString(e.Name()) {
				seen[e.Name()] = true
			}
		}
	}
	for _, o := range stored {
		if o.Kind == fileKindDraft && addonIDPattern.MatchString(o.Ref) {
			seen[o.Ref] = true
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// draftOutdated: is the folder on this disk another version than the newest one of all nodes?
func draftOutdated(id string, newest map[string]draftVersion) bool {
	v, known := newest[id]
	return known && v.Node != clusterNodeName() && localTree(addonDraftDir(id)) != v.Content
}

func packDraft(id string) ([]byte, string, error) {
	if !addonIDPattern.MatchString(id) {
		return nil, "", fileProblemf("the draft has no valid id")
	}
	defer lockAddonFiles(fileKindDraft, id)()
	dir := addonDraftDir(id)
	files, err := addonHashTree(dir)
	if err != nil || len(files) == 0 {
		return nil, "", errNotHere
	}
	if clusterOn() {
		v, known, err := draftVersionOf(id)
		if err != nil {
			return nil, "", err
		}
		if known && draftOutdated(id, map[string]draftVersion{id: v}) {
			return nil, "", errNotHere
		}
	}
	body, err := packAddon(dir, files)
	return body, addonTreeHash(files), err
}

// markDraft notes that the folder is the stored version, unless it was changed meanwhile.
func markDraft(id, content string) {
	defer lockAddonFiles(fileKindDraft, id)()
	if localTree(addonDraftDir(id)) == content {
		writeDraftMarker(id, content)
	}
}

func draftReady(ctx context.Context, id string) error {
	unlock, err := lockDraft(ctx, id)
	if err == nil {
		unlock()
	}
	return err
}

// lockDraft brings the newest version of a draft to this server and keeps it from changing until
// unlock is called.
func lockDraft(ctx context.Context, id string) (unlock func(), err error) {
	if !addonIDPattern.MatchString(id) {
		return nil, errors.New("invalid addon id")
	}
	unlock = lockAddonFiles(fileKindDraft, id)
	if clusterOn() {
		if decided, err := draftFromNodes(ctx, id); err != nil {
			unlock()
			return nil, err
		} else if decided {
			return unlock, nil
		}
	}
	if !fileStorageInUse() {
		return unlock, nil
	}
	defer func() {
		if err != nil {
			unlock()
			log.Printf("addon: draft %s: %s", logSafe(id), logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
			unlock, err = nil, errors.New("a newer version of this draft is in the file storage, which cannot be read right now")
		}
	}()
	dir := addonDraftDir(id)
	_, statErr := os.Stat(dir)
	here, marker := statErr == nil, draftMarker(id)
	if here && marker == "" {
		return unlock, nil // newer than the storage
	}
	o, found, err := fileObjectFor(fileKindDraft, id)
	if err != nil {
		return unlock, err
	}
	if here && found && o.Content == marker {
		return unlock, nil
	}
	if here && localTree(dir) != marker { // changed by hand since then: keep it
		dropDraftMarker(id)
		return unlock, nil
	}
	if found {
		if err = fetchAddon(ctx, o, dir); err == nil {
			writeDraftMarker(id, o.Content)
		}
		return unlock, err
	}
	if !here {
		dropDraftMarker(id)
		return unlock, nil
	}
	// The stored version is gone. Only if this very version was discarded, the copy goes too.
	var one int
	if db.QueryRow(`SELECT 1 FROM file_objects WHERE kind=? AND ref=? AND state=? AND content=?`, fileKindDraft, id, fileRemoved, marker).Scan(&one) == nil {
		os.RemoveAll(dir)
	}
	dropDraftMarker(id)
	return unlock, nil
}

// draftChanged is called, with the lock held, after a draft was written.
func draftChanged(id string) {
	dropDraftMarker(id)
	fileStorageWake()
}

// draftDiscarded is called, with the lock held, after a draft was deleted on this server.
func draftDiscarded(id string) {
	dropDraftMarker(id)
	o, found, err := fileObjectFor(fileKindDraft, id)
	if err == nil && found {
		_, err = db.Exec(`INSERT INTO file_objects (id, kind, ref, content, state, created_at, updated_at) VALUES (?,?,?,?,?,?,?)`,
			newFileObjectID(), fileKindDraft, id, o.Content, fileRemoved, nowRFC(), nowRFC())
	}
	if err == nil {
		err = fileObjectsForget(fileKindDraft, id)
	}
	if err != nil {
		log.Printf("file storage: %v", err)
	}
}

// refreshAddonFiles brings the newest versions of an addon and its draft to this server, for
// code that reads the folders itself. A storage that does not answer is only logged. With several
// nodes the errors say that a folder on this disk is an older version, which must not be used.
func refreshAddonFiles(id string) (installed, draft error) {
	if !fileStorageInUse() && !clusterOn() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ref := addonRef{ID: id}
	if err := addonFilesReady(ctx, ref); err != nil {
		log.Printf("addon: %s: %s", logSafe(id), logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
	}
	draft = draftReady(ctx, id) // logs its error
	if !clusterOn() {
		return nil, nil
	}
	if rec, ok, err := loadAddonRef(ref); err == nil && ok && len(rec.files) > 0 && localTree(addonRefDir(ref)) != addonTreeHash(rec.files) {
		installed = errors.New("The files of the installed addon are on another node, which does not run now or could not send them. Try again when it runs, or install the addon again")
	}
	return installed, draft
}

// refreshDrafts does the same for all drafts, before they are listed. It returns the drafts whose
// newest version is on another node and cannot be fetched.
func refreshDrafts() (elsewhere map[string]*draftElsewhere) {
	if !fileStorageInUse() && !clusterOn() {
		return
	}
	stored, err := queryFileObjects(`kind=? AND state=?`, fileKindDraft, fileStored)
	if err != nil {
		log.Printf("file storage: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ids := draftIDs(stored)
	if clusterOn() {
		newest, err := draftVersions()
		if err != nil {
			logLine("addon drafts: %v", err)
		}
		for id, v := range newest {
			if v.Content != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		elsewhere = map[string]*draftElsewhere{}
	}
	for _, id := range ids {
		if e := (*draftElsewhere)(nil); errors.As(draftReady(ctx, id), &e) {
			elsewhere[id] = e
		}
	}
	return elsewhere
}
