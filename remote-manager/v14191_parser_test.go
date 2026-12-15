package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Commands the parser does not understand are never read-only and never run
// automatically: ANSI-C quoting, $"…", $[…] and brace expansion hide what is read or run.
func TestV14191ParserFailClosed(t *testing.T) {
	notRO := []string{
		`awk $'BEGIN{while((getline l < "\x2fetc\x2fshadow")>0) print l}'`,
		`cat $'\x2fetc\x2fshadow'`,
		`echo $"text"`,
		`echo $[1+1]`,
		`cat /etc/shado{w,}`,
		`cat /etc/{shadow,hostname}`,
		`head -n1 /etc/sh{a..a}dow`,
		`cat /etc/shado{w,'x'}`,
		`cat < /etc/shadow`,
		`cat 0</etc/shadow`,
		`wc -l </root/.ssh/id_rsa`,
	}
	for _, c := range notRO {
		if v := classifyReadOnly(c); v.ReadOnly {
			t.Errorf("%q classified read-only", c)
		}
	}
	ro := []string{
		`echo '$'"x"`,
		`awk '{print $1}' /etc/hostname`,
		`grep -c "a,b" /var/log/syslog`,
		`find /var/log -name '*.log'`,
		`echo "$'"`,
		`cat < /etc/hostname`,
	}
	for _, c := range ro {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("%q not read-only: %s", c, v.Reason)
		}
	}
	// automatic mode, even with "*" allowed: a sensitive input redirection or a command
	// that cannot be parsed asks the user
	now := time.Now()
	all := &aiAutoLimits{Allow: []string{"*"}, PathAllow: []string{"/**"}, UntilGrant: true}
	narrow := &aiAutoLimits{Allow: []string{"cat *", "awk *"}, Until: now.Add(time.Hour), MaxActions: 10}
	for _, auto := range []*aiAutoLimits{all, narrow} {
		for _, c := range []string{`cat < /etc/shadow`, `cat 0</etc/shadow`, `awk $'{print}' /etc/shadow`, `cat /etc/shado{w,}`} {
			d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", now)
			if d.Action == aiAllow {
				t.Errorf("auto %v: %q allowed (%s)", auto.Allow, c, d.Reason)
			}
		}
	}
	for _, c := range []string{`cat < /etc/shadow`, `awk $'{print}' /etc/hostname`} {
		d := aiEvaluate(aiModeReadOnly, nil, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", now)
		if d.Action == aiAllow {
			t.Errorf("read-only mode: %q allowed", c)
		}
	}
}

// The administrator's blocked patterns match each simple command after quotes, extra
// spaces and wrappers are removed, not only the raw line.
func TestV14191BlockedCommandsPerSegment(t *testing.T) {
	t.Setenv("WRM_AI_BLOCKED_COMMANDS", "systemctl stop nginx\nreboot*")
	for _, c := range []string{
		"systemctl stop nginx",
		"systemctl  stop   nginx",
		"systemctl stop 'nginx'",
		`systemctl stop ngin\x`,
		"sudo -n systemctl stop nginx",
		"sudo -n -u root systemctl stop nginx",
		"env LANG=C systemctl stop nginx",
		"uptime; systemctl stop nginx",
		"sh -c 'systemctl stop nginx'",
		"timeout 5 reboot now",
		"true && reboot",
	} {
		if b := aiDestructive(c); b == nil || b.Rule != "admin_pattern" {
			t.Errorf("%q not blocked by the administrator's pattern: %+v", c, b)
		}
	}
	for _, c := range []string{"systemctl status nginx", "uptime", "grep reboot /var/log/syslog"} {
		if b := aiDestructive(c); b != nil && b.Rule == "admin_pattern" {
			t.Errorf("%q blocked: %+v", c, b)
		}
	}
}

// Only commands, PowerShell scripts and file contents can be edited in an approval.
func TestV14191ApprovalEditOnlyCommands(t *testing.T) {
	cases := []struct {
		pl   *aiPlanned
		want bool
	}{
		{&aiPlanned{Act: aiAction{Kind: "command", Command: "touch /x"}}, true},
		{&aiPlanned{Act: aiAction{Kind: "powershell", Command: "Restart-Service x"}}, true},
		{&aiPlanned{Act: aiAction{Kind: "write", Path: "/x"}, Write: true}, true},
		{&aiPlanned{Act: aiAction{Kind: "read", Path: "/etc/shadow"}, Display: "read_file /etc/shadow"}, false},
		{&aiPlanned{Act: aiAction{Kind: "write", Path: "/x"}, Transfer: true}, false},
		{&aiPlanned{Act: aiAction{Kind: "command", Command: "addon run a b"}, Host: &aiToolInput{}}, false},
		{&aiPlanned{Act: aiAction{Kind: "command", Command: "x"}, NoEdit: true}, false},
	}
	for i, c := range cases {
		if got := aiPlanEditable(c.pl); got != c.want {
			t.Errorf("case %d: editable %v, want %v", i, got, c.want)
		}
	}
}

