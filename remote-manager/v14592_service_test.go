package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// demoKey is an encryption key that nobody uses.
var demoKey = strings.Repeat("demo", 8)

// Installing the service again, from another folder or after an interrupted installation.

type serviceBox struct {
	t               *testing.T
	base, data, old string
	envFile         string
	cut             bool // the installer stops before the definition of the service is written
}

func newServiceBox(t *testing.T) *serviceBox {
	t.Helper()
	v14592NoEnv(t)
	base := t.TempDir()
	b := &serviceBox{t: t, base: base, data: filepath.Join(base, "data"), old: filepath.Join(base, "old")}
	b.envFile = filepath.Join(b.data, "wrm_test.env")
	for _, d := range []string{b.data, b.old} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	t.Chdir(b.old)
	return b
}

func (b *serviceBox) write(path, content string) string {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		b.t.Fatal(err)
	}
	return path
}

// db makes a database that can be told from others by mark.
func (b *serviceBox) db(path, mark string) string {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		b.t.Fatal(err)
	}
	d, err := sql.Open("sqlite", path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer d.Close()
	for _, q := range []string{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`, `INSERT INTO app_settings VALUES ('mark', '` + mark + `')`} {
		if _, err := d.Exec(q); err != nil {
			b.t.Fatal(err)
		}
	}
	return path
}

func (b *serviceBox) mark(path string) (mark string) {
	d, err := sql.Open("sqlite", path)
	if err != nil {
		return err.Error()
	}
	defer d.Close()
	if err := d.QueryRow(`SELECT value FROM app_settings WHERE key='mark'`).Scan(&mark); err != nil {
		return err.Error()
	}
	return mark
}

func (b *serviceBox) install(o serviceOptions) (s serviceSpec, said string, err error) {
	b.t.Helper()
	o.Name = "wrm_test"
	if o.DataDir == "" && o.Scope == "" {
		o.DataDir = b.data
	}
	r, w, perr := os.Pipe()
	if perr != nil {
		b.t.Fatal(perr)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	if s, err = buildServiceSpec(o); err == nil && !b.cut {
		endMove(s) // after the definition of the service
	}
	os.Stdout, os.Stderr = stdout, stderr
	w.Close()
	out, _ := io.ReadAll(r)
	return s, string(out), err
}

func TestV14592InterruptedInstallation(t *testing.T) {
	b := newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	b.write(filepath.Join(b.old, "remote_manager.db.key"), strings.Repeat("ab", 32))
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	// as if the power went after the last file and before the end
	marker := b.write(filepath.Join(b.data, moveMarker), "remote_manager.db\nkeys\nwrm_test.env\n")

	// From another folder there is nothing to finish it with.
	t.Chdir(b.base)
	if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "did not come to its end") {
		t.Errorf("a service on data that may be incomplete: %v", err)
	}
	t.Chdir(b.old)
	s, _, err := b.install(serviceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if env := v14592Env(t, s.EnvFile); env["DB_PATH"] != s.DBPath || b.mark(s.DBPath) != "live" {
		t.Errorf("after the second installation: %v, database %q", env, b.mark(s.DBPath))
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("the marker: %v", err)
	}
}

// A database that somebody made by trying WRM in the current folder does not replace the one of
// the service.
func TestV14592TrialDatabaseDoesNotTakeOver(t *testing.T) {
	for _, place := range []string{"srv/wrm.db", "data/remote_manager.db", "data/wrm.db"} {
		b := newServiceBox(t)
		live := b.db(filepath.Join(b.base, place), "live")
		trial := b.db(filepath.Join(b.old, "remote_manager.db"), "trial")
		had := "PORT=8080\nENCRYPTION_KEY=" + demoKey + "\nDB_PATH=" + live + "\n"
		b.write(b.envFile, had)
		_, _, err := b.install(serviceOptions{})
		if err == nil || !strings.Contains(err.Error(), "DB_PATH="+live) || !strings.Contains(err.Error(), "DB_PATH="+trial) {
			t.Errorf("%s: %v", place, err)
		}
		if got, _ := os.ReadFile(b.envFile); string(got) != had {
			t.Errorf("%s: the settings changed: %s", place, got)
		}
		t.Setenv("DB_PATH", live)
		s, _, err := b.install(serviceOptions{})
		if err != nil || !sameCleanPath(s.DBPath, live) || s.moving() {
			t.Errorf("%s: with the database of the service: %+v %v", place, s, err)
		}
		if env := v14592Env(t, b.envFile); env["ENCRYPTION_KEY"] == "" || env["DB_PATH"] != live {
			t.Errorf("%s: its settings: %v", place, env)
		}
	}
	// The other database when that is what somebody wants.
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.base, "srv", "wrm.db"), "live")
	trial := b.db(filepath.Join(b.old, "remote_manager.db"), "trial")
	b.write(b.envFile, "ENCRYPTION_KEY="+demoKey+"\nDB_PATH="+live+"\n")
	t.Setenv("DB_PATH", trial)
	s, _, err := b.install(serviceOptions{})
	if err != nil || b.mark(s.DBPath) != "trial" || b.mark(live) != "live" || v14592Env(t, b.envFile)["ENCRYPTION_KEY"] != "" {
		t.Errorf("DB_PATH names the other database: %+v %v", s, err)
	}
}

// The same PostgreSQL named again in the terminal is the same data, so its key stays.
func TestV14592SamePostgresKeepsItsKey(t *testing.T) {
	b := newServiceBox(t)
	sqlite := b.db(filepath.Join(b.old, "remote_manager.db"), "from before PostgreSQL")
	b.write(b.envFile, "ENCRYPTION_KEY="+demoKey+"\nDB_URL=postgres://wrm@db.example.com/wrm\nDB_PATH="+filepath.Join(b.data, "remote_manager.db")+"\n")
	t.Setenv("DB_URL", "postgres://wrm@db.example.com/wrm")
	t.Setenv("DB_PATH", sqlite)
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	if env := v14592Env(t, b.envFile); env["ENCRYPTION_KEY"] == "" || env["DB_URL"] == "" {
		t.Errorf("env: %v", env)
	}
}

// A service installed for one user, or with -data-dir, keeps its place when the installer runs
// in another folder.
func TestV14592InstalledServiceKeepsItsPlace(t *testing.T) {
	s := serviceSpec{Name: "wrm_test", Exe: "/opt/wrm & co/wrm", WorkDir: "/opt/100%", DataDir: "/opt/100%", DBPath: "/opt/100%/wrm.db", EnvFile: "/opt/100% & more/wrm_test.env", LogFile: "/opt/x.log", Scope: "user"}
	for goos, def := range map[string]string{"linux": systemdUnit(s), "darwin": launchdPlist(s), "freebsd": freebsdRCScript(s), "openbsd": openbsdRCScript(s)} {
		if got := envFileOfDefinition(goos, "wrm_test", def); got != s.EnvFile {
			t.Errorf("%s: %q", goos, got)
		}
		if got := envFileOfDefinition(goos, "wrm_test", "written by hand"); got != "" {
			t.Errorf("%s: a definition without a file gives %q", goos, got)
		}
	}
}

func TestV14592LowPortOfTheOldFolder(t *testing.T) {
	b := newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	b.write(filepath.Join(b.old, "wrm_test.env"), "PORT=443\n")
	s, _, err := b.install(serviceOptions{})
	if err != nil || !s.LowPort || v14592Env(t, s.EnvFile)["PORT"] != "443" {
		t.Errorf("port 443 needs a permission: %+v %v", s, err)
	}
}

// The one-click move uses the settings of the WRM that runs, not a file that a removed
// installation left in the target folder.
func TestV14592MoveIgnoresLeftSettings(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	stale := "PORT=8080\nWRM_LOCAL_LOGIN=off\nHTTPS_CERT_FILE=/gone/cert.pem\nHTTPS_KEY_FILE=/gone/key.pem\n"
	b.write(b.envFile, stale)
	t.Setenv("DB_PATH", live)
	t.Setenv("PORT", "9090")
	s, _, err := b.install(serviceOptions{NewSettings: true})
	if err != nil {
		t.Fatal(err)
	}
	if env := v14592Env(t, s.EnvFile); env["PORT"] != "9090" || env["WRM_LOCAL_LOGIN"] != "" || env["HTTPS_CERT_FILE"] != "" {
		t.Errorf("env: %v", env)
	}
	if old, _ := os.ReadFile(s.EnvFile + ".old"); string(old) != stale {
		t.Errorf("the file that was there: %q", old)
	}
}

// The installer reads the settings as root in a folder of the service account.
func TestV14592LinkedSettingsAreRefused(t *testing.T) {
	b := newServiceBox(t)
	secret := b.write(filepath.Join(b.base, "secret"), "only=for root\n")
	if err := os.Symlink(secret, b.envFile); err != nil {
		t.Skip(err)
	}
	if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("a link in place of the settings: %v", err)
	}
	if _, err := os.Stat(b.envFile + ".old"); err == nil {
		t.Error("the file behind the link was copied")
	}
}

func TestV14592InstallerNamesWhatItReplaces(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.data, "remote_manager.db"), "live")
	b.write(b.envFile, "LISTEN_ADDR=127.0.0.1:8080\nENCRYPTION_KEY="+demoKey+"\nDB_PATH="+live+"\n")
	t.Setenv("PORT", "8443")
	_, said, err := b.install(serviceOptions{})
	if err != nil || !strings.Contains(said, "LISTEN_ADDR in "+b.envFile+" is replaced by PORT") || strings.Contains(said, "0123456789") {
		t.Errorf("%v: %s", err, said)
	}
}

// The list of v14.59 also named files that had not been copied: they stay.
func TestV14592OldListNamesOnlyCopies(t *testing.T) {
	b := newServiceBox(t)
	for p, content := range map[string]string{
		"old/remote_manager.db": "a", "old/remote_manager.db-wal": "b", "old/remote_manager.db.key": "aa", "old/keys/wrm.key": "another key", "old/wrm-selfsigned.key": "another certificate",
		"old/wrm-selfsigned.crt": "same", "old/wrm.env": "PORT=1\nMY_OWN=x\n", "old/wrm2.env": "PORT=1\n",
		"data/remote_manager.db": "x", "data/keys/wrm.key": "aa", "data/wrm-selfsigned.key": "other", "data/wrm-selfsigned.crt": "same", "data/wrm.env": "PORT=2\nDB_PATH=x\n", "data/wrm2.env": "PORT=2\n",
	} {
		b.write(filepath.Join(b.base, filepath.FromSlash(p)), content)
	}
	t.Setenv("DB_PATH", filepath.Join(b.data, "remote_manager.db"))
	var m movedData
	if err := json.Unmarshal([]byte(`{"from":`+string(jsonMarshal(b.old))+`,"to":`+string(jsonMarshal(b.data))+`,"files":["remote_manager.db","remote_manager.db-wal","remote_manager.db.key","keys/wrm.key","wrm-selfsigned.key","wrm-selfsigned.crt","wrm.env","wrm2.env"]}`), &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range oldDataLeft(&m) {
		rel, _ := filepath.Rel(b.old, p)
		got = append(got, filepath.ToSlash(rel))
	}
	if want := []string{"remote_manager.db", "remote_manager.db-wal", "remote_manager.db.key", "wrm-selfsigned.crt", "wrm2.env"}; !slices.Equal(got, want) {
		t.Errorf("offered for deletion: %v, want %v", got, want)
	}
}

// ─── the installer works as root in a folder of the service account ───

func TestV14592HandWrittenDefinition(t *testing.T) {
	for file, want := range map[string]string{
		"/etc/wrm.env":            "",
		"/etc/default/wrm":        "",
		"/srv/wrm/other.env":      "",
		"/srv/wrm/data/wrm.env":   "/srv/wrm/data/wrm.env",
		"-/srv/wrm/data/wrm.env ": "/srv/wrm/data/wrm.env",
	} {
		def := "[Service]\nEnvironmentFile=" + file + "\n"
		if got := envFileOfDefinition("linux", "wrm", def); got != "" {
			t.Errorf("a unit written by hand gives %q", got)
		}
		if got := envFileOfDefinition("linux", "wrm", "# WRM service, written by wrm -install-service.\n"+def); got != want && file != "/etc/wrm.env" {
			t.Errorf("%s: %q", file, got)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	for _, dir := range []string{"/etc", "/etc/", "/var/lib", "/"} {
		if _, err := collectServiceSpec(serviceOptions{Name: "wrm", DataDir: dir}); err == nil || !strings.Contains(err.Error(), "belongs to the system") {
			t.Errorf("-data-dir %s: %v", dir, err)
		}
	}
}

// Links that the account of the service puts into its folder do not give it files of others.
func TestV14592LinksInTheServiceFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("only administrators can change the folder there")
	}
	for _, name := range []string{"remote_manager.db.key", "remote_manager.db-shm", "keys", ".wrm-move-unfinished"} {
		b := newServiceBox(t)
		live := b.db(filepath.Join(b.data, "remote_manager.db"), "live")
		b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
		target := b.write(filepath.Join(b.base, "etc", "shadow"), "root")
		if name == "keys" {
			target = filepath.Dir(target)
		}
		if err := os.Chmod(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(b.data, name)); err != nil {
			t.Fatal(err)
		}
		if _, said, err := b.install(serviceOptions{}); name == moveMarker && err == nil {
			t.Errorf("%s: the link was accepted", name)
		} else if name != moveMarker && (err != nil || !strings.Contains(said, name+" is a link")) {
			t.Errorf("%s: %v %s", name, err, said)
		}
		if fi, err := os.Stat(target); err != nil || fi.Mode().Perm() != 0o755 {
			t.Errorf("%s: the installer changed the target of the link: %v %v", name, fi.Mode(), err)
		}
	}

	// The note in the old folder, and the settings there.
	b := newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	target := b.write(filepath.Join(b.base, "etc", "passwd"), "root:x:0:0\n")
	if err := os.Symlink(target, filepath.Join(b.old, movedNoteName(b.data))); err != nil {
		t.Fatal(err)
	}
	b.write(filepath.Join(b.old, "remote_manager.db.key"), "k")
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "root:x:0:0\n" {
		t.Errorf("the note went into the target of a link: %q", got)
	}
	b = newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	real := b.write(filepath.Join(b.base, "etc", "wrm.env"), "PORT=9443\nENCRYPTION_KEY="+demoKey+"\n")
	if err := os.Symlink(real, filepath.Join(b.old, "wrm_test.env")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "would be lost") {
		t.Errorf("settings behind a link were left out: %v", err)
	}
}

// A process of the service account that swaps names while the installer writes wins nothing.
func TestV14592InstallerWritesThroughOpenFiles(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		t.Skip("needs root on Unix")
	}
	if _, err := user.Lookup("nobody"); err != nil {
		t.Skip("no account nobody")
	}
	owner := func(path string) int {
		uid, _, _ := dirOwner(path)
		return int(uid)
	}
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.data, "remote_manager.db"), "live")
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
	target := b.write(filepath.Join(b.base, "etc", "shadow"), "root")
	stop, stopped := make(chan bool), make(chan bool)
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
			}
			entries, _ := os.ReadDir(b.data)
			for _, e := range entries {
				if p := filepath.Join(b.data, e.Name()); strings.Contains(e.Name(), ".tmp-") && e.Type().IsRegular() {
					os.Remove(p)
					os.Symlink(target, p)
				}
			}
		}
	}()
	for i := range 20 {
		t.Setenv("PORT", strconv.Itoa(9000+i))
		b.install(serviceOptions{User: "nobody"})
	}
	close(stop)
	<-stopped
	if uid := owner(target); uid != 0 {
		t.Errorf("a file of root belongs to uid %d now", uid)
	}
	os.Remove(b.envFile)
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
	t.Setenv("PORT", "9100")
	if _, _, err := b.install(serviceOptions{User: "nobody"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{b.data, b.envFile, b.envFile + ".old", live} {
		if uid, want := owner(p), owner(b.data); uid != want || uid == 0 {
			t.Errorf("%s belongs to uid %d, the folder to %d", p, uid, want)
		}
	}
	// A path in the settings that this account can write is not read with the rights of root.
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\nENCRYPTION_KEY_FILE="+target+"\n")
	if _, _, err := b.install(serviceOptions{User: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(b.data, "shadow")); !os.IsNotExist(err) {
		t.Errorf("a file of root was copied to the service: %v", err)
	}
	if got := v14592Env(t, b.envFile)["ENCRYPTION_KEY_FILE"]; got != target {
		t.Errorf("the path of the key: %q", got)
	}
	// but the one that the terminal names is
	t.Setenv("ENCRYPTION_KEY_FILE", target)
	if _, _, err := b.install(serviceOptions{User: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if uid := owner(filepath.Join(b.data, "shadow")); uid != owner(b.data) || owner(target) != 0 {
		t.Errorf("the key file of the terminal: uid %d", uid)
	}
}

func TestV14592KeyOfTheServiceIsNeverLost(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.base, "srv", "wrm.db"), "live")
	trial := b.db(filepath.Join(b.old, "remote_manager.db"), "trial")
	b.write(b.envFile, "PORT=8080\nENCRYPTION_KEY="+demoKey+"\nDB_PATH="+live+"\n")
	t.Setenv("DB_PATH", trial)
	if _, said, err := b.install(serviceOptions{}); err != nil || !strings.Contains(said, "only in "+b.envFile+".old") {
		t.Fatalf("the other database: %v %s", err, said)
	}
	t.Setenv("DB_PATH", live)
	if s, _, err := b.install(serviceOptions{}); err != nil || s.DBPath != live && b.mark(s.DBPath) != "live" {
		t.Fatalf("back to the live one: %v %s", err, s.DBPath)
	}
	copies, _ := filepath.Glob(b.envFile + ".old*")
	if !slices.ContainsFunc(copies, func(p string) bool { return v14592Env(t, p)["ENCRYPTION_KEY"] == demoKey }) {
		t.Errorf("the key is in none of %v", copies)
	}
}

// An installation that stopped after the copy and before the definition of the service: the old
// place goes on, and the next installation copies again.
func TestV14592CopyWithoutDefinition(t *testing.T) {
	b := newServiceBox(t)
	src := b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	b.write(filepath.Join(b.old, "wrm_test.env"), "PORT=8080\nDB_PATH="+src+"\n")
	b.cut = true
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_PATH", src)
	if moveTargetTaken(b.data) {
		t.Error("the page would say that another installation has its data there")
	}
	os.Remove(src)
	b.db(src, "newer")
	b.cut = false
	s, said, err := b.install(serviceOptions{})
	if err != nil || b.mark(s.DBPath) != "newer" || !strings.Contains(said, "unfinished-move-") {
		t.Errorf("again: %v, database %q, said %q", err, b.mark(s.DBPath), said)
	}

	// The service started on the new data although the installer did not come to its end.
	b.cut = true
	marker := b.write(filepath.Join(b.data, moveMarker), "remote_manager.db\nkeys\nrecordings\n")
	t.Setenv("DB_PATH", s.DBPath)
	was := serviceMode
	defer func() { serviceMode = was }()
	serviceMode = ""
	finishMoveAtStart()
	if _, err := os.Lstat(marker); err != nil {
		t.Errorf("a start by hand removed the marker: %v", err)
	}
	serviceMode = "systemd"
	finishMoveAtStart()
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Errorf("the marker stays: %v", err)
	}
	b.write(marker, "other.db\nkeys\n") // another database is being installed: not the business of this one
	t.Setenv("WRM_SERVICE_ENV_FILE", b.envFile)
	finishMoveAtStart()
	if _, err := os.Lstat(marker); err != nil {
		t.Errorf("a service removed the marker of another installation: %v", err)
	}
}

// Another database was to be installed, that was stopped, and the service goes on with its own.
func TestV14592InterruptedOtherDatabase(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.data, "wrm.db"), "live")
	other := b.db(filepath.Join(b.old, "remote_manager.db"), "trial")
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
	t.Setenv("DB_PATH", other)
	s, err := collectServiceSpec(serviceOptions{Name: "wrm_test", DataDir: b.data})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := beginMove(s, installerEnvironment()); err != nil {
		t.Fatal(err)
	}
	b.write(filepath.Join(b.data, "keys", "wrm.key"), "key of the other database")
	recording := b.write(filepath.Join(b.data, "recordings", "1.cast"), "recorded by the service meanwhile")
	t.Setenv("DB_PATH", live)
	s, said, err := b.install(serviceOptions{})
	if err != nil || s.DBPath != live || b.mark(live) != "live" {
		t.Fatalf("go on with the database of the service: %v %s", err, said)
	}
	if _, err := os.Lstat(recording); err != nil {
		t.Errorf("the recordings of the service: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(b.data, "keys")); !os.IsNotExist(err) {
		t.Errorf("the key of the other database is still there: %v", err)
	}
}

func TestV14592PathsOfTheTerminalAreAbsolute(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.data, "remote_manager.db"), "live")
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
	b.write(filepath.Join(b.old, "cert.pem"), "x")
	t.Chdir(b.old)
	t.Setenv("HTTPS_CERT_FILE", "cert.pem")
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := v14592Env(t, b.envFile)["HTTPS_CERT_FILE"]; !filepath.IsAbs(got) || !regularFileExists(got) {
		t.Errorf("the certificate: %q", got)
	}
}

// Files that the folder of the old database leads to are not copied with the rights of root when
// they belong to somebody else.
func TestV14592OldFolderOfAnotherAccount(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		t.Skip("needs root on Unix")
	}
	nobody, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("no account nobody")
	}
	uid, _ := strconv.Atoi(nobody.Uid)
	for _, c := range []struct {
		name  string
		owner int // of the old folder
		file  int // owner of the secret
		plant func(b *serviceBox, secret string)
		leak  bool // the content may be copied
		fails bool
	}{
		{"key link", uid, 0, func(b *serviceBox, secret string) {
			os.Symlink(secret, filepath.Join(b.old, "remote_manager.db.key"))
		}, false, true},
		{"key folder link", uid, 0, func(b *serviceBox, secret string) {
			os.Symlink(filepath.Dir(secret), filepath.Join(b.old, "keys"))
		}, false, true},
		{"hard link", uid, 0, func(b *serviceBox, secret string) {
			os.Link(secret, filepath.Join(b.old, "remote_manager.db.key"))
		}, false, true},
		{"settings", uid, 0, func(b *serviceBox, secret string) {
			b.write(filepath.Join(b.old, "wrm_test.env"), "ENCRYPTION_KEY_FILE="+secret+"\n")
		}, false, false},
		{"certificate link", uid, 0, func(b *serviceBox, secret string) {
			os.Symlink(secret, filepath.Join(b.old, "wrm-selfsigned.key"))
		}, false, false},
		{"own key elsewhere", uid, uid, func(b *serviceBox, secret string) {
			os.Symlink(secret, filepath.Join(b.old, "remote_manager.db.key"))
		}, true, false},
		{"key of the administrator", 0, 0, func(b *serviceBox, secret string) {
			b.write(filepath.Join(b.old, "wrm_test.env"), "ENCRYPTION_KEY_FILE="+secret+"\n")
		}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newServiceBox(t)
			db := b.db(filepath.Join(b.old, "remote_manager.db"), "live")
			secret := b.write(filepath.Join(b.base, "etc", "wrm.key"), "only for root")
			c.plant(b, secret)
			os.Chown(secret, c.file, -1)
			os.Chown(db, c.owner, -1)
			os.Chown(b.old, c.owner, -1)
			s, said, err := b.install(serviceOptions{User: "nobody"})
			if (err != nil) != c.fails {
				t.Errorf("%v\n%s", err, said)
			}
			leaked := false
			filepath.WalkDir(b.data, func(p string, _ os.DirEntry, _ error) error {
				raw, _ := os.ReadFile(p)
				leaked = leaked || string(raw) == "only for root"
				return nil
			})
			if leaked != c.leak {
				t.Errorf("copied: %v\n%s", leaked, said)
			}
			if c.name == "settings" && v14592Env(t, s.EnvFile)["ENCRYPTION_KEY_FILE"] != secret {
				t.Errorf("the key file: %v", v14592Env(t, s.EnvFile))
			}
			if o, _, _ := dirOwner(secret); int(o) != c.file {
				t.Errorf("the secret belongs to %d now", o)
			}
		})
	}
}

// A first installation that failed is simply repeated: there is nothing to look for elsewhere.
func TestV14592FirstInstallationRepeated(t *testing.T) {
	b := newServiceBox(t)
	t.Setenv("PORT", "8443")
	b.cut = true
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	b.cut = false
	os.Unsetenv("PORT")
	s, _, err := b.install(serviceOptions{})
	if err != nil || v14592Env(t, s.EnvFile)["PORT"] != "8443" || s.DBPath != filepath.Join(b.data, "remote_manager.db") {
		t.Errorf("the second attempt: %v %+v", err, s)
	}
}

// A service in a folder of the system, and one that gets another -data-dir, take their data along.
func TestV14592ServiceMovesWithItsData(t *testing.T) {
	for _, how := range []string{"system folder", "-data-dir", "postgres"} {
		b := newServiceBox(t)
		opt := filepath.Join(b.base, "opt")
		b.write(filepath.Join(opt, "x"), "")
		b.write(filepath.Join(opt, "remote_manager.db.key"), demoKey)
		settings := "PORT=8443\nDB_PATH=" + filepath.Join(opt, "remote_manager.db") + "\n"
		if how == "postgres" {
			settings += "DB_URL=postgres://db.example.com/wrm\n"
		} else {
			b.db(filepath.Join(opt, "remote_manager.db"), "live")
		}
		conf := b.write(filepath.Join(opt, "conf", "wrm_test.env"), settings)
		installedEnvFile = func(serviceOptions) string { return conf }
		t.Cleanup(func() { installedEnvFile = findInstalledEnvFile })
		if how == "system folder" {
			before := systemFolders
			systemFolders = append(slices.Clone(before), filepath.Dir(conf))
			t.Cleanup(func() { systemFolders = before })
			s, err := collectServiceSpec(serviceOptions{Name: "wrm_test"})
			if err != nil || s.DataDir != systemServiceDataDir() || s.SourceDBPath != filepath.Join(opt, "remote_manager.db") {
				t.Errorf("%s: %v %+v", how, err, s)
			}
			continue
		}
		s, said, err := b.install(serviceOptions{DataDir: b.data})
		if err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		env := v14592Env(t, s.EnvFile)
		if env["PORT"] != "8443" || env["DB_PATH"] != filepath.Join(b.data, "remote_manager.db") {
			t.Errorf("%s: %v\n%s", how, env, said)
		}
		if how == "postgres" {
			if env["DB_URL"] == "" {
				t.Errorf("%s: %v", how, env)
			}
		} else if got := b.mark(s.DBPath); got != "live" {
			t.Errorf("%s: %s", how, got)
		}
		if raw, _ := os.ReadFile(serviceEncryptionKeyPath(s.DBPath)); string(raw) != demoKey {
			t.Errorf("%s: the key is %q", how, raw)
		}
		// another database here needs a decision
		b.db(filepath.Join(b.old, "remote_manager.db"), "trial")
		third := filepath.Join(b.base, "third")
		_, _, err = b.install(serviceOptions{DataDir: third})
		if err == nil || !strings.Contains(err.Error(), "this folder has a") || !strings.Contains(err.Error(), "-data-dir "+third) {
			t.Errorf("%s: a trial database took over: %v", how, err)
		}
		// what the message says
		t.Setenv("DB_PATH", filepath.Join(opt, "remote_manager.db"))
		s, _, err = b.install(serviceOptions{DataDir: third})
		if env := v14592Env(t, s.EnvFile); err != nil || env["PORT"] != "8443" || (env["DB_URL"] != "") != (how == "postgres") || how != "postgres" && b.mark(s.DBPath) != "live" {
			t.Errorf("%s: go on with the data of the service: %v %v", how, err, env)
		}
		os.Unsetenv("DB_PATH")
	}
}

// An administrator keeps the database on another disk.
func TestV14592LinkedDatabaseStays(t *testing.T) {
	b := newServiceBox(t)
	real := b.db(filepath.Join(b.base, "disk", "wrm.db"), "live")
	link := filepath.Join(b.data, "remote_manager.db")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	b.write(b.envFile, "PORT=8080\nDB_PATH="+link+"\n")
	if _, said, err := b.install(serviceOptions{}); err != nil || !strings.Contains(said, "is a link") || b.mark(link) != "live" {
		t.Errorf("%v\n%s", err, said)
	}
}

// The new folder of the service is the one in which its database already lies.
func TestV14592DataDirOfTheDatabase(t *testing.T) {
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.base, "disk", "wrm.db"), "live")
	conf := b.write(filepath.Join(b.base, "conf", "wrm_test.env"), "PORT=8443\nENCRYPTION_KEY="+demoKey+"\nDB_PATH="+live+"\n")
	v14592Installed(t, conf)
	s, _, err := b.install(serviceOptions{DataDir: filepath.Dir(live)})
	if env := v14592Env(t, s.EnvFile); err != nil || s.moving() || env["PORT"] != "8443" || env["ENCRYPTION_KEY"] != demoKey || b.mark(s.DBPath) != "live" {
		t.Errorf("%v %v", err, env)
	}

	// Another settings file next to the database was not copied, so it is not offered for deletion.
	b.write(filepath.Join(filepath.Dir(live), "wrm_test.env"), "ENCRYPTION_KEY=another\n")
	if s, _, err = b.install(serviceOptions{DataDir: b.data}); err != nil {
		t.Fatal(err)
	}
	var m movedData
	if err := json.Unmarshal([]byte(v1459Setting(t, s.DBPath, movedDataSetting)), &m); err != nil || !slices.Equal(m.Files, []string{"wrm.db"}) {
		t.Errorf("offered for deletion: %v %v", m.Files, err)
	}
}

func v14592Installed(t *testing.T, envFile string) {
	installedEnvFile = func(serviceOptions) string { return envFile }
	t.Cleanup(func() { installedEnvFile = findInstalledEnvFile })
}

// An administrator keeps the keys on another disk, and folders have names that are no text.
func TestV14592UnusualFolders(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("links and such names need Linux or BSD")
	}
	b := newServiceBox(t)
	live := b.db(filepath.Join(b.data, "remote_manager.db"), "live")
	key := b.write(filepath.Join(b.base, "disk", "wrm.key"), demoKey)
	os.Chmod(key, 0o640)
	if err := os.Symlink(filepath.Dir(key), filepath.Join(b.data, "keys")); err != nil {
		t.Skip(err)
	}
	b.write(b.envFile, "PORT=8080\nDB_PATH="+live+"\n")
	if _, said, err := b.install(serviceOptions{}); err != nil || !strings.Contains(said, "keys is a link") {
		t.Errorf("%v\n%s", err, said)
	}
	if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("the key on the other disk: %v %v", fi.Mode(), err)
	}

	b = newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	odd := filepath.Join("remote_manager.db.addons", "caf\xe9", "x\xff.js")
	b.write(filepath.Join(b.old, odd), "x")
	os.Chmod(filepath.Join(b.old, odd), 0o755)
	if _, _, err := b.install(serviceOptions{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(b.data, odd)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the file with an odd name: %v", err)
	}
}

// The copy has what the log of the old database had, and a WRM that is still running, also when
// it does nothing, stops the installation.
func TestV14592DatabaseInUse(t *testing.T) {
	b := newServiceBox(t)
	src := b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	d, err := sql.Open("sqlite", src)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA journal_mode=WAL`, `UPDATE app_settings SET value='in the log'`} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "linux" { // elsewhere a process does not see its own locks
		if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "still running") {
			t.Errorf("a database that is open: %v", err)
		}
	}
	// as a power cut leaves it: the log is not in the database yet
	cut := filepath.Join(b.base, "cut")
	for _, x := range []string{"", "-wal"} {
		raw, err := os.ReadFile(src + x)
		if err != nil {
			t.Fatal(err)
		}
		b.write(filepath.Join(cut, "remote_manager.db"+x), string(raw))
	}
	t.Chdir(cut)
	s, _, err := b.install(serviceOptions{})
	if err != nil || b.mark(s.DBPath) != "in the log" {
		t.Errorf("%v, database %q", err, b.mark(s.DBPath))
	}
	left, _ := filepath.Glob(filepath.Join(b.base, "*", ".wrm-install-*"))
	above, _ := filepath.Glob("/.wrm-install-*")
	if len(left)+len(above) > 0 {
		t.Errorf("private copies are still there: %v %v", left, above)
	}

	// A journal that names another file, which SQLite would remove.
	b = newServiceBox(t)
	src = b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	victim := b.write(filepath.Join(b.base, "victim"), "x")
	b.write(src+"-journal", string(superJournalMagic)+strings.Repeat("\x00", 1020)+victim+"\x00\x00\x00\x00\x00\x00\x00\x00"+string(superJournalMagic))
	if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "more than one database") || !regularFileExists(victim) {
		t.Errorf("a journal that names another file: %v", err)
	}
}

