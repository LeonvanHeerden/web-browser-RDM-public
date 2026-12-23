package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fileStub is an S3 bucket that can fail in the ways a real one does.
type fileStub struct {
	*s3Stub
	mu        sync.Mutex
	down      bool // answers 503
	denyPut   bool
	denyDel   bool
	versions  bool
	deleted   []string // key@version
	gets      int
	onPut     func()
	cutAt     int // a GET breaks off after so many bytes
	url       string
	putBodies int
}

func (f *fileStub) set(change func()) { f.mu.Lock(); change(); f.mu.Unlock() }

func (f *fileStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down, denyPut, denyDel, versions, onPut, cutAt := f.down, f.denyPut, f.denyDel, f.versions, f.onPut, f.cutAt
	if r.Method == http.MethodGet {
		f.gets++
	}
	if r.Method == http.MethodPut {
		f.putBodies++
	}
	f.mu.Unlock()
	switch {
	case down:
		f.fail(w, http.StatusServiceUnavailable, "SlowDown", "try later")
	case denyPut && r.Method == http.MethodPut:
		f.fail(w, http.StatusForbidden, "AccessDenied", "Access Denied")
	case denyDel && r.Method == http.MethodDelete:
		f.fail(w, http.StatusForbidden, "AccessDenied", "Access Denied")
	case r.Method == http.MethodPut:
		if onPut != nil {
			onPut()
		}
		if versions {
			w.Header().Set("x-amz-version-id", "v1")
		}
		f.s3Stub.ServeHTTP(w, r)
	case r.Method == http.MethodDelete:
		f.set(func() {
			f.deleted = append(f.deleted, strings.TrimPrefix(r.URL.Path, "/"+f.bucket+"/")+"@"+r.URL.Query().Get("versionId"))
		})
		f.s3Stub.ServeHTTP(w, r)
	case r.Method == http.MethodGet && cutAt > 0:
		f.s3Stub.mu.Lock()
		body := f.objects[strings.TrimPrefix(r.URL.Path, "/"+f.bucket+"/")]
		f.s3Stub.mu.Unlock()
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Write(body[:min(cutAt, len(body))])
		panic(http.ErrAbortHandler)
	default:
		f.s3Stub.ServeHTTP(w, r)
	}
}

func (f *fileStub) keys() []string {
	f.s3Stub.mu.Lock()
	defer f.s3Stub.mu.Unlock()
	var out []string
	for k := range f.objects {
		out = append(out, k)
	}
	return out
}

// change replaces the stored bytes of an object without WRM knowing.
func (f *fileStub) change(o fileObject, with func([]byte) []byte) {
	f.s3Stub.mu.Lock()
	defer f.s3Stub.mu.Unlock()
	k := "team/" + o.Key
	f.objects[k] = with(append([]byte(nil), f.objects[k]...))
}

type fileEnv struct {
	t       *testing.T
	stub    *fileStub
	admin   *testClient
	storage int
	node    string // data directory of the node the test acts as
	now     time.Time
}

func resetFileStorage() {
	for _, k := range fileStorageSettings {
		s, _ := settingSpecFor(k)
		setSetting(k, s.Default)
	}
	db.Exec(`DELETE FROM file_objects`)
	db.Exec(`DELETE FROM session_recordings WHERE path LIKE 'v1455/%'`)
	setInternal("file_storage_state", "")
	forgetNode()
	fileStep = func(string) {}
}

// forgetNode drops what a process keeps in memory, as a restart does.
func forgetNode() {
	clearFileProblems()
	addonReady.Clear()
	fileMoveID, fileMoveFailed = "", map[string]bool{}
	fileKeeping.Lock()
	fileKeeping.last = time.Time{}
	fileKeeping.Unlock()
}

func newFileEnv(t *testing.T, name string) *fileEnv {
	t.Helper()
	resetFileStorage()
	t.Cleanup(resetFileStorage)
	setSetting("storages_enabled", "1")
	e := &fileEnv{t: t, stub: &fileStub{s3Stub: newS3Stub(t, "files-bucket", "AKIAFILES", "files-secret-value")}, now: time.Now()}
	s3 := httptest.NewServer(e.stub)
	t.Cleanup(s3.Close)
	e.stub.url = s3.URL
	e.on("a")
	e.admin = newTestUser(t, newTestServer(t), "v1455-"+name, true)
	e.storage = e.addStorage(e.admin.userID, "files", s3.URL, "files-bucket", "team")
	confirmStepUp(e.admin)
	return e
}

func (e *fileEnv) addStorage(owner int, name, url, bucket, prefix string) int {
	e.t.Helper()
	res, err := db.Exec(`INSERT INTO storages (user_id, name, endpoint, region, bucket, prefix, access_key, secret) VALUES (?,?,?,?,?,?,?,?)`,
		owner, name, url, "us-east-1", bucket, prefix, "AKIAFILES", encryptValue("files-secret-value"))
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	e.t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, id) })
	return int(id)
}

// on switches to another node: its own data directory, the same database.
func (e *fileEnv) on(node string) {
	e.t.Helper()
	if e.node == "" {
		e.node = e.t.TempDir()
	}
	dir := filepath.Join(filepath.Dir(e.node), "node-"+node)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		e.t.Fatal(err)
	}
	e.node = dir
	e.t.Setenv("DB_PATH", filepath.Join(dir, "wrm.db"))
	e.t.Setenv("WRM_RECORDINGS_DIR", filepath.Join(dir, "recordings"))
	forgetNode()
}

// enable turns the storage on through the API, for everything of the last weeks.
func (e *fileEnv) enable() {
	e.t.Helper()
	if code, body := e.put(map[string]interface{}{"file_storage": "s3", "file_storage_id": e.storage}); code != 200 {
		e.t.Fatalf("enable: %d %s", code, body)
	}
	updateFileState(func(st *fileStorageState) { st.EnabledAt = time.Now().UTC().AddDate(0, 0, -20).Format(time.RFC3339) })
}

func (e *fileEnv) put(v map[string]interface{}) (int, string) { return e.call(e.admin, "PUT", "", v) }

func (e *fileEnv) call(c *testClient, method, path string, v interface{}) (int, string) {
	e.t.Helper()
	var body io.Reader
	if v != nil {
		b, _ := json.Marshal(v)
		body = bytes.NewReader(b)
	}
	resp := c.do(method, "/api/admin/file-storage"+path, body, "application/json")
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *fileEnv) view() map[string]interface{} {
	e.t.Helper()
	code, body := e.call(e.admin, "GET", "", nil)
	var v map[string]interface{}
	if code != 200 || json.Unmarshal([]byte(body), &v) != nil {
		e.t.Fatalf("view: %d %s", code, body)
	}
	return v
}

// tick runs passes until nothing more is to be done.
func (e *fileEnv) tick() {
	for i := 0; fileStorageTick(context.Background(), e.now); i++ {
		if i > 1000 {
			e.t.Fatal("the background work does not end")
		}
	}
}

type testRecording struct {
	session int64
	rel     string
	content string
	file    []byte
}

func (r testRecording) local() string {
	return filepath.Join(recordingsDir(), filepath.FromSlash(r.rel))
}

