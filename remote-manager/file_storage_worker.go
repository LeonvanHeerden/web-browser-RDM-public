package main

// The background work of the shared file storage (file_storage.go): uploading what is new,
// moving what was there before, removing what was deleted, and telling somebody when that fails.
//
// Each pass compares the database, the local disk and the storage, and does what is missing. It
// keeps no list of tasks of its own, so there is nothing to lose in a crash. New recordings are
// uploaded in every pass, also while a long move of old files is running.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	fileTickEvery     = 30 * time.Second
	fileMoveSlice     = 20 * time.Second // a move gives way to new recordings this often
	fileProblemWait   = time.Hour        // before one problematic file is tried again
	fileProbeEvery    = 24 * time.Hour
	fileNotifyAfter   = 30 * time.Minute
	fileBacklogLate   = time.Hour
	fileDeletesLate   = 24 * time.Hour
	fileDeletesPass   = 500
	fileUploadPageLen = 200
)

var (
	fileWorkMu  sync.Mutex // one pass at a time
	fileWake    = make(chan struct{}, 1)
	fileKeeping struct {
		sync.Mutex
		last time.Time // the last housekeeping of this process
	}
)

// fileStorageWake starts the next pass at once. It never blocks.
func fileStorageWake() {
	select {
	case fileWake <- struct{}{}:
	default:
	}
}

func fileStorageLoop() {
	select { // let the server start first
	case <-fileWake:
	case <-time.After(15 * time.Second):
	}
	for {
		if fileStorageTick(context.Background(), time.Now()) {
			continue
		}
		select {
		case <-fileWake:
		case <-time.After(fileTickEvery):
		}
	}
}

// ─── PROBLEMS OF SINGLE FILES ────────────────────────

// fileProblem is one file that could not be stored or moved. It does not stop the others. The
// list is only in memory: after a restart every file gets a new chance.
type fileProblem struct {
	Kind  string `json:"kind"`
	Ref   string `json:"-"`
	Name  string `json:"name"`
	Error string `json:"error"`
	At    string `json:"at"`
	Node  string `json:"node,omitempty"` // where the file is, with several nodes
	until time.Time
}

var fileProblems = struct {
	sync.Mutex
	m map[string]fileProblem
}{m: map[string]fileProblem{}}

func noteFileProblem(kind, ref string, err error, now time.Time) {
	fileProblems.Lock()
	defer fileProblems.Unlock()
	key := kind + "\x00" + ref
	if _, known := fileProblems.m[key]; !known {
		log.Printf("file storage: %s %s: %s", kind, logSafe(ref), logSafe(err.Error()))
	}
	fileProblems.m[key] = fileProblem{Kind: kind, Ref: ref, Name: fileRefName(kind, ref), Error: truncateStr(err.Error(), 300),
		At: now.UTC().Format(time.RFC3339), until: now.Add(fileProblemWait)}
}

func clearFileProblem(kind, ref string) {
	fileProblems.Lock()
	delete(fileProblems.m, kind+"\x00"+ref)
	fileProblems.Unlock()
}

func clearFileProblems() {
	fileProblems.Lock()
	fileProblems.m = map[string]fileProblem{}
	fileProblems.Unlock()
}

func fileHasProblem(kind, ref string, now time.Time) bool {
	fileProblems.Lock()
	defer fileProblems.Unlock()
	p, ok := fileProblems.m[kind+"\x00"+ref]
	return ok && now.Before(p.until)
}

func listFileProblems() []fileProblem {
	fileProblems.Lock()
	defer fileProblems.Unlock()
	out := []fileProblem{}
	for key, p := range fileProblems.m {
		if time.Since(p.until) > 10*time.Minute { // not seen again: solved, or the file is gone
			delete(fileProblems.m, key)
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At+out[i].Ref > out[j].At+out[j].Ref })
	return out
}

