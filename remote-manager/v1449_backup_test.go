package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
)

// lockStub is an S3 bucket with versioning and Object Lock. The signature check is the one of
// s3Stub. deletes: "refuse" (a write-only key), "allow", "marker" (the key may hide objects
// but not delete versions) or "error" (the storage answers 503).
type lockStub struct {
	sig     *s3Stub
	mu      sync.Mutex
	deletes string
	lock    string // "on", "off", "denied", "unsupported"
	failPut bool
	url     string
	puts    map[string]lockPut
	order   []string
	deleted []string
}

type lockPut struct {
	hdr  http.Header
	body []byte
}

func (l *lockStub) set(f func()) { l.mu.Lock(); f(); l.mu.Unlock() }

func (l *lockStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.sig.verifySignature(r) {
		l.sig.fail(w, 403, "SignatureDoesNotMatch", l.sig.lastError)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/"+l.sig.bucket)
	key = strings.TrimPrefix(key, "/")
	switch {
	case key == "" && !r.URL.Query().Has("object-lock"): // HEAD and list: the key may only write
		l.sig.fail(w, 403, "AccessDenied", "Access Denied")
	case r.Method == "GET" && key == "" && r.URL.Query().Has("object-lock"):
		switch l.lock {
		case "on":
			io.WriteString(w, `<?xml version="1.0"?><ObjectLockConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>COMPLIANCE</Mode><Days>7</Days></DefaultRetention></Rule></ObjectLockConfiguration>`)
		case "off":
			l.sig.fail(w, 404, "ObjectLockConfigurationNotFoundError", "Object Lock configuration does not exist for this bucket")
		case "denied":
			l.sig.fail(w, 403, "AccessDenied", "Access Denied")
		default:
			io.WriteString(w, `<ListBucketResult></ListBucketResult>`)
		}
	case r.Method == "PUT":
		body, _ := io.ReadAll(r.Body)
		if l.failPut {
			l.sig.fail(w, 403, "AccessDenied", "Access Denied")
			return
		}
		sum := sha256.Sum256(body)
		md := md5.Sum(body)
		if r.Header.Get("Content-MD5") != base64.StdEncoding.EncodeToString(md[:]) ||
			r.Header.Get("x-amz-checksum-sha256") != base64.StdEncoding.EncodeToString(sum[:]) {
			l.sig.fail(w, 400, "BadDigest", "checksum missing or wrong")
			return
		}
		l.puts[key] = lockPut{hdr: r.Header.Clone(), body: body}
		l.order = append(l.order, key)
		w.Header().Set("x-amz-version-id", fmt.Sprintf("v%d", len(l.order)))
	case r.Method == "DELETE":
		version := r.URL.Query().Get("versionId")
		switch {
		case l.deletes == "error":
			l.sig.fail(w, 503, "SlowDown", "try later")
		case l.deletes == "allow" || (l.deletes == "marker" && version == ""):
			l.deleted = append(l.deleted, key+"@"+version)
			w.WriteHeader(204)
		default:
			l.sig.fail(w, 403, "AccessDenied", "Access Denied")
		}
	default:
		l.sig.fail(w, 405, "MethodNotAllowed", r.Method)
	}
}

func (l *lockStub) backups() (keys []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range l.order {
		if strings.HasSuffix(k, backupSuffix) {
			keys = append(keys, k)
		}
	}
	return keys
}

type backupEnv struct {
	stub     *lockStub
	admin    *testClient
	storage  int
	id       *age.HybridIdentity
	identity string // file
}

func confirmStepUp(c *testClient) {
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), c.userID)
}

func resetBackups() {
	for _, k := range backupSettings {
		s, _ := settingSpecFor(k)
		setSetting(k, s.Default)
	}
	db.Exec(`DELETE FROM backup_runs`)
	db.Exec(`DELETE FROM backup_restore_tests`)
	setInternal("backup_state", "")
}

