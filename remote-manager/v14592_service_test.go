package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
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
		if _, _, err := b.install(serviceOptions{DataDir: filepath.Join(b.base, "third")}); how != "postgres" && (err == nil || !strings.Contains(err.Error(), "has another one")) {
			t.Errorf("%s: a trial database took over: %v", how, err)
		}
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
