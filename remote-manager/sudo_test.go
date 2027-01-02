package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ─── validators and pure helpers ───────────────────────────

func TestSudoValidators(t *testing.T) {
	for _, m := range []string{"", "current", "specific", "none", "prompt"} {
		if !validSudoMode(m) {
			t.Errorf("validSudoMode(%q) = false, want true", m)
		}
	}
	for _, m := range []string{"Current", "CURRENT", "login", "root", "specific ", " current", "off"} {
		if validSudoMode(m) {
			t.Errorf("validSudoMode(%q) = true, want false", m)
		}
	}
	for _, h := range []string{"", "linux", "darwin", "freebsd", "windows"} {
		if !validSudoOSHint(h) {
			t.Errorf("validSudoOSHint(%q) = false, want true", h)
		}
	}
	for _, h := range []string{"Linux", "LINUX", "mac", "osx", "solaris", "windows "} {
		if validSudoOSHint(h) {
			t.Errorf("validSudoOSHint(%q) = true, want false", h)
		}
	}
	for _, f := range sudoFacilities {
		if !validSudoFacility(f) {
			t.Errorf("validSudoFacility(%q) = false, want true", f)
		}
	}
	if validSudoFacility("") || validSudoFacility("sudo") || validSudoFacility("AI") {
		t.Error("unknown facility accepted")
	}
	// canonical order, de-duplicated, unknown and empty entries dropped
	if got := normalizeSudoFacilities("monitoring,ai,scripts,ai,,bogus,system"); got != "ai,scripts,system,monitoring" {
		t.Errorf("normalizeSudoFacilities = %q, want ai,scripts,system,monitoring", got)
	}
	if normalizeSudoFacilities("bogus,,") != "" {
		t.Error("normalize should drop everything unknown")
	}
	if len(splitCSV("")) != 0 {
		t.Error("splitCSV of empty string should be empty")
	}
	if len(splitCSV("ai,scripts,security")) != 3 {
		t.Error("splitCSV should split on commas")
	}
}

// fakeSudo is a sudo stand-in. Like sudo without a terminal it remembers a
// sign-in per parent process. The file "mode" beside it chooses the behaviour:
// password, nopasswd, partial (a password for -v, none for commands) or
// nomemory (timestamp_timeout=0). "protected.log" beside it stands for a file
// that only root may read.
const fakeSudo = `#!/bin/sh
d='@DIR@'
mode=$(cat "$d/mode")
ticket="$d/ticket.$PPID"
k= s= v=
while :; do case "$1" in -k) k=1; shift;; -S) s=1; shift;; -n) shift;; -v) v=1; shift;; -p) shift 2;; --) shift; break;; *) break;; esac; done
if [ -n "$k" ]; then rm -f "$ticket"; exit 0; fi
ok=
[ -f "$ticket" ] && ok=1
[ "$mode" = nopasswd ] && ok=1
[ "$mode" = partial ] && [ -z "$v" ] && ok=1
if [ -z "$ok" ]; then
  [ -n "$s" ] || { echo "sudo: a password is required" >&2; exit 1; }
  IFS= read -r pw; echo read >> "$d/log"
  [ "$pw" = '@PW@' ] || { echo "Sorry, try again." >&2; exit 1; }
  [ "$mode" = nomemory ] || : > "$ticket"
fi
[ -n "$v" ] && exit 0
echo "run $*" >> "$d/log"
chmod u+r "$d/protected.log" 2>/dev/null
FAKE_ROOT=1 "$@"
rc=$?
chmod u-r "$d/protected.log" 2>/dev/null
exit $rc
`

const fakeSudoPW = "s3cret-pw"