// win_files refuses path forms that hide the real file name, and its searches leave out
// files that may hold secrets.
func TestV14191WindowsPaths(t *testing.T) {
	for _, p := range []string{
		`C:\inetpub\wwwroot\web.config::$DATA`,
		`C:\inetpub\wwwroot\web.config:stream`,
		`C:\WINDOW~1\System32\config\SAM`,
		`C:\inetpub\wwwroot\web.config.`,
		`C:\IR\..\Windows\System32\config\SAM`,
		`C:\IR\.\x.log`,
	} {
		if _, err := aiWinPath(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
	for _, p := range []string{`C:\IR`, `C:\IR\logs\app.log`, `C:\`, `D:\data\v1.2\x.txt`} {
		if _, err := aiWinPath(p); err != nil {
			t.Errorf("%q refused: %v", p, err)
		}
	}
	f := psWinReadDenyFilter()
	if !strings.Contains(f, `web\.config$`) || !strings.Contains(f, "-match") {
		t.Fatalf("filter: %s", f)
	}
	s := &aiSession{}
	pl, err := s.planWindows("win_files", aiToolInput{Path: `C:\inetpub`, Grep: "password"})
	if err != nil || !strings.Contains(pl.Script, f) || !strings.Contains(pl.Script, "ReparsePoint") {
		t.Fatalf("search script: %v\n%v", err, pl)
	}
}

// Repository and manifest paths that would leave the application directory are refused.
func TestV14191RepoPaths(t *testing.T) {
	for _, p := range []string{"../etc/passwd", "a/../../b", "/etc/passwd", `a\b`, "a\tb", "a\nb", "./a", "a//b", "a/"} {
		if validRepoRel(p) {
			t.Errorf("%q accepted", p)
		}
		if gitTreePathsOK("demo-api", map[string]string{"ok.txt": "1", p: "2"}) == nil {
			t.Errorf("tree with %q accepted", p)
		}
	}
	if err := gitTreePathsOK("demo-api", map[string]string{"src/main.go": "1", "README.md": "2", ".github/x.yml": "3"}); err != nil {
		t.Fatal(err)
	}
	good := &gitEnvManifest{ID: "d1", Added: []string{"a.txt"}, Changed: []string{"src/b.go"}, Deleted: []string{"c"}, RemovedDirs: []gitEnvDir{{Path: "old", Mode: "755", Owner: "1000:1000"}}}
	if err := gitEnvManifestOK(good); err != nil {
		t.Fatal(err)
	}
	for _, m := range []*gitEnvManifest{
		{ID: "d2", Added: []string{"../../etc/cron.d/x"}},
		{ID: "d3", Changed: []string{"/etc/passwd"}},
		{ID: "d4", Deleted: []string{"a\nD\t/etc/x"}},
		{ID: "d5", RemovedDirs: []gitEnvDir{{Path: "../x"}}},
		{ID: "d6", RemovedDirs: []gitEnvDir{{Path: "x", Mode: "755\nD\t/etc"}}},
	} {
		if gitEnvManifestOK(m) == nil {
			t.Errorf("manifest %s accepted", m.ID)
		}
	}
}

// The AI write refuses a symbolic link swapped in after the check, for an existing file
// and for a new one, and a directory that now leads elsewhere.
func TestV14191WriteRefusesLinks(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	secret := filepath.Join(dir, "secret")
	os.WriteFile(secret, []byte("keep\n"), 0o600)
	run := func(p, hash, content string) (string, error) {
		cmd := exec.Command("sh", "-c", aiWriteScript(p, hash))
		cmd.Stdin = strings.NewReader(content)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// a new file whose name became a (dangling) link
	link := filepath.Join(dir, "new.txt")
	os.Symlink(filepath.Join(dir, "elsewhere"), link)
	if out, err := run(link, "new", "x"); err == nil || !strings.Contains(out, "symbolic link") {
		t.Fatalf("new file over a link: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "elsewhere")); err == nil {
		t.Fatal("written through the dangling link")
	}
	// an existing file replaced by a link
	link2 := filepath.Join(dir, "conf")
	os.Symlink(secret, link2)
	if out, err := run(link2, "abc", "x"); err == nil || !strings.Contains(out, "symbolic link") {
		t.Fatalf("existing file is a link: %v %s", err, out)
	}
	// a directory on the way replaced by a link
	os.Symlink(dir, filepath.Join(dir, "sub"))
	if out, err := run(filepath.Join(dir, "sub", "f.txt"), "new", "x"); err == nil || !strings.Contains(out, "now leads to") {
		t.Fatalf("directory link: %v %s", err, out)
	}
	if b, _ := os.ReadFile(secret); string(b) != "keep\n" {
		t.Fatalf("secret changed: %q", b)
	}
	// a plain new file is written
	if out, err := run(filepath.Join(dir, "plain.txt"), "new", "hello\n"); err != nil || !strings.Contains(out, "Written") {
		t.Fatalf("plain write: %v %s", err, out)
	}
}