// The settings of the service belong to its account: what they name is not trusted more than
// that account, wherever it lies.
func TestV14592SettingsNameFilesOfRoot(t *testing.T) {
	uid := v14592Nobody(t)
	for _, how := range []string{"key", "database", "own database"} {
		b := newServiceBox(t)
		svc, root := filepath.Join(b.base, "svc"), filepath.Join(b.base, "root")
		secret := b.write(filepath.Join(root, "shadow"), "TOPSECRET")
		os.Chmod(root, 0o755)
		db := filepath.Join(root, "none.db")
		if how != "key" {
			db = b.db(filepath.Join(root, "other.db"), "TOPSECRET")
		}
		conf := b.write(filepath.Join(svc, "wrm_test.env"), "PORT=8443\nDB_PATH="+db+"\nENCRYPTION_KEY_FILE="+secret+"\n")
		os.Chown(svc, uid, -1)
		os.Chown(conf, uid, -1)
		if how == "own database" {
			os.Chown(db, uid, -1)
		}
		v14592Installed(t, conf)
		s, said, err := b.install(serviceOptions{User: "nobody"})
		if leaked := v14592Find(b.data, "TOPSECRET"); (how == "own database") != (len(leaked) == 1) || slices.Contains(leaked, filepath.Join(b.data, "shadow")) {
			t.Errorf("%s: %v %v\n%s", how, leaked, err, said)
		}
		if (how == "database") != (err != nil) || err == nil && v14592Env(t, s.EnvFile)["ENCRYPTION_KEY_FILE"] != secret {
			t.Errorf("%s: %v", how, err)
		}
	}

	// The settings in the folder of the service name a file as its database.
	installedEnvFile = findInstalledEnvFile
	b := newServiceBox(t)
	secret := b.write(filepath.Join(b.base, "root", "shadow"), "TOPSECRET")
	b.write(b.envFile, "PORT=8080\nDB_PATH="+secret+"\n")
	if _, _, err := b.install(serviceOptions{User: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if o, _, _ := dirOwner(secret); o != 0 {
		t.Errorf("the file of root belongs to uid %d now", o)
	}
}

// The account of the old folder replaces it, the database or a file while the installer reads.
func TestV14592OldFolderChangesMeanwhile(t *testing.T) {
	uid := v14592Nobody(t)
	for _, how := range []string{"folder", "database", "hard link"} {
		for i := range 25 {
			b := newServiceBox(t)
			home := filepath.Join(b.base, "home")
			old := filepath.Join(home, "wrm")
			src := b.db(filepath.Join(old, "remote_manager.db"), "live")
			root := filepath.Join(b.base, "root")
			b.db(filepath.Join(root, "remote_manager.db"), "TOPSECRET")
			secret := b.write(filepath.Join(root, "shadow"), "TOPSECRET")
			os.Chmod(root, 0o755)
			conf := b.write(filepath.Join(old, "wrm_test.env"), "PORT=8080\nENCRYPTION_KEY_FILE="+secret+"\n")
			for _, p := range []string{home, old, src, conf} {
				os.Chown(p, uid, uid)
			}
			link := old + "-link"
			os.Symlink(root, link)
			os.Lchown(link, uid, uid)
			swap := func() { // there and back
				os.Rename(old, old+"2")
				os.Rename(link, old)
				os.Rename(old, link)
				os.Rename(old+"2", old)
			}
			switch how {
			case "database":
				os.Link(src, filepath.Join(old, "own"))
				swap = func() {
					os.Symlink(filepath.Join(root, "remote_manager.db"), filepath.Join(old, "link"))
					os.Rename(filepath.Join(old, "link"), src)
					os.Link(filepath.Join(old, "own"), filepath.Join(old, "again"))
					os.Rename(filepath.Join(old, "again"), src)
				}
			case "hard link":
				swap = func() {
					os.Link(secret, src+".key")
					os.Remove(src + ".key")
				}
			}
			t.Setenv("DB_PATH", src)
			stop, stopped := make(chan bool), make(chan bool)
			go func() {
				defer close(stopped)
				for {
					select {
					case <-stop:
						return
					default:
						swap()
					}
				}
			}()
			_, said, err := b.install(serviceOptions{User: "nobody"})
			close(stop)
			<-stopped
			if leaked := v14592Find(b.data, "TOPSECRET"); len(leaked) > 0 {
				t.Fatalf("%s, attempt %d: %v %v\n%s", how, i, leaked, err, said)
			}
			if o, _, _ := dirOwner(secret); o != 0 {
				t.Fatalf("%s: the file of root belongs to uid %d now", how, o)
			}
		}
	}
}

// The settings lie in one folder and the database in another: a link there counts for the account
// that can make it, not for the one of the settings.
func TestV14592TwoFolders(t *testing.T) {
	uid := v14592Nobody(t)
	for name, c := range map[string]struct {
		author int
		key    string // link, own, root
		leak   bool
	}{
		"link, settings of root": {0, "link", false}, "link, settings of the account": {uid, "link", false},
		"file of root in the folder": {uid, "root", true}, "own file": {uid, "own", true}, "own file, settings of root": {0, "own", true},
	} {
		b := newServiceBox(t)
		svc, disk := filepath.Join(b.base, "svc"), filepath.Join(b.base, "disk")
		db := b.db(filepath.Join(disk, "wrm.db"), "live")
		secret := b.write(filepath.Join(b.base, "root", "secret"), "TOPSECRET")
		if c.key == "link" {
			os.Symlink(secret, db+".key")
		} else {
			b.write(db+".key", "TOPSECRET")
		}
		if c.key == "own" {
			os.Chown(db+".key", uid, -1)
		}
		conf := b.write(filepath.Join(svc, "wrm_test.env"), "PORT=8443\nDB_PATH="+db+"\n")
		os.Chown(svc, c.author, -1)
		os.Chown(conf, c.author, -1)
		os.Chown(disk, uid, -1)
		os.Chown(db, uid, -1)
		v14592Installed(t, conf)
		_, said, err := b.install(serviceOptions{User: "nobody"})
		if leaked := v14592Find(b.data, "TOPSECRET"); (len(leaked) > 0) != c.leak || (err == nil) != c.leak {
			t.Errorf("%s: %v %v\n%s", name, leaked, err, said)
		}
	}
}

// An account may keep its data behind a link, but it does not choose the folder of another one.
func TestV14592LinksOnTheWay(t *testing.T) {
	uid := v14592Nobody(t)
	b := newServiceBox(t)
	home, own, root := filepath.Join(b.base, "home"), filepath.Join(b.base, "disk", "own"), filepath.Join(b.base, "root")
	for _, d := range []string{home, own, filepath.Join(own, "sub"), root} {
		os.MkdirAll(d, 0o755)
	}
	for _, d := range []string{home, own} {
		os.Chown(d, uid, -1)
	}
	link := func(to, at string, by int) string {
		p := filepath.Join(home, at)
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
		os.Lchown(p, by, -1)
		return p
	}
	for dir, want := range map[string]string{
		link(own, "abs", uid):                                 own,
		link("../disk/own", "rel", uid):                       own,
		link("rel", "twice", uid):                             own,
		link(root, "of-root", 0):                              root,
		link(root, "foreign", uid):                            "",
		link("foreign", "through", 0):                         "",
		link("loop", "loop", uid):                             "",
		link("/../../../..//"+root+"/./", "odd", 0):           root,
		filepath.Join(home, "..", "disk", ".", "own"):         own,
		filepath.Join(link(b.base, "up", uid), "disk", "own"): own,
	} {
		r, err := openOldRoot(dir)
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "link") {
				t.Errorf("%s: %v", dir, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		is, _ := r.Stat(".")
		if fi, _ := os.Stat(want); !os.SameFile(is, fi) {
			t.Errorf("%s is not %s", dir, want)
		}
		r.Close()
	}
	if _, err := openOldRoot(filepath.Join(home, "missing", "x")); !os.IsNotExist(err) {
		t.Errorf("a folder that does not exist: %v", err)
	}
}

// The first installation may name a folder that does not exist yet.
func TestV14592MissingOldFolder(t *testing.T) {
	for _, url := range []string{"", "postgres://db.example.com/wrm"} {
		b := newServiceBox(t)
		t.Setenv("DB_PATH", filepath.Join(b.base, "new", "wrm.db"))
		t.Setenv("DB_URL", url)
		t.Setenv("PORT", "8443")
		s, said, err := b.install(serviceOptions{})
		if env := v14592Env(t, s.EnvFile); err != nil || env["PORT"] != "8443" || env["DB_PATH"] != filepath.Join(b.data, "wrm.db") || env["DB_URL"] != url {
			t.Errorf("%v %v\n%s", err, env, said)
		}
	}
}

// What SQLite still has in the log of a database behind a link is not left out without a word.
func TestV14592LogBehindALink(t *testing.T) {
	b := newServiceBox(t)
	real := b.db(filepath.Join(b.base, "disk", "live.db"), "live")
	if err := os.Symlink(real, filepath.Join(b.old, "remote_manager.db")); err != nil {
		t.Skip(err)
	}
	log := b.write(real+"-wal", "changes")
	if _, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "not in the database yet") {
		t.Errorf("the log was left out: %v", err)
	}
	os.Remove(log)
	if s, _, err := b.install(serviceOptions{}); runtime.GOOS != "windows" && (err != nil || b.mark(s.DBPath) != "live") {
		t.Errorf("a database behind a link: %v", err)
	}
}

// Links inside a copied folder come along, others are named, and the old folder is then not
// offered for deletion. Nothing is written into a folder that only the settings name.
func TestV14592LinksAreNotLost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	b := newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	b.write(filepath.Join(b.old, "remote_manager.db.addons", "a", "tool.js"), "x")
	os.Symlink("a/tool.js", filepath.Join(b.old, "remote_manager.db.addons", "tool"))
	b.write(filepath.Join(b.old, "recordings", "1.cast"), "x")
	os.Symlink(filepath.Join(b.base, "disk"), filepath.Join(b.old, "recordings", "2024"))
	os.Symlink("../../..", filepath.Join(b.old, "recordings", "up"))
	s, said, err := b.install(serviceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(filepath.Join(b.data, "remote_manager.db.addons", "tool")); err != nil || to != "a/tool.js" {
		t.Errorf("the link in the addons: %q %v", to, err)
	}
	var m movedData
	json.Unmarshal([]byte(v1459Setting(t, s.DBPath, movedDataSetting)), &m)
	if !strings.Contains(said, "2 files were not copied") || slices.Contains(m.Files, "recordings") || !slices.Contains(m.Files, "remote_manager.db.addons") {
		t.Errorf("offered for deletion: %v\n%s", m.Files, said)
	}

	uid := v14592Nobody(t)
	b = newServiceBox(t)
	root := filepath.Join(b.base, "root")
	b.write(filepath.Join(root, "recordings", "private", "1.cast"), "x")
	key := b.write(filepath.Join(b.base, "svc", "my.key"), demoKey)
	conf := b.write(filepath.Join(b.base, "svc", "wrm_test.env"), "PORT=8443\nDB_PATH="+filepath.Join(root, "wrm.db")+"\nENCRYPTION_KEY_FILE="+key+"\n")
	for _, p := range []string{filepath.Dir(conf), conf, key} {
		os.Chown(p, uid, -1)
	}
	v14592Installed(t, conf)
	if _, _, err := b.install(serviceOptions{User: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 || regularFileExists(filepath.Join(b.data, "my.key")) == false {
		t.Errorf("a note in a folder of root: %v", entries)
	}
	if _, err := os.Lstat(filepath.Join(b.data, "recordings")); err == nil {
		t.Error("the names in a folder of root were copied")
	}
}

func TestV14592LeftoversOfAKilledInstaller(t *testing.T) {
	dir := t.TempDir()
	for name, age := range map[string]time.Duration{".wrm-install-1": 48 * time.Hour, ".wrm-install-2": time.Minute, "other": 48 * time.Hour} {
		p := filepath.Join(dir, name)
		os.Mkdir(p, 0o700)
		os.WriteFile(filepath.Join(p, "old.db"), []byte("x"), 0o600)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
	}
	removeLeftovers(dir)
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if !slices.Equal(left, []string{".wrm-install-2", "other"}) {
		t.Errorf("left: %v", left)
	}
}

func v14592Nobody(t *testing.T) int {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		t.Skip("needs root on Unix")
	}
	nobody, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("no account nobody")
	}
	uid, _ := strconv.Atoi(nobody.Uid)
	return uid
}

// v14592Find returns the files below dir that have the text.
func v14592Find(dir, text string) (files []string) {
	filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error {
		if raw, _ := os.ReadFile(p); strings.Contains(string(raw), text) {
			files = append(files, p)
		}
		return nil
	})
	return files
}

// What lies next to a link to the database is from the time before the link: SQLite looks next to
// the file itself.
func TestV14592OldLogNextToALink(t *testing.T) {
	b := newServiceBox(t)
	link, real := filepath.Join(b.old, "remote_manager.db"), filepath.Join(b.base, "disk", "wrm.db")
	d, err := sql.Open("sqlite", link+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	run := func(q string) {
		t.Helper()
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	run(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`)
	run(`INSERT INTO app_settings VALUES ('mark','before')`)
	run(`PRAGMA wal_checkpoint(TRUNCATE)`)
	run(`UPDATE app_settings SET value='old'`)
	was, _ := os.ReadFile(link)
	wal, _ := os.ReadFile(link + "-wal")
	if len(wal) == 0 {
		t.Fatal("no -wal")
	}
	d.Close()
	// WRM was killed, and only the database itself went to another disk
	for _, x := range []string{"", "-wal", "-shm"} {
		os.Remove(link + x)
	}
	b.write(real, string(was))
	b.write(link+"-wal", string(wal))
	os.Symlink(real, link)
	if d, err = sql.Open("sqlite", link+"?_pragma=journal_mode(WAL)"); err != nil {
		t.Fatal(err)
	}
	run(`UPDATE app_settings SET value='live'`)
	d.Close()
	s, said, err := b.install(serviceOptions{})
	if err != nil || b.mark(s.DBPath) != "live" {
		t.Fatalf("the service got %q, not what WRM had: %v %s", b.mark(s.DBPath), err, said)
	}
}

// The folder of root has folders of another account in it, which must not choose files of root.
func TestV14592FolderOfAnotherInTheOldOne(t *testing.T) {
	uid := v14592Nobody(t)
	for _, how := range []string{"link", "hard link"} {
		b := newServiceBox(t)
		secret := b.write(filepath.Join(b.base, "root", "secret"), "TOPSECRET")
		b.write(filepath.Join(b.old, "wrm_test.env"), "PORT=8443\nDB_URL=postgres://db.example.com/wrm\n")
		os.Chmod(b.old, 0o755)
		b.write(filepath.Join(b.old, "recordings", "own"), "MINE")
		for _, d := range []string{"keys", "recordings"} {
			os.MkdirAll(filepath.Join(b.old, d), 0o700)
			os.Chown(filepath.Join(b.old, d), uid, -1)
		}
		if how == "link" {
			at := filepath.Join(b.old, "keys", "wrm.key")
			os.Symlink(secret, at)
			os.Lchown(at, uid, -1)
		} else {
			os.Link(secret, filepath.Join(b.old, "recordings", "x"))
		}
		_, said, err := b.install(serviceOptions{User: "nobody"})
		if leaked := v14592Find(b.data, "TOPSECRET"); len(leaked) > 0 {
			t.Errorf("%s: %v has the file of root", how, leaked)
		}
		if how == "link" && !errors.Is(err, errOtherAccount) {
			t.Errorf("%s: %v %s", how, err, said)
		}
		if how == "hard link" && (err != nil || !strings.Contains(said, "1 files were not copied") || len(v14592Find(b.data, "MINE")) != 1) {
			t.Errorf("%s: %v %s", how, err, said)
		}
	}
}

// A disk that is not mounted is no reason for an empty service.
func TestV14592LinkToNothing(t *testing.T) {
	b := newServiceBox(t)
	b.write(filepath.Join(b.old, "remote_manager.db.key"), demoKey)
	os.Symlink(filepath.Join(b.base, "unmounted", "wrm.db"), filepath.Join(b.old, "remote_manager.db"))
	if s, _, err := b.install(serviceOptions{}); err == nil || !strings.Contains(err.Error(), "mounted") || regularFileExists(s.DBPath) {
		t.Errorf("database: %v", err)
	}
	for _, dir := range []string{"link", "link/wrm"} {
		b := newServiceBox(t)
		os.Symlink(filepath.Join(b.base, "unmounted"), filepath.Join(b.base, "link"))
		t.Setenv("DB_PATH", filepath.Join(b.base, dir, "remote_manager.db"))
		_, _, err := b.install(serviceOptions{})
		if (dir == "link" || os.Geteuid() == 0) && (err == nil || !strings.Contains(err.Error(), "mounted")) {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

// An installation that fails leaves no key behind in a folder that was there, and empty, before.
func TestV14592EmptyKeyFolder(t *testing.T) {
	b := newServiceBox(t)
	b.db(filepath.Join(b.old, "remote_manager.db"), "live")
	b.write(filepath.Join(b.old, "remote_manager.db.key"), demoKey)
	os.MkdirAll(filepath.Join(b.data, "keys"), 0o700)
	conf := b.write(filepath.Join(b.old, "wrm_test.env"), "WRM_TLS_CERT="+filepath.Join(b.old, "missing.pem")+"\nENCRYPTION_KEY_FILE="+filepath.Join(b.old, "missing.key")+"\n")
	if _, _, err := b.install(serviceOptions{}); err == nil {
		t.Fatal("a missing key file is no error")
	}
	if left := v14592Find(b.data, demoKey); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	os.Remove(conf)
	if s, said, err := b.install(serviceOptions{}); err != nil || b.mark(s.DBPath) != "live" {
		t.Errorf("the next attempt: %v %s", err, said)
	}
}