func newBackupEnv(t *testing.T, name string) *backupEnv {
	t.Helper()
	resetBackups()
	t.Cleanup(func() {
		waitUntil(t, "the background backup to finish", func() bool { return !backupActive.Load() })
		resetBackups()
	})
	setSetting("storages_enabled", "1")
	e := &backupEnv{stub: &lockStub{sig: newS3Stub(t, "vault-bucket", "AKIABACKUP", "backup-secret-value"), deletes: "refuse", lock: "on", puts: map[string]lockPut{}}}
	s3 := httptest.NewServer(e.stub)
	t.Cleanup(s3.Close)
	e.stub.url = s3.URL
	e.admin = newTestUser(t, newTestServer(t), name, true)
	res, err := db.Exec(`INSERT INTO storages (user_id, name, endpoint, region, bucket, prefix, access_key, secret) VALUES (?,?,?,?,?,?,?,?)`,
		e.admin.userID, "vault", s3.URL, "us-east-1", "vault-bucket", "wrm", "AKIABACKUP", encryptValue("backup-secret-value"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	e.storage = int(id)
	t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, id) })
	if e.id, err = age.GenerateHybridIdentity(); err != nil {
		t.Fatal(err)
	}
	e.identity = filepath.Join(t.TempDir(), "identity.txt")
	if err := os.WriteFile(e.identity, []byte("# test\n"+e.id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	confirmStepUp(e.admin)
	return e
}

func (e *backupEnv) settings() map[string]interface{} {
	return map[string]interface{}{"backup_enabled": "1", "backup_storage_id": e.storage, "backup_recipients": e.id.Recipient().String()}
}

// on turns the backups on without the first automatic run, for tests that start their own.
func (e *backupEnv) on(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{"backup_storage_id": fmt.Sprint(e.storage), "backup_recipients": e.id.Recipient().String(), "backup_enabled": "1"} {
		if _, err := setSetting(k, v); err != nil {
			t.Fatal(err)
		}
	}
	updateBackupState(func(b *backupState) { b.EnabledAt = nowRFC() })
}

// fetch runs one backup and stores the uploaded object in a file.
func (e *backupEnv) fetch(t *testing.T, kind string) (backupRun, string) {
	t.Helper()
	run, err := runBackup(context.Background(), kind, 0)
	if err != nil {
		t.Fatal(err)
	}
	e.stub.mu.Lock()
	body := e.stub.puts[run.ObjectKey].body
	e.stub.mu.Unlock()
	p := filepath.Join(t.TempDir(), "b"+backupSuffix)
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return run, p
}

func restoreTest(t *testing.T, file, identity string) (restoreReport, int) {
	t.Helper()
	work := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRestoreTestCLI(file, identity, work, &out, &errOut)
	var rep restoreReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("report: %v\n%s", err, out.String())
	}
	if left, _ := os.ReadDir(work); len(left) != 0 {
		t.Fatalf("the restore test left %v behind", left)
	}
	if rep.OK != (code == 0) {
		t.Fatalf("exit code %d with ok=%v", code, rep.OK)
	}
	return rep, code
}

func noWorkDirs(t *testing.T) {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(backupDBFile()), ".wrm-backup-*"))
	if len(left) > 0 {
		t.Fatalf("plaintext work directories left: %v", left)
	}
}

// useKey gives the CLI the key that belongs to the test database.
func useKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "wrm.key")
	if err := os.WriteFile(p, []byte(fmt.Sprintf("%x\n", encryptionKey)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENCRYPTION_KEY_FILE", p)
}

// auditWriters write audit entries without a pause. They stop with the test at the latest: writers
// that outlive a failed test make the next ones fail as well.
func auditWriters(t *testing.T, n int, action string) (stop func()) {
	t.Helper()
	end := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			for k := 0; ; k++ {
				select {
				case <-end:
					return
				default:
					auditLogAs(nil, 0, "writer", action, fmt.Sprintf("%d-%d", i, k), nil)
				}
			}
		})
	}
	stop = sync.OnceFunc(func() {
		close(end)
		wg.Wait()
	})
	t.Cleanup(stop)
	return stop
}