// record writes a finished recording of a session: the file and its rows. It is ten days old, so
// that the retention may remove it.
func (e *fileEnv) record(content string) testRecording {
	e.t.Helper()
	uid := newFileObjectID()
	r := testRecording{rel: "v1455/01/" + uid + ".cast.gz", content: content}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	io.WriteString(gz, content)
	gz.Close()
	r.file = buf.Bytes()
	if err := os.MkdirAll(filepath.Dir(r.local()), 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(r.local(), r.file, 0o600); err != nil {
		e.t.Fatal(err)
	}
	at := time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO terminal_sessions (uid, user_id, username, conn_name, host, started_at, ended_at, status) VALUES (?,?,?,?,?,?,?,'closed')`,
		uid, e.admin.userID, "v1455-user", "demo-api", "host.example.com", at, at)
	if err != nil {
		e.t.Fatal(err)
	}
	r.session, _ = res.LastInsertId()
	sum := sha256.Sum256(r.file)
	if _, err := db.Exec(`INSERT INTO session_recordings (session_id, format, path, size_bytes, data_bytes, sha256, created_at) VALUES (?,?,?,?,?,?,?)`,
		r.session, recordingFormat, r.rel, len(r.file), len(content), hex.EncodeToString(sum[:]), at); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *fileEnv) play(r testRecording) (int, string) {
	e.t.Helper()
	resp := e.admin.do("GET", fmt.Sprintf("/api/recordings/%d/cast", r.session), nil, "")
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err.Error()
	}
	return resp.StatusCode, string(b)
}

func (e *fileEnv) wantPlays(what string, r testRecording) {
	e.t.Helper()
	if code, body := e.play(r); code != 200 || body != r.content {
		e.t.Fatalf("%s: the recording does not play: %d %.200s", what, code, body)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func objectOf(t *testing.T, kind, ref string) fileObject {
	t.Helper()
	o, found, err := fileObjectFor(kind, ref)
	if err != nil || !found {
		t.Fatalf("no object for %s %s: %v", kind, ref, err)
	}
	return o
}

func countObjects(where string, args ...interface{}) (n int) {
	db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE `+where, args...).Scan(&n)
	return n
}

func fileAudits(action string) (n int) {
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, action).Scan(&n)
	return n
}

// noise is content that does not compress, always the same for one seed.
func noise(n int, seed int64) string {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return base64.StdEncoding.EncodeToString(b)[:n]
}

// ─── ENCRYPTION ──────────────────────────────────────

func sealBytes(t *testing.T, id string, content []byte) (sealedFile, []byte) {
	t.Helper()
	var out bytes.Buffer
	s, err := sealFile(&out, bytes.NewReader(content), id)
	if err != nil {
		t.Fatal(err)
	}
	return s, out.Bytes()
}

func openBytes(s sealedFile, id string, stored []byte) ([]byte, error) {
	f, err := openSealed(io.NopCloser(bytes.NewReader(stored)), id, s.Key, s.Size, s.SHA256, nil)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// Whatever is done to a stored object, reading it fails; nothing but the stored content comes out.
func TestV1455SealedFileDetectsEveryChange(t *testing.T) {
	const chunk = 64 << 10
	for _, n := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3*chunk + 100} {
		content := []byte(noise(n, int64(n)))
		s, stored := sealBytes(t, "object-one", content)
		if s.Size != int64(n) || s.Stored != int64(len(stored)) {
			t.Fatalf("%d bytes: %+v", n, s)
		}
		if got, err := openBytes(s, "object-one", stored); err != nil || !bytes.Equal(got, content) {
			t.Fatalf("%d bytes: round trip: %v", n, err)
		}
	}
	content := []byte(noise(3*chunk+100, 7))
	s, stored := sealBytes(t, "object-one", content)
	other, otherStored := sealBytes(t, "object-two", []byte(noise(3*chunk+100, 8)))
	body := bytes.Index(stored, []byte("\n---")) + 1
	body += bytes.IndexByte(stored[body:], '\n') + 1 + 16 // the MAC line and the nonce
	const sealed = chunk + 16
	part := func(i int) []byte { return stored[body+i*sealed : min(body+(i+1)*sealed, len(stored))] }
	join := func(parts ...[]byte) []byte {
		return append(append([]byte(nil), stored[:body]...), bytes.Join(parts, nil)...)
	}
	flip := func(at int) []byte {
		b := append([]byte(nil), stored...)
		b[at] ^= 1
		return b
	}
	if !bytes.Equal(join(part(0), part(1), part(2), part(3)), stored) {
		t.Fatal("the test does not cut the object at its chunks")
	}
	cases := map[string][]byte{
		"empty":                nil,
		"header changed":       flip(5),
		"object id changed":    flip(bytes.Index(stored, []byte("object-one"))),
		"MAC changed":          flip(body - 20),
		"nonce changed":        flip(body - 1),
		"first chunk changed":  flip(body),
		"last chunk changed":   flip(len(stored) - 1),
		"last byte missing":    stored[:len(stored)-1],
		"last chunk missing":   join(part(0), part(1), part(2)),
		"only the header":      join(),
		"middle chunk missing": join(part(0), part(2), part(3)),
		"chunks swapped":       join(part(1), part(0), part(2), part(3)),
		"chunk repeated":       join(part(0), part(1), part(1), part(2), part(3)),
		"something appended":   append(append([]byte(nil), stored...), 'x'),
		"another object":       otherStored,
	}
	for name, b := range cases {
		got, err := openBytes(s, "object-one", b)
		var damaged *fileDamagedError
		if !errors.As(err, &damaged) {
			t.Errorf("%s: not refused: %v", name, err)
		}
		if !bytes.HasPrefix(content, got) {
			t.Errorf("%s: gave out something that was never stored", name)
		}
	}
	// The right object under another name, or with the key of another object.
	if _, err := openBytes(s, "object-two", stored); err == nil {
		t.Error("an object was accepted under another id")
	}
	if _, err := openBytes(sealedFile{Key: other.Key, Size: s.Size, SHA256: s.SHA256}, "object-one", stored); err == nil {
		t.Error("the key of another object was accepted")
	}
	// The database expects another content.
	if _, err := openBytes(sealedFile{Key: s.Key, Size: s.Size, SHA256: other.SHA256}, "object-one", stored); err == nil {
		t.Error("another checksum was accepted")
	}
	// A connection that breaks is not a damaged file.
	f, err := openSealed(io.NopCloser(io.MultiReader(bytes.NewReader(stored[:body+sealed+5]), &brokenReader{})), "object-one", s.Key, s.Size, s.SHA256, nil)
	if err == nil {
		_, err = io.Copy(io.Discard, f)
	}
	var unavailable *fileUnavailableError
	if !errors.As(err, &unavailable) {
		t.Errorf("a broken connection: %v", err)
	}
}

type brokenReader struct{}