// installFakeSudo puts the fake sudo first on PATH and returns its folder.
func installFakeSudo(t *testing.T, mode string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the scripts are POSIX shell")
	}
	dir := t.TempDir()
	script := strings.NewReplacer("@DIR@", dir, "@PW@", fakeSudoPW).Replace(fakeSudo)
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	setFakeSudo(t, dir, mode)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func setFakeSudo(t *testing.T, dir, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte(mode), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeSudoLog(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	return string(b)
}

// runScript runs a wrapped script the way the server does, with each shell the
// machine has: sh can be dash or bash, and they differ in when they replace
// themselves with the last command.
func runScript(t *testing.T, script, input string, check func(t *testing.T, out, errOut string, err error)) {
	t.Helper()
	for _, shell := range []string{"sh", "dash", "bash"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		cmd := exec.Command(shell, "-c", script)
		cmd.Stdin = strings.NewReader(input)
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		if strings.Contains(out.String(), fakeSudoPW) || strings.Contains(errb.String(), fakeSudoPW) {
			t.Errorf("%s: the password appeared in the output: %q / %q", shell, out.String(), errb.String())
		}
		check(t, out.String(), errb.String(), err)
	}
}

// WRM's own scripts run as root, and never receive the password.
func TestSudoRootScript(t *testing.T) {
	g := &sudoGrant{pw: fakeSudoPW}
	for _, mode := range []string{"password", "nopasswd", "partial"} {
		t.Run(mode, func(t *testing.T) {
			dir := installFakeSudo(t, mode)
			script, line := g.rootScript(`echo "root=$FAKE_ROOT pw=$sudo_pw"; read x; echo "got:$x"; cat`)
			if strings.Contains(script, fakeSudoPW) || line != fakeSudoPW+"\n" {
				t.Fatalf("the password belongs on the input line only: %q %q", script, line)
			}
			runScript(t, script, line+"FIRST\nREST", func(t *testing.T, out, errOut string, err error) {
				if err != nil || out != "root=1 pw=\ngot:FIRST\nREST" {
					t.Errorf("out=%q err=%v stderr=%q", out, err, errOut)
				}
			})
			if left, _ := filepath.Glob(filepath.Join(dir, "ticket.*")); len(left) != 0 {
				t.Errorf("the sign-in should be removed afterwards: %v", left)
			}
		})
	}
	for name, c := range map[string]struct{ mode, pw string }{
		"wrong password": {"password", "not-it"},
		"no memory":      {"nomemory", fakeSudoPW},
	} {
		t.Run(name, func(t *testing.T) {
			installFakeSudo(t, c.mode)
			script, line := (&sudoGrant{pw: c.pw}).rootScript("echo RAN; cat")
			runScript(t, script, line+"INPUT", func(t *testing.T, out, errOut string, err error) {
				if err == nil || out != "" {
					t.Errorf("nothing may run: out=%q err=%v stderr=%q", out, err, errOut)
				}
			})
		})
	}
	// passwordless: the script is left as it is
	if script, line := (&sudoGrant{}).rootScript("echo hi"); script != "echo hi" || line != "" {
		t.Errorf("passwordless: %q %q", script, line)
	}
}

// A command the assistant wrote runs as the login user: only what it puts
// behind sudo runs as root, and nothing in it can read the password.
func TestSudoSignedInScript(t *testing.T) {
	g := &sudoGrant{pw: fakeSudoPW}
	root := `sh -c 'echo "root=$FAKE_ROOT"'`
	cases := []struct{ name, command, want string }{
		{"only the sudo part is root", `echo "root=$FAKE_ROOT"; sudo ` + root + `; echo "root=$FAKE_ROOT"`, "root=\nroot=1\nroot=\n"},
		{"sudo last", `sudo ` + root, "root=1\n"},
		{"command substitution", `x=$(sudo ` + root + `); echo "$x"`, "root=1\n"},
		{"pipeline", `echo hi | sudo cat`, "hi\n"},
		{"subshell", `(cd / && sudo ` + root + `)`, "root=1\n"},
		{"twice", `sudo echo a && sudo -n echo b`, "a\nb\n"},
		{"ends with a comment", `sudo echo c # done`, "c\n"},
		{"the input is empty", `read x; echo "got:$x pw=$sudo_pw"; cat`, "got: pw=\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			installFakeSudo(t, "password")
			script, line := g.signedInScript(c.command)
			runScript(t, script, line, func(t *testing.T, out, errOut string, err error) {
				if err != nil || out != c.want {
					t.Errorf("out=%q want %q err=%v stderr=%q", out, c.want, err, errOut)
				}
			})
		})
	}
	installFakeSudo(t, "password")
	script, line := g.signedInScript(`sh -c 'exit 3'`)
	runScript(t, script, line, func(t *testing.T, out, errOut string, err error) {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 3 {
			t.Errorf("the exit status should survive: %v", err)
		}
	})
}

func TestAiUsesSudo(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"sudo id", true},
		{"sudo -n true", true},
		{"sudo systemctl restart nginx", true},
		{"FOO=bar sudo id", true}, // an assignment is skipped before the command
		{"echo hi", false},
		{"id", false},
		{"echo sudo", false}, // "sudo" as an argument, not a command
		{"systemctl restart nginx", false},
	}
	for _, c := range cases {
		if got := aiUsesSudo(c.cmd); got != c.want {
			t.Errorf("aiUsesSudo(%q) = %v, want %v", c.cmd, got, c.want)
		}
	}
}

