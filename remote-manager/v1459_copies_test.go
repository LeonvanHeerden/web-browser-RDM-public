package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func v1459Setting(t *testing.T, file, key string) string {
	t.Helper()
	d, err := sql.Open("sqlite", file+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	v, err := readInternalSetting(context.Background(), d, key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func v1459SetSetting(t *testing.T, file, key, value string) {
	t.Helper()
	d, err := sql.Open("sqlite", file+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := writeInternalSetting(context.Background(), d, key, value); err != nil {
		t.Fatal(err)
	}
}

// v1459Kill ends a server of v1458Serve and waits until it has let go of its database.
func v1459Kill(t *testing.T, e *v1452Env, cmd *exec.Cmd) {
	t.Helper()
	cmd.Process.Kill()
	release, err := holdDatabaseFile(e.db, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func v1459Post(t *testing.T, c *testClient, path string, body interface{}) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return c.do("POST", path, bytes.NewReader(b), "application/json")
}

func v1459Copies(t *testing.T, e *v1452Env) []string {
	t.Helper()
	entries, err := os.ReadDir(upgradeCopiesDir(e.db))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, x := range entries {
		names = append(names, x.Name())
	}
	return names
}

// TestV1459CopyBeforeUpgrade starts the real server on the database of another version: it
// copies database and key once, keeps three copies, and -restore brings a copy back.
func TestV1459CopyBeforeUpgrade(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	key, err := os.ReadFile(e.db + ".key")
	if err != nil {
		t.Fatal(err)
	}
	e.seed(v1452FileKey(t, e.db+".key"))
	serve := func() {
		t.Helper()
		cmd, _ := v1458Serve(t, e, v1458FreePort(t))
		v1459Kill(t, e, cmd)
	}
	v1459SetSetting(t, e.db, runVersionSetting, "v14.0.0")
	serve()
	names := v1459Copies(t, e)
	if len(names) != 1 || !strings.HasSuffix(names[0], "_v14.0.0_to_"+AppVersion) {
		t.Fatalf("copies: %v", names)
	}
	first := filepath.Join(upgradeCopiesDir(e.db), names[0])
	if got, err := os.ReadFile(filepath.Join(first, backupKeyName)); err != nil || !bytes.Equal(got, key) {
		t.Errorf("key in the copy: %v", err)
	}
	if v := v1459Setting(t, filepath.Join(first, backupDBName), runVersionSetting); v != "v14.0.0" {
		t.Errorf("the copy was made after the upgrade: %q", v)
	}
	if fi, err := os.Stat(first); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder of the copy: %v %v", fi.Mode(), err)
	}
	if v := v1459Setting(t, e.db, runVersionSetting); v != AppVersion {
		t.Errorf("noted version %q", v)
	}
	serve()
	if n := v1459Copies(t, e); len(n) != 1 {
		t.Errorf("a normal start made a copy: %v", n)
	}

	// Only the newest three stay, and nothing that has another name is touched.
	root := upgradeCopiesDir(e.db)
	for _, n := range []string{"20200101T000000Z_v1.0.0_to_v1.1.0", "20210101T000000Z_v1.1.0_to_v1.2.0", "20220101T000000Z_v1.2.0_to_v1.3.0", "mine"} {
		if err := os.Mkdir(filepath.Join(root, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	pruneUpgradeCopies(root)
	if n := strings.Join(v1459Copies(t, e), " "); strings.Contains(n, "2020") || !strings.Contains(n, "2021") || !strings.Contains(n, "mine") || !strings.Contains(n, names[0]) {
		t.Errorf("after pruning: %s", n)
	}

	// Another computer, with nothing but the folder.
	target := t.TempDir()
	var out, errs bytes.Buffer
	t.Setenv("DB_PATH", "")
	t.Setenv("ENCRYPTION_KEY", "")
	os.Unsetenv("ENCRYPTION_KEY")
	if code := runRestoreCLI(first, "", target, false, &out, &errs); code != 0 {
		t.Fatalf("restore: %s", errs.String())
	}
	if got := v1452FileKey(t, filepath.Join(target, backupDBName+".key")); !bytes.Equal(got, v1452FileKey(t, e.db+".key")) {
		t.Error("the restored key is another one")
	}
	if !strings.Contains(out.String(), "audit log:    complete") {
		t.Errorf("restore says: %s", out.String())
	}
	// A changed copy is refused.
	if err := os.WriteFile(filepath.Join(first, backupDBName), []byte("SQLite format 3\x00 broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runRestoreCLI(first, "", t.TempDir(), false, &out, &errs); code == 0 || !strings.Contains(errs.String(), "SHA-256") {
		t.Errorf("a changed copy: %d %s", code, errs.String())
	}
}

// TestV1459CopyFails: without room for the copy WRM starts all the same, says so, and tries
// again at the next start.
func TestV1459CopyFails(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	if err := os.WriteFile(upgradeCopiesDir(e.db), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, _ := v1458Serve(t, e, v1458FreePort(t))
	v1459Kill(t, e, cmd)
	var info upgradeCopyInfo
	if err := json.Unmarshal([]byte(v1459Setting(t, e.db, upgradeCopySetting)), &info); err != nil || info.Error == "" || info.Dir != "" {
		t.Errorf("state: %+v %v", info, err)
	}
	if v := v1459Setting(t, e.db, runVersionSetting); v == AppVersion {
		t.Error("the version was noted, so nobody tries again")
	}
}

// TestV1459RecoveryFile: who gets the file, what is in it, and that it opens with its password only.
func TestV1459RecoveryFile(t *testing.T) {
	e := newBackupEnv(t, "recovery")
	t.Cleanup(func() { setSetting("allow_secret_export", "1"); setInternal(recoverySetting, "") })
	const password = "abcde-fghij-kmnop-qrstu-vwxyz"
	ask := func(c *testClient, pw string) *http.Response {
		t.Helper()
		return v1459Post(t, c, "/api/admin/backups/recovery", map[string]string{"password": pw})
	}
	status := func(r *http.Response) int { defer r.Body.Close(); return r.StatusCode }

	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.admin.userID)
	if c := status(ask(e.admin, password)); c != 403 {
		t.Errorf("without a confirmation: %d", c)
	}
	confirmStepUp(e.admin)
	for _, bad := range []string{"", "secret", "ABCDE-fghij-kmnop-qrstu-vwxyz", password + "-abcde"} {
		if c := status(ask(e.admin, bad)); c != 400 {
			t.Errorf("password %q: %d", bad, c)
		}
	}
	if p := v1459Posture(t); p.Value != "none" || p.Status != "warn" {
		t.Errorf("before: %+v", p)
	}
	setSetting("allow_secret_export", "0")
	if c := status(ask(e.admin, password)); c != 403 {
		t.Errorf("with the export policy off: %d", c)
	}
	if recoveryPosture() != nil {
		t.Error("the check asks for a file the policy forbids")
	}
	setSetting("allow_secret_export", "1")

	r := ask(e.admin, password)
	var file bytes.Buffer
	file.ReadFrom(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Disposition"), "wrm-recovery-") || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", r.StatusCode, r.Header)
	}
	if p := v1459Posture(t); p.Value != "ok" || p.Status != "ok" {
		t.Errorf("after: %+v", p)
	}
	var details string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='backup.recovery_file' ORDER BY id DESC LIMIT 1`).Scan(&details)
	if details == "" || strings.Contains(details, "abcde") {
		t.Errorf("audit entry: %q", details)
	}
	if left := filesStartingWith(filepath.Join(filepath.Dir(backupDBFile()), backupTempPrefix("backup", backupDBFile()))); len(left) > 0 {
		t.Errorf("work files left: %v", left)
	}

	path := filepath.Join(t.TempDir(), "wrm-recovery"+backupSuffix)
	if err := os.WriteFile(path, file.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if code, _, errs := v1459Restore(t, path, target, "abcde-fghij-kmnop-qrstu-vwxyy"); code == 0 || !strings.Contains(errs, "not the password") {
		t.Errorf("wrong password: %d %s", code, errs)
	}
	if code, out, errs := v1459Restore(t, path, target, " ABCDE-fghij-kmnop-qrstu-vwxyz"); code != 0 {
		t.Fatalf("restore: %s %s", out, errs)
	}
	if got := v1452FileKey(t, filepath.Join(target, backupDBName+".key")); !bytes.Equal(got, encryptionKey) {
		t.Error("the restored key is another one")
	}
	setInternal(recoverySetting, `{"at":"2026-01-01T00:00:00Z","by":"x","key_id":"other"}`)
	if p := v1459Posture(t); p.Value != "old_key" {
		t.Errorf("after a rotation: %+v", p)
	}
}

func v1459Posture(t *testing.T) postureCheck {
	t.Helper()
	p := recoveryPosture()
	if len(p) != 1 {
		t.Fatalf("checks: %v", p)
	}
	return p[0]
}

// v1459Restore runs -restore with the password on the standard input and no key around.
func v1459Restore(t *testing.T, file, target, password string) (code int, out, errs string) {
	t.Helper()
	for _, n := range []string{"ENCRYPTION_KEY", "ENCRYPTION_KEY_FILE", "DB_PATH"} {
		if v, ok := os.LookupEnv(n); ok {
			os.Unsetenv(n)
			defer os.Setenv(n, v)
		}
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(password + "\n")
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close() }()
	var o, x bytes.Buffer
	code = runRestoreCLI(file, "", target, false, &o, &x)
	return code, o.String(), x.String()
}

// TestV1459MoveCopiesEverything: an installation into the data directory takes the addons,
// recordings and kept keys along, an error leaves no trace, and an interrupted move is set aside.
func TestV1459MoveCopiesEverything(t *testing.T) {
	base := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	oldDir, newDir := filepath.Join(base, "old"), filepath.Join(base, "new")
	src := filepath.Join(oldDir, "remote_manager.db")
	files := map[string]string{
		"remote_manager.db.addons/demo/addon.json": "{}", "remote_manager.db.copies/x/manifest.json": "{}",
		"recordings/2026/12/a.cast.gz": "rec", "wrm-selfsigned.key": "tls", "remote_manager.db.key": strings.Repeat("ab", 32),
		"remote_manager.db.key.old-1234": strings.Repeat("cd", 32), "holiday.jpg": "not ours",
	}
	for n, content := range files {
		p := filepath.Join(oldDir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(base, src+".medium"); err != nil {
		t.Fatal(err)
	}
	d, err := sql.Open("sqlite", src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	t.Setenv("DB_PATH", src)
	t.Setenv("HTTPS_CERT_FILE", "cert.pem")
	opts := serviceOptions{Name: "wrm_test", DataDir: newDir}

	// The environment file cannot be written: everything else is taken back.
	s, err := collectServiceSpec(opts)
	if err != nil {
		t.Fatal(err)
	}
	broken := s
	broken.EnvFile = filepath.Join(newDir, "missing", "wrm_test.env")
	if _, err := prepareServiceMove(broken); err == nil {
		t.Fatal("the broken move worked")
	}
	if _, err := os.Stat(newDir); !os.IsNotExist(err) {
		entries, _ := os.ReadDir(newDir)
		t.Fatalf("left after a failed move: %v", entries)
	}

	// A move that was cut off left a marker and half a database.
	os.MkdirAll(newDir, 0o700)
	os.WriteFile(filepath.Join(newDir, moveMarker), []byte("remote_manager.db\n../old\n"), 0o600)
	os.WriteFile(filepath.Join(newDir, "remote_manager.db"), []byte("half"), 0o600)
	undo, err := prepareServiceMove(s)
	if err != nil {
		t.Fatal(err)
	}
	endMove(s)
	if aside, _ := filepath.Glob(filepath.Join(newDir, "unfinished-move-*", "remote_manager.db")); len(aside) != 1 {
		t.Errorf("set aside: %v", aside)
	}
	for from, to := range map[string]string{
		"remote_manager.db.addons/demo/addon.json": "", "remote_manager.db.copies/x/manifest.json": "", "recordings/2026/12/a.cast.gz": "",
		"wrm-selfsigned.key": "", "remote_manager.db.key": "keys/wrm.key", "remote_manager.db.key.old-1234": "keys/wrm.key.old-1234",
	} {
		if to == "" {
			to = from
		}
		if got, err := os.ReadFile(filepath.Join(newDir, filepath.FromSlash(to))); err != nil || string(got) != files[from] {
			t.Errorf("%s: %q %v", to, got, err)
		}
	}
	for _, n := range []string{"holiday.jpg", moveMarker, "remote_manager.db.medium"} { // the last one is a link
		if _, err := os.Stat(filepath.Join(newDir, n)); !os.IsNotExist(err) {
			t.Errorf("%s is in the new folder", n)
		}
	}
	env, _ := os.ReadFile(s.EnvFile)
	if v := parseEnvFile(string(env))["HTTPS_CERT_FILE"]; !filepath.IsAbs(v) {
		t.Errorf("HTTPS_CERT_FILE=%q", v)
	}

	// What can be deleted afterwards is what was copied, and nothing else.
	var m movedData
	if err := json.Unmarshal([]byte(v1459Setting(t, s.DBPath, movedDataSetting)), &m); err != nil || m.From != oldDir || m.To != newDir {
		t.Fatalf("moved data: %+v %v", m, err)
	}
	t.Setenv("DB_PATH", s.DBPath)
	alias := filepath.Join(base, "alias") // somebody turned the old folder's parent into a link to the data in use
	os.Mkdir(alias, 0o700)
	if err := os.Symlink(newDir, filepath.Join(alias, "old")); err != nil {
		t.Fatal(err)
	}
	if err := deleteOldData(&movedData{From: filepath.Join(alias, "old") + "/.", Files: m.Files}); err == nil {
		t.Error("the data in use could be deleted through a link")
	}
	if _, err := os.Stat(s.DBPath); err != nil {
		t.Fatal("the database in use was deleted through a link")
	}
	m.Files = append(m.Files, "../new", "/etc")
	if err := deleteOldData(&m); err != nil {
		t.Fatal(err)
	}
	var left []string
	entries, _ := os.ReadDir(oldDir)
	for _, x := range entries {
		left = append(left, x.Name())
	}
	for _, n := range left {
		if n != "holiday.jpg" && n != "keys" && n != "remote_manager.db.medium" && !strings.HasPrefix(n, "MOVED-TO-") {
			t.Errorf("still in the old folder: %s", n)
		}
	}
	if _, err := os.Stat(filepath.Join(oldDir, "holiday.jpg")); err != nil {
		t.Error("a file of the user was deleted")
	}
	if _, err := os.Stat(s.DBPath); err != nil {
		t.Error("the database in use was deleted")
	}
	undo()
	if _, err := os.Stat(s.DBPath); !os.IsNotExist(err) {
		t.Error("undo left the database")
	}
}

// TestV1459SafetyAPI: only administrators, and nothing to move outside Windows.
func TestV1459SafetyAPI(t *testing.T) {
	e := newBackupEnv(t, "safety")
	confirmStepUp(e.admin)
	r := v1459Post(t, e.admin, "/api/admin/safety/move", nil)
	r.Body.Close()
	if r.StatusCode != 409 {
		t.Errorf("move: %d", r.StatusCode)
	}
	r = v1459Post(t, e.admin, "/api/admin/safety/delete-old", nil)
	r.Body.Close()
	if r.StatusCode != 409 {
		t.Errorf("delete without old data: %d", r.StatusCode)
	}
	for addr, want := range map[string]bool{"127.0.0.1:5000": true, "[::1]:5000": true, "192.0.2.7:5000": false} {
		q := httptest.NewRequest("GET", "/", nil)
		q.RemoteAddr = addr
		if requestFromThisComputer(q) != want {
			t.Errorf("%s", addr)
		}
		q.Header.Set("X-Forwarded-For", "192.0.2.7")
		if requestFromThisComputer(q) {
			t.Errorf("%s through a proxy", addr)
		}
	}
	ok := []doctorCheck{{Name: "database", Status: "ok"}, {Name: "encryption key", Status: "warn"}, {Name: "web server", Status: "fail"}}
	if err := copiedDataFailure(ok); err != nil {
		t.Error(err)
	}
	if copiedDataFailure(ok[:1]) == nil || copiedDataFailure(append(ok, doctorCheck{Name: "encryption key", Status: "fail"})) == nil {
		t.Error("a bad copy passes")
	}
}
