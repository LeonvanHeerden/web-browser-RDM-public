package main

// Shared file storage (access platform plan A5c).
//
// Session recordings and addon files can live in an S3-compatible storage instead of on the disk
// of the WRM server. Every object is encrypted before it is uploaded (file_storage_crypto.go) and
// has a random name, so the storage provider learns only how many objects there are, how large
// they are and when they were written. The local disk stays the default. The shared storage is the
// base for several WRM nodes: a recording made on one of them plays on every other one, and an
// addon installed on one runs on every other one.
//
// Everything WRM writes to a disk, and where it belongs:
//
//	shared (this file)
//	  session recordings                  <recordings>/YYYY/MM/*.gz   evidence; any node must play them
//	  organisation and personal addons    <db>.addons/<id>, .users/   any node must run them; the local
//	                                                                  folder stays as a checked copy
//	  addon drafts of the assistant       <db>.addons/.drafts/<id>    work a user continues on any node
//
//	local to one node, by nature
//	  the database, its WAL and copies    DB_PATH                     has its own way to several nodes
//	  the encryption key, wrapped keys    <db>.key …                  must never leave with the data
//	  TLS certificate, key, HTTPS config                              belongs to the address of one node
//	  the first-start setup code                                      for whoever sits at this server
//	  Bitwarden CLI profile and runtime   <db>.bitwarden …            a sign-in that lives in this process
//	  Medium runtime tree                 <db>.medium                 tools and keys of a running deployment
//	  OpenCode runtime, sandbox, PID                                  downloaded program and its processes
//	  addon apps, containers, sockets                                 run on this node
//	  backup, restore, upload work dirs   .wrm-*-<db>-*               temporary, removed at the end
//	  diagnostics, health probe files                                 describe this node
//	  SIEM file destination                                           a log path the operator chose here
//	  service files, updater, release     the WRM program itself      installed per node
//
// Uploads to servers and files in the chat are streamed or kept in memory and never written to
// the disk; settings, themes, logos and file edit history are in the database.
//
// Rules this code keeps:
//
//   - a live session never depends on the storage. A recording is written to the local disk and
//     uploaded after the session has ended;
//   - a local file is removed only after the object was read back, decrypted with the key from the
//     database and compared with the checksum of the recording;
//   - every step can be interrupted. The state is in file_objects, and each run compares the disk,
//     the database and the storage again instead of trusting that the last one came to its end;
//   - an object that is changed, shortened or exchanged is refused; a storage that does not answer
//     only makes things wait.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	fileKindRecording = "recording"
	fileKindAddon     = "addon"
	fileKindDraft     = "addon_draft"

	fileUploading = "uploading"
	fileStored    = "stored"
	fileDeleting  = "deleting"
	fileRemoved   = "removed" // a discarded draft: tells other nodes to remove their copy; has no object

	fileMaxObject     = 5 << 30 // the largest single PutObject S3 accepts
	fileUploadTimeout = 2 * time.Hour
	fileUploadStale   = 3 * time.Hour // longer than any upload may take
)

// fileStorageSettings are changed only through /api/admin/file-storage, which checks them together.
var fileStorageSettings = []string{"file_storage", "file_storage_id", "file_storage_prefix"}