// A backup taken while others write is consistent, encrypted, immutable and restorable.
func TestV1449BackupSnapshotDuringWrites(t *testing.T) {
	e := newBackupEnv(t, "bk-writes")
	e.on(t)
	stopWriters := auditWriters(t, 3, "test.backup_write")
	written := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='test.backup_write'`).Scan(&n)
		return n
	}
	waitUntil(t, "the writers to start", func() bool { return written() > 20 })
	before := time.Now().UTC().Add(-time.Second)
	run, file := e.fetch(t, "daily")
	stopWriters()
	noWorkDirs(t)

	put := e.stub.puts[run.ObjectKey]
	if !regexp.MustCompile(`^wrm/wrm-backups/[0-9a-f]{16}/\d{4}/\d\d/\d\d/\d{8}T\d{6}Z-daily\.wrmbak\.age$`).MatchString(run.ObjectKey) {
		t.Fatalf("object key %q", run.ObjectKey)
	}
	if put.hdr.Get("x-amz-object-lock-mode") != "COMPLIANCE" {
		t.Fatalf("lock headers: %v", put.hdr)
	}
	until, err := time.Parse(time.RFC3339, put.hdr.Get("x-amz-object-lock-retain-until-date"))
	if err != nil || until.Before(before.Add(30*24*time.Hour)) || until.After(time.Now().Add(30*24*time.Hour)) {
		t.Fatalf("retain until %v %v", until, err)
	}
	if !bytes.HasPrefix(put.body, []byte("age-encryption.org/v1")) || bytes.Contains(put.body, []byte("SQLite format 3")) || bytes.Contains(put.body, []byte("bk-writes")) {
		t.Fatal("the uploaded object is not an encrypted age file")
	}

	useKey(t)
	rep, _ := restoreTest(t, file, e.identity)
	if !rep.OK || rep.EncryptionKey != "environment" || rep.KeyedEntries <= 20 || rep.KeyedEntries >= verifyAuditChain().Keyed || rep.ManifestSHA256 != run.ManifestSHA256 {
		t.Fatalf("report %+v", rep)
	}
	for k, v := range rep.Checks {
		if v != checkOK {
			t.Fatalf("%s = %s", k, v)
		}
	}
	var action, det string
	db.QueryRow(`SELECT action, details FROM audit_log WHERE action LIKE 'backup.run%' ORDER BY id DESC LIMIT 1`).Scan(&action, &det)
	if action != "backup.run" || !strings.Contains(det, run.ManifestSHA256) || !strings.Contains(det, run.ObjectKey) {
		t.Fatalf("audit %s %s", action, det)
	}
}

// Without the key the report must not claim that every entry was checked.
func TestV1449RestoreTestHonestWithoutKey(t *testing.T) {
	e := newBackupEnv(t, "bk-nokey")
	e.on(t)
	auditLogAs(nil, 0, "system", "test.backup_keyed", "", nil)
	_, file := e.fetch(t, "manual")
	rep, _ := restoreTest(t, file, e.identity)
	if !rep.OK || rep.EncryptionKey != "not_available" || rep.KeyedEntries == 0 || rep.Checks["audit_entries"] != checkNotChecked || rep.Note == "" {
		t.Fatalf("report %+v", rep)
	}
	if rep.Checks["audit_links"] != checkOK || rep.Checks["audit_head"] != checkOK {
		t.Fatalf("checks %v", rep.Checks)
	}
	// A key of another installation is found during the test, not after the disaster.
	t.Setenv("ENCRYPTION_KEY", "some-other-installation-key-0001")
	if rep, _ := restoreTest(t, file, e.identity); rep.OK || rep.EncryptionKey != "mismatch" || rep.Checks["audit_entries"] != checkNotChecked {
		t.Fatalf("foreign key: %+v", rep)
	}
}

// A backup whose database was changed before it was packed (by someone who can write to the
// WRM host, so that hash and manifest agree) is caught by the audit chain.
func TestV1449RestoreDetectsChangedAudit(t *testing.T) {
	e := newBackupEnv(t, "bk-forged")
	useKey(t)
	for i := 0; i < 4; i++ {
		auditLogAs(nil, 0, "system", "test.backup_chain", fmt.Sprint(i), nil)
	}
	forge := func(change string, adjust func(*backupManifest)) string {
		dir := t.TempDir()
		snap := filepath.Join(dir, "s.db")
		m, err := makeSnapshot(context.Background(), snap, "manual", time.Now(), settingBool("backup_include_key"))
		if err != nil {
			t.Fatal(err)
		}
		if change != "" {
			d, err := sql.Open("sqlite", snap)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`DROP TRIGGER IF EXISTS audit_log_no_update`, `DROP TRIGGER IF EXISTS audit_log_no_delete`, change} {
				if _, err := d.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			d.Close()
			if m.DBSHA256, m.DBBytes, err = hashFile(snap); err != nil {
				t.Fatal(err)
			}
		}
		if adjust != nil {
			adjust(&m)
		}
		raw, _ := json.Marshal(m)
		out := filepath.Join(dir, "f.age")
		f, _ := os.Create(out)
		if err := writeBackupArchive(f, []age.Recipient{e.id.Recipient()}, raw, snap, nil); err != nil {
			t.Fatal(err)
		}
		f.Close()
		return out
	}
	const last = `(SELECT MAX(id) FROM audit_log)`
	for _, c := range []struct{ name, change, check string }{
		{"edited entry", `UPDATE audit_log SET target='forged' WHERE id=` + last + `-1`, "audit_entries"},
		{"removed entry", `DELETE FROM audit_log WHERE id=` + last + `-1`, "audit_head"},
		{"cut-off end", `DELETE FROM audit_log WHERE id=` + last, "audit_head"},
	} {
		if rep, _ := restoreTest(t, forge(c.change, nil), e.identity); rep.OK || rep.Checks[c.check] != checkFailed {
			t.Errorf("%s: %+v", c.name, rep)
		}
	}
	// Also when the manifest was made to agree, the broken link shows.
	relink := func(m *backupManifest) { m.Audit.Rows-- }
	if rep, _ := restoreTest(t, forge(`DELETE FROM audit_log WHERE id=`+last+`-1`, relink), e.identity); rep.OK || rep.Checks["audit_links"] != checkFailed {
		t.Errorf("removed entry with adjusted manifest: %+v", rep)
	}
	if rep, _ := restoreTest(t, forge("", func(m *backupManifest) { m.DBSHA256 = strings.Repeat("0", 64) }), e.identity); rep.OK || rep.Checks["sha256"] != checkFailed {
		t.Errorf("wrong hash: %+v", rep)
	}
	if rep, _ := restoreTest(t, forge("", func(m *backupManifest) { m.Format = "wrm-backup/9" }), e.identity); rep.OK || rep.Checks["manifest"] != checkFailed {
		t.Errorf("unknown format: %+v", rep)
	}
	if rep, _ := restoreTest(t, forge("", nil), e.identity); !rep.OK {
		t.Errorf("unchanged: %+v", rep)
	}
}

func TestV1449RestoreRefusals(t *testing.T) {
	e := newBackupEnv(t, "bk-refuse")
	e.on(t)
	auditLogAs(nil, 0, "system", "test.backup_refuse", "", nil)
	_, file := e.fetch(t, "manual")
	raw, _ := os.ReadFile(file)
	write := func(name string, b []byte) string {
		p := filepath.Join(t.TempDir(), name)
		os.WriteFile(p, b, 0o600)
		return p
	}
	flipped := append([]byte(nil), raw...)
	flipped[len(flipped)/2] ^= 1
	other, _ := age.GenerateHybridIdentity()
	restore := func(file, identity, dir string, force bool) (string, int) {
		var out, errOut bytes.Buffer
		code := runRestoreCLI(file, identity, dir, force, &out, &errOut)
		return out.String() + errOut.String(), code
	}
	for _, c := range []struct{ name, file, identity, want string }{
		{"changed byte", write("a.age", flipped), e.identity, "damaged or was changed"},
		{"cut off", write("b.age", raw[:len(raw)-20]), e.identity, "damaged or was changed"},
		{"wrong identity", file, write("other.txt", []byte(other.String())), "does not open the backup"},
		{"no identity", file, "", "-age-identity"},
		{"not a backup", write("c.age", []byte("hello")), e.identity, "not a readable age backup"},
	} {
		dir := t.TempDir()
		msg, code := restore(c.file, c.identity, dir, false)
		if code == 0 || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %s", c.name, code, msg)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: left %v", c.name, left)
		}
	}

	// An existing database: refused without -force, kept aside with it.
	dir := t.TempDir()
	target := filepath.Join(dir, backupDBName)
	old, err := sql.Open("sqlite", target)
	if err != nil {
		t.Fatal(err)
	}
	old.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA journal_mode=WAL`, `CREATE TABLE marker (v TEXT)`, `INSERT INTO marker VALUES ('old')`} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if msg, code := restore(file, e.identity, dir, false); code == 0 || !strings.Contains(msg, "already exists") {
		t.Fatalf("existing database: %d %s", code, msg)
	}
	// Still open, though idle: a running WRM. -force does not help.
	if msg, code := restore(file, e.identity, dir, true); code == 0 || !strings.Contains(msg, "is in use") {
		t.Fatalf("open database: %d %s", code, msg)
	}
	// A heartbeat from another host on shared storage counts too.
	old.Exec(`CREATE TABLE server_heartbeat (id INTEGER PRIMARY KEY, pid INTEGER, host TEXT, at TEXT)`)
	old.Exec(`INSERT INTO server_heartbeat VALUES (1, 77, 'node-b', ?)`, nowRFC())
	old.Close()
	if msg, code := restore(file, e.identity, dir, true); code == 0 || !strings.Contains(msg, "node-b") {
		t.Fatalf("heartbeat: %d %s", code, msg)
	}
	old, _ = sql.Open("sqlite", target)
	old.Exec(`UPDATE server_heartbeat SET at='2026-01-01T00:00:00Z'`)
	old.Close()
	// A failed restore with -force leaves the old database in place.
	if _, code := restore(write("d.age", flipped), e.identity, dir, true); code == 0 {
		t.Fatal("a damaged backup was restored")
	}
	d, _ := sql.Open("sqlite", target)
	var v string
	if err := d.QueryRow(`SELECT v FROM marker`).Scan(&v); err != nil || v != "old" {
		t.Fatalf("the old database is gone: %v", err)
	}
	d.Close()
	// A stale write-ahead log must not reach the restored database.
	os.WriteFile(target+"-wal", []byte("stale"), 0o600)
	msg, code := restore(file, e.identity, dir, true)
	if code != 0 || !strings.Contains(msg, "NOT checked") || !strings.Contains(msg, "IMPORTANT: the encryption key") {
		t.Fatalf("restore: %d %s", code, msg)
	}
	if _, err := os.Stat(target + "-wal"); !os.IsNotExist(err) {
		t.Fatal("the old write-ahead log is still next to the restored database")
	}
	d, _ = sql.Open("sqlite", target)
	defer d.Close()
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM users WHERE username='bk-refuse'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("restored database: %d %v", n, err)
	}
	kept, _ := filepath.Glob(target + ".before-restore-*")
	if len(kept) == 0 {
		t.Fatal("the replaced database was not kept")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".wrm-*")); len(left) > 0 {
		t.Fatalf("work directories left: %v", left)
	}
}