func TestSudoPromptScan(t *testing.T) {
	// an undeclared or Windows connection never matches anything
	if sudoPromptScan("", []byte("you cannot perform this operation unless you are root")) {
		t.Error("empty OS hint should match nothing")
	}
	if sudoPromptScan("windows", []byte("you cannot perform this operation unless you are root")) {
		t.Error("windows should match nothing")
	}
	// root-needed errors match any Unix family
	for _, os := range []string{"linux", "darwin", "freebsd"} {
		if !sudoPromptScan(os, []byte("error: you cannot perform this operation unless you are root")) {
			t.Errorf("%s: root-needed error should match", os)
		}
	}
	// the "a password is required" rule matches every Unix family (sudo prints
	// the same "sudo: " prefix on Linux, macOS and FreeBSD)
	if !sudoPromptScan("linux", []byte("sudo: a password is required")) {
		t.Error("linux sudo -n error should match")
	}
	if !sudoPromptScan("freebsd", []byte("sudo: a password is required")) {
		t.Error("freebsd sudo -n error should match")
	}
	// every localized "a password is required" message from sudoers.mo matches
	for _, os := range []string{"linux", "darwin", "freebsd"} {
		for _, text := range sudoPasswordRequiredLocalized {
			if !sudoPromptScan(os, []byte("prefix "+text+" suffix")) {
				t.Errorf("%s: localized sudo -n error %q should match", os, text)
			}
		}
	}
	// a password prompt is never a trigger any more: the terminal does not answer it
	for _, text := range []string{"[sudo] password for leon:", "==== AUTHENTICATING FOR"} {
		if sudoPromptScan("linux", []byte(text)) {
			t.Errorf("%q should not match: the terminal never answers prompts", text)
		}
	}
	// ordinary output matches nothing
	if sudoPromptScan("linux", []byte("hello world, nothing special")) {
		t.Error("ordinary output should not match")
	}
}

func TestSudoPromptScanCarryCoversNeedles(t *testing.T) {
	// the pump keeps sudoScanCarry bytes between reads, so every needle must fit
	// inside that window or a split message could be missed
	for i := range sudoPromptRules {
		n := len(sudoPromptRules[i].needle)
		if n == 0 || n > sudoScanCarry {
			t.Errorf("needle %q has length %d, outside 1..%d", sudoPromptRules[i].text, n, sudoScanCarry)
		}
	}
}

func TestTerminalSudoOS(t *testing.T) {
	calls := 0
	detect := func() (string, string, error) {
		calls++
		return "linux", "LANG=hr_HR.UTF-8", nil
	}
	// Auto is stored as "": the server is asked
	if os, _, err := terminalSudoOS("", detect); err != nil || os != "linux" || calls != 1 {
		t.Errorf("Auto: os=%q calls=%d err=%v, want linux from one detection", os, calls, err)
	}
	// a chosen family is used as it is
	if os, _, err := terminalSudoOS("windows", detect); err != nil || os != "windows" || calls != 1 {
		t.Errorf("chosen: os=%q calls=%d err=%v, want windows without detection", os, calls, err)
	}
}

// A terminal on a connection with the default (Auto) OS family: the localized
// "a password is required" message gives the hint, and a password prompt stays
// unanswered.
func TestSudoTerminalAutoHintAndNoAnswer(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "sudo-terminal", false)
	if _, err := db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, u.userID); err != nil {
		t.Fatal(err)
	}
	connID := u.addConnection("sudo-terminal-host", startTestSSHServer(t))
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "current", Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/ssh?id="+strconv.Itoa(connID)+"&cols=200&rows=24",
		http.Header{"Origin": {srv.URL}, "Cookie": {u.cookie.Name + "=" + u.cookie.Value}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	var text strings.Builder
	waitFor := func(want string) {
		t.Helper()
		ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		for !strings.Contains(text.String(), want) {
			_, msg, err := ws.ReadMessage()
			if err != nil {
				t.Fatalf("waiting for %q: %v; got %q", want, err, text.String())
			}
			text.Write(msg)
		}
	}
	send := func(s string) {
		t.Helper()
		if err := ws.WriteMessage(websocket.BinaryMessage, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	waitFor("$ ")
	send("echo sudo: nužna je lozinka\r")
	waitFor("says a command needs root")

	send("sudo true\r")
	waitFor("[sudo] password for tester: ")
	// nothing may answer the prompt: the server would print "password accepted"
	ws.SetReadDeadline(time.Now().Add(time.Second))
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			break
		}
		text.Write(msg)
	}
	if strings.Contains(text.String(), "password accepted") {
		t.Errorf("WRM answered a password prompt: %q", text.String())
	}
}

func TestParseSudoDetect(t *testing.T) {
	cases := []struct {
		name   string
		out    string
		os     string
		locale string
	}{
		{"linux hr", "Linux\nLANG=hr_HR.UTF-8 LC_ALL= LC_MESSAGES=\n", "linux", "LANG=hr_HR.UTF-8 LC_ALL= LC_MESSAGES="},
		{"darwin", "Darwin\nLANG=en_US.UTF-8 LC_ALL= LC_MESSAGES=\n", "darwin", "LANG=en_US.UTF-8 LC_ALL= LC_MESSAGES="},
		{"freebsd", "FreeBSD\nLANG= LC_ALL= LC_MESSAGES=C.UTF-8\n", "freebsd", "LANG= LC_ALL= LC_MESSAGES=C.UTF-8"},
		{"unknown", "OpenBSD\nLANG=\n", "", "LANG="},
		{"empty", "", "", ""},
		{"windows-like", "MINGW64_NT-10.0\nLANG=\n", "", "LANG="},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os, locale := parseSudoDetect(c.out)
			if os != c.os || locale != c.locale {
				t.Fatalf("parseSudoDetect(%q) = (%q, %q), want (%q, %q)", c.out, os, locale, c.os, c.locale)
			}
		})
	}
}