func initFileStorageSchema() {
	ensureTable("file_objects", `CREATE TABLE IF NOT EXISTS file_objects (
		id TEXT PRIMARY KEY,
		kind TEXT NOT NULL DEFAULT '',
		ref TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL DEFAULT 'uploading',
		storage_id INTEGER NOT NULL DEFAULT 0,
		object_key TEXT NOT NULL DEFAULT '',
		version_id TEXT NOT NULL DEFAULT '',
		file_key TEXT NOT NULL DEFAULT '',
		size_bytes INTEGER NOT NULL DEFAULT 0,
		stored_bytes INTEGER NOT NULL DEFAULT 0,
		sha256 TEXT NOT NULL DEFAULT '',
		damaged_at TEXT NOT NULL DEFAULT '',
		attempts INTEGER NOT NULL DEFAULT 0,
		next_at TEXT NOT NULL DEFAULT '',
		last_error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT '')`,
		"id", "kind", "ref", "content", "state", "storage_id", "object_key", "version_id", "file_key", "size_bytes",
		"stored_bytes", "sha256", "damaged_at", "attempts", "next_at", "last_error", "created_at", "updated_at")
	mustExec(`CREATE INDEX IF NOT EXISTS idx_file_objects_ref ON file_objects(kind, ref)`)
	mustExec(`CREATE INDEX IF NOT EXISTS idx_file_objects_state ON file_objects(state)`)
}

// ─── MODE AND STATE ──────────────────────────────────

func fileStorageOn() bool { return getSetting("file_storage") == "s3" }

// fileStorageHandsOff: WRM_FILE_STORAGE=local. A copy of the database, started for a test or as a
// standby, must neither upload nor delete anything in the storage of the real installation. It
// can still read.
func fileStorageHandsOff() bool { return settingLocked("file_storage") && !fileStorageOn() }

// fileStorageInUse: is there anything to look up in the storage at all? Without it, nothing in
// this file changes how WRM works with its local files. When that cannot be read the answer is
// yes: then the files are looked for and checked, and the caller sees the error of the database.
func fileStorageInUse() bool {
	if fileStorageOn() {
		return true
	}
	var one int
	return !errors.Is(db.QueryRow(`SELECT 1 FROM file_objects LIMIT 1`).Scan(&one), sql.ErrNoRows)
}

type fileMoveRun struct {
	ID         string `json:"id"`
	Direction  string `json:"direction"` // up (to the storage), down (to the local disk)
	Status     string `json:"status"`    // running, done, stopped, failed
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	UserID     int    `json:"user_id"`
	By         string `json:"by"`
	Total      int    `json:"total"`
	Done       int    `json:"done"`
	Bytes      int64  `json:"bytes"`
	Failed     int    `json:"failed"`
	Missing    int    `json:"missing"`
	LastError  string `json:"last_error,omitempty"`

	Nodes map[string]*fileMoveNode `json:"nodes,omitempty"` // the part of each node
}

type fileStorageState struct {
	EnabledAt string         `json:"enabled_at,omitempty"` // files from then on are uploaded by themselves
	Pins      map[int]string `json:"pins,omitempty"`       // storage id → fingerprint an administrator confirmed

	ProbeAt   string `json:"probe_at,omitempty"`
	ProbeErr  string `json:"probe_error,omitempty"`
	Deletable string `json:"deletable,omitempty"` // yes, no, unknown
	DeleteErr string `json:"delete_error,omitempty"`
	Versioned bool   `json:"versioned,omitempty"`

	fileWork                      // of a server without other nodes (see mine)
	Nodes    map[string]*fileWork `json:"nodes,omitempty"`

	Move *fileMoveRun `json:"move,omitempty"`
}

var fileStateMu sync.Mutex

// readFileState: an error means that the state is not known. That is not an empty state, which
// has no confirmed addresses and no running move.
func readFileState() (fileStorageState, error) {
	v, err := readInternalSetting(context.Background(), db, "file_storage_state")
	if err != nil {
		return fileStorageState{}, fmt.Errorf("the state of the file storage could not be read: %w", err)
	}
	return parseFileState(v), nil
}

func parseFileState(v string) (st fileStorageState) {
	if v != "" {
		if err := json.Unmarshal([]byte(v), &st); err != nil {
			log.Printf("file storage: stored state is unreadable: %v", err)
		}
	}
	return st
}