// With backup_include_key the one offline identity restores everything.
func TestV1449RestoreWithBundledKey(t *testing.T) {
	e := newBackupEnv(t, "bk-bundled")
	e.on(t)
	setSetting("backup_include_key", "1")
	_, file := e.fetch(t, "manual")
	rep, _ := restoreTest(t, file, e.identity)
	if !rep.OK || rep.EncryptionKey != "bundled" || rep.Checks["audit_entries"] != checkOK {
		t.Fatalf("report %+v", rep)
	}
	dir := t.TempDir()
	keyFile := filepath.Join(dir, backupDBName+".key")
	os.WriteFile(keyFile, []byte("another-installation-key-000000"), 0o600)
	var out, errOut bytes.Buffer
	if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "another installation") {
		t.Fatalf("a foreign key file must stop the restore: %s", errOut.String())
	}
	if code := runRestoreCLI(file, e.identity, dir, true, &out, &errOut); code != 0 {
		t.Fatalf("restore: %s", errOut.String())
	}
	b, err := os.ReadFile(keyFile)
	if err != nil || !bytes.Equal(keyFromFileContent(b), encryptionKey) {
		t.Fatalf("the key was not restored: %v", err)
	}
	if kept, _ := filepath.Glob(keyFile + ".before-restore-*"); len(kept) != 1 {
		t.Fatalf("the replaced key was not kept: %v", kept)
	}
}