// ─── storage ───────────────────────────────────────────────

func TestSudoConfigStorage(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "sudo-storage", false)
	connID := u.addConnection("sudo-storage-host", "example.com")

	if _, err := loadSudoConfig(connID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a connection without sudo settings should give ErrNoRows, got %v", err)
	}

	enc := encryptValue("sekret")
	s := &connectionSudo{ConnID: connID, Enabled: true, Mode: "specific", PasswordEnc: enc, Facilities: "ai,scripts", OSHint: "linux"}
	if err := saveSudoConfig(db, s); err != nil {
		t.Fatal(err)
	}
	got, err := loadSudoConfig(connID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Mode != "specific" || decryptValue(got.PasswordEnc) != "sekret" || got.Facilities != "ai,scripts" || got.OSHint != "linux" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if !sudoHasPassword(got) {
		t.Error("sudoHasPassword should be true for a stored specific password")
	}

	// saving again replaces the row (upsert)
	s2 := &connectionSudo{ConnID: connID, Enabled: false, Mode: "", Facilities: "", OSHint: ""}
	if err := saveSudoConfig(db, s2); err != nil {
		t.Fatal(err)
	}
	got2, err := loadSudoConfig(connID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Enabled || got2.PasswordEnc != "" || got2.Mode != "" {
		t.Errorf("upsert did not replace the settings: %+v", got2)
	}

	// an explicit delete removes the row
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "current", Facilities: "ai"}); err != nil {
		t.Fatal(err)
	}
	deleteSudoConfig(connID)
	if _, err := loadSudoConfig(connID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleteSudoConfig did not remove the row: %v", err)
	}

	// deleting the connection cascades to its sudo settings
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "current", Facilities: "ai"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM connections WHERE id=?`, connID); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSudoConfig(connID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("ON DELETE CASCADE did not remove the sudo settings: %v", err)
	}
}

// ─── permission ────────────────────────────────────────────

func TestSudoUserMaySudo(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()

	admin := newTestUser(t, srv, "sudo-may-admin", true)
	if !userMaySudo(admin.userID) {
		t.Error("an administrator should always have sudo access")
	}
	plain := newTestUser(t, srv, "sudo-may-plain", false)
	if userMaySudo(plain.userID) {
		t.Error("a plain account should not have sudo access")
	}
	if _, err := db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, plain.userID); err != nil {
		t.Fatal(err)
	}
	if !userMaySudo(plain.userID) {
		t.Error("an account with sudo_access should have sudo access")
	}
	if userMaySudo(0) || userMaySudo(999999) {
		t.Error("an unknown or zero user should not have sudo access")
	}
}

// ─── who gets the password ─────────────────────────────────

// sudoEnv is an owner with sudo access and a connection to a host that runs
// commands, with the fake sudo in front of them.
type sudoEnv struct {
	srv   *httptest.Server
	owner *testClient
	host  *fakeHost
	conn  int
	dir   string // of the fake sudo
}

func newSudoEnv(t *testing.T, name, mode, facilities string) *sudoEnv {
	t.Helper()
	e := &sudoEnv{srv: newTestServer(t), dir: installFakeSudo(t, "password")}
	e.host = startFakeHost(t, testSSHUser, testSSHPass)
	e.owner = newTestUser(t, e.srv, name, false)
	if _, err := db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, e.owner.userID); err != nil {
		t.Fatal(err)
	}
	e.conn = e.owner.addConnection(name+"-host", e.host.addr)
	e.save(t, mode, facilities, fakeSudoPW)
	return e
}

func (e *sudoEnv) save(t *testing.T, mode, facilities, pw string) {
	t.Helper()
	s := &connectionSudo{ConnID: e.conn, Enabled: true, Mode: mode, Facilities: facilities}
	if mode == "specific" {
		s.PasswordEnc = encryptValue(pw)
	}
	if err := storeSudoConfig(s); err != nil {
		t.Fatal(err)
	}
}

func TestSudoFor(t *testing.T) {
	e := newSudoEnv(t, "sudo-for", "specific", "scripts")
	grant := func(facility string) *sudoGrant { return sudoFor(nil, e.owner.userID, e.conn, facility) }

	if g := grant("scripts"); g == nil || g.pw != fakeSudoPW {
		t.Fatalf("specific mode should give the stored password: %+v", g)
	}
	if grant("ai") != nil {
		t.Error("a facility that is not allowed should give nothing")
	}
	if g := grant(sudoFiles); g == nil {
		t.Error("the file manager needs no facility")
	}
	e.save(t, "current", "scripts", "")
	if g := grant("scripts"); g == nil || g.pw != testSSHPass {
		t.Errorf("current mode should give the login password: %+v", g)
	}
	e.save(t, "none", "scripts", "")
	if g := grant("scripts"); g == nil || g.pw != "" {
		t.Errorf("none mode should give a grant without a password: %+v", g)
	}
	e.save(t, "prompt", "", "")
	if grant(sudoFiles) != nil {
		t.Error("prompt mode stores nothing to use")
	}

	// a share member with sudo access never gets the owner's password
	e.save(t, "specific", "scripts", fakeSudoPW)
	member := newTestUser(t, e.srv, "sudo-for-member", false)
	db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, member.userID)
	share := mustShare(t, e.owner.userID, "members", RoleOperator, "")
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, member.userID, RoleOperator)
	if sudoFor(nil, member.userID, e.conn, "scripts") != nil || sudoFor(nil, member.userID, e.conn, sudoFiles) != nil {
		t.Error("a share must never use the owner's password")
	}
	admin := newTestUser(t, e.srv, "sudo-for-admin", true)
	if sudoFor(nil, admin.userID, e.conn, "scripts") != nil {
		t.Error("an administrator does not use another owner's password")
	}

	// the administrators' switch
	setSetting("sudo_enabled", "0")
	defer setSetting("sudo_enabled", "1")
	if grant("scripts") != nil || userMaySudo(e.owner.userID) {
		t.Error("switched off, nobody may use sudo")
	}
	if code := e.owner.jsonDo("GET", "/api/connections/"+strconv.Itoa(e.conn)+"/sudo", nil, nil); code != 403 {
		t.Errorf("switched off: GET %d, want 403", code)
	}
	setSetting("sudo_enabled", "1")

	// without the permission
	db.Exec(`UPDATE users SET sudo_access=0 WHERE id=?`, e.owner.userID)
	if grant("scripts") != nil {
		t.Error("a user without sudo access should get nothing")
	}
}

// A changed destination removes the stored password, however it changed.
func TestSudoDroppedWhenDestinationChanges(t *testing.T) {
	changes := map[string]func(e *sudoEnv){
		"host":  func(e *sudoEnv) { db.Exec(`UPDATE connections SET host='other.example.com' WHERE id=?`, e.conn) },
		"port":  func(e *sudoEnv) { db.Exec(`UPDATE connections SET host='127.0.0.1:1' WHERE id=?`, e.conn) },
		"login": func(e *sudoEnv) { db.Exec(`UPDATE connections SET username='someone-else' WHERE id=?`, e.conn) },
		"route": func(e *sudoEnv) {
			jump := e.owner.addConnection("sudo-drop-jump", "jump.example.com")
			db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jump, e.conn)
		},
	}
	n := 0
	for name, change := range changes {
		n++
		t.Run(name, func(t *testing.T) {
			e := newSudoEnv(t, "sudo-drop-"+strconv.Itoa(n), "specific", "scripts")
			change(e)
			if sudoFor(nil, e.owner.userID, e.conn, "scripts") != nil {
				t.Error("the password must not follow the connection")
			}
			if _, err := loadSudoConfig(e.conn); !errors.Is(err, sql.ErrNoRows) {
				t.Errorf("the stored password should be removed: %v", err)
			}
		})
	}
	// the jump host itself moves
	e := newSudoEnv(t, "sudo-drop-via", "specific", "scripts")
	jump := e.owner.addConnection("sudo-via-jump", "jump.example.com")
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jump, e.conn)
	e.save(t, "specific", "scripts", fakeSudoPW)
	if sudoFor(nil, e.owner.userID, e.conn, "scripts") == nil {
		t.Fatal("saved with the jump host, the password is usable")
	}
	db.Exec(`UPDATE connections SET host='elsewhere.example.com' WHERE id=?`, jump)
	sudoRecheck(nil, e.owner.userID, e.owner.userID)
	if _, err := loadSudoConfig(e.conn); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a moved jump host should remove the password: %v", err)
	}
}

// sudo checks the password on its own, and a refused one is not tried again.
func TestSudoWrongPasswordBlocks(t *testing.T) {
	e := newSudoEnv(t, "sudo-block", "specific", "scripts")
	e.save(t, "specific", "scripts", "wrong-one")
	c, err := loadConnectionRaw(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	first, second := sudoFor(nil, e.owner.userID, e.conn, "scripts"), sudoFor(nil, e.owner.userID, e.conn, "scripts")
	if first.check(cl) || second.check(cl) {
		t.Error("a wrong password must not pass")
	}
	if got := strings.Count(fakeSudoLog(e.dir), "read"); got != 1 {
		t.Errorf("sudo was asked %d times, want 1", got)
	}
	if sudoFor(nil, e.owner.userID, e.conn, "scripts") != nil {
		t.Error("the settings should be blocked")
	}
	var view struct {
		Blocked bool `json:"blocked"`
	}
	if code := e.owner.jsonDo("GET", "/api/connections/"+strconv.Itoa(e.conn)+"/sudo", nil, &view); code != 200 || !view.Blocked {
		t.Errorf("the owner should see the block: %d %+v", code, view)
	}
	e.save(t, "specific", "scripts", fakeSudoPW) // saving again allows the next try
	if !sudoFor(nil, e.owner.userID, e.conn, "scripts").check(cl) {
		t.Error("the right password should pass")
	}
}

// Reading scripts use root only for the file the login user cannot read.
func TestSudoHelpersReadOnlyWhatNeedsRoot(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	e := newSudoEnv(t, "sudo-helpers", "specific", "monitoring")
	open, protected := filepath.Join(e.dir, "open.log"), filepath.Join(e.dir, "protected.log")
	for _, p := range []string{open, protected} {
		if err := os.WriteFile(p, []byte("ERROR one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Chmod(protected, 0o200)
	c, err := loadConnectionRaw(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	input := "0\tF\t" + open + "\tERROR\n0\tF\t" + protected + "\tERROR\n"
	watch := func(g *sudoGrant) []monitorLogWatchResult {
		out, err := monitorSSHScript(context.Background(), cl, g, monitorLogWatchScript, input)
		if err != nil || strings.Contains(out, fakeSudoPW) {
			t.Fatalf("%v %q", err, out)
		}
		return parseMonitorLogWatch(out, 2)
	}
	got := watch(nil)
	if got[0].Count != 1 || !got[1].Missing {
		t.Errorf("without sudo the protected file stays unread: %+v", got)
	}
	got = watch(sudoFor(nil, e.owner.userID, e.conn, "monitoring"))
	if got[0].Count != 1 || got[1].Count != 1 {
		t.Errorf("with sudo both are read: %+v", got)
	}
	log := fakeSudoLog(e.dir)
	if !strings.Contains(log, protected) || strings.Contains(log, open) {
		t.Errorf("only the protected file may be read as root:\n%s", log)
	}
}

// The file manager: a typed password works for everybody, as before; the stored
// one serves the owner only.
func TestSudoChmod(t *testing.T) {
	e := newSudoEnv(t, "sudo-chmod", "specific", "ai")
	file := filepath.Join(e.host.home, "demo.sh")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	url := "/api/remote/chmod?id=" + strconv.Itoa(e.conn)
	mode := func() os.FileMode {
		st, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	if code := e.owner.jsonDo("POST", url, map[string]interface{}{"path": file, "mode": "640", "sudo": true}, nil); code != 200 || mode() != 0o640 {
		t.Fatalf("stored password: %d %o\n%s", code, mode(), fakeSudoLog(e.dir))
	}
	db.Exec(`UPDATE users SET sudo_access=0 WHERE id=?`, e.owner.userID)
	var refused map[string]interface{}
	if code := e.owner.jsonDo("POST", url, map[string]interface{}{"path": file, "mode": "600", "sudo": true, "sudo_password": fakeSudoPW}, &refused); code != 200 || mode() != 0o600 {
		t.Fatalf("a typed password needs no permission: %d %o %v", code, mode(), refused)
	}
}

func TestSudoApprovalNotice(t *testing.T) {
	e := newSudoEnv(t, "sudo-notice", "specific", "ai")
	c, err := loadConnectionRaw(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	s := &aiSession{UserID: e.owner.userID, ConnID: e.conn, conn: c}
	if got := s.aiSudoNotice("sudo systemctl restart demo"); !strings.Contains(got, "Runs as root") || !strings.Contains(got, "stored password") {
		t.Errorf("notice = %q", got)
	}
	if got := s.aiSudoNotice("echo sudo"); got != "" {
		t.Errorf("no sudo, no notice: %q", got)
	}
}

// An export without secrets carries no password, so the import stores the
// setting switched off.
func TestSudoImportWithoutPassword(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "sudo-import", true)
	var res map[string]interface{}
	code := u.jsonDo("POST", "/api/config/import", map[string]interface{}{"connections": []map[string]interface{}{{
		"id": 1, "name": "sudo-imported", "protocol": "SSH", "host": "demo.example.com", "username": "demo", "auth_method": "PASSWORD",
		"sudo": map[string]interface{}{"enabled": true, "mode": "specific", "facilities": "ai"},
	}}}, &res)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	var enabled int
	if err := db.QueryRow(`SELECT s.enabled FROM connection_sudo s JOIN connections c ON c.id=s.conn_id WHERE c.name='sudo-imported'`).Scan(&enabled); err != nil || enabled != 0 {
		t.Errorf("enabled=%d err=%v, want a switched-off setting", enabled, err)
	}
}

// ─── the HTTP handler ──────────────────────────────────────

type sudoHandlerView struct {
	Enabled     bool     `json:"enabled"`
	Mode        string   `json:"mode"`
	Facilities  []string `json:"facilities"`
	OSHint      string   `json:"os_hint"`
	HasPassword bool     `json:"has_password"`
}

func TestSudoHandler(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	// step-up must not interfere with these checks; restore whatever was set
	oldStepUp := getSetting("require_step_up")
	setSetting("require_step_up", "0")
	defer setSetting("require_step_up", oldStepUp)

	// a user without sudo access is refused even on a connection they own
	plain := newTestUser(t, srv, "sudo-h-plain", false)
	plainConn := plain.addConnection("sudo-h-plain-host", "example.com")
	pbase := "/api/connections/" + strconv.Itoa(plainConn) + "/sudo"
	var view sudoHandlerView
	if code := plain.jsonDo("GET", pbase, nil, &view); code != 403 {
		t.Errorf("GET sudo without access: %d, want 403", code)
	}
	if code := plain.jsonDo("POST", pbase, map[string]interface{}{"enabled": true, "mode": "current", "facilities": []string{"ai"}}, nil); code != 403 {
		t.Errorf("POST sudo without access: %d, want 403", code)
	}

	// an administrator has access implicitly
	admin := newTestUser(t, srv, "sudo-h-admin", true)
	connID := admin.addConnection("sudo-h-admin-host", "example.com")
	base := "/api/connections/" + strconv.Itoa(connID) + "/sudo"

	// GET with no settings → an empty view
	var v sudoHandlerView
	if code := admin.jsonDo("GET", base, nil, &v); code != 200 {
		t.Fatalf("GET sudo: %d", code)
	}
	if v.Enabled || v.Mode != "" || len(v.Facilities) != 0 || v.HasPassword {
		t.Errorf("empty settings GET: %+v", v)
	}

	// validation errors
	bad := []struct {
		body map[string]interface{}
		want string
	}{
		{map[string]interface{}{"enabled": true, "mode": "bogus", "facilities": []string{"ai"}}, "mode"},
		{map[string]interface{}{"enabled": true, "mode": "current", "facilities": []string{"ai"}, "os_hint": "solaris"}, "os"},
		{map[string]interface{}{"enabled": true, "mode": "current", "facilities": []string{}}, "facility"},
		{map[string]interface{}{"enabled": true, "mode": "", "facilities": []string{"ai"}}, "mode"},
		{map[string]interface{}{"enabled": true, "mode": "specific", "facilities": []string{"ai"}}, "password"},
	}
	for _, c := range bad {
		if code := admin.jsonDo("POST", base, c.body, nil); code != 400 {
			t.Errorf("POST %+v → %d, want 400", c.body, code)
		}
	}

	// current mode on a connection that has a login password
	if code := admin.jsonDo("POST", base, map[string]interface{}{"enabled": true, "mode": "current", "facilities": []string{"ai", "scripts"}}, nil); code != 200 {
		t.Fatalf("POST current mode: %d", code)
	}
	var saved sudoHandlerView
	if code := admin.jsonDo("GET", base, nil, &saved); code != 200 {
		t.Fatalf("GET after save: %d", code)
	}
	if !saved.Enabled || saved.Mode != "current" || len(saved.Facilities) != 2 || saved.HasPassword {
		t.Errorf("saved current settings: %+v", saved)
	}

	// current mode on a connection without a login password is refused
	noPW, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, user_id)
		VALUES (?,?,?,?,?,?,?)`, "sudo-h-nopw", "SSH", "example.com", testSSHUser, "PASSWORD", "", admin.userID)
	if err != nil {
		t.Fatal(err)
	}
	noPWID, _ := noPW.LastInsertId()
	nbase := "/api/connections/" + strconv.Itoa(int(noPWID)) + "/sudo"
	if code := admin.jsonDo("POST", nbase, map[string]interface{}{"enabled": true, "mode": "current", "facilities": []string{"ai"}}, nil); code != 400 {
		t.Errorf("current mode without a login password: %d, want 400", code)
	}

	// specific mode stores the password; an empty follow-up keeps the stored one
	if code := admin.jsonDo("POST", base, map[string]interface{}{"enabled": true, "mode": "specific", "password": "leak-check", "facilities": []string{"ai"}}, nil); code != 200 {
		t.Fatalf("POST specific mode: %d", code)
	}
	var specific sudoHandlerView
	if code := admin.jsonDo("GET", base, nil, &specific); code != 200 {
		t.Fatalf("GET after specific save: %d", code)
	}
	if !specific.Enabled || specific.Mode != "specific" || !specific.HasPassword {
		t.Errorf("saved specific settings: %+v", specific)
	}
	// the stored password must never reach the browser
	resp := admin.do("GET", base, nil, "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), "leak-check") {
		t.Error("GET sudo leaked the specific password")
	}
	// an empty password keeps the stored one instead of failing
	if code := admin.jsonDo("POST", base, map[string]interface{}{"enabled": true, "mode": "specific", "password": "", "facilities": []string{"ai", "monitoring"}}, nil); code != 200 {
		t.Errorf("specific mode with an empty password should keep the stored one: %d", code)
	}
	var kept sudoHandlerView
	admin.jsonDo("GET", base, nil, &kept)
	if !kept.HasPassword || len(kept.Facilities) != 2 {
		t.Errorf("keeping the stored password should keep has_password and the new facilities: %+v", kept)
	}

	// disabling clears the settings
	if code := admin.jsonDo("POST", base, map[string]interface{}{"enabled": false}, nil); code != 200 {
		t.Fatalf("POST disable: %d", code)
	}
	var off sudoHandlerView
	admin.jsonDo("GET", base, nil, &off)
	if off.Enabled || off.Mode != "" || off.HasPassword || len(off.Facilities) != 0 {
		t.Errorf("disabled settings should be cleared: %+v", off)
	}
}