// updateFileState changes the state; change must not use db (changeInternal). Nothing is written
// over a state that could not be read.
func updateFileState(change func(*fileStorageState)) (st fileStorageState, err error) {
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	err = changeInternal("file_storage_state", func(old string) (string, error) {
		st = parseFileState(old)
		change(&st)
		b, err := json.Marshal(st)
		return string(b), err
	})
	if err != nil {
		return st, fmt.Errorf("the state of the file storage could not be changed: %w", err)
	}
	return st, nil
}

// ─── TARGET ──────────────────────────────────────────

var (
	errFileStorageGone  = errors.New("the storage does not exist any more")
	errFileStorageAdmin = errors.New("the storage must belong to an active administrator")
	errFileStorageMoved = errors.New("the address, bucket or prefix of the storage was changed. Check it and confirm it in Admin → File storage")
	errFileStorageNew   = errors.New("the storage was not confirmed yet. Save it in Admin → File storage")
)

// loadFileStorage loads a storage by id. It must belong to an active administrator: the owner of
// a storage may change where it points.
func loadFileStorage(id int) (Storage, error) {
	if id <= 0 {
		return Storage{}, errors.New("choose the storage for files")
	}
	var owner, admin int
	err := db.QueryRow(`SELECT s.user_id, (u.is_admin=1 AND u.disabled=0) FROM storages s JOIN users u ON u.id=s.user_id WHERE s.id=?`, id).Scan(&owner, &admin)
	if errors.Is(err, sql.ErrNoRows) {
		return Storage{}, errFileStorageGone
	}
	if err != nil {
		return Storage{}, err
	}
	if admin != 1 {
		return Storage{}, errFileStorageAdmin
	}
	return loadStorage(id, owner)
}

// pinnedFileStorage also refuses a storage whose address changed after an administrator
// confirmed it, so an edited storage cannot silently redirect uploads, reads or deletions.
func pinnedFileStorage(id int) (Storage, error) {
	s, err := loadFileStorage(id)
	if err != nil {
		return s, err
	}
	fp := backupTargetPrint(s)
	st, err := readFileState()
	if err != nil {
		return s, err
	}
	pin := st.Pins[id]
	if pin == "" {
		if id != settingInt("file_storage_id") || !settingLocked("file_storage_id") {
			return s, errFileStorageNew
		}
		// Chosen through WRM_FILE_STORAGE_ID: the first use confirms it.
		_, err = updateFileState(func(st *fileStorageState) { st.pin(id, fp) })
		return s, err
	}
	if !hmac.Equal([]byte(pin), []byte(fp)) {
		return s, errFileStorageMoved
	}
	return s, nil
}

func (st *fileStorageState) pin(id int, print string) {
	if st.Pins == nil {
		st.Pins = map[int]string{}
	}
	st.Pins[id] = print
}

func fileStorageFolder() (string, error) {
	p, err := validateBackupPrefix(getSetting("file_storage_prefix"))
	if err != nil {
		p = "wrm-files"
	}
	id, err := backupInstallID()
	return p + "/" + id, err
}

// fileStoragesUsed lists the storages WRM needs: the one for new files, and every one that still
// holds some.
func fileStoragesUsed() ([]int, error) {
	seen := map[int]bool{}
	var out []int
	add := func(id int) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if fileStorageOn() {
		add(settingInt("file_storage_id"))
	}
	rows, err := db.Query(`SELECT DISTINCT storage_id FROM file_objects WHERE storage_id > 0 ORDER BY storage_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		add(id)
	}
	return out, rows.Err()
}

// fileStorageProblem says why a storage WRM needs must not be used, nil when all is well.
func fileStorageProblem() error {
	ids, err := fileStoragesUsed()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := pinnedFileStorage(id); err != nil {
			return err
		}
	}
	return nil
}

// fileStorageHolds counts the objects WRM still has in a storage.
func fileStorageHolds(id int) (n int, err error) {
	err = db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE storage_id=?`, id).Scan(&n)
	return n, err
}

// ─── OBJECTS ─────────────────────────────────────────