// fileRefName names a file for an administrator: the session of a recording, the id of an addon.
func fileRefName(kind, ref string) string {
	if kind == fileKindRecording {
		var id int64
		if db.QueryRow(`SELECT session_id FROM session_recordings WHERE path=?`, ref).Scan(&id) == nil {
			return fmt.Sprintf("#%d", id)
		}
		return "?"
	}
	if kind == fileKindAddon {
		if a, ok := parseAddonFileRef(ref); ok {
			if a.Owner > 0 {
				return a.ID + " (" + usernameOf(a.Owner) + ")"
			}
			return a.ID
		}
	}
	return ref
}

// ─── ONE PASS ────────────────────────────────────────

// fileStorageTick does everything that is due and reports whether more work waits.
func fileStorageTick(ctx context.Context, now time.Time) (more bool) {
	fileWorkMu.Lock()
	defer fileWorkMu.Unlock()
	if fileStorageHandsOff() || !fileStorageInUse() {
		return false
	}
	st, err := readFileState()
	if err != nil {
		logLine("file storage: %v", err)
		return false
	}
	on := fileStorageOn()
	if on && st.EnabledAt == "" { // turned on through WRM_FILE_STORAGE
		st, _ = updateFileState(func(s *fileStorageState) {
			if s.EnabledAt == "" {
				s.EnabledAt = now.UTC().Format(time.RFC3339)
			}
		})
	}
	fileHousekeeping(now, on)
	mine := *st.mine()
	if t, ok := parseTS(mine.NextTry); ok && now.Before(t) && t.Sub(now) <= time.Hour { // a clock set back does not stop it for long
		return false
	}
	moving := st.Move != nil && st.Move.Status == "running"
	if isLeader() {
		fileDeletes(ctx, now)
	}
	if !on && !moving {
		return false
	}
	var target Storage
	if on {
		target, err = pinnedFileStorage(settingInt("file_storage_id"))
	}
	if err == nil && on {
		err = uploadNewFiles(ctx, target, st.EnabledAt, now)
	}
	if err == nil && moving {
		more, err = moveFiles(ctx, target, *st.Move, now)
	}
	if err == nil && on {
		// After a failure only a complete check proves that the storage works again.
		t, ok := parseTS(st.ProbeAt)
		if mine.Failures > 0 || isLeader() && (!ok || now.Sub(t) >= fileProbeEvery || st.ProbeErr != "") {
			_, err = probeFileStorage(ctx, target, now)
		}
	}
	fileStorageOutcome(err, now)
	return more && err == nil
}

// fileStorageOutcome keeps the state of the storage, waits longer after every failure and tells
// the administrators when it lasts.
func fileStorageOutcome(workErr error, now time.Time) {
	tell := false
	at := now.UTC().Format(time.RFC3339)
	state, err := readFileState()
	if err != nil { // the next pass tries again
		if workErr != nil {
			logLine("file storage: %s", logSafe(workErr.Error()))
		}
		logLine("file storage: %v", err)
		return
	}
	old := *state.mine()
	if workErr == nil && old.Failures == 0 && old.LastOK != "" {
		if t, ok := parseTS(old.LastOK); ok && now.Sub(t) < 10*time.Minute && !now.Before(t) {
			return // nothing new; do not write to the database every half minute
		}
	}
	reason := ""
	if workErr != nil {
		reason = truncateStr(workErr.Error(), 300)
	}
	_, err = updateFileState(func(all *fileStorageState) {
		st := all.mine()
		if workErr == nil {
			*st = fileWork{LastOK: at}
			return
		}
		if st.Failures == 0 {
			st.FailSince = at
		}
		wait := 30 * time.Minute
		if st.Failures < 6 {
			wait = 30 * time.Second << st.Failures
		}
		st.Failures++
		st.LastError, st.NextTry = reason, now.UTC().Add(wait).Format(time.RFC3339)
		if since, ok := parseTS(st.FailSince); ok && now.Sub(since) >= fileNotifyAfter && !all.notifiedLately(now) {
			st.NotifiedAt, tell = at, true
		}
	})
	if err != nil {
		logLine("file storage: %v", err)
	}
	if workErr == nil {
		if old.Failures > 0 {
			log.Printf("file storage: works again")
			auditLogAs(nil, 0, "system", "file_storage.recovered", clusterNodeName(), map[string]interface{}{"failing_since": old.FailSince})
		}
		return
	}
	if old.Failures == 0 {
		log.Printf("file storage: %s", logSafe(reason))
		auditLogAs(nil, 0, "system", "file_storage.upload_failed", clusterNodeName(), map[string]interface{}{"error": reason})
	}
	if !tell || !fileStorageOn() {
		return
	}
	if name := clusterNodeName(); name != "" {
		reason = name + ": " + reason
	}
	for _, id := range activeAdminIDs() {
		notifyUser(id, "file_storage.failed", func(lang string) (string, string) {
			if lang == "hr" {
				return "WRM ne može spremati datoteke", "Spremište datoteka ne radi: " + reason + " Nove snimke zasad ostaju na WRM poslužitelju i ništa se ne gubi. Pogledaj Administracija → Spremište datoteka."
			}
			return "WRM cannot store files", "The file storage does not work: " + reason + " New recordings stay on the WRM server for now and nothing is lost. See Admin → File storage."
		})
	}
}

