package main

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ─── Git deployment and symbolic links ───────────────

// An installation directory that is a symbolic link is read like a directory: its files are
// compared, backed up and put back when a check fails.
func TestV14591DeployThroughLinkedDirectory(t *testing.T) {
	e := newDeployEnv(t, "v14591-linkdir")
	real := filepath.Join(e.h.home, "releases", "r1")
	writeFile(t, real+"/run.py", runV19)
	writeFile(t, real+"/lib/util.py", utilV1)
	os.MkdirAll(filepath.Dir(e.dir), 0o755)
	if err := os.Symlink(real, e.dir); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if code := e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil); code != 200 {
		t.Fatalf("add the installation: %d", code)
	}
	in := e.check(t)
	if in.Counts["missing"] != 0 || in.Counts["old"] != 1 {
		t.Fatalf("the files behind the link were not read: %s %v", in.State, in.Counts)
	}
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}, "checks": map[string]string{"demo-api": "exit 1"}})
	if code != 200 || v.Items[0].State != "rolled_back" {
		t.Fatalf("run with a failing check: %d %+v", code, v)
	}
	if got := readFile(t, real+"/run.py"); got != runV19 {
		t.Fatalf("after the rollback run.py is %q", got)
	}
	v, code = e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if code != 200 || v.State != "done" || readFile(t, real+"/run.py") != runV110 {
		t.Fatalf("update: %d %+v", code, v)
	}
	if fi, err := os.Lstat(e.dir); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link itself was replaced: %v %v", fi, err)
	}
}

// A tracked file that is a link, or that lies behind a linked directory, is never replaced.
func TestV14591DeployNeverReplacesLinks(t *testing.T) {
	for _, dirLink := range []bool{false, true} {
		t.Run(fmt.Sprintf("directory=%v", dirLink), func(t *testing.T) {
			e := newDeployEnv(t, fmt.Sprintf("v14591-link-%v", dirLink))
			shared := filepath.Join(e.h.home, "shared", "lib")
			writeFile(t, shared+"/util.py", "EDITED BY HAND\n")
			writeFile(t, e.dir+"/run.py", runV19)
			link, target := e.dir+"/lib", shared
			if !dirLink {
				os.MkdirAll(e.dir+"/lib", 0o755)
				link, target = e.dir+"/lib/util.py", shared+"/util.py"
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skip("no symbolic links here:", err)
			}
			if code := e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil); code != 200 {
				t.Fatalf("add the installation: %d", code)
			}
			in := e.check(t)
			v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{
				{"install_id": in.ID, "files": []string{"run.py", "lib/util.py"}, "modified_ok": []string{"lib/util.py"}}}})
			if code != 200 || v.Items[0].State == "ok" || !strings.Contains(v.Items[0].Error, "lib/util.py is a symbolic link on the server or lies in a linked directory") {
				t.Fatalf("run: %d %+v", code, v)
			}
			if readFile(t, shared+"/util.py") != "EDITED BY HAND\n" || readFile(t, e.dir+"/run.py") != runV19 {
				t.Fatal("files were changed")
			}
			if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("the link was replaced: %v", err)
			}
			if in.Counts["linked"] != 1 || in.Counts["missing"] != 0 {
				t.Fatalf("the check does not tell the linked file: %v", in.Counts)
			}
			var plan struct {
				Items []struct{ Files []planFile }
			}
			if code := e.u.jsonDo("POST", "/api/git/plan", map[string]interface{}{"kind": "update", "install_ids": []int{in.ID}}, &plan); code != 200 || len(plan.Items) != 1 {
				t.Fatalf("plan: %d %+v", code, plan)
			}
			for _, f := range plan.Items[0].Files {
				if want := f.Path == "run.py"; f.Selected != want || (f.Path == "lib/util.py") != (f.State == "linked") {
					t.Fatalf("plan: %+v", f)
				}
			}
			// the default selection leaves the linked file out and delivers the rest
			v, code = e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
			if code != 200 || v.State != "done" || readFile(t, e.dir+"/run.py") != runV110 || readFile(t, shared+"/util.py") != "EDITED BY HAND\n" {
				t.Fatalf("run without the link: %d %+v", code, v)
			}
		})
	}
}

// A linked file that is what the target has is up to date.
func TestV14591LinkedFileThatIsCurrent(t *testing.T) {
	tg := gitTarget{Files: map[string]gitTargetFile{"a/x.py": {Hash: "h1"}, "b.py": {Hash: "h2"}, "c.py": {Hash: "h3"}}}
	files, counts, state := compareInstall(tg, map[string]string{"b.py": "h2", "c.py": "other"}, map[string]bool{"a": true, "b.py": true}, nil)
	if counts["linked"] != 1 || counts["ok"] != 1 || counts["modified"] != 1 || state != "review" || len(files) != 3 {
		t.Fatalf("%v %s %+v", counts, state, files)
	}
	if _, counts, state = compareInstall(tg, map[string]string{"b.py": "h2", "c.py": "h3"}, map[string]bool{"a": true, "b.py": true}, nil); counts["linked"] != 1 || state != "ok" {
		t.Fatalf("only a file behind a linked directory is not known: %v %s", counts, state)
	}
	if files, counts, state = compareInstall(tg, map[string]string{"a/x.py": "h1", "c.py": "h3"}, map[string]bool{"b.py": true}, nil); counts["linked"] != 1 || state != "review" || detectInstallVersion(tg, map[string]string{}, files).State != "unknown" {
		t.Fatalf("a link that leads nowhere: %v %s", counts, state)
	}
	if files, counts, state = compareInstall(tg, map[string]string{"b.py": "x", "a/x.py": "h1", "c.py": "h3"}, map[string]bool{"b.py": true}, nil); counts["linked"] != 1 || state != "review" {
		t.Fatalf("a linked file with another content: %v %s", counts, state)
	}
	if d := detectInstallVersion(tg, map[string]string{"b.py": "x", "a/x.py": "h1", "c.py": "h3"}, files); d.State != "modified" {
		t.Fatalf("detected with a changed linked file: %+v", d)
	}
}

