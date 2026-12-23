package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The disk of every node is its own: uploads, moves to the storage and the retention have to be
// done where the files are, and what concerns the storage itself once.

type loopFiles struct {
	*fileEnv
	c *clusterState
}

func newLoopFiles(t *testing.T, name string) *loopFiles {
	e := newFileEnv(t, name)
	e.enable()
	f := &loopFiles{fileEnv: e, c: loopNode(t, "node-a", true, "node-b")}
	f.at("node-a")
	return f
}

// at makes this process the given node: node-a is the leader.
func (f *loopFiles) at(name string) {
	f.on(name)
	f.c.name, f.c.homes.self, f.c.boot = name, name, "boot-of-"+name
	f.c.setLeader(name == "node-a")
	f.c.homes.forgetAll()
}

// recordAt makes a recording of a session of the given node, on its disk.
func (f *loopFiles) recordAt(node, content string) testRecording {
	f.t.Helper()
	f.at(node)
	r := f.record(content)
	polExec(f.t, `UPDATE terminal_sessions SET node=? WHERE id=?`, node, r.session)
	return r
}

func (f *loopFiles) state() fileStorageState {
	f.t.Helper()
	st, err := readFileState()
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

func TestV1457LoopsFilesUpload(t *testing.T) {
	f := newLoopFiles(t, "v1457up")
	ra, rb := f.recordAt("node-a", "recorded at a"), f.recordAt("node-b", "recorded at b")
	stored := func() int { return countObjects(`kind=? AND state=?`, fileKindRecording, fileStored) }
	f.at("node-b")
	f.tick()
	if o := objectOf(t, fileKindRecording, rb.rel); o.State != fileStored || stored() != 1 {
		t.Fatalf("node-b stored %d recordings, want its own: %+v", stored(), o)
	}
	if n := len(listFileProblems()); n != 0 {
		t.Errorf("a file on another node is not a problem: %v", listFileProblems())
	}
	f.at("node-a")
	f.tick()
	if o := objectOf(t, fileKindRecording, ra.rel); o.State != fileStored || stored() != 2 {
		t.Fatalf("%d recordings are stored", stored())
	}

	// The storage refuses node-b only: node-a goes on, and what node-b reports stays visible.
	f.recordAt("node-b", "second at b")
	f.stub.set(func() { f.stub.down = true })
	f.tick()
	f.stub.set(func() { f.stub.down = false })
	f.at("node-a")
	f.tick()
	st := f.state()
	if a, b := st.Nodes["node-a"], st.Nodes["node-b"]; a == nil || a.Failures != 0 || b == nil || b.Failures == 0 || b.NextTry == "" {
		t.Fatalf("failures: a %+v, b %+v", a, b)
	}
	if w, node := st.shown(); node != "node-b" || w.LastError == "" {
		t.Errorf("shown is %q of %q", w.LastError, node)
	}
	if st.Failures != 0 || st.ProbeErr != "" {
		t.Errorf("the failure of one node counts for the storage: %+v", st)
	}
	// node-b is stopped: nobody has a failure to look at.
	loopStart(f.c, "node-b", nil)
	if w, _ := st.shown(); w.FailSince != "" {
		t.Errorf("a stopped node still fails: %+v", w)
	}
}

// When the storage does not answer anybody, the administrators are told once.
func TestV1457LoopsFilesTellOnce(t *testing.T) {
	f := newLoopFiles(t, "v1457tell")
	told := func() string {
		return loopText(t, `SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='file_storage.failed'`, f.admin.userID)
	}
	broken := errors.New("the storage does not answer")
	now := time.Now()
	for _, node := range []string{"node-a", "node-b"} {
		f.at(node)
		fileStorageOutcome(broken, now)
		fileStorageOutcome(broken, now.Add(time.Hour))
	}
	if n := told(); n != "1" {
		t.Errorf("the administrator was told %s times, want once", n)
	}
	f.at("node-b")
	fileStorageOutcome(broken, now.Add(26*time.Hour))
	if n := told(); n != "2" {
		t.Errorf("told %s times after a day, want again", n)
	}
}

func TestV1457LoopsFilesMove(t *testing.T) {
	f := newLoopFiles(t, "v1457move")
	if _, err := updateFileState(func(st *fileStorageState) { st.EnabledAt = nowRFC() }); err != nil { // only the move takes older ones
		t.Fatal(err)
	}
	left, err := filesNotIn(settingInt("file_storage_id")) // of other tests: their files are gone
	if err != nil {
		t.Fatal(err)
	}
	ra, rb, lost := f.recordAt("node-a", "at a"), f.recordAt("node-b", "at b"), f.recordAt("node-b", "lost")
	if err := os.Remove(lost.local()); err != nil {
		t.Fatal(err)
	}
	start := func(direction string) error {
		r := httptest.NewRequest("POST", "/api/admin/file-storage/move", strings.NewReader(`{"direction":"`+direction+`"}`))
		return startFileMove(r, f.admin.userID)
	}
	before := fileAudits("file_storage.moved")
	f.at("node-a")
	if err := start("up"); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if m := f.state().Move; m.Status != "running" || m.Done != 1 || m.Missing != 0 {
		t.Fatalf("node-a is done, node-b has not begun: %+v", m)
	}
	f.at("node-b")
	f.tick()
	if m := f.state().Move; m.Status != "running" || m.Done != 2 {
		t.Fatalf("only the leader ends the move: %+v", m)
	}
	f.at("node-a")
	f.tick()
	if m := f.state().Move; m.Status != "done" || m.Done != 2 || m.Missing != left+1 || m.Failed != 0 {
		t.Errorf("the end of the move: %+v", m)
	}
	if n := fileAudits("file_storage.moved") - before; n != 1 {
		t.Errorf("%d entries in the audit log, want 1", n)
	}
	for _, r := range []testRecording{ra, rb} {
		if o := objectOf(t, fileKindRecording, r.rel); o.State != fileStored {
			t.Errorf("not stored: %+v", o)
		}
	}
	// Back to one disk only when one server runs.
	if _, err := setSetting("file_storage", "local"); err != nil {
		t.Fatal(err)
	}
	if err := start("down"); !errors.Is(err, errMoveDownNodes) {
		t.Errorf("a move to the disk of one of two nodes: %v", err)
	}
	loopStart(f.c, "node-b", nil)
	if err := start("down"); err != nil {
		t.Fatal(err)
	}
	loopStart(f.c, "node-b", &clusterNode{Name: "node-b", Boot: "later"})
	f.tick()
	if m := f.state().Move; m.Status != "stopped" || m.Done != 0 {
		t.Errorf("another node started during the move: %+v", m)
	}
}

// An addon was updated at one node: the old copy on the disk of the other one is no damage.
func TestV1457LoopsFilesOldAddon(t *testing.T) {
	f := newLoopFiles(t, "v1457addon")
	const id = "v1457.old"
	ref := addonRef{ID: id}
	install := func(version string) {
		f.at("node-a")
		cluster = nil // the request would go to the home of the administrator
		f.install(id, version, "version "+version)
		cluster = f.c
	}
	install("1.0.0")
	f.tick()
	f.at("node-b")
	if err := addonFilesReady(context.Background(), ref); err != nil || localTree(addonRefDir(ref)) == "" {
		t.Fatalf("node-b has no copy: %v", err)
	}
	install("2.0.0")
	f.at("node-b")
	f.tick()
	if p := listFileProblems(); len(p) != 0 {
		t.Errorf("problems at node-b: %+v", p)
	}
	f.at("node-a")
	f.tick()
	f.at("node-b")
	if err := addonFilesReady(context.Background(), ref); err != nil {
		t.Errorf("node-b does not get the new version: %v", err)
	}
	if err := os.WriteFile(filepath.Join(addonRefDir(ref), "plugin.wasm"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	cluster = nil
	_, _, err := packInstalled(addonFileRef(ref))
	cluster = f.c
	if !isFileProblem(err) {
		t.Errorf("on one server a changed addon is a problem: %v", err)
	}
}

func TestV1457LoopsRetention(t *testing.T) {
	f := newLoopFiles(t, "v1457keep")
	if _, err := setSetting("recording_retention_days", "7"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("recording_retention_days", "180") })
	a, b, inStorage := f.recordAt("node-a", "a"), f.recordAt("node-b", "b"), f.recordAt("node-b", "stored")
	gone, late := f.recordAt("node-b", "gone"), f.recordAt("node-b", "late")
	polExec(t, `UPDATE terminal_sessions SET node='node-old' WHERE id IN (?,?)`, gone.session, late.session)
	polExec(t, `DELETE FROM session_recordings WHERE session_id=?`, late.session) // a row never changes
	polExec(t, `INSERT INTO session_recordings (session_id, format, path, created_at) VALUES (?,?,?,'2020-01-01T00:00:00Z')`, late.session, recordingFormat, late.rel)
	polExec(t, `INSERT INTO file_objects (id, kind, ref, state) VALUES ('v1457ret',?,?,?)`, fileKindRecording, inStorage.rel, fileStored)
	names := map[string]string{a.rel: "a", b.rel: "b", inStorage.rel: "stored", gone.rel: "gone", late.rel: "late"}
	left := func() string {
		var out []string
		for _, p := range strings.Split(loopList(t, `SELECT path FROM session_recordings WHERE path LIKE 'v1455/%' ORDER BY id`), ",") {
			if p != "" {
				out = append(out, names[p])
			}
		}
		return strings.Join(out, " ")
	}
	files := func(r testRecording) bool { return exists(r.local()) }
	f.at("node-a")
	cleanupRecordings()
	if got := left(); got != "b gone" {
		t.Errorf("after the leader: %q, want what may still have a file on another node", got)
	}
	f.at("node-b")
	if !files(b) {
		t.Fatal("the file of node-b is gone")
	}
	cleanupRecordings()
	if got := left(); got != "" || files(b) || files(gone) {
		t.Errorf("after node-b: %q, files b %v gone %v", got, files(b), files(gone))
	}
}

func TestV1457LoopsSessionsAfterStop(t *testing.T) {
	newV1454DB(t)
	dir := t.TempDir()
	t.Setenv("WRM_RECORDINGS_DIR", dir)
	uid := polUser(t, "loops-rec", false)
	session := func(name, node, status, ended string) int {
		return polExec(t, `INSERT INTO terminal_sessions (uid, user_id, username, started_at, ended_at, status, node) VALUES (?,?,'u','2026-03-04T05:06:07Z',?,?,?)`, name, uid, ended, status, node)
	}
	const before = "2026-03-04T06:00:00Z"
	plain := session("plain", "node-1", "interrupted", before)
	recorded := session("recorded", "node-1", "interrupted", before)
	old := session("old", "", "interrupted", before)
	other := session("other", "node-2", "active", "")
	for _, n := range []string{"recorded", "old"} {
		p := filepath.Join(dir, "2026", "03", n+".cast.gz")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loopNode(t, "node-1", false, "node-2")
	recoverTerminalSessions()
	if got := loopText(t, `SELECT ended_at FROM terminal_sessions WHERE id=?`, plain); got != before {
		t.Errorf("a session without a recording ended again at %s", got)
	}
	for _, id := range []int{recorded, old} {
		if n := loopText(t, `SELECT COUNT(*) FROM session_recordings WHERE session_id=?`, id); n != "1" {
			t.Errorf("session %d has %s recordings", id, n)
		}
	}
	if got := loopText(t, `SELECT status FROM terminal_sessions WHERE id=?`, other); got != "active" {
		t.Errorf("the session of the other node is %s", got)
	}
	cluster = nil // later one server goes on alone
	recoverTerminalSessions()
	if got := loopText(t, `SELECT status FROM terminal_sessions WHERE id=?`, other); got != "interrupted" {
		t.Errorf("a session of a node that is gone stays %s", got)
	}
}

// A new leader does not start a backup while the one before it still makes one.
func TestV1457LoopsBackupOnce(t *testing.T) {
	e := newBackupEnv(t, "v1457-backup")
	e.on(t)
	c := loopNode(t, "node-1", true, "node-2")
	release, ok := holdWork("backup")
	if !ok {
		t.Fatal("nobody has the claim")
	}
	runs := func() string { return loopText(t, `SELECT COUNT(*) FROM backup_runs`) }
	loopStart(c, "node-1", &clusterNode{Name: "node-1", Boot: "boot-of-node-1"})
	c.name, c.boot = "node-2", "boot-of-node-2"
	backupTick(context.Background(), time.Now())
	if _, err := runBackup(context.Background(), "manual", 0); !errors.Is(err, errBackupBusy) || runs() != "0" {
		t.Errorf("a second backup: %v, %s runs", err, runs())
	}
	loopStart(c, "node-1", nil) // it was killed
	backupTick(context.Background(), time.Now())
	if runs() != "1" || len(e.stub.backups()) != 1 {
		t.Errorf("%s runs, %d backups; want one by the new leader", runs(), len(e.stub.backups()))
	}
	release() // must not free what somebody else holds by now
	if _, ok := holdWork("backup"); !ok {
		t.Error("the claim was not given back after the run")
	}
	release()
	if h := loopText(t, `SELECT value FROM app_settings WHERE key='_holder_backup'`); h != "node-2/boot-of-node-2" {
		t.Errorf("held by %q", h)
	}
	polExec(t, `DELETE FROM app_settings WHERE key='_holder_backup'`)
}