func (*brokenReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// diskBucket keeps objects on the disk, so that only WRM's own memory is measured.
func diskBucket(t *testing.T) *httptest.Server {
	dir := t.TempDir()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, sha256Hex(r.URL.Path))
		switch r.Method {
		case http.MethodPut:
			f, err := os.Create(p)
			if err == nil {
				_, err = io.Copy(f, r.Body)
				f.Close()
			}
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodGet:
			http.ServeFile(w, r, p)
		case http.MethodDelete:
			os.Remove(p)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// A recording much larger than the memory it may use is uploaded, checked and played.
func TestV1455LargeRecordingIsStreamed(t *testing.T) {
	e := newFileEnv(t, "large")
	e.storage = e.addStorage(e.admin.userID, "disk", diskBucket(t).URL, "disk-bucket", "")
	e.enable()
	r := e.record("small")
	const size = 96 << 20
	f, err := os.Create(r.local())
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(f, h), rand.New(rand.NewSource(1)), size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	sum := hex.EncodeToString(h.Sum(nil))
	s, err := pinnedFileStorage(e.storage)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := storeRecording(context.Background(), s, recordingFile{Path: r.rel, SHA: sum, Size: size}); err != nil {
		t.Fatal(err)
	}
	rd, err := openRecording(context.Background(), r.rel, sum)
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, rd)
	rd.Close()
	runtime.ReadMemStats(&after)
	if err != nil || n != size || exists(r.local()) {
		t.Fatalf("read %d of %d bytes, local file kept: %v, %v", n, size, exists(r.local()), err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > size/4 {
		t.Fatalf("%s allocated for a recording of %s", humanSize(int64(used)), humanSize(size))
	}
}

// ─── RECORDINGS ──────────────────────────────────────

func TestV1455RecordingLifecycle(t *testing.T) {
	e := newFileEnv(t, "life")
	before := e.record("made before the storage was turned on\r\n")
	e.tick()
	if len(e.stub.keys()) != 0 || !exists(before.local()) {
		t.Fatal("with the default settings nothing may leave the server")
	}
	e.enable()
	updateFileState(func(st *fileStorageState) { st.EnabledAt = nowRFC() })
	e.tick()
	if len(e.stub.keys()) != 0 || !exists(before.local()) {
		t.Fatal("older recordings are moved only on request")
	}
	updateFileState(func(st *fileStorageState) { st.EnabledAt = time.Now().UTC().AddDate(0, 0, -20).Format(time.RFC3339) })
	r := e.record("secret-output-of-the-session\r\n")
	e.wantPlays("before the upload", r)
	e.tick()
	if exists(r.local()) {
		t.Fatal("the local file stayed after the upload")
	}
	o := objectOf(t, fileKindRecording, r.rel)
	keys := e.stub.keys()
	if len(keys) != 2 {
		t.Fatalf("objects: %v", keys)
	}
	all := strings.Join(keys, " ")
	for _, leak := range []string{"v1455", "demo-api", "host", "cast", "recording"} {
		if strings.Contains(all, leak) {
			t.Errorf("an object name tells %q: %s", leak, all)
		}
	}
	e.stub.change(o, func(b []byte) []byte {
		if bytes.Contains(b, []byte("secret-output")) || bytes.Contains(b, r.file[:20]) || !bytes.HasPrefix(b, []byte("age-encryption.org/v1")) {
			t.Error("the object is not encrypted")
		}
		return b
	})
	if !strings.HasPrefix(o.FileKey, "ENC:") {
		t.Fatalf("the key of the object is not encrypted: %s", o.FileKey)
	}
	e.wantPlays("from the storage", r)
	if resp := e.admin.do("GET", fmt.Sprintf("/api/recordings/%d/cast?download=1", r.session), nil, ""); resp.StatusCode != 200 || resp.Header.Get("Content-Disposition") == "" {
		t.Fatalf("download: %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	if left, _ := filepath.Glob(filepath.Join(e.node, ".wrm-files-*")); len(left) > 0 {
		t.Fatalf("work directories left: %v", left)
	}

	// A recording cut off by a crash still plays as far as it goes.
	cut := e.record(noise(50000, 5))
	os.WriteFile(cut.local(), cut.file[:len(cut.file)/2], 0o600)
	sum, size := fileSHA256(cut.local())
	db.Exec(`DELETE FROM session_recordings WHERE path=?`, cut.rel)
	db.Exec(`INSERT INTO session_recordings (session_id, format, path, size_bytes, sha256, truncated, created_at) VALUES (?,?,?,?,?,1,?)`,
		cut.session, recordingFormat, cut.rel, size, sum, time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339))
	e.tick()
	if code, body := e.play(cut); code != 200 || exists(cut.local()) || len(body) < 1000 || !strings.HasPrefix(cut.content, body) {
		t.Fatalf("cut off recording: %d, %d bytes", code, len(body))
	}
	db.Exec(`DELETE FROM session_recordings WHERE path=?`, cut.rel)
	fileObjectsForget(fileKindRecording, cut.rel)
	e.tick()

	// Retention: the rows go, the key goes at once, the object as soon as the storage allows it.
	setSetting("recording_retention_days", "7")
	t.Cleanup(func() { setSetting("recording_retention_days", "90") })
	e.stub.set(func() { e.stub.denyDel = true })
	cleanupRecordings()
	if code, _ := e.play(r); code != 404 {
		t.Fatalf("a recording past its retention still plays: %d", code)
	}
	if countObjects(`state=? AND file_key=''`, fileDeleting) != 2 {
		t.Fatal("the keys of deleted recordings were not erased")
	}
	e.tick()
	if len(e.stub.keys()) != 2 || countObjects(`state=? AND attempts=1`, fileDeleting) != 2 {
		t.Fatal("a refused deletion must be remembered")
	}
	e.stub.set(func() { e.stub.denyDel = false })
	e.tick()
	if len(e.stub.keys()) != 2 {
		t.Fatal("a failed deletion must wait before it is tried again")
	}
	e.now = e.now.Add(2 * time.Minute)
	e.tick()
	if len(e.stub.keys()) != 0 || countObjects(`1=1`) != 0 {
		t.Fatalf("objects after the retention: %v, rows %d", e.stub.keys(), countObjects(`1=1`))
	}
}

// Every way to damage an object in the bucket ends in a refusal, an audit entry and an alert.
func TestV1455DamagedObjectIsRefused(t *testing.T) {
	e := newFileEnv(t, "damage")
	e.enable()
	r, other := e.record("the original\r\n"), e.record("something else!\r\n")
	big := e.record(noise(fileCheckFirst+3<<20, 3))
	e.tick()
	o, oo, bo := objectOf(t, fileKindRecording, r.rel), objectOf(t, fileKindRecording, other.rel), objectOf(t, fileKindRecording, big.rel)
	var original, foreign []byte
	e.stub.change(o, func(b []byte) []byte { original = append(original, b...); return b })
	e.stub.change(oo, func(b []byte) []byte { foreign = append(foreign, b...); return b })
	flip := func(at int) func([]byte) []byte {
		return func(b []byte) []byte { b[(at+len(b))%len(b)] ^= 1; return b }
	}
	for name, damage := range map[string]func([]byte) []byte{
		"changed":   flip(-1),
		"shortened": func(b []byte) []byte { return b[:len(b)-1] },
		"swapped":   func([]byte) []byte { return foreign },
	} {
		audits := fileAudits("file_storage.integrity_failed")
		e.stub.change(o, damage)
		if code, body := e.play(r); code != 500 || !strings.Contains(body, "damaged") {
			t.Fatalf("%s: %d %s", name, code, body)
		}
		e.play(r)
		if n := fileAudits("file_storage.integrity_failed") - audits; n != 1 {
			t.Fatalf("%s: %d audit entries", name, n)
		}
		if c := fileStoragePosture(true, e.now); len(c) != 1 || c[0].Value != "damaged" || c[0].Count != 1 {
			t.Fatalf("%s: posture %+v", name, c)
		}
		e.stub.change(o, func([]byte) []byte { return original })
		e.wantPlays(name+", then repaired", r)
		if countObjects(`damaged_at != ''`) != 0 {
			t.Fatalf("%s: the mark stayed after the repair", name)
		}
	}
	e.stub.s3Stub.mu.Lock()
	delete(e.stub.objects, "team/"+o.Key)
	e.stub.s3Stub.mu.Unlock()
	if code, body := e.play(r); code != 500 || !strings.Contains(body, "not in the storage any more") {
		t.Fatalf("missing: %d %s", code, body)
	}
	// The row of the recording points at the object of another one.
	db.Exec(`UPDATE file_objects SET sha256=?, size_bytes=?, stored_bytes=?, file_key=?, object_key=? WHERE id=?`, oo.SHA256, oo.Size, oo.Stored, oo.FileKey, oo.Key, o.ID)
	if code, body := e.play(r); code != 500 || strings.Contains(body, "something else") {
		t.Fatalf("exchanged row: %d %s", code, body)
	}

	// A large recording is streamed; damage in the middle breaks it off, and from then on the
	// answer is a clear one.
	e.wantPlays("large", big)
	e.stub.change(bo, flip(-10))
	if code, body := e.play(big); code != 0 {
		t.Fatalf("a damaged large recording ended as if it were complete: %d, %d bytes", code, len(body))
	}
	if code, body := e.play(big); code != 500 || !strings.Contains(body, "damaged") {
		t.Fatalf("large, second time: %d %.100s", code, body)
	}
	// A broken connection is not damage.
	e.stub.change(bo, flip(-10))
	e.wantPlays("large, repaired", big)
	e.stub.set(func() { e.stub.cutAt = 300 })
	if code, _ := e.play(big); code != 503 {
		t.Fatalf("broken connection: %d", code)
	}
	if countObjects(`damaged_at != '' AND id=?`, bo.ID) != 0 {
		t.Fatal("a broken connection was taken for damage")
	}
}

// While the storage is down everything stays on the server, and later it is caught up.
func TestV1455OutageAndRetry(t *testing.T) {
	e := newFileEnv(t, "outage")
	e.enable()
	stored := e.record("stored earlier\r\n")
	e.tick()
	e.stub.set(func() { e.stub.denyPut = true })
	r := e.record("made during the outage\r\n")
	e.tick()
	if !exists(r.local()) {
		t.Fatal("the local file is gone although the upload failed")
	}
	e.wantPlays("during the outage", r)
	st := must(readFileState())
	if st.Failures != 1 || st.LastError == "" || st.NextTry == "" {
		t.Fatalf("state %+v", st)
	}
	puts := e.stub.putBodies
	e.now = e.now.Add(10 * time.Second)
	e.tick()
	if e.stub.putBodies != puts {
		t.Fatal("it must wait after a failure")
	}
	if c := fileStoragePosture(true, e.now)[0]; c.Value != "backlog" || c.Count != 1 {
		t.Fatalf("posture %+v", c)
	}
	var told int
	count := func() int {
		db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='file_storage.failed'`, e.admin.userID).Scan(&told)
		return told
	}
	for i := 0; i < 8; i++ {
		e.now = e.now.Add(31 * time.Minute)
		e.tick()
		if i == 0 && count() != 1 {
			t.Fatalf("%d notices after half an hour", told)
		}
	}
	if count() != 1 {
		t.Fatalf("%d notices, want one a day", told)
	}
	if c := fileStoragePosture(true, e.now)[0]; c.Value != "failing" {
		t.Fatalf("posture %+v", c)
	}
	// Reading what is there is another matter: a storage that does not answer says so.
	e.stub.set(func() { e.stub.down = true })
	if code, body := e.play(stored); code != 503 || !strings.Contains(body, "does not answer") {
		t.Fatalf("playback without the storage: %d %s", code, body)
	}
	e.stub.set(func() { e.stub.down, e.stub.denyPut = false, false })
	e.now = e.now.Add(31 * time.Minute)
	recovered := fileAudits("file_storage.recovered")
	e.tick()
	if st = must(readFileState()); st.Failures != 0 || st.LastError != "" || exists(r.local()) || fileAudits("file_storage.recovered") != recovered+1 {
		t.Fatalf("not caught up: %+v", st)
	}
	e.wantPlays("after the outage", r)
	e.wantPlays("after the outage", stored)
	// Failed attempts left nothing in the bucket or the database.
	e.now = e.now.Add(time.Hour)
	e.tick()
	if len(e.stub.keys()) != 2 || countObjects(`1=1`) != 2 {
		t.Fatalf("objects %v, rows %d", e.stub.keys(), countObjects(`1=1`))
	}
	if c := fileStoragePosture(true, e.now)[0]; c.Status != "ok" {
		t.Fatalf("posture %+v", c)
	}
}

// crash stops the work at a step, as a power failure would, and starts the process anew.
func (e *fileEnv) crash(step string, work func()) {
	e.t.Helper()
	reached := false
	fileStep = func(s string) {
		if s == step && !reached {
			reached = true
			panic("crash at " + s)
		}
	}
	func() {
		defer func() {
			if r := recover(); r != nil && !strings.HasPrefix(fmt.Sprint(r), "crash at") {
				panic(r)
			}
		}()
		work()
	}()
	fileStep = func(string) {}
	if !reached {
		e.t.Fatalf("step %q was never reached", step)
	}
	forgetNode()
}

// The recording survives a crash at any step, plays at every moment, and in the end there is
// exactly one copy of it.
func TestV1455CrashAtEveryStep(t *testing.T) {
	e := newFileEnv(t, "crash")
	e.enable()
	clean := func(what string, r testRecording, wantLocal bool) {
		t.Helper()
		e.wantPlays(what, r)
		if exists(r.local()) != wantLocal {
			t.Fatalf("%s: local file present: %v", what, !wantLocal)
		}
		e.now = e.now.Add(fileUploadStale + time.Hour)
		e.tick()
		e.now = e.now.Add(time.Hour)
		e.tick()
		want := 1
		if wantLocal {
			want = 0
		}
		if n := len(e.stub.keys()); n != want || countObjects(`1=1`) != want {
			t.Fatalf("%s: %d objects, %d rows, want %d", what, n, countObjects(`1=1`), want)
		}
		if left, _ := filepath.Glob(filepath.Join(e.node, ".wrm-files-*")); len(left) > 0 {
			t.Fatalf("%s: work directories left: %v", what, left)
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(r.local()), "*"+filePartSuffix)); len(left) > 0 {
			t.Fatalf("%s: partial files left: %v", what, left)
		}
		e.wantPlays(what+", later", r)
	}
	for _, step := range []string{"recorded", "uploaded", "verified", "stored"} {
		r := e.record("crash at " + step + "\r\n")
		e.crash(step, func() { fileStorageTick(context.Background(), e.now) })
		if !exists(r.local()) {
			t.Fatalf("%s: the local file is gone", step)
		}
		e.wantPlays(step+", right after", r)
		cleanFileWorkDirs(backupDBFile())
		e.tick()
		clean(step, r, false)

		// and the deletion
		db.Exec(`DELETE FROM session_recordings WHERE path=?`, r.rel)
		fileObjectsForget(fileKindRecording, r.rel)
		e.crash("deleted", func() { fileStorageTick(context.Background(), e.now) })
		e.tick()
		if len(e.stub.keys()) != 0 || countObjects(`1=1`) != 0 {
			t.Fatalf("%s: the deletion was not finished", step)
		}
	}
	for _, step := range []string{"fetched", "local"} {
		e.put(map[string]interface{}{"file_storage": "s3"})
		updateFileState(func(st *fileStorageState) { st.EnabledAt = time.Now().UTC().AddDate(0, 0, -20).Format(time.RFC3339) })
		r := e.record("crash at " + step + "\r\n")
		e.tick()
		e.put(map[string]interface{}{"file_storage": "local"})
		if code, body := e.call(e.admin, "POST", "/move", map[string]string{"direction": "down"}); code != 200 {
			t.Fatal(code, body)
		}
		e.crash(step, func() { fileStorageTick(context.Background(), e.now) })
		e.wantPlays(step+", right after", r)
		e.tick()
		clean(step, r, true)
		db.Exec(`DELETE FROM session_recordings WHERE path=?`, r.rel)
	}
}

// A recording whose retention ends while it is being uploaded is not brought back by the upload.
func TestV1455DeletedDuringUpload(t *testing.T) {
	e := newFileEnv(t, "race")
	e.enable()
	r := e.record("deleted in the middle\r\n")
	fileStep = func(s string) {
		if s == "verified" {
			os.Remove(r.local())
			db.Exec(`DELETE FROM session_recordings WHERE path=?`, r.rel)
			fileObjectsForget(fileKindRecording, r.rel)
		}
	}
	e.tick()
	fileStep = func(string) {}
	e.tick()
	if len(e.stub.keys()) != 0 || countObjects(`1=1`) != 0 {
		t.Fatalf("objects %v, rows %d", e.stub.keys(), countObjects(`1=1`))
	}
	if st := must(readFileState()); st.Failures != 0 || len(listFileProblems()) != 0 {
		t.Fatalf("a cancelled upload is not a failure: %+v %v", st, listFileProblems())
	}
	// An object whose row went without notice is given up by the housekeeping.
	r = e.record("orphan\r\n")
	e.tick()
	db.Exec(`DELETE FROM session_recordings WHERE path=?`, r.rel)
	e.now = e.now.Add(2 * time.Hour)
	e.tick()
	if len(e.stub.keys()) != 0 || countObjects(`1=1`) != 0 {
		t.Fatalf("orphan: objects %v, rows %d", e.stub.keys(), countObjects(`1=1`))
	}
}

// After wrm -rotate-encryption-key the same objects still open: only their keys in the database
// were encrypted again.
func TestV1455KeyRotationKeepsRecordings(t *testing.T) {
	e := newFileEnv(t, "rotate")
	e.enable()
	r := e.record("recorded before the rotation\r\n")
	e.tick()
	o := objectOf(t, fileKindRecording, r.rel)
	key, err := unwrapFileKey(o.FileKey)
	if err != nil {
		t.Fatal(err)
	}
	var object []byte
	e.stub.change(o, func(b []byte) []byte { object = append(object, b...); return b })

	v := newV1452Env(t)
	v.start()
	oldKey := v1452FileKey(t, v.db+".key")
	d := v.open()
	v1452Exec(t, d, `INSERT INTO file_objects (id, kind, ref, state, file_key) VALUES (?,?,?,?,?)`, o.ID, o.Kind, o.Ref, fileStored,
		v1452Encrypt(t, oldKey, base64.RawStdEncoding.EncodeToString(key)))
	d.Close()
	if code, out := v.run("rotate"); code != 0 {
		t.Fatalf("rotate: %d\n%s", code, out)
	}
	var stored string
	if err := v.open().QueryRow(`SELECT file_key FROM file_objects WHERE id=?`, o.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if _, err := decryptWith(oldKey, stored); err == nil {
		t.Fatal("the key of the object is still encrypted with the old key")
	}
	plain, err := decryptWith(v1452FileKey(t, v.db+".key"), stored)
	if err != nil {
		t.Fatal(err)
	}
	newRaw, _ := base64.RawStdEncoding.DecodeString(plain)
	got, err := openBytes(sealedFile{Key: newRaw, Size: o.Size, SHA256: o.SHA256}, o.ID, object)
	if err != nil || !bytes.Equal(got, r.file) {
		t.Fatalf("the object does not open after the rotation: %v", err)
	}
	// Without the right encryption key the answer is clear and nothing is marked as damaged.
	db.Exec(`UPDATE file_objects SET file_key=? WHERE id=?`, v1452Encrypt(t, oldKey, "x"), o.ID)
	if code, body := e.play(r); code != 500 || !strings.Contains(body, "encryption key") || countObjects(`damaged_at != ''`) != 0 {
		t.Fatalf("wrong key: %d %s", code, body)
	}
}

// ─── ADDONS ──────────────────────────────────────────

func (e *fileEnv) install(id, version, result string) {
	e.t.Helper()
	body := addonZip(e.t, map[string]string{
		"addon.json":  fmt.Sprintf(`{"id":%q,"name":"Shared demo","version":%q,"capabilities":["server.wasm","ui.panel"],"ui":{"panel":"ui/panel.html"},"server":{"module":"plugin.wasm","exports":["status"]}}`, id, version),
		"plugin.wasm": string(wasmConstModule(result)), "ui/panel.html": "<p>" + result + "</p>",
	})
	if r := addonPost(e.admin, "/api/addons/install", body); r.Code != 200 {
		e.t.Fatalf("install %s %s: %d %s", id, version, r.Code, r.Raw)
	}
	e.t.Cleanup(func() { db.Exec(`DELETE FROM addons WHERE id=?`, id) })
}

func (e *fileEnv) wantAddon(what, id, result string) {
	e.t.Helper()
	if r := addonReq(e.admin, "GET", "/api/addons/"+id+"/asset/ui/panel.html", ""); r.Code != 200 || !strings.Contains(r.Raw, result) {
		e.t.Fatalf("%s: panel %d %s", what, r.Code, r.Raw)
	}
	if r := addonReq(e.admin, "POST", "/api/addons/"+id+"/call/status", "{}"); r.Code != 200 || !strings.Contains(r.Raw, result) {
		e.t.Fatalf("%s: server code %d %s", what, r.Code, r.Raw)
	}
}

func (e *fileEnv) refusesAddon(what, id string, want int) {
	e.t.Helper()
	if r := addonReq(e.admin, "GET", "/api/addons/"+id+"/asset/ui/panel.html", ""); r.Code != want {
		e.t.Fatalf("%s: panel %d %s", what, r.Code, r.Raw)
	}
	if r := addonReq(e.admin, "POST", "/api/addons/"+id+"/call/status", "{}"); r.Code == 200 {
		e.t.Fatalf("%s: the server code ran: %s", what, r.Raw)
	}
}

// An addon installed on one node runs on another: installed, updated, damaged and removed.
func TestV1455AddonOnSecondNode(t *testing.T) {
	e := newFileEnv(t, "nodes")
	e.enable()
	const id = "v1455.shared"
	e.install(id, "1.0.0", "first version")
	if r := addonReq(e.admin, "POST", "/api/addons/"+id+"/enable", ""); r.Code != 200 {
		t.Fatal(r.Code, r.Raw)
	}
	e.wantAddon("node a", id, "first version")
	e.on("b")
	e.refusesAddon("before the upload", id, 503)
	e.on("a")
	e.tick()
	e.on("b")
	e.wantAddon("node b", id, "first version")
	gets := e.stub.gets
	e.wantAddon("node b again", id, "first version")
	if e.stub.gets != gets {
		t.Fatal("the local copy was not used")
	}

	e.on("a")
	e.install(id, "1.1.0", "second version")
	e.wantAddon("updated on a", id, "second version")
	e.on("b")
	e.refusesAddon("the old copy must not run as the new version", id, 503)
	e.on("a")
	e.tick()
	e.on("b")
	e.wantAddon("updated on b", id, "second version")
	if len(e.stub.keys()) != 2 { // the old version goes with the next pass
		t.Fatalf("objects %v", e.stub.keys())
	}
	e.tick()
	if len(e.stub.keys()) != 1 {
		t.Fatalf("objects %v", e.stub.keys())
	}

	// A file changed on this node is refused once and fetched again.
	module := filepath.Join(addonDir(id), "plugin.wasm")
	os.WriteFile(module, wasmConstModule("planted"), 0o644)
	if r := addonReq(e.admin, "POST", "/api/addons/"+id+"/call/status", "{}"); r.Code == 200 {
		t.Fatalf("changed server code ran: %s", r.Raw)
	}
	e.wantAddon("after the repair", id, "second version")

	// A damaged object is never unpacked.
	o := objectOf(t, fileKindAddon, "0/"+id)
	e.stub.change(o, func(b []byte) []byte { b[len(b)-1] ^= 1; return b })
	e.on("c")
	e.refusesAddon("damaged", id, 409)
	if exists(addonDir(id)) {
		t.Fatal("something of a damaged object was written")
	}
	e.on("b")
	e.wantAddon("the copy on b does not need the storage", id, "second version")
	e.stub.set(func() { e.stub.down = true })
	forgetNode()
	e.wantAddon("nor while the storage is down", id, "second version")
	e.stub.set(func() { e.stub.down = false })

	if r := addonReq(e.admin, "DELETE", "/api/addons/"+id, ""); r.Code != 200 {
		t.Fatal(r.Code, r.Raw)
	}
	e.tick()
	if len(e.stub.keys()) != 0 {
		t.Fatalf("objects after the removal: %v", e.stub.keys())
	}
	e.on("a")
	e.refusesAddon("removed", id, 404)
}

// An archive with the right checksum but a path outside its folder writes nothing.
func TestV1455AddonArchivePaths(t *testing.T) {
	e := newFileEnv(t, "paths")
	e.enable()
	s, err := pinnedFileStorage(e.storage)
	if err != nil {
		t.Fatal(err)
	}
	for i, files := range []map[string]string{
		{"../outside.html": "x"}, {"/outside.html": "x"}, {`a\..\outside.html`: "x"}, {"a/../../outside.html": "x"},
	} {
		body := addonZip(t, files)
		o, err := storeFile(context.Background(), s, fileUpload{Kind: fileKindAddon, Ref: fmt.Sprintf("0/v1455.path%d", i), Content: "x",
			Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }})
		if err != nil {
			t.Fatal(err)
		}
		final := addonDir(fmt.Sprintf("v1455.path%d", i))
		if err := fetchAddon(context.Background(), o, final); err == nil || exists(final) {
			t.Fatalf("%v was unpacked: %v", files, err)
		}
		if left, _ := filepath.Glob(filepath.Join(e.node, "**", "outside*")); len(left) > 0 || exists(filepath.Join(e.node, "outside.html")) {
			t.Fatalf("written outside: %v", left)
		}
	}
	// Right paths, but not the files the database names.
	body := addonZip(t, map[string]string{"panel.html": "x"})
	o, err := storeFile(context.Background(), s, fileUpload{Kind: fileKindAddon, Ref: "0/v1455.other", Content: addonTreeHash(map[string]string{"panel.html": sha256Hex("y")}),
		Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := fetchAddon(context.Background(), o, addonDir("v1455.other")); err == nil || exists(addonDir("v1455.other")) {
		t.Fatalf("other files were accepted: %v", err)
	}
}

func TestV1455DraftsOnSecondNode(t *testing.T) {
	e := newFileEnv(t, "drafts")
	e.enable()
	const id = "v1455.draft"
	write := func(text string) {
		t.Helper()
		if _, err := addonDraftSave(context.Background(), id, map[string]string{"addon.json": addonDemoManifest(id), "panel.html": text, "theme.css": ":root{}"}, false); err != nil {
			t.Fatal(err)
		}
	}
	text := func() string { s, _ := addonDraftRead(addonDraftDir(id), "panel.html"); return s }
	listed := func() bool {
		for _, d := range addonDraftList() {
			if d.ID == id {
				return true
			}
		}
		return false
	}
	write("one")
	e.tick()
	e.on("b")
	if !listed() || text() != "one" {
		t.Fatalf("draft on b: %q", text())
	}
	if _, err := addonDraftSave(context.Background(), id, map[string]string{"panel.html": "two"}, true); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.on("a")
	if !listed() || text() != "two" {
		t.Fatalf("draft on a after the change on b: %q", text())
	}
	// Written while the storage was down: the local version is the newer one and is not lost.
	e.stub.set(func() { e.stub.denyPut = true })
	write("three")
	e.tick()
	if !listed() || text() != "three" {
		t.Fatalf("draft during an outage: %q", text())
	}
	e.stub.set(func() { e.stub.denyPut = false })
	e.now = e.now.Add(time.Hour)
	e.tick()
	e.on("b")
	if !listed() || text() != "three" {
		t.Fatalf("draft on b after the outage: %q", text())
	}
	if err := addonDraftRemove(id); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.on("a")
	if listed() || exists(addonDraftDir(id)) {
		t.Fatal("a draft discarded on b is still on a")
	}
	if len(e.stub.keys()) != 0 {
		t.Fatalf("objects: %v", e.stub.keys())
	}
	// A database without the record (restored from an older backup) never costs a draft.
	write("four")
	e.tick()
	db.Exec(`DELETE FROM file_objects`)
	if !listed() || text() != "four" {
		t.Fatal("the draft was removed although nobody discarded it")
	}
}

// ─── MOVES ───────────────────────────────────────────

func (e *fileEnv) move(direction string) *fileMoveRun {
	e.t.Helper()
	if code, body := e.call(e.admin, "POST", "/move", map[string]string{"direction": direction}); code != 200 {
		e.t.Fatalf("move %s: %d %s", direction, code, body)
	}
	e.tick()
	return must(readFileState()).Move
}

func TestV1455MoveThereAndBack(t *testing.T) {
	e := newFileEnv(t, "move")
	const id = "v1455.moved"
	e.install(id, "1.0.0", "moved addon")
	addonReq(e.admin, "POST", "/api/addons/"+id+"/enable", "")
	db.Exec(`UPDATE addons SET files='' WHERE id=?`, id) // installed by an old version
	var recs []testRecording
	for i := 0; i < 5; i++ {
		recs = append(recs, e.record(fmt.Sprintf("old recording %d\r\n", i)))
	}
	changed := e.record("changed on the disk\r\n")
	os.WriteFile(changed.local(), []byte("not the recording"), 0o600)
	if code, _ := e.call(e.admin, "POST", "/move", map[string]string{"direction": "up"}); code != 400 {
		t.Fatal("a move without a storage must be refused")
	}
	e.enable()
	updateFileState(func(st *fileStorageState) { st.EnabledAt = nowRFC() })
	audits := fileAudits("file_storage.moved") + fileAudits("file_storage.move_failed")

	// Interrupted twice, by a crash and by an outage, then finished.
	e.call(e.admin, "POST", "/move", map[string]string{"direction": "up"})
	if code, _ := e.call(e.admin, "POST", "/move", map[string]string{"direction": "up"}); code != 400 {
		t.Fatal("two moves at once")
	}
	e.crash("verified", func() { fileStorageTick(context.Background(), e.now) })
	e.stub.set(func() { e.stub.denyPut = true })
	e.tick()
	if st := must(readFileState()); st.Move.Status != "running" || st.LastError == "" {
		t.Fatalf("during the outage: %+v", st)
	}
	e.stub.set(func() { e.stub.denyPut = false })
	e.now = e.now.Add(time.Hour)
	e.tick()
	m := must(readFileState()).Move
	if m.Status != "failed" || m.Done != 5 || m.Failed != 1 || !strings.Contains(m.LastError, "checksum differs") {
		t.Fatalf("up: %+v", m)
	}
	if n := fileAudits("file_storage.moved") + fileAudits("file_storage.move_failed") - audits; n != 1 {
		t.Fatalf("%d audit entries for one run", n)
	}
	if !exists(changed.local()) || countObjects(`state=? AND ref=?`, fileStored, changed.rel) != 0 {
		t.Fatal("a changed local file must stay and must not be uploaded")
	}
	if v := e.view()["problems"].([]interface{}); len(v) != 1 || v[0].(map[string]interface{})["name"] != fmt.Sprintf("#%d", changed.session) {
		t.Fatalf("problems: %v", v)
	}
	for _, r := range recs {
		if exists(r.local()) {
			t.Fatal("a moved file stayed on the disk")
		}
		e.wantPlays("in the storage", r)
	}
	e.on("b")
	e.wantAddon("addon of an old version on another node", id, "moved addon")
	e.on("a")

	// To another storage: everything follows, nothing is written to the disk in plain text.
	second := &fileStub{s3Stub: newS3Stub(t, "second-bucket", "AKIAFILES", "files-secret-value")}
	srv := httptest.NewServer(second)
	t.Cleanup(srv.Close)
	first := e.storage
	e.storage = e.addStorage(e.admin.userID, "second", srv.URL, "second-bucket", "")
	if code, body := e.put(map[string]interface{}{"file_storage_id": e.storage}); code != 200 {
		t.Fatal(code, body)
	}
	e.wantPlays("still in the first storage", recs[0])
	if m := e.move("up"); m.Done != 6 || countObjects(`storage_id=? AND state=?`, first, fileStored) != 0 {
		t.Fatalf("to the second storage: %+v, %d left", m, countObjects(`storage_id=? AND state=?`, first, fileStored))
	}
	e.now = e.now.Add(fileUploadStale + time.Hour) // the upload the crash interrupted goes as well
	e.tick()
	if len(e.stub.keys()) != 0 || len(second.keys()) != 6 {
		t.Fatalf("first %d, second %d objects", len(e.stub.keys()), len(second.keys()))
	}
	e.wantPlays("in the second storage", recs[0])

	// Back to the disk.
	if code, _ := e.call(e.admin, "POST", "/move", map[string]string{"direction": "down"}); code != 400 {
		t.Fatal("a move back while new files go to the storage")
	}
	if code, body := e.put(map[string]interface{}{"file_storage": "local"}); code != 200 {
		t.Fatal(code, body)
	}
	e.wantPlays("read from the storage in local mode", recs[1])
	if m := e.move("down"); m.Status != "done" || m.Done != 6 || m.Failed != 0 {
		t.Fatalf("down: %+v", m)
	}
	e.tick()
	if len(second.keys()) != 0 || countObjects(`1=1`) != 0 || fileStorageInUse() {
		t.Fatalf("left in the storage: %v, %d rows", second.keys(), countObjects(`1=1`))
	}
	for _, r := range recs {
		b, err := os.ReadFile(r.local())
		if err != nil || !bytes.Equal(b, r.file) {
			t.Fatalf("not the same file as before: %v", err)
		}
		e.wantPlays("back on the disk", r)
	}
	e.wantAddon("back on the disk", id, "moved addon")
	if st, _ := os.Stat(recs[0].local()); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

// A damaged object stops neither the move nor the other files, and is kept.
func TestV1455MoveBackKeepsDamaged(t *testing.T) {
	e := newFileEnv(t, "moveback")
	e.enable()
	good, bad := e.record("good\r\n"), e.record("bad\r\n")
	e.tick()
	o := objectOf(t, fileKindRecording, bad.rel)
	e.stub.change(o, func(b []byte) []byte { b[len(b)-1] ^= 1; return b })
	e.put(map[string]interface{}{"file_storage": "local"})
	if m := e.move("down"); m.Status != "failed" || m.Done != 1 || m.Failed != 1 {
		t.Fatalf("%+v", m)
	}
	if !exists(good.local()) || exists(bad.local()) || countObjects(`state=? AND id=?`, fileStored, o.ID) != 1 {
		t.Fatal("the damaged object must stay as it is, and nothing of it on the disk")
	}
	// Stopped by an administrator.
	e.call(e.admin, "POST", "/move", map[string]string{"direction": "down"})
	stopped := fileAudits("file_storage.move_stopped")
	if code, _ := e.call(e.admin, "DELETE", "/move", nil); code != 200 || must(readFileState()).Move.Status != "stopped" || fileAudits("file_storage.move_stopped") != stopped+1 {
		t.Fatalf("stop: %d %+v", code, must(readFileState()).Move)
	}
}

// ─── SETTINGS AND ACCESS ─────────────────────────────

func TestV1455Access(t *testing.T) {
	e := newFileEnv(t, "access")
	user := newTestUser(t, e.admin.srv, "v1455-plain", false)
	auditor := newTestUser(t, e.admin.srv, "v1455-auditor", false)
	db.Exec(`UPDATE users SET role='auditor' WHERE id=?`, auditor.userID)
	confirmStepUp(user)
	for _, c := range []*testClient{user, auditor} {
		for _, m := range []string{"GET ", "PUT ", "POST /check", "POST /confirm", "POST /retry", "POST /move", "DELETE /move", "GET /leftovers", "DELETE /leftovers", "DELETE /failed-deletes"} {
			method, path, _ := strings.Cut(m, " ")
			if code, _ := e.call(c, method, path, map[string]string{}); code != 403 {
				t.Errorf("%s as a user without admin rights: %d", m, code)
			}
		}
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.admin.userID)
	on := map[string]interface{}{"file_storage": "s3", "file_storage_id": e.storage}
	if code, body := e.put(on); code != 403 || !strings.Contains(body, "step_up") || fileStorageOn() || len(e.stub.keys()) != 0 {
		t.Fatalf("without a fresh confirmation: %d %s", code, body)
	}
	confirmStepUp(e.admin)
	if resp := e.admin.do("PUT", "/api/admin/settings", strings.NewReader(`{"file_storage":"s3"}`), "application/json"); resp.StatusCode != 400 {
		t.Fatalf("through the general settings: %d", resp.StatusCode)
	}
	foreign := e.addStorage(user.userID, "of a user", e.stub.url, "files-bucket", "team")
	for what, v := range map[string]map[string]interface{}{
		"storage of a user":   {"file_storage": "s3", "file_storage_id": foreign},
		"no storage":          {"file_storage": "s3", "file_storage_id": 0},
		"storage that is not": {"file_storage": "s3", "file_storage_id": 99999999},
		"bad prefix":          {"file_storage_prefix": "../up"},
		"bad mode":            {"file_storage": "ftp"},
		"unknown setting":     {"registration": "open"},
	} {
		if code, body := e.put(v); code != 400 || fileStorageOn() {
			t.Fatalf("%s: %d %s", what, code, body)
		}
	}
	e.stub.set(func() { e.stub.denyPut = true })
	if code, body := e.put(on); code != 400 || fileStorageOn() || !strings.Contains(body, "could not be written") {
		t.Fatalf("a storage that cannot be written to: %d %s", code, body)
	}
	e.stub.set(func() { e.stub.denyPut, e.stub.denyDel = false, true })
	configs := fileAudits("file_storage.config")
	e.enable()
	if v := e.view()["state"].(map[string]interface{}); v["deletable"] != "no" {
		t.Fatalf("missing right to delete: %v", v)
	}
	e.stub.set(func() { e.stub.denyDel = false })
	var det string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='file_storage.config' ORDER BY id DESC LIMIT 1`).Scan(&det)
	if fileAudits("file_storage.config") != configs+1 || !strings.Contains(det, "files-bucket") || strings.Contains(det, "REDACTED") || strings.Contains(det, "***") {
		t.Fatalf("audit: %s", det)
	}
	code, body := e.call(e.admin, "GET", "", nil)
	if code != 200 || strings.Contains(body, "files-secret-value") || strings.Contains(body, "ENC:") || strings.Contains(body, "file_key") {
		t.Fatalf("the view gives a secret away: %s", body)
	}

	// The storage cannot be deleted while it is used.
	if resp := e.admin.do("DELETE", fmt.Sprintf("/api/storages/%d", e.storage), nil, ""); resp.StatusCode != 409 {
		t.Fatalf("delete the storage in use: %d", resp.StatusCode)
	}

	// Its owner edits the address: from then on nothing goes there, nothing is read from there,
	// until an administrator confirms it.
	r := e.record("before the change\r\n")
	e.tick()
	db.Exec(`UPDATE storages SET prefix='elsewhere' WHERE id=?`, e.storage)
	after := e.record("after the change\r\n")
	keys := len(e.stub.keys())
	e.now = e.now.Add(time.Hour)
	e.tick()
	if !exists(after.local()) || len(e.stub.keys()) != keys {
		t.Fatal("a file went to an address nobody confirmed")
	}
	if code, _ := e.play(r); code != 503 {
		t.Fatalf("read from an unconfirmed address: %d", code)
	}
	if c := fileStoragePosture(false, e.now)[0]; c.Value != "target" {
		t.Fatalf("posture %+v", c)
	}
	if v := e.view(); !strings.Contains(fmt.Sprint(v["problem"]), "was changed") || len(v["changed"].([]interface{})) != 1 {
		t.Fatalf("view: %v %v", v["problem"], v["changed"])
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.admin.userID)
	if code, _ := e.call(e.admin, "POST", "/confirm", nil); code != 403 {
		t.Fatalf("confirmed without step-up: %d", code)
	}
	confirmStepUp(e.admin)
	if code, body := e.call(e.admin, "POST", "/confirm", nil); code != 200 {
		t.Fatal(code, body)
	}
	e.tick()
	if exists(after.local()) {
		t.Fatal("not uploaded after the confirmation")
	}
	db.Exec(`UPDATE storages SET prefix='team' WHERE id=?`, e.storage)
	e.call(e.admin, "POST", "/confirm", nil)
	e.wantPlays("the first address again", r)

	// The administrator leaves. Another one enters the same storage and takes the files over.
	db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, e.admin.userID)
	next := newTestUser(t, e.admin.srv, "v1455-next", true)
	confirmStepUp(next)
	e.admin = next
	if code, _ := e.play(r); code != 503 {
		t.Fatalf("storage of a disabled administrator: %d", code)
	}
	old := e.storage
	e.storage = e.addStorage(next.userID, "taken over", e.stub.url, "files-bucket", "team")
	e.enable()
	if must(fileStorageHolds(old)) != 0 {
		t.Fatal("the files were not taken over")
	}
	e.wantPlays("taken over", r)
}

// WRM_FILE_STORAGE=local: a copy of the installation reads, but changes nothing in the storage.
func TestV1455HandsOff(t *testing.T) {
	e := newFileEnv(t, "handsoff")
	e.enable()
	r, gone := e.record("in the storage\r\n"), e.record("to be deleted\r\n")
	e.tick()
	t.Setenv("WRM_FILE_STORAGE", "local")
	fresh := e.record("made on the copy\r\n")
	fileObjectsForget(fileKindRecording, gone.rel)
	e.tick()
	if len(e.stub.keys()) != 2 || !exists(fresh.local()) {
		t.Fatalf("objects %v", e.stub.keys())
	}
	e.wantPlays("the copy reads", r)
	for _, m := range []string{"POST /move", "DELETE /leftovers", "DELETE /failed-deletes", "POST /check"} {
		method, path, _ := strings.Cut(m, " ")
		if code, _ := e.call(e.admin, method, path, map[string]string{"direction": "down"}); code != 409 {
			t.Errorf("%s: %d", m, code)
		}
	}
	if v := e.view(); v["hands_off"] != true {
		t.Fatal("the page does not say it")
	}

	// Chosen through the environment: the first use confirms the address, a later change does not.
	t.Setenv("WRM_FILE_STORAGE", "s3")
	t.Setenv("WRM_FILE_STORAGE_ID", fmt.Sprint(e.storage))
	setInternal("file_storage_state", "")
	e.tick()
	updateFileState(func(st *fileStorageState) { st.EnabledAt = time.Now().UTC().AddDate(0, 0, -20).Format(time.RFC3339) })
	e.tick()
	if exists(fresh.local()) {
		t.Fatal("not uploaded")
	}
	db.Exec(`UPDATE storages SET bucket='other-bucket' WHERE id=?`, e.storage)
	if _, err := pinnedFileStorage(e.storage); !errors.Is(err, errFileStorageMoved) {
		t.Fatalf("a changed bucket: %v", err)
	}
}

func TestV1455LeftoversAndVersions(t *testing.T) {
	e := newFileEnv(t, "leftovers")
	e.stub.versions = true
	e.enable()
	if v := e.view()["state"].(map[string]interface{}); v["versioned"] != true {
		t.Fatalf("versioned bucket: %v", v)
	}
	r := e.record("known\r\n")
	e.tick()
	o := objectOf(t, fileKindRecording, r.rel)
	if o.Version != "v1" {
		t.Fatalf("version %q", o.Version)
	}
	folder := "team/" + must(fileStorageFolder()) + "/"
	e.stub.put(folder+"0123456789abcdef0123456789abcdef", []byte("unknown"))
	e.stub.put("team/wrm-files/another-installation/x", []byte("not ours"))
	ask := func() string { _, b := e.call(e.admin, "GET", "/leftovers", nil); return b }
	if b := ask(); !strings.Contains(b, `"count":0`) {
		t.Fatalf("objects of unknown age: %s", b)
	}
	e.stub.s3Stub.mu.Lock()
	e.stub.modified = time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	e.stub.s3Stub.mu.Unlock()
	if b := ask(); !strings.Contains(b, `"count":0`) {
		t.Fatalf("a new object may belong to a running upload: %s", b)
	}
	e.stub.s3Stub.mu.Lock()
	e.stub.modified = "2020-01-01T00:00:00.000Z"
	e.stub.s3Stub.mu.Unlock()
	if b := ask(); !strings.Contains(b, `"count":1`) {
		t.Fatalf("leftovers: %s", b)
	}
	if code, body := e.call(e.admin, "DELETE", "/leftovers", nil); code != 200 {
		t.Fatal(code, body)
	}
	if len(e.stub.keys()) != 2 {
		t.Fatalf("objects: %v", e.stub.keys())
	}
	e.wantPlays("after the cleaning", r)
	fileObjectsForget(fileKindRecording, r.rel)
	e.tick()
	if last := e.stub.deleted[len(e.stub.deleted)-1]; last != "team/"+o.Key+"@v1" {
		t.Fatalf("a versioned object must be deleted by its version: %s", last)
	}
}