// ─── through the API ───────────────────────────────────────

func sudoAuditCount(connID int, action string) (n int) {
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND details LIKE ?`, action, `%"id":`+strconv.Itoa(connID)+`%`).Scan(&n)
	return n
}

// Saving a connection that now leads elsewhere removes the password at once,
// and so does saving the jump host it goes through.
func TestSudoDroppedByConnectionEdit(t *testing.T) {
	keepRoleSettings(t)
	setSetting("require_step_up", "0")
	e := newSudoEnv(t, "sudo-edit", "specific", "scripts")
	url := "/api/connections/" + strconv.Itoa(e.conn)
	body := map[string]interface{}{"name": "sudo-edit-renamed", "protocol": "SSH", "host": e.host.addr,
		"username": testSSHUser, "auth_method": "PASSWORD"}
	if code := e.owner.jsonDo("PUT", url, body, nil); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	if _, err := loadSudoConfig(e.conn); err != nil {
		t.Fatalf("a new name keeps the password: %v", err)
	}
	body["username"] = "someone-else"
	if code := e.owner.jsonDo("PUT", url, body, nil); code != 200 {
		t.Fatalf("new login: %d", code)
	}
	if _, err := loadSudoConfig(e.conn); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a new login removes the password: %v", err)
	}
	if sudoAuditCount(e.conn, "connection.sudo_dropped") != 1 {
		t.Error("the removal should be audited")
	}
}

// The settings route stores Prompt without a facility or a password, and every
// use of a stored password is audited without it.
func TestSudoPromptModeAndAudit(t *testing.T) {
	keepRoleSettings(t)
	setSetting("require_step_up", "0")
	e := newSudoEnv(t, "sudo-prompt", "specific", "scripts")
	url := "/api/connections/" + strconv.Itoa(e.conn) + "/sudo"
	c, err := loadConnectionRaw(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if !sudoFor(nil, e.owner.userID, e.conn, "scripts").check(cl) {
		t.Fatal("the stored password should pass")
	}
	if sudoAuditCount(e.conn, "connection.sudo_used") != 1 {
		t.Error("a use should be audited")
	}
	var leaked int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE details LIKE ?`, "%"+fakeSudoPW+"%").Scan(&leaked)
	if leaked != 0 {
		t.Error("the audit log holds the password")
	}
	var view struct {
		Mode        string `json:"mode"`
		HasPassword bool   `json:"has_password"`
	}
	if code := e.owner.jsonDo("POST", url, map[string]interface{}{"enabled": true, "mode": "prompt", "password": "ignored-here"}, &view); code != 200 || view.Mode != "prompt" || view.HasPassword {
		t.Fatalf("save prompt: %d %+v", code, view)
	}
	s, err := loadSudoConfig(e.conn)
	if err != nil || s.PasswordEnc != "" {
		t.Errorf("prompt stores no password: %+v %v", s, err)
	}
}

// Where just-in-time access covers the connection, the password waits for the grant.
func TestSudoNeedsJITGrant(t *testing.T) {
	keepJIT(t)
	e := newSudoEnv(t, "sudo-jit", "specific", "scripts")
	if sudoFor(nil, e.owner.userID, e.conn, "scripts") == nil {
		t.Fatal("without a rule the password is usable")
	}
	setSetting("require_step_up", "0")
	setSetting("jit_enabled", "1")
	admin := newTestUser(t, e.srv, "sudo-jit-admin", true)
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconv.Itoa(e.conn)})
	if sudoFor(nil, e.owner.userID, e.conn, "scripts") != nil {
		t.Error("a protected connection needs its grant")
	}
}