func TestV1449DeleteProbe(t *testing.T) {
	e := newBackupEnv(t, "bk-probe")
	e.on(t)
	s, err := confirmedBackupStorage()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ deletes, lock, wantDel, wantLock, delStatus, lockStatus string }{
		{"refuse", "on", "no", "yes", "ok", "ok"},
		{"allow", "off", "yes", "no", "bad", "bad"},
		{"marker", "unsupported", "marker", "no", "bad", "bad"},
		{"error", "denied", "unknown", "unknown", "warn", "warn"},
	} {
		e.stub.set(func() { e.stub.deletes, e.stub.lock = c.deletes, c.lock })
		st, err := probeBackupTarget(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		if st.Deletable != c.wantDel || st.Lock != c.wantLock {
			t.Errorf("%+v: got deletable=%s lock=%s", c, st.Deletable, st.Lock)
		}
		for _, p := range backupPosture(true, time.Now()) {
			if (p.ID == "backup_deletable" && p.Status != c.delStatus) || (p.ID == "backup_no_lock" && p.Status != c.lockStatus) {
				t.Errorf("%+v: posture %+v", c, p)
			}
		}
	}
	// The probe is deleted by its version, because a plain delete proves nothing.
	if len(e.stub.deleted) == 0 || !strings.Contains(e.stub.deleted[0], "/delete-probe@v") {
		t.Fatalf("deleted: %v", e.stub.deleted)
	}
	// A storage that cannot be reached is unknown, never good.
	dead := s
	dead.Endpoint = "http://127.0.0.1:1"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if st, _ := probeBackupTarget(ctx, dead); st.Deletable != "unknown" || st.Lock != "unknown" {
		t.Fatalf("unreachable storage: %+v", st)
	}
}

func postureByID(strict bool, now time.Time) map[string]postureCheck {
	out := map[string]postureCheck{}
	for _, c := range backupPosture(strict, now) {
		out[c.ID] = c
	}
	return out
}

func TestV1449BackupPosture(t *testing.T) {
	e := newBackupEnv(t, "bk-posture")
	if p := postureByID(false, time.Now()); len(p) != 1 || p["backup_missing"].Status != "info" || p["backup_missing"].Value != "off" {
		t.Fatalf("off on Home: %v", p)
	}
	if p := postureByID(true, time.Now()); p["backup_missing"].Status != "bad" {
		t.Fatalf("off on Business: %v", p)
	}
	e.on(t)
	now := time.Now()
	if p := postureByID(true, now); p["backup_missing"].Status != "warn" || p["backup_missing"].Value != "none" || p["restore_test_stale"].Status != "warn" {
		t.Fatalf("just turned on: %v", p)
	}
	if _, err := runBackup(context.Background(), "manual", 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		after        time.Duration
		home, strict string
	}{{0, "ok", "ok"}, {40 * time.Minute, "warn", "warn"}, {26 * time.Hour, "warn", "bad"}} {
		if h, s := postureByID(false, now.Add(c.after))["backup_missing"].Status, postureByID(true, now.Add(c.after))["backup_missing"].Status; h != c.home || s != c.strict {
			t.Errorf("after %s: home %s, business %s", c.after, h, s)
		}
	}
	setSetting("backup_interval_minutes", "1440")
	if s := postureByID(true, now.Add(24*time.Hour+10*time.Minute))["backup_missing"].Status; s != "ok" {
		t.Errorf("a daily schedule is late too early: %s", s)
	}
	later := now.Add(36 * 24 * time.Hour)
	if p := postureByID(true, later)["restore_test_stale"]; p.Status != "bad" || p.Value != "none" {
		t.Errorf("no test for 36 days: %+v", p)
	}
	if p := postureByID(false, later)["restore_test_stale"]; p.Status != "info" {
		t.Errorf("Home: %+v", p)
	}
	add := func(tested, backup time.Time, ok int) {
		db.Exec(`INSERT INTO backup_restore_tests (received_at, tested_at, backup_at, ok) VALUES (?,?,?,?)`, nowRFC(), tested.UTC().Format(time.RFC3339), backup.UTC().Format(time.RFC3339), ok)
	}
	add(later, now, 1) // a fresh test of an old backup says nothing about today's backups
	add(later, later, 0)
	if p := postureByID(true, later)["restore_test_stale"]; p.Status != "bad" || p.Value != "stale" {
		t.Errorf("old backup or failed test: %+v", p)
	}
	add(later.Add(-34*24*time.Hour), later.Add(-34*24*time.Hour), 1)
	if p := postureByID(true, later)["restore_test_stale"]; p.Status != "ok" {
		t.Errorf("tested 34 days ago: %+v", p)
	}
	// Every check reaches the security page.
	found := 0
	for _, c := range securityPosture(httptest.NewRequest("GET", "/", nil))["checks"].([]postureCheck) {
		if oneOf(c.ID, "backup_missing", "backup_deletable", "backup_no_lock", "restore_test_stale") {
			found++
		}
	}
	if found != 4 {
		t.Errorf("%d backup checks in the posture", found)
	}
}