type fileObject struct {
	ID, Kind, Ref, Content, State string
	StorageID                     int
	Key, Version, FileKey         string
	Size, Stored                  int64
	SHA256, DamagedAt             string
	Attempts                      int
	CreatedAt                     string
}

const fileObjectCols = `id, kind, ref, content, state, storage_id, object_key, version_id, file_key, size_bytes, stored_bytes, sha256, damaged_at, attempts, created_at`

func scanFileObject(sc interface{ Scan(...interface{}) error }) (fileObject, error) {
	var o fileObject
	err := sc.Scan(&o.ID, &o.Kind, &o.Ref, &o.Content, &o.State, &o.StorageID, &o.Key, &o.Version, &o.FileKey, &o.Size, &o.Stored,
		&o.SHA256, &o.DamagedAt, &o.Attempts, &o.CreatedAt)
	return o, err
}

func fileObjectByID(id string) (fileObject, error) {
	return scanFileObject(db.QueryRow(`SELECT `+fileObjectCols+` FROM file_objects WHERE id=?`, id))
}

// fileObjectFor returns the stored object of one file.
func fileObjectFor(kind, ref string) (fileObject, bool, error) {
	o, err := scanFileObject(db.QueryRow(`SELECT `+fileObjectCols+` FROM file_objects WHERE kind=? AND ref=? AND state=? ORDER BY created_at DESC, id LIMIT 1`, kind, ref, fileStored))
	if errors.Is(err, sql.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

// queryFileObjects runs a query over fileObjectCols and reads all of it, so that no connection is
// held while the storage is asked.
func queryFileObjects(where string, args ...interface{}) ([]fileObject, error) {
	rows, err := db.Query(`SELECT `+fileObjectCols+` FROM file_objects WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fileObject
	for rows.Next() {
		o, err := scanFileObject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// fileObjectsForget marks every object of a file for deletion. Its key is erased at once, so the
// content is unreadable from then on, even while the storage does not answer. The object itself
// is removed by the background job, which tries again until it succeeds.
func fileObjectsForget(kind, ref string) error {
	return forgetFileObjects(`kind=? AND ref=?`, kind, ref)
}

func forgetFileObject(id string) error { return forgetFileObjects(`id=?`, id) }

func forgetFileObjects(where string, args ...interface{}) error {
	res, err := db.Exec(`UPDATE file_objects SET state=?, file_key='', attempts=0, next_at='', last_error='', updated_at=? WHERE state IN (?,?) AND `+where,
		append([]interface{}{fileDeleting, nowRFC(), fileUploading, fileStored}, args...)...) // #nosec G202 -- constant conditions, values are bound
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		fileStorageWake()
	}
	return nil
}

// ─── UPLOAD ──────────────────────────────────────────

// newFileObjectID names an object: random, so the name tells nothing about the file.
func newFileObjectID() string { return sha256Hex(randomToken(32))[:32] }

// fileStep is replaced in tests, to stop at any point as a crash would.
var fileStep = func(string) {}

// fileProblemError concerns one file only; the next one may still work.
type fileProblemError struct{ msg string }

func (e *fileProblemError) Error() string { return e.msg }

func fileProblemf(format string, args ...interface{}) error {
	return &fileProblemError{fmt.Sprintf(format, args...)}
}

func isFileProblem(err error) bool {
	var p *fileProblemError
	var d *fileDamagedError
	return errors.As(err, &p) || errors.As(err, &d)
}

// openLocal opens a file on this server for its upload. A file that cannot be read concerns no
// other one.
func openLocal(path string) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		f, err := os.Open(path) // #nosec G304 -- recordingAbsPath keeps it inside the recordings directory
		if err != nil {
			return nil, fileProblemf("the local file cannot be read: %v", err)
		}
		return f, nil
	}
}

type fileUpload struct {
	Kind, Ref, Content string
	SHA256             string // of the content as it was recorded; "" = not known
	Open               func() (io.ReadCloser, error)
}

func fileWorkDir() (string, error) {
	p := backupDBFile()
	return newPrivateTempDir(filepath.Dir(p), backupTempPrefix("files", p))
}

// cleanFileWorkDirs removes work directories a crash left behind. They hold encrypted data only.
func cleanFileWorkDirs(dbPath string) {
	dir := filepath.Dir(dbPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), backupTempPrefix("files", dbPath)) {
			err := os.RemoveAll(filepath.Join(dir, e.Name())) // #nosec G703 -- a directory WRM made next to its own database (DB_PATH of the operator)
			if err != nil {
				log.Printf("file storage: cannot remove the leftover directory %q: %v", e.Name(), err) // #nosec G706 -- quoted name with WRM's own prefix
			}
		}
	}
}

// sealUpload writes the encrypted object to path and checks that the content is the recorded one.
func sealUpload(u fileUpload, id, path string) (sealedFile, error) {
	src, err := u.Open()
	if err != nil {
		return sealedFile{}, err
	}
	defer src.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- inside the private work directory
	if err != nil {
		return sealedFile{}, err
	}
	sealed, err := sealFile(out, src, id)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return sealed, fmt.Errorf("encrypt the file: %w", err)
	}
	if u.SHA256 != "" && sealed.SHA256 != u.SHA256 {
		return sealed, fileProblemf("the file on this server is not the one that was recorded (its checksum differs), so it was not uploaded")
	}
	if sealed.Stored > fileMaxObject {
		return sealed, fileProblemf("the file is %s, more than the 5 GB one upload may have", humanSize(sealed.Size))
	}
	return sealed, nil
}

// storeFile uploads one file, reads it back, and only then makes it the current object of the
// file. Every attempt has its own random name and key, so an answer that arrives late, or a
// second node doing the same, can never change an object that is already in use.
func storeFile(ctx context.Context, s Storage, u fileUpload) (fileObject, error) {
	ctx, cancel := context.WithTimeout(withStorageSource(ctx, "files"), fileUploadTimeout)
	defer cancel()
	c, err := s.clientFor()
	if err != nil {
		return fileObject{}, err
	}
	dir, err := fileWorkDir()
	if err != nil {
		return fileObject{}, fmt.Errorf("create the work directory: %w", err)
	}
	defer os.RemoveAll(dir)
	id := newFileObjectID()
	path := filepath.Join(dir, "object")
	sealed, err := sealUpload(u, id, path)
	if err != nil {
		return fileObject{}, err
	}
	wrapped, err := wrapFileKey(sealed.Key)
	if err != nil {
		return fileObject{}, err
	}
	folder, err := fileStorageFolder()
	if err != nil {
		return fileObject{}, err
	}
	now := nowRFC()
	if _, err := db.Exec(`INSERT INTO file_objects (id, kind, ref, content, state, storage_id, object_key, file_key, size_bytes, stored_bytes, sha256, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, u.Kind, u.Ref, u.Content, fileUploading, s.ID, folder+"/"+id, wrapped,
		sealed.Size, sealed.Stored, sealed.SHA256, now, now); err != nil {
		return fileObject{}, err
	}
	fileStep("recorded")
	o, err := finishUpload(ctx, c, id, path, sealed)
	if err != nil {
		if kept, stored := settleUpload(id); stored {
			o, err = kept, nil
		}
	}
	if err != nil {
		return o, err
	}
	fileStep("stored")
	return o, nil
}

// settleUpload is called after an error of finishUpload. An error does not say that the object was
// not stored: the answer to the COMMIT can get lost after the database did it, and then this
// object is the only one left, because the same transaction gave up the one before. So only an
// object that is still "uploading" is given up, and the row says how it ended. When the database
// cannot be asked, nothing is given up; the housekeeping removes uploads that never ended.
func settleUpload(id string) (o fileObject, stored bool) {
	if err := forgetFileObjects(`id=? AND state=?`, id, fileUploading); err != nil {
		logLine("file storage: %v", err)
		return o, false
	}
	o, err := fileObjectByID(id)
	if err != nil {
		logLine("file storage: %v", err)
		return o, false
	}
	return o, o.State == fileStored
}

// putSealed uploads the encrypted object. The storage checks the checksum as well.
func putSealed(ctx context.Context, c *s3Client, key, path string, sealed sealedFile) (http.Header, error) {
	h := http.Header{}
	h.Set("Content-Type", "application/octet-stream")
	h.Set("x-amz-checksum-sha256", base64.StdEncoding.EncodeToString(sealed.StoredSHA))
	return c.putFile(ctx, key, func() (io.ReadCloser, error) { return os.Open(path) }, sealed.Stored, hex.EncodeToString(sealed.StoredSHA), h) // #nosec G304 -- inside the private work directory
}

// objectVersion: the version a versioned bucket gave the object ("" elsewhere).
func objectVersion(hdr http.Header) string {
	if v := hdr.Get("x-amz-version-id"); v != "null" {
		return v
	}
	return ""
}

func finishUpload(ctx context.Context, c *s3Client, id, path string, sealed sealedFile) (fileObject, error) {
	o, err := fileObjectByID(id)
	if err != nil {
		return o, err
	}
	hdr, err := putSealed(ctx, c, o.Key, path, sealed)
	if err != nil {
		return o, fmt.Errorf("upload: %w", err)
	}
	if v := objectVersion(hdr); v != "" {
		if _, err := db.Exec(`UPDATE file_objects SET version_id=? WHERE id=?`, v, id); err != nil {
			return o, err
		}
	}
	fileStep("uploaded")
	// Read it back with the key as the database has it: what is compared is what a later playback
	// will find.
	if o, err = fileObjectByID(id); err != nil {
		return o, err
	}
	f, err := openObject(ctx, c, o, nil)
	if err == nil {
		_, err = io.Copy(io.Discard, f)
		f.Close()
	}
	if err != nil {
		return o, fmt.Errorf("read the uploaded object back: %w", errors.New(err.Error())) // concerns the storage, not this one file
	}
	fileStep("verified")
	return o, commitUpload(&o)
}

// errFileCancelled: the file was deleted while its upload was running.
var errFileCancelled = &fileProblemError{"the file was deleted during the upload"}

func commitUpload(o *fileObject) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowRFC()
	res, err := tx.Exec(`UPDATE file_objects SET state=?, updated_at=? WHERE id=? AND state=?`, fileStored, now, o.ID, fileUploading)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errFileCancelled
	}
	// The object it replaces: an older version of an addon, or the copy in another storage.
	if _, err := tx.Exec(`UPDATE file_objects SET state=?, file_key='', attempts=0, next_at='', updated_at=? WHERE kind=? AND ref=? AND state=? AND id != ?`,
		fileDeleting, now, o.Kind, o.Ref, fileStored, o.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	o.State = fileStored
	return nil
}

// ─── READ ────────────────────────────────────────────

// openObject starts reading an object. done, when set, is told how the reading ended.
func openObject(ctx context.Context, c *s3Client, o fileObject, done func(error)) (*openedFile, error) {
	key, err := unwrapFileKey(o.FileKey)
	if err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, o.Key, "")
	if err != nil {
		var e *s3Error
		if errors.As(err, &e) && e.Code == "NoSuchKey" {
			err = &fileDamagedError{"the object is not in the storage any more"}
			if done != nil {
				done(err)
			}
			return nil, err
		}
		return nil, &fileUnavailableError{err}
	}
	if resp.ContentLength >= 0 && resp.ContentLength != o.Stored {
		resp.Body.Close()
		err := &fileDamagedError{fmt.Sprintf("the object has %d bytes instead of %d", resp.ContentLength, o.Stored)}
		if done != nil {
			done(err)
		}
		return nil, err
	}
	return openSealed(resp.Body, o.ID, key, o.Size, o.SHA256, done)
}

// openStoredFile opens a stored object for use. A damaged one is recorded and reported.
func openStoredFile(ctx context.Context, o fileObject) (*openedFile, error) {
	ctx = withStorageSource(ctx, "files")
	s, err := pinnedFileStorage(o.StorageID)
	if err != nil {
		return nil, &fileUnavailableError{err}
	}
	c, err := s.clientFor()
	if err != nil {
		return nil, &fileUnavailableError{err}
	}
	return openObject(ctx, c, o, func(err error) { fileObjectRead(o, err) })
}

// fileObjectRead records how reading an object ended. The first damaged read raises an alert;
// a later complete one clears the mark (the storage was repaired).
func fileObjectRead(o fileObject, err error) {
	var damaged *fileDamagedError
	switch {
	case err == io.EOF && o.DamagedAt != "":
		db.Exec(`UPDATE file_objects SET damaged_at='', last_error='' WHERE id=?`, o.ID)
	case errors.As(err, &damaged):
		res, dberr := db.Exec(`UPDATE file_objects SET damaged_at=?, last_error=? WHERE id=? AND state=? AND damaged_at=''`, nowRFC(), truncateStr(damaged.reason, 300), o.ID, fileStored)
		if dberr != nil {
			log.Printf("file storage: %v", dberr)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return
		}
		auditLogAs(nil, 0, "system", "file_storage.integrity_failed", o.Kind, map[string]interface{}{"object_id": o.ID, "storage_id": o.StorageID, "reason": damaged.reason})
		raiseAlert("file_storage_damaged", alertInput{Action: "file_storage.integrity_failed", Username: "system"},
			"A file in the file storage is not what WRM stored there ("+fileKindName("en", o.Kind)+"): "+damaged.reason,
			"Datoteka u spremištu datoteka nije ono što je WRM spremio ("+fileKindName("hr", o.Kind)+"): "+damaged.reason, true)
	}
}

func fileKindName(lang, kind string) string {
	names := map[string][2]string{fileKindRecording: {"session recording", "snimka sesije"}, fileKindAddon: {"addon", "addon"}, fileKindDraft: {"addon draft", "nacrt addona"}}
	if lang == "hr" {
		return names[kind][1]
	}
	return names[kind][0]
}

// ─── RECORDINGS ──────────────────────────────────────

var errRecordingMissing = errors.New("the recording file is missing")

// openRecording opens a recording wherever it is: on this server, in the storage, or on the disk of
// another node.
func openRecording(ctx context.Context, rel, sha string) (io.ReadCloser, error) {
	abs, ok := recordingAbsPath(rel)
	if !ok {
		return nil, errRecordingMissing
	}
	for try := 0; ; try++ {
		if f, here, err := openLocalRecording(abs, rel, sha); here {
			return f, err
		}
		o, found, err := fileObjectFor(fileKindRecording, rel)
		if err != nil {
			return nil, err
		}
		if found {
			if sha != "" && o.SHA256 != sha {
				err := &fileDamagedError{"its checksum is not the one of the recording"}
				fileObjectRead(o, err)
				return nil, err
			}
			return openStoredRecording(ctx, o)
		}
		if try > 0 { // the second look finds a file that was just moved back
			return openRecordingAtNode(ctx, rel, sha)
		}
	}
}

// checkedRecordings remembers which large files on this server had the right checksum, so that
// watching one again does not read all of it first. A file that changes its size or its time, or
// is replaced, is checked again.
var checkedRecordings = struct {
	sync.Mutex
	m map[string]os.FileInfo // path + checksum → the file that was checked
}{m: map[string]os.FileInfo{}}

// openLocalRecording opens a recording on this server after comparing all of it with the checksum
// that WRM stored when the session ended. Without a checksum there is nothing to compare. here is
// false when there is no such file that can be opened.
func openLocalRecording(abs, rel, sha string) (rc io.ReadCloser, here bool, err error) {
	f, err := os.Open(abs) // #nosec G304 -- recordingAbsPath keeps it inside the recordings directory
	if err != nil {
		return nil, false, err
	}
	if sha == "" {
		return f, true, nil
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, true, err
	}
	key := abs + "\n" + sha
	checkedRecordings.Lock()
	was := checkedRecordings.m[key]
	checkedRecordings.Unlock()
	if was != nil && os.SameFile(was, st) && was.Size() == st.Size() && was.ModTime().Equal(st.ModTime()) {
		return f, true, nil
	}
	h, small := sha256.New(), bytes.Buffer{}
	to := io.Writer(h)
	if st.Size() <= fileCheckFirst { // sent from memory: exactly what was checked
		to = io.MultiWriter(h, &small)
	}
	if _, err = io.Copy(to, f); err == nil && hex.EncodeToString(h.Sum(nil)) != sha {
		err = &fileDamagedError{"its checksum is not the one of the recording"}
		recordingChanged(rel, err)
	}
	if err == nil && st.Size() > fileCheckFirst {
		if _, err = f.Seek(0, io.SeekStart); err == nil {
			checkedRecordings.Lock()
			if len(checkedRecordings.m) >= 1000 {
				clear(checkedRecordings.m)
			}
			checkedRecordings.m[key] = st
			checkedRecordings.Unlock()
			return f, true, nil
		}
	}
	f.Close()
	if err != nil {
		return nil, true, err
	}
	return io.NopCloser(&small), true, nil
}

// recordingChanged records that the file of a recording on this server is not what WRM wrote.
func recordingChanged(rel string, reason error) {
	var session int
	db.QueryRow(`SELECT session_id FROM session_recordings WHERE path=?`, rel).Scan(&session)
	auditLogRef(nil, 0, "system", "recording.integrity_failed", rel, map[string]interface{}{"reason": reason.Error(), "node": clusterNodeName()}, auditRef{SessionID: session})
}

// Up to this size the whole recording is checked before the first byte is sent. A larger one is
// streamed: every part is still checked before it is sent, and a damaged one breaks off.
const fileCheckFirst = 8 << 20

func openStoredRecording(ctx context.Context, o fileObject) (io.ReadCloser, error) {
	f, err := openStoredFile(ctx, o)
	if err != nil {
		return nil, err
	}
	if o.Size <= fileCheckFirst {
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(b)), nil
	}
	if o.DamagedAt == "" {
		return f, nil
	}
	// It was damaged before: check all of it first, so that the answer is a clear one.
	_, err = io.Copy(io.Discard, f)
	f.Close()
	if err != nil {
		return nil, err
	}
	return openStoredFile(ctx, o)
}

// isStorageError: the storage failed or the object is damaged, as opposed to a recording that
// was cut off by a crash.
func isStorageError(err error) bool {
	var u *fileUnavailableError
	var d *fileDamagedError
	var n *nodeAwayError
	return errors.As(err, &u) || errors.As(err, &d) || errors.As(err, &n)
}

// recordingOpenError answers a failed playback.
func recordingOpenError(w http.ResponseWriter, err error) {
	var unavailable *fileUnavailableError
	var away *nodeAwayError
	switch {
	case errors.Is(err, errRecordingMissing):
		jsonError(w, "Recording file is missing", http.StatusNotFound)
	case errors.As(err, &away):
		jsonError(w, "The recording cannot be opened: "+away.Error()+".", http.StatusServiceUnavailable)
	case errors.As(err, &unavailable):
		log.Printf("recording: %s", logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
		jsonError(w, "The file storage with this recording does not answer. Try again later; Admin → File storage shows the reason.", http.StatusServiceUnavailable)
	default:
		log.Printf("recording: %s", logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
		jsonError(w, "Recording: "+err.Error(), http.StatusInternalServerError)
	}
}