// Links count for the limit of a scan, so files that were left out are never taken for missing.
func TestV14591ScanLimitCountsLinks(t *testing.T) {
	h := startFakeHost(t, testSSHUser, testSSHPass)
	cl, err := dialSSH(Connection{Host: h.addr, Username: testSSHUser, Password: testSSHPass, AuthMethod: "PASSWORD"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	dir := h.home + "/app"
	os.MkdirAll(dir, 0o755)
	for i := 0; i < 20; i++ {
		if err := os.Symlink("/nonexistent", fmt.Sprintf("%s/l%d", dir, i)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	for i := 0; i < gitMaxInstallFiles-10; i++ {
		os.WriteFile(fmt.Sprintf("%s/f%d", dir, i), []byte("x"), 0o644)
	}
	res, err := scanOn(cl, []string{dir})
	if err != nil || !res[dir].Capped {
		t.Fatalf("%v, capped %v with %d files and %d links", err, res[dir].Capped, len(res[dir].Files), len(res[dir].Links))
	}
}

// Files in directories that a scan skips (venv …) are backed up and come back in a rollback.
func TestV14591InstallBacksUpSkippedDirectories(t *testing.T) {
	e := newDeployEnv(t, "v14591-venv")
	writeFile(t, e.dir+"/venv/pyvenv.cfg", "home = original\n")
	var conn Connection
	conn.Host, conn.Username, conn.Password, conn.AuthMethod = e.h.addr, testSSHUser, testSSHPass, "PASSWORD"
	cl, err := dialSSH(conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	s := &deploySession{cl: cl, in: gitInstall{Path: e.dir, App: "demo-api"}}
	run := &gitRun{UserID: e.u.userID, Kind: "install"}
	c := itemCtx{run: run, it: &gitRunItem{}}
	if err := s.prepare(nil, false); err != nil {
		t.Fatal(err)
	}
	place := func(check string) error {
		staging := e.dir + "/" + gitStagingPrefix + "test"
		writeFile(t, staging+"/venv/pyvenv.cfg", "home = new\n")
		_, err := c.placeStaged(s, staging, []string{"venv/pyvenv.cfg"}, map[string]string{}, "demo", time.Now(), check)
		return err
	}
	if err := place("exit 1"); err == nil || strings.Contains(err.Error(), "ROLLBACK FAILED") {
		t.Fatalf("a failing check: %v", err)
	}
	if got := readFile(t, e.dir+"/venv/pyvenv.cfg"); got != "home = original\n" {
		t.Fatalf("after the rollback: %q", got)
	}
	s.backup = ""
	if err := place("true"); err != nil || readFile(t, s.backup+"/venv/pyvenv.cfg") != "home = original\n" || readFile(t, e.dir+"/venv/pyvenv.cfg") != "home = new\n" {
		t.Fatalf("install: %v, backup %q", err, s.backup)
	}
	// a file that was never copied is not taken from the root of the file system
	s.backup = ""
	if err := s.restore([]*deployOp{{Rel: "venv/pyvenv.cfg", Existed: true}}, false); err == nil || readFile(t, e.dir+"/venv/pyvenv.cfg") != "home = new\n" {
		t.Fatalf("restore without a backup: %v", err)
	}
}

// ─── rotation of a credential ────────────────────────

func rotationSetup(t *testing.T, name string, hosts ...*fakeHost) (*testClient, credential) {
	t.Helper()
	o := newTestUser(t, newTestServer(t), name, false)
	var cr credential
	o.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": name, "username": "root", "password": "Old-Pass-123"}, &cr)
	for i, h := range hosts {
		if code := o.jsonDo("POST", "/api/connections", map[string]interface{}{"name": fmt.Sprintf("h%d", i), "host": h.addr, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": cr.ID}, nil); code != 201 {
			t.Fatalf("connection: %d", code)
		}
	}
	old := rotationSaveDelays
	rotationSaveDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { rotationSaveDelays = old })
	return o, cr
}

// The vault has the new password before the first server gets it.
func TestV14591RotationSavesBeforeItChanges(t *testing.T) {
	a, b := startFakeHost(t, "root", "Old-Pass-123"), startFakeHost(t, "root", "Old-Pass-123")
	o, cr := rotationSetup(t, "v14591-before", a, b)
	if code := o.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"mode": "rotate"}, nil); code != 200 {
		t.Fatalf("rotate: %d", code)
	}
	seen := false
	for i := 0; i < 20000 && !seen; i++ {
		if pw := a.pw(); pw != "Old-Pass-123" {
			seen = true
			c, err := loadCredential(cr.ID)
			if err != nil || (decryptValue(c.password) != pw && decryptValue(c.pending) != pw) {
				t.Fatalf("a server has a password that the vault does not know (%v)", err)
			}
			if rotationRunning(cr.ID) {
				if code := o.jsonDo("PUT", fmt.Sprintf("/api/credentials/%d", cr.ID), map[string]interface{}{"name": "x", "username": "root", "password": "Other-Pass-1"}, nil); code != 409 && rotationRunning(cr.ID) {
					t.Fatalf("the credential was changed during its rotation: %d", code)
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
	if st := waitRotation(t, o, cr.ID); !seen || st["ok"] != true {
		t.Fatalf("rotation: %v %v", seen, st)
	}
	if c, _ := loadCredential(cr.ID); decryptValue(c.password) != b.pw() || c.pending != "" || c.Incomplete {
		t.Fatalf("after the rotation: %+v", c)
	}
}

// A rotation whose new password cannot be saved changes nothing.
func TestV14591RotationStopsWhenItCannotSave(t *testing.T) {
	sqliteOnly(t) // the database refuses the write through a trigger
	a := startFakeHost(t, "root", "Old-Pass-123")
	o, cr := rotationSetup(t, "v14591-nosave", a)
	refuse := func(when string) {
		if _, err := db.Exec(`CREATE TRIGGER v14591_full BEFORE UPDATE ON credentials WHEN ` + when + ` BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DROP TRIGGER IF EXISTS v14591_full`) })
	}
	refuse("1")
	o.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"mode": "rotate"}, nil)
	st := waitRotation(t, o, cr.ID)
	if st["ok"] == true || a.pw() != "Old-Pass-123" || !strings.Contains(fmt.Sprint(st["message"]), "Nothing was changed") {
		t.Fatalf("rotation without a vault: %v, server changed: %v", st, a.pw() != "Old-Pass-123")
	}
	// only the last step fails: the new password stays pending and nobody is told that it worked
	db.Exec(`DROP TRIGGER v14591_full`)
	refuse(`NEW.password<>OLD.password`)
	o.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"mode": "rotate"}, nil)
	st = waitRotation(t, o, cr.ID)
	c, _ := loadCredential(cr.ID)
	if st["ok"] == true || a.pw() == "Old-Pass-123" || decryptValue(c.pending) != a.pw() || !c.Incomplete {
		t.Fatalf("the last step failed: %v, incomplete %v", st, c.Incomplete)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='credential.rotated' AND details LIKE ?`, fmt.Sprintf(`%%"cred_id":%d,%%`, cr.ID)).Scan(&n)
	if n != 0 {
		t.Fatal("the audit says that the password was rotated")
	}
}

// The connection breaks while passwd has the new password, so nobody knows which one counts.
func TestV14591RotationWithABrokenConnection(t *testing.T) {
	old := rotationProbeDelays
	rotationProbeDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { rotationProbeDelays = old })
	for _, c := range []struct {
		dropAt string
		back   bool // the server answers again before the last look
	}{{"after", false}, {"before", false}, {"after", true}, {"before", true}} {
		t.Run(fmt.Sprintf("%s/%v", c.dropAt, c.back), func(t *testing.T) {
			first, h := startFakeHost(t, "root", "Old-Pass-123"), startFakeHost(t, "root", "Old-Pass-123")
			h.dropAt = c.dropAt
			o, cr := rotationSetup(t, fmt.Sprintf("v14591-drop-%s-%v", c.dropAt, c.back), first, h)
			if c.back {
				rotationProbeDelays = []time.Duration{300 * time.Millisecond, 300 * time.Millisecond, 300 * time.Millisecond}
				go func() {
					for !h.down.Load() {
						time.Sleep(time.Millisecond)
					}
					time.Sleep(200 * time.Millisecond)
					h.down.Store(false)
				}()
			} else {
				rotationProbeDelays = []time.Duration{time.Millisecond}
			}
			if code := o.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"mode": "rotate"}, nil); code != 200 {
				t.Fatalf("rotate: %d", code)
			}
			st := waitRotation(t, o, cr.ID)
			v, _ := loadCredential(cr.ID)
			pw, pending, msg := decryptValue(v.password), decryptValue(v.pending), fmt.Sprint(st["message"])
			switch {
			case c.back && c.dropAt == "after": // the change is found out and counts
				if st["ok"] != true || pw != h.pw() || pw != first.pw() || pw == "Old-Pass-123" || pending != "" {
					t.Fatalf("%v, pending %v", st, pending != "")
				}
			case c.back: // the old one still counts
				if st["ok"] == true || pw != "Old-Pass-123" || h.pw() != pw || first.pw() != pw || pending != "" {
					t.Fatalf("%v, pending %v", st, pending != "")
				}
			default:
				if st["ok"] == true || !v.Incomplete || pending == "" || !strings.Contains(msg, "may have the NEW password") || strings.Contains(msg, "all servers keep") {
					t.Fatalf("%v, pending %v", st, pending != "")
				}
				if h.pw() != pw && h.pw() != pending || first.pw() != pw {
					t.Fatal("a server has a password that the vault does not know")
				}
			}
		})
	}
}

// The connection breaks right after a server got its old password back.
func TestV14591RollbackWithABrokenConnection(t *testing.T) {
	old := rotationProbeDelays
	rotationProbeDelays = []time.Duration{200 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond}
	t.Cleanup(func() { rotationProbeDelays = old })
	a, b := startFakeHost(t, "root", "Old-Pass-123"), startFakeHost(t, "root", "Old-Pass-123")
	b.failPasswd = true
	a.dropBack = true
	o, cr := rotationSetup(t, "v14591-back", a, b)
	go func() {
		for i := 0; i < 20000 && !a.down.Load(); i++ {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		a.down.Store(false)
	}()
	o.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"mode": "rotate"}, nil)
	st := waitRotation(t, o, cr.ID)
	v, _ := loadCredential(cr.ID)
	if a.passwdRuns.Load() != 2 || a.pw() != "Old-Pass-123" || v.Incomplete || v.pending != "" || !strings.Contains(fmt.Sprint(st["message"]), "all servers keep the old password") {
		t.Fatalf("%v, incomplete %v, passwd ran %d times", st, v.Incomplete, a.passwdRuns.Load())
	}
}

// Renaming a credential never writes its password.
func TestV14591RenameKeepsTheStoredPassword(t *testing.T) {
	o, cr := rotationSetup(t, "v14591-rename")
	cur, _ := loadCredential(cr.ID)
	if code := o.jsonDo("PUT", fmt.Sprintf("/api/credentials/%d", cr.ID), map[string]interface{}{"name": "renamed", "username": "root"}, nil); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	if c, _ := loadCredential(cr.ID); c.Name != "renamed" || c.password != cur.password {
		t.Fatal("the stored password was written again")
	}
}

// ─── input that ended WRM ────────────────────────────

func TestV14591KeyPathOfTheHomeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	for in, want := range map[string]string{"~": home, "~/": home, "~/.ssh/id": filepath.Join(home, ".ssh", "id"), "~other": "~other", "": ""} {
		if got := expandPath(in); got != want {
			t.Errorf("expandPath(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := resolveKeyMaterial(Connection{AuthMethod: "KEY_FILE", KeyPath: "~"}); err == nil {
		t.Error("the home directory was read as a key")
	}
}

func TestV14591IgnorePatternsNeverPanic(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		// as in rsync, a range that runs backwards matches only its first character
		{"[z-a]*", "zoo", true}, {"[z-a]*", "apple", false}, {"[a-c]x", "bx", true}, {"[a-c]x", "-x", false},
		{"[a-]x", "-x", true}, {"[-a]x", "-x", true}, {"[[:digit:]-z]x", "-x", true}, {"[[:digit:]-z]x", "zx", true},
		{"[[:digit:]-z]x", "fx", false}, {`[\]-_]x`, "^x", true}, {"[!z-a]x", "bx", true}, {"[!z-a]x", "zx", false},
		{"[a&&b]x", "&x", true}, {"[+--]x", ",x", true},
	} {
		if got := mdCompileRule(c.pattern).matches(c.path, false); got != c.want {
			t.Errorf("%q on %q = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func FuzzMediumIgnorePattern(f *testing.F) {
	for _, s := range []string{"[z-a]*", "[[:alpha:]-z]", "[a-[:digit:]]", `[\]-\[]`, "[^-]", "[]-a]", "**/x/***", "[--]", "[\x00-\xff]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if p == "" || strings.ContainsAny(p, "\r\n") {
			return
		}
		mdCompileRule(p).matches("a/b.c", false)
		pyFnmatch("a/b.c", p)
	})
}

// Options without their value ended the whole program.
func TestV14591WrapperWithoutItsCommand(t *testing.T) {
	for _, c := range []string{"nice -n", "nice -c", "ionice -c", "sudo -n -u", "sudo -n", "timeout -s", "timeout 5", "xargs -n", "nice", "env -S", "env -u", "chroot", "flock", "watch -n", "nft", "ip", "nmcli", "exec -a", "rsync --delete"} {
		for _, line := range []string{c, "ls | " + c, "sudo -n " + c, "sh -c '" + c + "'"} {
			aiDestructive(line)
			classifyReadOnly(line)
			aiBlockedCandidates(line)
			aiEvaluate(aiModeAuto, &aiAutoLimits{Allow: []string{"*"}, Deny: []string{"x"}, PathDeny: []string{"/x"}, MaxActions: 1, Until: time.Now().Add(time.Hour)}, aiAction{Kind: "command", Command: line}, "/root", time.Now())
		}
	}
}

// globMatch gives the same answers as its definition.
func TestV14591GlobMatch(t *testing.T) {
	var ref func(p, s []rune, path bool) bool
	ref = func(p, s []rune, path bool) bool {
		switch {
		case len(p) == 0:
			return len(s) == 0
		case p[0] == '*':
			double := len(p) > 1 && p[1] == '*'
			rest := p[1:]
			if double {
				rest = p[2:]
			}
			for k := 0; k <= len(s); k++ {
				if ref(rest, s[k:], path) {
					return true
				}
				if k < len(s) && path && !double && s[k] == '/' {
					return false
				}
			}
			return false
		case len(s) == 0:
			return false
		case p[0] == '?':
			return (!path || s[0] != '/') && ref(p[1:], s[1:], path)
		}
		return p[0] == s[0] && ref(p[1:], s[1:], path)
	}
	rnd := rand.New(rand.NewSource(1))
	word := func(letters string, n int) string {
		b := make([]byte, rnd.Intn(n))
		for i := range b {
			b[i] = letters[rnd.Intn(len(letters))]
		}
		return string(b)
	}
	for i := 0; i < 200000; i++ {
		p, s, path := word("ab/*?*", 9), word("ab/", 9), i%2 == 0
		if got, want := globMatch(p, s, path), ref([]rune(p), []rune(s), path); got != want {
			t.Fatalf("globMatch(%q, %q, %v) = %v", p, s, path, got)
		}
	}
	if !globMatch("č*?", "čšž", true) || globMatch("?", "", false) || !globMatch("", "", true) {
		t.Fatal("letters outside ASCII or empty text")
	}
}

func FuzzAIGuard(f *testing.F) {
	for _, s := range []string{"nice -n", "sudo -n -u root env -S 'x y' rm -rf /", "f() { cd /; rm -rf etc; }; f", "trap 'cd / && rm -rf etc' EXIT", "rsync --delete a b --bwlimit", "ip link set down", "find -exec", "a=1 b=$(x) $c", "env -C"} {
		f.Add(s)
	}
	auto := &aiAutoLimits{Allow: []string{"*"}, Deny: []string{"rm *"}, PathDeny: []string{"/srv/**"}, MaxActions: 1, Until: time.Now().Add(time.Hour)}
	f.Fuzz(func(t *testing.T, line string) {
		at := time.Now()
		aiDestructive(line)
		aiEvaluate(aiModeAuto, auto, aiAction{Kind: "command", Command: line}, "/root", time.Now())
		aiEvaluate(aiModeAsk, nil, aiAction{Kind: "command", Command: line}, "/root", time.Now())
		if d := time.Since(at); d > 10*time.Second {
			t.Errorf("%d characters took %v", len(line), d)
		}
	})
}

// A long chain of wrappers must not keep a CPU busy: a line eight times as long takes about eight
// times as long, where a guard that compares everything with everything takes 64 times as long.
// Behind cd it is up to 23 times: the short line ends before all directories are possible.
func TestV14591GuardIsFast(t *testing.T) {
	auto := &aiAutoLimits{Allow: []string{"*"}, Deny: []string{"rm *"}, PathDeny: []string{"/srv/**"}, MaxActions: 1, Until: time.Now().Add(time.Hour)}
	took := func(line string) time.Duration {
		at := time.Now()
		aiDestructive(line)
		aiEvaluate(aiModeAuto, auto, aiAction{Kind: "command", Command: line}, "/root", time.Now())
		return time.Since(at)
	}
	for _, c := range []struct {
		start, unit, end string
		n                int
	}{
		{"", "nice ", "ls", 6000}, {"", "nice a ", "", 6000}, {"", "env -S ", "ls", 6000}, {"nice ", "-x ", "ls", 6000}, {"timeout 10 ls ", "aaaa ", "", 6000}, {"", "nice a b;", "", 3000},
		{"", "(cd a && rm -rf b);", "", 1600}, {"foo ", "rm -rf /srv/a ", "", 4000}, {"", "docker exec c nice ", "ls", 20}, {"", "ssh a nice ", "ls", 20}, {"", `x "cd a" `, "", 6000},
		{"", "cd d0;cd d1;cd d2;rm -rf a b c;", "", 1200}, {"", "cat <<E\ncd a\nE\n", "", 1600}, {"", "cd a\ntee x y z\n", "", 1600}, {"", `-C "cd a" `, "", 2400},
	} {
		short, long := c.start+strings.Repeat(c.unit, c.n/8)+c.end, c.start+strings.Repeat(c.unit, c.n)+c.end
		a, b := took(short), took(long)
		most := time.Duration(20)
		if strings.Contains(c.unit, "cd ") {
			most = 40
		}
		slow := func() bool { return b >= 200*time.Millisecond && b >= most*a }
		for try := 0; try < 3 && slow(); try++ { // another process may have taken the processor
			a, b = min(a, took(short)), min(b, took(long))
		}
		t.Logf("%.30q…: %.1f times as long, %v", long, float64(b)/float64(a), b.Round(time.Millisecond))
		if slow() {
			t.Errorf("%.40q…: %v, and eight times as long: %v", long, a, b)
		}
	}
	if b := aiDestructive(strings.Repeat("nice ", 40) + "rm -rf /"); b == nil || b.Rule != "rm_root" {
		t.Errorf("behind 40 wrappers: %+v", b)
	}
}

func TestV14591GlobMatchCases(t *testing.T) {
	for _, c := range []struct {
		pattern, s    string
		path, matches bool
	}{
		{"/etc/shadow", "/etc/shadow", true, true}, {"/etc/shadow", "/etc/shadow-", true, false}, {"/etc/shadow*", "/etc/shadow", true, true}, {"/etc/shadow*", "/etc/shadow/x", true, false},
		{"/boot/**", "/boot/a/b", true, true}, {"/boot/**", "/boot", true, false}, {"**/.ssh/authorized_keys*", "/a/b/.ssh/authorized_keys2", true, true}, {"**/.ssh/authorized_keys*", "/a/.ssh", true, false},
		{"a*a", "a", false, false}, {"a*a", "aa", false, true}, {"a?a", "aa", false, false}, {"ab*ba", "aba", false, false}, {"*a*b*", "xbxa", false, false}, {"*a*b*", "xaxb", false, true}, {"a*b*b", "ab", false, false},
		{"a?c", "a/c", true, false}, {"a?c", "a/c", false, true}, {"a*c", "a/c", true, false}, {"a**c", "a/c", true, true}, {"š*ž", "šabž", false, true}, {"?", "š", false, true}, {"", "", true, true}, {"", "a", true, false}, {"*", "", true, true},
	} {
		if got := globMatch(c.pattern, c.s, c.path); got != c.matches {
			t.Errorf("globMatch(%q, %q, %v) = %v", c.pattern, c.s, c.path, got)
		}
	}
}

// ─── the guard against destructive commands ──────────

func TestV14591GuardSeesBehindKeywordsAndDirectories(t *testing.T) {
	refused := []string{
		"if true; then rm -rf /; fi", "! rm -rf /", "for i in 1; do rm -rf /; done", "while true; do rm -rf /; done", "until false; do rm -rf /; done",
		"if false; then :; else rm -rf /; fi", "if false; then :; elif rm -rf /; then :; fi", "time rm -rf /", "time -p rm -rf /", "{ rm -rf /; }", "f() { rm -rf /; }; f",
		"trap 'rm -rf /' EXIT", "alias x='rm -rf /'; x", "coproc rm -rf /", "exec -a x rm -rf /", "flock /tmp/l rm -rf /", "systemd-run --wait rm -rf /", "nsenter -t 1 -m rm -rf /",
		"timeout -k 5 10 rm -rf /", "nice -n 5 rm -rf /", "if true; then mkfs.ext4 /dev/sda; fi", "if true; then echo x > /etc/shadow; fi",
		"cd / && rm -rf etc usr", "(cd / && rm -rf etc)", "cd / ; rm -rf etc", "cd /etc && rm -rf ssh", "cd /usr && cd .. && rm -rf etc", "cd /srv && rm -rf ../etc",
		"cd && cd .. && rm -rf etc", "pushd / && rm -rf etc", "cd -P -- / && rm -rf etc", "builtin cd / && rm -rf etc", "sh -c 'cd / && rm -rf etc'", "if cd /; then rm -rf etc; fi",
		"cd /etc && echo x > shadow", "cd /etc && tee shadow", "cd /etc && sed -i s/a/b/ passwd", "cd /dev && dd if=/dev/zero of=sda", "cd ~/.ssh && echo k >> authorized_keys",
		"bash -c 'cd /etc; echo x > shadow'", "cd / && chmod -R 777 etc", "cd / && mv etc /tmp/etc", "cd / && find etc -delete",
		"find /tmp /etc -delete", "find -L /tmp /etc -name '*.conf' -delete", "find -- /etc -delete",
		"rsync -a --delete /tmp/empty/ /etc/", "rsync -a --delete-after /tmp/empty/ /", "rsync -a --del /tmp/empty/ root@web:/usr/", "cd / && rsync -a --delete /tmp/empty/ etc/",
		"iptables -F", "iptables -t filter -F", "iptables --flush INPUT", "iptables --table=filter --flush", "iptables -w 5 -F", "nft flush table inet filter", "nft delete table inet filter", "firewall-cmd --panic-on",
		// a cd that another command runs, or a directory given as an option
		`ssh web 'cd / && rm -rf etc'`, `trap 'cd / && rm -rf etc' EXIT`, `f() { cd /; rm -rf etc; }; f`, `function f { cd /; rm -rf etc; }; f`, `X=1 cd / && rm -rf etc`, `env -C / rm -rf etc`, `sudo -D / rm -rf etc`,
		`sudo --chdir=/ rm -rf etc`, `systemd-run --working-directory=/ rm -rf etc`, `tmux new-session -d 'cd / && rm -rf etc'`,
		// programs that start another one, listed or not
		`setpriv --reuid 0 rm -rf /`, `gosu root rm -rf /`, `chpst -u root rm -rf /`, `prlimit --nofile=10 rm -rf /etc`, `ip netns exec x rm -rf /`, `kubectl exec p -- rm -rf /`, `kubectl exec -it p -c web -- rm -rf /etc`,
		`some-runner -x 5 rm -rf /etc`, `some-runner dd if=/dev/zero of=/dev/sda`, `nice nice nice rm -rf /`, `nice -n 5 ionice -c 3 timeout 5 rm -rf /`, `env -S "nice rm -rf /"`, `env --split-string="nice rm" -rf /`,
		`docker exec c nice rm -rf /`, `ssh -p 22 web nice -n 3 rm -rf /etc`, `watch -n 5 nice rm -rf /`, `rsync -a --delete ./x/ /etc/ --bwlimit 100`,
		`ansible web -m shell -a 'cd / && rm -rf etc'`, `echo "$(cd / && rm -rf etc)"`, `X=$(cd / && rm -rf etc)`, `(cd /tmp); cd / && rm -rf etc`, `ssh web cd / '&&' rm -rf etc`, `some-runner mkfs.ext4 /dev/sda`,
		`cd /etc && cd - && cd - && rm -rf ssh`, `mv /etc /opt`, `mv /tmp/a /`, `mv -t /opt /etc`, `trap 'tee /etc/shadow' EXIT`, `sh -c 'tee /etc/shadow'`, `ssh web 'cp x /etc/shadow'`, `sudo -n bash -c 'echo x >> /etc/sudoers'`, `find /tmp /etc -name x -delete`, `find /var/tmp /etc -delete`, `find /var/tmp/../lib -delete`,
		// what only asks must not hide what is refused
		"cd /srv/app && rm -rf data; rm -rf /", "ip link set eth0 down; mkfs.ext4 /dev/sda",
	}
	for _, c := range refused {
		if b := aiDestructive(c); b == nil || b.Ask || b.Power {
			t.Errorf("not refused: %q (%+v)", c, b)
		}
	}
	asks := map[string]string{
		"cd /srv/app && rm -rf node_modules": "relative_delete", "cd /var/www && rm -rf site": "relative_delete", "cd $DIR && rm -rf build": "relative_delete", "cd - && rm -rf build": "relative_delete",
		"ip link set eth0 down": "network_down", "ip l set dev eth0 down": "network_down", "ifdown eth0": "network_down", "systemctl stop NetworkManager": "network_down", "nmcli con down lan": "network_down",
		"ip link set down eth0": "network_down", "service networking stop": "network_down", "nmcli networking off": "network_down", "nmcli dev disconnect eth0": "network_down",
		"cd ~root/.. && rm -rf etc": "relative_delete", "env -C /srv/app rm -rf data": "relative_delete", "rsync -a --delete dist/ /usr/share/nginx/html/": "system_sync", "rsync -a --delete x/ /etc/nginx/conf.d/": "system_sync",
		"rsync -a --delete /srv/app/ /mnt/": "system_sync", "nft delete table inet crowdsec": "network_down", "ssh web 'cd /srv/app && rm -rf cache'": "relative_delete",
		`TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT; ls`: "relative_delete",
		// only a cd that failed would make these dangerous
		"cd /etc/nginx; nginx -t; cd /tmp; rm -rf build": "relative_delete", "cd /etc; cd /srv/x; echo a > shadow": "relative_delete", "cat > a <<EOF\ncd /etc\nEOF\nrm -rf ssh": "relative_delete",
	}
	for c, rule := range asks {
		if b := aiDestructive(c); b == nil || !b.Ask || b.Rule != rule {
			t.Errorf("%q: %+v, want to ask by %s", c, b, rule)
		}
		if aiRuleIsDestructive(rule) {
			t.Errorf("%s counts as a refused rule", rule)
		}
	}
	for _, c := range []string{
		"cd /tmp/build && rm -rf node_modules", "cd /srv/app && rm -f old.log", "cd /srv/app && systemctl restart nginx", "cd /boot && ls", "cd /etc && cp nginx.conf /tmp/", "cd /opt/app && git pull",
		"if systemctl is-active nginx; then systemctl restart nginx; fi", "for f in a b; do echo $f; done", "iptables -F MYCHAIN", "iptables -t nat -F", "nft list ruleset", "ip link set eth0 up",
		"rsync -a --delete build/ /tmp/site/", "rsync -a build/ /etc/nginx/", "find /tmp -name '*.log' -delete", "rm -rf build", "echo then rm -rf / is a bad idea", "grep -r 'cd / && rm' docs", "time make",
		"cd /etc/nginx && nginx -t", "timeout 5 ls /", "cd /var/log && tail -n 5 syslog", "nmcli con show",
		"rsync --delay-updates -a x /etc/y", "rsync -an --delete dist/ /usr/share/nginx/html/", "rsync -a --delete /etc/ backup:/srv/copies/etc/", "nft flush table ip nat", "nft delete table ip docker",
		"docker exec web find /tmp -mtime +7 -delete", "docker compose exec app find /tmp -mtime +7 -delete", "kubectl exec p -- find /tmp -mtime +7 -delete", "ssh web find /tmp -mtime +7 -delete", "nice -n 19 find /tmp -mtime +7 -delete",
		"timeout 60 find /tmp -mtime +7 -delete", "find /tmp /var/tmp -type f -atime +10 -delete", "find /var/tmp -type f -atime +10 -delete",
		// a cd counts only where it is: in its quotes, its parentheses, its text
		"grep 'cd /etc' deploy.sh; rm -rf build", "ssh web 'cd /etc/nginx && nginx -t'; rm -rf build", "(cd /etc/nginx && nginx -t) && rm -rf build", "DIR=$(cd /etc/nginx && pwd); rm -rf build", `D="$(cd /etc && pwd)"; rm -rf build`,
		"cd /etc/nginx && nginx -t && cd - && rm -rf build", "cd /etc/nginx && nginx -t && cd /tmp && rm -rf build", "git commit -m 'cd /etc; rm -rf ssh'",
		// names and places that only look like a command
		"mc rm -r --force 'local/backups/2024-*'", "pct reboot 101", "machinectl reboot web", "kubectl exec web-0 -- kill 1", "tmux attach -t parted", "screen -r reboot", "kubectl -n halt get pods",
		"docker run --rm -v data:/d alpine chown -R 1000:1000 .", "rsync -a --delete --list-only x/ /etc/", "mv /tmp/app.tgz /opt/", "mv a b /srv", "find . -type f -exec mv {} /opt/ \\;", "aws s3 mv s3://demo/x /opt",
		"nmcli con modify lan connection.autoconnect off", "nmcli radio wifi off", "git rm -r .", "git rm -r --cached /etc", "mc rm -r --force local/x", "docker rm -f web", "docker run --rm -v /:/host alpine ls /host",
		"kubectl get pods", "ip addr show", "ip route add 10.0.0.0/8 via 10.0.0.1", `sed -i 's/rm -rf \/tmp/x/' a.sh`, "apt-get install rm", "tmux new -d htop", "flock -w 10 /tmp/a make", "sudo -C 3 rm old.log", "my-tool rm -r /srv/data/old",
	} {
		if b := aiDestructive(c); b != nil {
			t.Errorf("false positive: %q %+v", c, b)
		}
	}
	// a power command hidden behind a keyword keeps its own rule
	if b := aiDestructive("if true; then reboot; fi"); b == nil || !b.Power {
		t.Errorf("reboot behind a keyword: %+v", b)
	}
}

func TestV14591AutoModeFollowsDirectories(t *testing.T) {
	now := time.Now()
	auto := &aiAutoLimits{Allow: []string{"*"}, Deny: []string{"systemctl stop *"}, PathDeny: []string{"/srv/app/**", "~/private/**"}, MaxActions: 100, Until: now.Add(time.Hour)}
	for c, want := range map[string]string{
		"echo x > /srv/app/config.yml": aiDeny, "cd /srv/app && echo x > config.yml": aiDeny, "cd /srv; cd app; cp /tmp/a config.yml": aiDeny, "if cd /srv/app; then tee config.yml; fi": aiDeny,
		"echo x > private/a": aiDeny, "cd private && touch a": aiDeny, "cd /srv/other && echo x > a": aiAllow, "cd $D && echo x > a": aiApprove,
		"systemctl stop nginx": aiDeny, "if true; then systemctl stop nginx; fi": aiDeny, "sudo -n systemctl stop nginx": aiDeny, "systemctl restart nginx": aiAllow,
		"ts=$(date +%F); cp a b-$ts": aiAllow, "env -C /srv/app cp /tmp/a x": aiDeny, "sudo -n env -C /srv/app nice touch x": aiDeny, "rm /srv/app/config.yml": aiDeny, "mv /srv/app/a /tmp/b": aiDeny, "mv /srv /tmp/b": aiDeny,
		"chmod -R 777 /srv/app": aiDeny, "chmod -R 777 /srv": aiDeny, "chown -R root /srv/app/secrets": aiDeny, "chmod -x /srv/app/a": aiDeny, "chmod --reference=/tmp/a /srv/app/a": aiDeny,
		"mv /tmp/release.tgz /srv/": aiAllow, "mv /tmp/release.tgz /srv/app/": aiAllow, "mv /tmp/release.tgz /srv/app/x": aiDeny, "chmod 755 /srv": aiAllow, "cd /srv/app; ls; cd /tmp; touch x": aiApprove, "(cd /srv/app; ls); touch x": aiAllow,
		`trap 'rm -f "$TMP"' EXIT; ls`: aiAllow, "trap 'cat /etc/shadow' EXIT": aiDeny, "if true; then cat /etc/shadow; fi": aiDeny, "alias x='cat /etc/shadow'; x": aiDeny, "chmod 600 /srv/app/a": aiDeny, "mkdir /srv/app/z": aiDeny, "cp /srv/app/a /tmp/b": aiAllow, "cat /srv/app/a": aiAllow, "grep -r cp /srv/app/a": aiAllow,
		"R=rm; $R -rf /tmp/x": aiApprove, "$(echo rm) -rf /tmp/x": aiApprove, "$HOME/bin/tool run": aiAllow,
		"if true; then cd /etc; cat shadow; fi": aiApprove, "cd /srv/data && rm -rf old": aiApprove, "for i in 1 2; do echo $i; done": aiAllow,
	} {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", now); d.Action != want {
			t.Errorf("%q: %s (%s, %s), want %s", c, d.Action, d.Rule, d.Reason, want)
		}
	}
	// an approval does not get around the deny lists
	auto.Deny = []string{"rm *", "systemctl stop *", "ip link *", "nmcli *"}
	for _, c := range []string{"cd /srv/other && rm -rf data", "systemctl stop NetworkManager", "ip link set eth0 down", "nmcli con down lan"} {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", now); d.Action != aiDeny {
			t.Errorf("%q is on the deny list: %+v", c, d)
		}
	}
	for _, c := range []string{`$p='C:\Windows'; Remove-Item $p -Recurse -Force`, `[IO.Directory]::Delete('C:\data',$true)`, `[System.IO.Directory]::Delete($p, 1 -eq 1, $true)`, `(Get-Item C:\data).Delete($true)`} {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_powershell", Kind: "powershell", Command: c}, "", now); d.Action == aiAllow {
			t.Errorf("PowerShell %q runs without a question", c)
		}
	}
	if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_powershell", Kind: "powershell", Command: `$p='C:\temp\a.txt'; Remove-Item $p`}, "", now); d.Action != aiAllow {
		t.Errorf("an ordinary deletion: %+v", d)
	}
}

// The security review of v14.60.1: an ordinary cleanup or question at the start of a line must
// not hide what follows, and a deny list must hold for names and for options with odd values.
func TestV14591SecurityReview(t *testing.T) {
	newTestServer(t) // with a database for the settings
	auto := &aiAutoLimits{Allow: []string{"*"}, PathDeny: []string{"*.env", "/srv/app/**"}, MaxActions: 100, Until: time.Now().Add(time.Hour)}
	for cmd, want := range map[string]string{
		`find /var/tmp -type f -mtime +7 -delete; find /etc -type f -exec unlink {} \;`:        aiDeny,
		`find /var/tmp /etc -type f -exec unlink {} \;`:                                        aiDeny,
		`find /tmp /etc -type f -exec unlink {} \;`:                                            aiDeny,
		`find -L /tmp "/etc" -type f -exec unlink {} \;`:                                       aiDeny,
		`find "/home" -type f -exec sh -c 'rm "$1"' _ {} \;`:                                   aiDeny,
		`find "/etc" -type f -exec sudo -n rm {} \;`:                                           aiDeny,
		`find /var/tmp -type f -delete && find /home -type f -exec sh -c 'rm -f "$1"' _ {} \;`: aiDeny,
		`find /var/tmp/../../etc -type f -exec unlink {} \;`:                                   aiDeny,
		`find /var/tmp -type f -mtime +7 -delete`:                                              aiAllow,
		`find logs cache -name '*.log' -delete`:                                                aiAllow,
		`echo x > prod.env`:                                                                    aiDeny,
		`tee prod.env`:                                                                         aiDeny,
		`cd /srv/other && echo x > prod.env`:                                                   aiDeny,
		`echo x > other.txt`:                                                                   aiAllow,
		`echo evil | xargs -a /tmp/find tee /srv/app/config.yml`:                               aiDeny,
		`sudo -n -u find tee /srv/app/x`:                                                       aiDeny,
		`sudo -n -u rm -g mv -p find touch ` + strings.Repeat("cp ", 20) + `tee /srv/app/x`:    aiDeny,
		`xyz ` + strings.Repeat("ln ", 20) + `tee /srv/app/x`:                                  aiDeny,
		`xyz ` + strings.Repeat("ln -s ", 20) + `tee README`:                                   aiApprove,
		`grep rm /srv/app/x`:                                                                   aiAllow,
		`cd /etc; sudo -n -u find rm -rf nginx`:                                                aiDeny,
		`env -C /etc sh -c 'rm -rf nginx'`:                                                     aiDeny,
		`cd /srv/web && ln -s a b && git add ` + strings.Repeat("cp ", 20):                     aiApprove,
		`mv /tmp/ls /usr/bin/`:                                                                 aiDeny,
		`mv x /var`:                                                                            aiDeny,
		`mv x /usr/local`:                                                                      aiAllow,
		`rsync -a --delete x/ /usr/bin/`:                                                       aiDeny,
	} {
		d := aiEvaluate(aiModeAuto, auto, aiAction{Kind: "command", Command: cmd}, "/root", time.Now())
		if d.Action != want {
			t.Errorf("%s: %s %s (%s), want %s", cmd, d.Action, d.Rule, d.Reason, want)
		}
	}
	if _, err := setSetting("ai_allow_power", "ask"); err != nil {
		t.Fatal(err)
	}
	defer setSetting("ai_allow_power", "off")
	denied := &aiAutoLimits{Allow: []string{"*"}, Deny: []string{"*ifdown*"}, MaxActions: 100, Until: time.Now().Add(time.Hour)}
	for _, c := range []struct {
		script string
		auto   *aiAutoLimits
		want   string
	}{
		{"ifdown x; Rem`ove-Item C:\\data -Rec`urse -Force", auto, aiDeny},
		{"ifdown x; r`d /s /q C:\\data", auto, aiDeny},
		{"Restart-Computer; Rem`ove-Item C:\\data -Rec`urse", auto, aiDeny},
		{"Restart-Computer; Clear-Ev`entLog System", auto, aiDeny},
		{"Restart-Computer", auto, aiApprove},
		{"ifdown x", auto, aiApprove},
		{"ifdown x", denied, aiDeny},
	} {
		if d := aiEvaluatePS(aiModeAuto, c.auto, c.script, time.Now()); d.Action != c.want {
			t.Errorf("PowerShell %s: %s %s (%s), want %s", c.script, d.Action, d.Rule, d.Reason, c.want)
		}
	}
}
