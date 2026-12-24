package main

import (
	"fmt"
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
			if code != 200 || v.Items[0].State == "ok" || !strings.Contains(v.Items[0].Error, "nothing was changed: lib/util.py") {
				t.Fatalf("run: %d %+v", code, v)
			}
			if readFile(t, shared+"/util.py") != "EDITED BY HAND\n" || readFile(t, e.dir+"/run.py") != runV19 {
				t.Fatal("files were changed")
			}
			if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("the link was replaced: %v", err)
			}
			// without the linked file the rest is delivered
			v, code = e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID, "files": []string{"run.py"}}}})
			if code != 200 || v.State != "done" || readFile(t, e.dir+"/run.py") != runV110 || readFile(t, shared+"/util.py") != "EDITED BY HAND\n" {
				t.Fatalf("run without the link: %d %+v", code, v)
			}
		})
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
		"R=rm; $R -rf /tmp/x": aiApprove, "$(echo rm) -rf /tmp/x": aiApprove, "$HOME/bin/tool run": aiAllow,
		"if true; then cd /etc; cat shadow; fi": aiApprove, "cd /srv/data && rm -rf old": aiApprove, "for i in 1 2; do echo $i; done": aiAllow,
	} {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", now); d.Action != want {
			t.Errorf("%q: %s (%s, %s), want %s", c, d.Action, d.Rule, d.Reason, want)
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