func TestV1449RestoreReportEndpoint(t *testing.T) {
	e := newBackupEnv(t, "bk-report")
	e.on(t)
	_, file := e.fetch(t, "manual")
	rep, _ := restoreTest(t, file, e.identity)
	post := func(auth string, body interface{}) int {
		var b []byte
		if s, ok := body.(string); ok {
			b = []byte(s)
		} else {
			b, _ = json.Marshal(body)
		}
		req, _ := http.NewRequest("POST", e.admin.srv.URL+backupReportPath, bytes.NewReader(b))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	mcpRate.Lock()
	mcpRate.m = map[string]*rateWindow{}
	mcpRate.Unlock()
	if c := post("Bearer ", rep); c != 401 { // no token exists: an empty one must not match
		t.Fatalf("without a token: %d", c)
	}
	var made map[string]string
	if c := e.admin.jsonDo("POST", "/api/admin/backups/report-token", nil, &made); c != 200 || !strings.HasPrefix(made["token"], backupReportKeyPrefix) {
		t.Fatalf("create: %d %v", c, made)
	}
	if raw := getInternal("backup_state"); strings.Contains(raw, made["token"]) || !strings.Contains(raw, sha256Hex(made["token"])) {
		t.Fatal("the token must be stored hashed")
	}
	bearer := "Bearer " + made["token"]
	stale, unknown, failed := rep, rep, rep
	stale.TestedAt = time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339)
	unknown.ManifestSHA256 = strings.Repeat("a", 64)
	failed.OK, failed.Error, failed.ManifestSHA256 = false, "damaged", ""
	for _, c := range []struct {
		name, auth string
		body       interface{}
		want       int
	}{
		{"wrong token", bearer + "x", rep, 401},
		{"no token", "", rep, 401},
		{"not JSON", bearer, "nope", 400},
		{"too large", bearer, `{"file":"` + strings.Repeat("x", backupReportMaxBody) + `"}`, 413},
		{"old report", bearer, stale, 400},
		{"unknown backup", bearer, unknown, 422},
		{"good", bearer, rep, 200},
	} {
		if got := post(c.auth, c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if p := postureByID(true, time.Now())["restore_test_stale"]; p.Status != "ok" {
		t.Fatalf("posture after a report: %+v", p)
	}
	if c := post(bearer, failed); c != 200 {
		t.Fatalf("failed test: %d", c)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='backup.failed'`, e.admin.userID).Scan(&n)
	if n != 1 {
		t.Fatalf("a failed restore test told the administrator %d times", n)
	}
	// The token opens nothing else, and a session cookie does not replace it.
	req, _ := http.NewRequest("GET", e.admin.srv.URL+"/api/admin/backups", nil)
	req.Header.Set("Authorization", bearer)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("the report token opened the settings: %d", resp.StatusCode)
	}
	if c := e.admin.jsonDo("POST", backupReportPath, rep, nil); c != 401 {
		t.Fatalf("a session posted a report: %d", c)
	}
	if c := e.admin.jsonDo("DELETE", "/api/admin/backups/report-token", nil, nil); c != 200 {
		t.Fatalf("revoke: %d", c)
	}
	if c := post(bearer, rep); c != 401 {
		t.Fatalf("revoked token: %d", c)
	}
	limited := false
	for i := 0; i < 25; i++ {
		limited = limited || post(bearer, rep) == 429
	}
	if !limited {
		t.Fatal("no rate limit")
	}
}

func TestV1449BackupSettingsAPI(t *testing.T) {
	e := newBackupEnv(t, "bk-settings")
	user := newTestUser(t, e.admin.srv, "bk-settings-user", false)
	if c := user.jsonDo("GET", "/api/admin/backups", nil, nil); c != 403 {
		t.Fatalf("a user read the backup settings: %d", c)
	}
	var out map[string]interface{}
	put := func(body map[string]interface{}) int {
		out = nil
		return e.admin.jsonDo("PUT", "/api/admin/backups", body, &out)
	}
	// Without a fresh confirmation, also when the step-up policy is off.
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.admin.userID)
	if c := put(e.settings()); c != 403 || out["step_up"] != true {
		t.Fatalf("no step-up: %d %v", c, out)
	}
	if c := e.admin.jsonDo("POST", "/api/admin/backups/report-token", nil, nil); c != 403 {
		t.Fatalf("report token without step-up: %d", c)
	}
	confirmStepUp(e.admin)
	bad := e.settings()
	bad["backup_recipients"] = e.id.String()
	if c := put(bad); c != 400 || !strings.Contains(fmt.Sprint(out["error"]), "private key") || strings.Contains(fmt.Sprint(out["error"]), e.id.String()[:30]) {
		t.Fatalf("a private key: %d %v", c, out)
	}
	bad["backup_recipients"] = ""
	if c := put(bad); c != 400 {
		t.Fatalf("no recipient: %d", c)
	}
	if c := e.admin.jsonDo("PUT", "/api/admin/settings", map[string]string{"backup_enabled": "1"}, nil); c != 400 {
		t.Fatalf("the general settings must not change backups: %d", c)
	}
	res, _ := db.Exec(`INSERT INTO storages (user_id, name, endpoint, bucket) VALUES (?,?,?,?)`, user.userID, "mine", "https://s3.example.com", "b")
	foreign, _ := res.LastInsertId()
	bad = e.settings()
	bad["backup_storage_id"] = foreign
	if c := put(bad); c != 400 || !strings.Contains(fmt.Sprint(out["error"]), "administrator") {
		t.Fatalf("a user's storage: %d %v", c, out)
	}

	if c := put(e.settings()); c != 200 {
		t.Fatalf("save: %d %v", c, out)
	}
	target := out["target"].(map[string]interface{})
	if target["deletable"] != "no" || target["lock"] != "yes" || strings.Contains(fmt.Sprint(out), "backup-secret-value") {
		t.Fatalf("answer: %v", out)
	}
	waitUntil(t, "the first backup after turning on", func() bool { return len(e.stub.backups()) == 1 && !backupActive.Load() })
	if c := e.admin.jsonDo("DELETE", fmt.Sprintf("/api/storages/%d", e.storage), nil, nil); c != 409 {
		t.Fatalf("the backup storage was deleted: %d", c)
	}

	// An edited storage does not silently redirect the backups.
	db.Exec(`UPDATE storages SET bucket='other-bucket' WHERE id=?`, e.storage)
	if _, err := runBackup(context.Background(), "manual", 0); err == nil || !strings.Contains(err.Error(), "was changed") {
		t.Fatalf("changed storage: %v", err)
	}
	db.Exec(`UPDATE storages SET bucket='vault-bucket' WHERE id=?`, e.storage)
	// Nor does a storage whose owner is no longer an administrator.
	db.Exec(`UPDATE users SET is_admin=0 WHERE id=?`, e.admin.userID)
	if _, err := confirmedBackupStorage(); err == nil {
		t.Fatal("the owner is not an administrator any more")
	}
	db.Exec(`UPDATE users SET is_admin=1 WHERE id=?`, e.admin.userID)

	t.Setenv("WRM_BACKUP_LOCK_DAYS", "90")
	if c := put(map[string]interface{}{"backup_lock_days": 10}); c != 400 || !strings.Contains(fmt.Sprint(out["error"]), "WRM_BACKUP_LOCK_DAYS") {
		t.Fatalf("locked setting: %d %v", c, out)
	}
}

func TestV1449BackupSettingValidation(t *testing.T) {
	//lint:ignore SA1019 classic keys of older age versions must keep working
	a, _ := age.GenerateX25519Identity()
	//lint:ignore SA1019 classic keys of older age versions must keep working
	b, _ := age.GenerateX25519Identity()
	ra, rb := a.Recipient().String(), b.Recipient().String()
	spec, _ := settingSpecFor("backup_recipients")
	if v, err := validateSetting(spec, " "+ra+",\n"+strings.ToUpper(rb)+" "+ra); err != nil || v != ra+","+rb {
		t.Fatalf("recipients: %q %v", v, err)
	}
	// Post-quantum keys are long; the full number of them must fit.
	pq, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	many := []string{pq.Recipient().String()}
	for len(many) < backupMaxRecipients {
		id, err := age.GenerateHybridIdentity()
		if err != nil {
			t.Fatal(err)
		}
		many = append(many, id.Recipient().String())
	}
	if v, err := validateSetting(spec, strings.Join(many, "\r\n")); err != nil || v != strings.Join(many, ",") {
		t.Fatalf("post-quantum recipients: %v", err)
	}
	if v := shortRecipients(ra + "," + many[0]); len(v) > 130 || !strings.HasPrefix(v, ra+", age1pq1") {
		t.Fatalf("audit text: %q", v)
	}
	wrongEnd := "x"
	if strings.HasSuffix(ra, wrongEnd) {
		wrongEnd = "q"
	}
	for _, v := range []string{"age1qqqq", "ssh-ed25519 AAAA", ra[:len(ra)-1] + wrongEnd, ra + "," + pq.Recipient().String()} {
		if _, err := validateSetting(spec, v); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
	spec, _ = settingSpecFor("backup_prefix")
	if v, err := validateSetting(spec, "/a/b/"); err != nil || v != "a/b" {
		t.Fatalf("prefix: %q %v", v, err)
	}
	for _, v := range []string{"", "../x", "a//b", "a b", "x?y"} {
		if _, err := validateSetting(spec, v); err == nil {
			t.Errorf("prefix %q was accepted", v)
		}
	}
	for _, k := range backupSettings {
		if s, ok := settingSpecFor(k); !ok || (k == "backup_enabled" && s.Default != "0") || (k == "backup_include_key" && s.Default != "0") {
			t.Errorf("%s: %+v", k, s)
		}
	}
}

// The first failure is told once; the second in a row is a security alert.
func TestV1449BackupFailures(t *testing.T) {
	e := newBackupEnv(t, "bk-fail")
	e.on(t)
	e.stub.set(func() { e.stub.failPut = true })
	count := func() (events, alerts int) {
		db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='backup.failed'`, e.admin.userID).Scan(&events)
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND target='backup_failed'`).Scan(&alerts)
		return
	}
	_, base := count()
	for i, want := range [][2]int{{1, 0}, {1, 1}, {1, 1}} {
		if _, err := runBackup(context.Background(), "interval", 0); err == nil {
			t.Fatal("the upload was refused, yet the run is ok")
		}
		if ev, al := count(); ev != want[0] || al-base != want[1] {
			t.Fatalf("failure %d: %d notifications, %d alerts", i+1, ev, al-base)
		}
	}
	noWorkDirs(t)
	var action string
	db.QueryRow(`SELECT action FROM audit_log WHERE action LIKE 'backup.run%' ORDER BY id DESC LIMIT 1`).Scan(&action)
	if siemOutcome(action) != "failure" || siemOutcome("backup.run") != "success" || siemOutcome("backup.restore_report_refused") != "failure" {
		t.Fatalf("SIEM outcome of %s", action)
	}
	if kind, due := backupDue(time.Now()); due || kind != "daily" {
		t.Fatalf("right after a failure: %s %v", kind, due)
	}
	e.stub.set(func() { e.stub.failPut = false })
	if _, err := runBackup(context.Background(), "interval", 0); err != nil {
		t.Fatal(err)
	}
	if st := must(readBackupState()); st.Failures != 0 || st.NotifiedAt != "" {
		t.Fatalf("state after success: %+v", st)
	}
}

func TestV1449BackupSchedule(t *testing.T) {
	newBackupEnv(t, "bk-schedule")
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	add := func(ts, kind, status string) {
		db.Exec(`INSERT INTO backup_runs (started_at, kind, status) VALUES (?,?,?)`, ts, kind, status)
	}
	check := func(now, kind string, due bool) {
		t.Helper()
		if k, d := backupDue(at(now)); k != kind || d != due {
			t.Errorf("%s: %s %v, want %s %v", now, k, d, kind, due)
		}
	}
	check("2026-05-01T10:00:00Z", "daily", true)
	add("2026-05-01T10:00:00Z", "daily", "ok")
	check("2026-05-01T10:14:00Z", "interval", false)
	check("2026-05-01T10:15:00Z", "interval", true)
	add("2026-05-01T23:55:00Z", "interval", "ok")
	check("2026-05-02T00:00:10Z", "daily", true) // a new day does not wait for the interval
	setSetting("backup_interval_minutes", "1440")
	add("2026-05-02T00:00:10Z", "daily", "failed")
	check("2026-05-02T00:10:00Z", "daily", false)
	check("2026-05-02T00:15:10Z", "daily", true) // a failure is tried again soon
	add("2026-05-02T00:15:10Z", "daily", "ok")
	check("2026-05-02T20:00:00Z", "interval", false)
}

func TestV1449BackupLeftovers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "x.db")
	mk := func(name string, age time.Duration) string {
		p := filepath.Join(filepath.Dir(dbPath), name)
		os.Mkdir(p, 0o700)
		os.WriteFile(filepath.Join(p, "remote_manager.db"), []byte("plain"), 0o600)
		old := time.Now().Add(-age)
		os.Chtimes(p, old, old)
		return p
	}
	gone := []string{mk(".wrm-backup-x.db-1", 0), mk(".wrm-restore-x.db-1", 2*time.Hour)}
	stays := []string{mk(".wrm-restore-x.db-2", 0), mk(".wrm-backup-y.db-1", 2*time.Hour), mk("other", 0)}
	cleanBackupLeftovers(dbPath)
	for _, p := range gone {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s stayed", p)
		}
	}
	for _, p := range stays {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
}

// The key a backup storage should have can neither list nor HEAD the bucket. WRM must still
// save such a storage, say what it is, and not report it as down.
func TestV1449WriteOnlyStorageKey(t *testing.T) {
	e := newBackupEnv(t, "v1449writeonly")
	var out map[string]interface{}
	in := map[string]interface{}{"name": "write only", "kind": "s3", "endpoint": e.stub.url, "region": "us-east-1", "bucket": "vault-bucket",
		"path_style": true, "access_key": "AKIABACKUP", "secret": "backup-secret-value", "allow_write": true}
	if c := e.admin.jsonDo("POST", "/api/storages/test", in, &out); c != 200 || out["write_only"] != true {
		t.Fatalf("test: %d %v", c, out)
	}
	if c := e.admin.jsonDo("POST", "/api/storages", in, &out); c != 200 {
		t.Fatalf("create: %d %v", c, out)
	}
	id := int(out["id"].(float64))
	t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, id) })
	refreshStorageStatus()
	if ok, msg, at := storageStatusFor(id); !ok || at == "" {
		t.Fatalf("status: %v %q %q", ok, msg, at)
	}
	// Neither listing nor reading the lock configuration: nothing proves the key.
	e.stub.set(func() { e.stub.lock = "denied" })
	if c := e.admin.jsonDo("POST", "/api/storages", in, &out); c != 400 {
		t.Fatalf("no permission at all: %d %v", c, out)
	}
	e.stub.set(func() { e.stub.lock = "on" })
	in["secret"] = "wrong-secret-value"
	if c := e.admin.jsonDo("POST", "/api/storages", in, &out); c != 400 {
		t.Fatalf("wrong secret: %d %v", c, out)
	}
}