// ─── UPLOADS ─────────────────────────────────────────

type recordingFile struct {
	ID                 int64
	Path, SHA, Created string
	Size               int64
}

// recordingsToStore lists recordings without an object in the storage, from the given time and
// after the given row. With a storage id, those in another storage are listed as well.
func recordingsToStore(since string, afterID int64, storageID int) ([]recordingFile, error) {
	rows, err := db.Query(`SELECT r.id, r.path, r.sha256, r.size_bytes, r.created_at FROM session_recordings r
		WHERE r.id > ? AND r.created_at >= ? AND NOT EXISTS (SELECT 1 FROM file_objects o WHERE o.kind=? AND o.ref=r.path AND o.state=? AND (?=0 OR o.storage_id=?))
		ORDER BY r.id LIMIT ?`, afterID, since, fileKindRecording, fileStored, storageID, storageID, fileUploadPageLen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recordingFile
	for rows.Next() {
		var f recordingFile
		if err := rows.Scan(&f.ID, &f.Path, &f.SHA, &f.Size, &f.Created); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// localRecording: is the recording a regular file on this server?
func localRecording(rel string) (string, bool) {
	abs, ok := recordingAbsPath(rel)
	if !ok {
		return "", false
	}
	st, err := os.Stat(abs)
	return abs, err == nil && st.Mode().IsRegular()
}

var errNotHere = errors.New("the file is not on this server")

// storeRecording uploads one recording and then removes the local file.
func storeRecording(ctx context.Context, s Storage, f recordingFile) error {
	abs, here := localRecording(f.Path)
	if !here {
		return errNotHere
	}
	if _, err := storeFile(ctx, s, fileUpload{Kind: fileKindRecording, Ref: f.Path, SHA256: f.SHA,
		Open: openLocal(abs)}); err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		// Somebody may be watching it (Windows). The next housekeeping removes it.
		log.Printf("file storage: the uploaded recording stays on this server for now: %v", err)
	}
	return nil
}

// uploadNewFiles uploads every recording made since the storage was turned on, and every addon
// and draft whose current version is not there. It stops at the first error of the storage.
func uploadNewFiles(ctx context.Context, s Storage, since string, now time.Time) error {
	for after := int64(0); ; {
		list, err := recordingsToStore(since, after, 0)
		if err != nil {
			return err
		}
		for _, f := range list {
			after = f.ID
			if fileHasProblem(fileKindRecording, f.Path, now) {
				continue
			}
			if err := oneFile(fileKindRecording, f.Path, now, storeRecording(ctx, s, f)); err != nil {
				return err
			}
		}
		if len(list) < fileUploadPageLen {
			break
		}
	}
	addons, err := addonsToStore(0)
	if err != nil {
		return err
	}
	for _, u := range addons {
		if fileHasProblem(u.Kind, u.Ref, now) {
			continue
		}
		_, err := u.store(ctx, s)
		if err := oneFile(u.Kind, u.Ref, now, err); err != nil {
			return err
		}
	}
	return nil
}

// oneFile sorts out the result of one file: only an error of the storage is passed on.
func oneFile(kind, ref string, now time.Time, err error) error {
	switch {
	case err == nil:
		clearFileProblem(kind, ref)
	case errors.Is(err, errNotHere), errors.Is(err, errFileCancelled):
	case isFileProblem(err):
		noteFileProblem(kind, ref, err, now)
	default:
		return err
	}
	return nil
}

// ─── MOVES ───────────────────────────────────────────

// fileMoveFailed remembers the files the running move could not do, so that the move comes to its
// end. After a restart they are tried once more. With several nodes fileMoveElsewhere has the files
// that are not on this disk and that the leader may find in another storage; a node that becomes
// the leader (fileMoveLeads) looks at them again. Guarded by fileWorkMu.
var (
	fileMoveFailed    = map[string]bool{}
	fileMoveElsewhere = map[string]bool{}
	fileMoveLeads     bool
	fileMoveID        string
)

var errMoveUnsuitable = errors.New("the setting was changed during the move")

// moveFiles works on the running move for a while.
func moveFiles(ctx context.Context, target Storage, run fileMoveRun, now time.Time) (more bool, err error) {
	if (run.Direction == "up") != fileStorageOn() {
		finishMove("stopped", errMoveUnsuitable.Error())
		return false, nil
	}
	if run.Direction == "down" && clusterOn() {
		if len(cluster.others()) > 0 {
			finishMove("stopped", errMoveDownNodes.Error())
			return false, nil
		}
		if !isLeader() {
			return false, nil
		}
	}
	if fileMoveID != run.ID {
		fileMoveID, fileMoveFailed, fileMoveElsewhere, fileMoveLeads = run.ID, map[string]bool{}, map[string]bool{}, false
		updateMove((*fileMoveRun).begin)
	}
	started := time.Now()
	step := moveUpStep
	if run.Direction == "down" {
		step = moveDownStep
	}
	for {
		if leads := isLeader(); leads != fileMoveLeads {
			fileMoveLeads, fileMoveElsewhere = leads, map[string]bool{}
		}
		did, err := step(ctx, target, now)
		if err != nil {
			return false, err // the move goes on when the storage works again
		}
		st, err := readFileState()
		if err != nil {
			return false, err
		}
		if !did && !moveDoneHere(target) {
			return false, nil // the other nodes are still at work
		}
		if !did {
			status := "done"
			if st.Move != nil && st.Move.Failed > 0 {
				status = "failed"
			}
			finishMove(status, "")
			return false, nil
		}
		if st.Move == nil || st.Move.Status != "running" { // stopped by an administrator
			return false, nil
		}
		if time.Since(started) >= fileMoveSlice {
			return true, nil
		}
	}
}

func updateMove(change func(*fileMoveRun)) {
	if _, err := updateFileState(func(st *fileStorageState) {
		if st.Move != nil {
			change(st.Move)
		}
	}); err != nil {
		logLine("file storage: %v", err)
	}
}

// moved counts one file of the running move.
func moved(kind, ref string, size int64, now time.Time, err error) error {
	key := kind + "\x00" + ref
	switch {
	case err == nil:
		clearFileProblem(kind, ref)
		updateMove(func(m *fileMoveRun) { m.Done++; m.Bytes += size })
	case errors.Is(err, errNotHere):
		fileMoveFailed[key] = true
		updateMove(func(m *fileMoveRun) { m.Missing++ })
	case errors.Is(err, errFileCancelled):
	case isFileProblem(err):
		fileMoveFailed[key] = true
		noteFileProblem(kind, ref, err, now)
		updateMove(func(m *fileMoveRun) { m.fail(truncateStr(err.Error(), 300)) })
	default:
		return err
	}
	return nil
}

// finishMove ends the run and writes its one entry in the audit log.
func finishMove(status, reason string) {
	var run fileMoveRun
	ended := false
	if _, err := updateFileState(func(st *fileStorageState) {
		if st.Move == nil || st.Move.Status != "running" {
			return
		}
		st.Move.Status, st.Move.FinishedAt = status, nowRFC()
		if status != "stopped" { // files may have come and gone since they were counted
			st.Move.Total = st.Move.Done + st.Move.Failed + st.Move.Missing
		}
		if reason != "" {
			st.Move.LastError = reason
		}
		run, ended = *st.Move, true
	}); err != nil {
		logLine("file storage: %v", err)
	}
	if !ended {
		return
	}
	action := "file_storage.moved"
	if status != "done" {
		action = "file_storage.move_" + status
	}
	auditLogAs(nil, run.UserID, run.By, action, map[string]string{"up": "to the storage", "down": "to the local disk"}[run.Direction],
		map[string]interface{}{"started_at": run.StartedAt, "files": run.Done, "bytes": run.Bytes, "failed": run.Failed, "not_on_this_server": run.Missing, "error": run.LastError})
}

// moveUpStep stores one local file, or one that is in another storage, in the current storage.
func moveUpStep(ctx context.Context, target Storage, now time.Time) (bool, error) {
	for after := int64(0); ; {
		list, err := recordingsToStore("", after, target.ID)
		if err != nil {
			return false, err
		}
		for _, f := range list {
			after = f.ID
			key := fileKindRecording + "\x00" + f.Path
			if fileMoveFailed[key] || fileMoveElsewhere[key] {
				continue
			}
			err := storeRecording(ctx, target, f)
			if errors.Is(err, errNotHere) && fileMoveLeads {
				err = restoreObject(ctx, target, fileKindRecording, f.Path)
			}
			if clusterOn() && errors.Is(err, errNotHere) { // another node may have it (moveDoneHere)
				fileMoveElsewhere[key] = true
				continue
			}
			return true, moved(fileKindRecording, f.Path, f.Size, now, err)
		}
		if len(list) < fileUploadPageLen {
			break
		}
	}
	addons, err := addonsToStore(target.ID)
	if err != nil {
		return false, err
	}
	for _, u := range addons {
		key := u.Kind + "\x00" + u.Ref
		if fileMoveFailed[key] || fileMoveElsewhere[key] {
			continue
		}
		size, err := u.store(ctx, target)
		if clusterOn() && errors.Is(err, errNotHere) {
			fileMoveElsewhere[key] = true
			continue
		}
		return true, moved(u.Kind, u.Ref, size, now, err)
	}
	return false, nil
}

// restoreObject copies a file from the storage it is in to the current one. It is decrypted and
// encrypted again on the way and never written to the disk in plain text.
func restoreObject(ctx context.Context, target Storage, kind, ref string) error {
	o, found, err := fileObjectFor(kind, ref)
	if err != nil {
		return err
	}
	if !found || o.StorageID == target.ID {
		return errNotHere
	}
	_, err = storeFile(ctx, target, fileUpload{Kind: kind, Ref: ref, Content: o.Content, SHA256: o.SHA256,
		Open: func() (io.ReadCloser, error) { return openStoredFile(ctx, o) }})
	return err
}

// moveDownStep brings one file back to the local disk and gives its object up.
func moveDownStep(ctx context.Context, _ Storage, now time.Time) (bool, error) {
	for after := ""; ; {
		list, err := queryFileObjects(`state=? AND id > ? ORDER BY id LIMIT ?`, fileStored, after, fileUploadPageLen)
		if err != nil {
			return false, err
		}
		for _, o := range list {
			after = o.ID
			if fileMoveFailed[o.Kind+"\x00"+o.Ref] {
				continue
			}
			if o.Kind == fileKindRecording {
				err = bringRecordingBack(ctx, o)
			} else {
				err = bringAddonBack(ctx, o)
			}
			return true, moved(o.Kind, o.Ref, o.Size, now, err)
		}
		if len(list) < fileUploadPageLen {
			return false, nil
		}
	}
}

func bringRecordingBack(ctx context.Context, o fileObject) error {
	abs, ok := recordingAbsPath(o.Ref)
	if !ok {
		return fileProblemf("the recording has no valid file name")
	}
	if _, here := localRecording(o.Ref); here {
		if sum, _ := fileSHA256(abs); sum != o.SHA256 {
			return fileProblemf("another file with the name of this recording is on the server; it was not overwritten")
		}
	} else if err := fetchRecording(ctx, o, abs); err != nil {
		return err
	}
	fileStep("local")
	return forgetFileObject(o.ID)
}

// fetchRecording writes an object to the disk: first under another name, then checked on the disk
// itself, and only then in its place.
func fetchRecording(ctx context.Context, o fileObject, abs string) error {
	f, err := openStoredFile(ctx, o)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return err
	}
	part := abs + filePartSuffix
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- recordingAbsPath keeps it inside the recordings directory
	if err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	fileStep("fetched")
	if err == nil {
		if sum, _ := fileSHA256(part); sum != o.SHA256 {
			err = errors.New("the file written to the local disk differs from what was read; check the disk")
		}
	}
	if err == nil {
		err = os.Rename(part, abs)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	return syncDir(filepath.Dir(abs))
}

const filePartSuffix = ".wrm-part"

// ─── DELETIONS ───────────────────────────────────────

// fileDeletes removes the objects of deleted files. Their keys are already gone, so what is left
// is unreadable; the objects are removed to give the space back.
func fileDeletes(ctx context.Context, now time.Time) {
	list, err := queryFileObjects(`state=? AND next_at <= ? ORDER BY next_at, id LIMIT ?`, fileDeleting, now.UTC().Format(time.RFC3339), fileDeletesPass)
	if err != nil {
		logLine("file storage: %v", err)
		return
	}
	ctx = withStorageSource(ctx, "files")
	clients := map[int]*s3Client{}
	broken := map[int]error{}
	for _, o := range list {
		if _, known := clients[o.StorageID]; !known && broken[o.StorageID] == nil {
			s, err := pinnedFileStorage(o.StorageID)
			if err == nil {
				clients[o.StorageID], err = s.clientFor()
			}
			if err != nil {
				broken[o.StorageID] = err
			}
		}
		err := broken[o.StorageID]
		if err == nil {
			dctx, cancel := context.WithTimeout(ctx, time.Minute)
			err = deleteObject(dctx, clients[o.StorageID], o)
			cancel()
			var e *s3Error
			if err != nil && (!errors.As(err, &e) || e.Status >= 500) {
				broken[o.StorageID] = err // it does not answer: do not wait for it once per object
			}
		}
		if err == nil {
			fileStep("deleted")
			if _, err := db.Exec(`DELETE FROM file_objects WHERE id=? AND state=?`, o.ID, fileDeleting); err != nil {
				log.Printf("file storage: %v", err)
			}
			continue
		}
		wait := 6 * time.Hour
		if o.Attempts < 9 {
			wait = time.Minute << o.Attempts
		}
		if _, err := db.Exec(`UPDATE file_objects SET attempts=attempts+1, next_at=?, last_error=? WHERE id=?`,
			now.UTC().Add(wait).Format(time.RFC3339), truncateStr(err.Error(), 300), o.ID); err != nil {
			log.Printf("file storage: %v", err)
		}
	}
}

// deleteObject removes an object, by its version where the bucket keeps versions.
func deleteObject(ctx context.Context, c *s3Client, o fileObject) error {
	err := c.deleteVersion(ctx, o.Key, o.Version)
	var e *s3Error
	if errors.As(err, &e) && (e.Code == "NoSuchKey" || e.Code == "NoSuchVersion") {
		return nil // already gone
	}
	return err
}

// ─── HOUSEKEEPING ────────────────────────────────────

// fileHousekeeping runs at the first pass and once an hour: objects whose recording or addon is
// gone, uploads a crash interrupted, and local copies left after an upload.
func fileHousekeeping(now time.Time, on bool) {
	fileKeeping.Lock()
	due := fileKeeping.last.IsZero() || now.Sub(fileKeeping.last) >= time.Hour || now.Before(fileKeeping.last)
	if due {
		fileKeeping.last = now
	}
	fileKeeping.Unlock()
	if !due {
		return
	}
	if on {
		defer removeUploadedLocalFiles()
	}
	if !isLeader() {
		return
	}
	if err := forgetFileObjects(`state=? AND created_at < ?`, fileUploading, now.UTC().Add(-fileUploadStale).Format(time.RFC3339)); err != nil {
		logLine("file storage: %v", err)
	}
	if err := forgetFileObjects(`kind=? AND state=? AND NOT EXISTS (SELECT 1 FROM session_recordings r WHERE r.path=file_objects.ref)`, fileKindRecording, fileStored); err != nil {
		logLine("file storage: %v", err)
	}
	forgetRemovedAddons()
}

// removeUploadedLocalFiles removes local recordings whose upload was confirmed but whose file
// stayed (a crash, or a file that was open). The checksum decides, not the name.
func removeUploadedLocalFiles() {
	root := recordingsDir()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return fs.SkipAll // no recordings on this server
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if o, found, err := fileObjectFor(fileKindRecording, rel); err == nil && found {
			if sum, _ := fileSHA256(p); sum == o.SHA256 {
				if err := os.Remove(p); err != nil { // #nosec G122 -- WRM's own recordings directory; the object with the same content is confirmed
					log.Printf("file storage: %v", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		logLine("file storage: %v", err)
	}
}

// ─── CHECKS ──────────────────────────────────────────

// fileBacklog counts the recordings that wait on this server for their upload, and since when.
func fileBacklog(st fileStorageState) (n int, bytes int64, oldest string) {
	if !fileStorageOn() || st.EnabledAt == "" {
		return 0, 0, ""
	}
	for after := int64(0); ; {
		list, err := recordingsToStore(st.EnabledAt, after, 0)
		if err != nil {
			return n, bytes, oldest
		}
		for _, f := range list {
			after = f.ID
			if _, here := localRecording(f.Path); here {
				n++
				bytes += f.Size
				if oldest == "" || f.Created < oldest {
					oldest = f.Created
				}
			}
		}
		if len(list) < fileUploadPageLen {
			return n, bytes, oldest
		}
	}
}

// fileStoragePosture tells whether recordings reach the storage and come back intact.
func fileStoragePosture(strict bool, now time.Time) []postureCheck {
	if !fileStorageInUse() {
		return nil
	}
	c := postureCheck{ID: "file_storage", Kind: "check", Status: "ok", Value: "ok"}
	st, err := readFileState()
	bad := func(value string, count int) []postureCheck {
		c.Status, c.Value, c.Count = "warn", value, count
		if strict && settingBool("session_recording") {
			c.Status = "bad"
		}
		return []postureCheck{c}
	}
	var damaged int
	if err == nil {
		err = db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE state=? AND damaged_at != ''`, fileStored).Scan(&damaged)
	}
	if err != nil { // nothing is known: that must not look like a storage without problems
		logLine("file storage: %v", err)
		return bad("unknown", 0)
	}
	if damaged > 0 {
		return bad("damaged", damaged)
	}
	if fileStorageProblem() != nil {
		return bad("target", 0)
	}
	if fileStorageOn() {
		w, _ := st.shown()
		if since, ok := parseTS(w.FailSince); ok && now.Sub(since) >= fileNotifyAfter {
			return bad("failing", int(now.Sub(since)/time.Minute))
		}
		if f := filesEverywhere(st); f.Waiting > 0 {
			if t, ok := parseTS(f.Oldest); ok && now.Sub(t) >= fileBacklogLate {
				return bad("backlog", f.Waiting)
			}
		}
	}
	var late int
	db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE state=? AND updated_at < ?`, fileDeleting, now.UTC().Add(-fileDeletesLate).Format(time.RFC3339)).Scan(&late)
	if late > 0 {
		c.Status, c.Value, c.Count = "warn", "deletes", late
	}
	return []postureCheck{c}
}

// probeFileStorage writes a small encrypted object, reads it back and deletes it. Writing and
// reading must work; a storage that refuses to delete can be used, but keeps what was deleted.
func probeFileStorage(ctx context.Context, s Storage, now time.Time) (fileStorageState, error) {
	ctx, cancel := context.WithTimeout(withStorageSource(ctx, "files"), 2*time.Minute)
	defer cancel()
	got := fileStorageState{Deletable: "unknown"}
	workErr := func() error {
		c, err := s.clientFor()
		if err != nil {
			return err
		}
		dir, err := fileWorkDir()
		if err != nil {
			return fmt.Errorf("create the work directory: %w", err)
		}
		defer os.RemoveAll(dir)
		return probeObject(ctx, c, filepath.Join(dir, "probe"), &got)
	}()
	if workErr != nil {
		got.ProbeErr = truncateStr(workErr.Error(), 300)
	}
	if !isLeader() { // what this node could not do is in its own part of the state
		return got, workErr
	}
	st, err := updateFileState(func(st *fileStorageState) {
		st.ProbeAt = now.UTC().Format(time.RFC3339)
		st.ProbeErr, st.Deletable, st.DeleteErr, st.Versioned = got.ProbeErr, got.Deletable, got.DeleteErr, got.Versioned
	})
	if workErr == nil {
		workErr = err
	}
	return st, workErr
}

func probeObject(ctx context.Context, c *s3Client, path string, got *fileStorageState) error {
	id := newFileObjectID()
	content := "WRM checks with this object that it can write, read and delete files in this storage.\n"
	sealed, err := sealUpload(fileUpload{Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }}, id, path)
	if err != nil {
		return err
	}
	folder, err := fileStorageFolder()
	if err != nil {
		return err
	}
	o := fileObject{ID: id, Key: folder + "/" + id, Size: sealed.Size, Stored: sealed.Stored, SHA256: sealed.SHA256}
	hdr, err := putSealed(ctx, c, o.Key, path, sealed)
	if err != nil {
		return fmt.Errorf("a test object could not be written: %w", err)
	}
	if o.Version = objectVersion(hdr); o.Version != "" {
		got.Versioned = true
	}
	defer func() {
		switch err := deleteObject(ctx, c, o); {
		case err == nil:
			got.Deletable = "yes"
		case deleteRefused(err):
			got.Deletable, got.DeleteErr = "no", truncateStr(err.Error(), 300)
		default:
			got.DeleteErr = truncateStr(err.Error(), 300)
		}
	}()
	resp, err := c.get(ctx, o.Key, "")
	if err != nil {
		return fmt.Errorf("the test object could not be read back: %w", err)
	}
	f, err := openSealed(resp.Body, id, sealed.Key, o.Size, o.SHA256, nil)
	if err == nil {
		_, err = io.Copy(io.Discard, f)
		f.Close()
	}
	if err != nil {
		return fmt.Errorf("the test object came back changed: %w", err)
	}
	return nil
}
