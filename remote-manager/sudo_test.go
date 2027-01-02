package main

import (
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
	for _, m := range []string{"", "current", "specific", "none"} {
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

func TestSudoWrapAndStdin(t *testing.T) {
	// no password → the script is passed through untouched
	script, stdin := sudoWrapScript("echo hi", "")
	if script != "echo hi" || stdin != "" {
		t.Errorf("sudoWrapScript with empty pw should pass through, got %q / %q", script, stdin)
	}
	// a password wraps the script; the password is the first stdin line and
	// never part of the script text
	script, stdin = sudoWrapScript("echo hi", "s3cret-pw")
	if !strings.HasPrefix(script, "sh -c ") {
		t.Errorf("wrapped script should run through sh -c: %q", script)
	}
	if strings.Contains(script, "s3cret-pw") {
		t.Errorf("the password leaked into the script text: %q", script)
	}
	if stdin != "s3cret-pw\n" {
		t.Errorf("stdin = %q, want the password on its own line", stdin)
	}
	if got := sudoStdin("pw", "input"); got != "pw\ninput" {
		t.Errorf("sudoStdin = %q, want pw\\ninput", got)
	}
	if got := sudoStdin("", "input"); got != "input" {
		t.Errorf("sudoStdin with empty pw should pass through, got %q", got)
	}
}

// fakeSudo is a sudo stand-in for the wrapper test. Mode "nopasswd" behaves like
// NOPASSWD sudo (no password asked, sudo -n -v succeeds); mode "password" asks
// for the password on standard input (sudo -S) and checks it against FAKE_SUDO_PW.
const fakeSudo = `#!/bin/sh
if [ "$1" = "-n" ] && [ "$2" = "-v" ]; then
  [ "$FAKE_SUDO_MODE" = "nopasswd" ] && exit 0
  echo "sudo: a password is required" >&2; exit 1
fi
if [ "$1" = "-n" ]; then
  shift
  [ "$FAKE_SUDO_MODE" = "nopasswd" ] || { echo "sudo: a password is required" >&2; exit 1; }
  exec "$@"
fi
if [ "$1" = "-S" ]; then
  shift 3
  IFS= read -r pw
  [ "$pw" = "$FAKE_SUDO_PW" ] || { echo "sorry, try again" >&2; exit 1; }
  exec "$@"
fi
exit 1
`

// TestSudoWrapRuns runs the real wrapper under sh against the fake sudo, in
// both sudo modes. The password must never reach the script's standard input
// or output, even when the script tries to read or print it.
func TestSudoWrapRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper is POSIX shell")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on this machine")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(fakeSudo), 0o755); err != nil {
		t.Fatal(err)
	}
	const secret = "s3cret-pw"
	cases := []struct {
		name, mode, script, input string
		want                      string // expected output when the script runs
	}{
		{"nopasswd runs the script", "nopasswd", "cat", "INPUT", "INPUT"},
		{"password reaches sudo only", "password", "cat", "INPUT", "INPUT"},
		{"nopasswd: script never reads the password", "nopasswd", "read x; echo \"got:$x\"", "INPUT\n", "got:INPUT\n"},
		{"password: script never reads the password", "password", "read x; echo \"got:$x\"", "INPUT\n", "got:INPUT\n"},
		{"a prompt printed by the script gets no password", "nopasswd",
			"echo '[sudo] password for leon:'; read x; echo \"got:$x\"", "INPUT\n", "[sudo] password for leon:\ngot:INPUT\n"},
		{"the script cannot print the shell variable", "password", "echo \"v=$sudo_pw\"; cat", "INPUT", "v=\nINPUT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wrapped, pwLine := sudoWrapScript(c.script, secret)
			cmd := exec.Command("sh", "-c", wrapped)
			cmd.Stdin = strings.NewReader(sudoStdin(secret, c.input))
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_SUDO_MODE="+c.mode, "FAKE_SUDO_PW="+secret)
			var out, errb strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &errb
			if err := cmd.Run(); err != nil {
				t.Fatalf("run: %v (stderr %q)", err, errb.String())
			}
			if out.String() != c.want {
				t.Errorf("output = %q, want %q", out.String(), c.want)
			}
			if strings.Contains(out.String(), secret) || strings.Contains(errb.String(), secret) {
				t.Errorf("the password appeared in the output: %q / %q", out.String(), errb.String())
			}
			if pwLine != secret+"\n" {
				t.Errorf("unexpected password line %q", pwLine)
			}
		})
	}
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

// ─── resolution ────────────────────────────────────────────

func TestSudoForRequest(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "sudo-forreq", false)
	if _, err := db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, u.userID); err != nil {
		t.Fatal(err)
	}
	connID := u.addConnection("sudo-forreq-host", "example.com") // login password is testSSHPass

	// no settings → nothing
	if cfg, pw := sudoForRequest(u.userID, connID, "ai"); cfg != nil || pw != "" {
		t.Error("a connection without sudo settings should give nothing")
	}
	// the facility is not allowed → nothing
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "current", Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := sudoForRequest(u.userID, connID, "ai"); cfg != nil {
		t.Error("a facility that is not allowed should give nothing")
	}
	// allowed, current mode → the connection's login password
	if cfg, pw := sudoForRequest(u.userID, connID, "scripts"); cfg == nil || pw != testSSHPass {
		t.Errorf("current mode should resolve to the login password, got cfg=%v pw=%q", cfg, pw)
	}
	// specific mode → the stored password
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "specific", PasswordEnc: encryptValue("spw"), Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	if _, pw := sudoForRequest(u.userID, connID, "scripts"); pw != "spw" {
		t.Errorf("specific mode should resolve to the stored password, got %q", pw)
	}
	// none mode → the settings but no password
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "none", Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	cfg2, pw2 := sudoForRequest(u.userID, connID, "scripts")
	if cfg2 == nil || pw2 != "" {
		t.Errorf("none mode should give the settings with an empty password, got cfg=%v pw=%q", cfg2, pw2)
	}
	// disabled → nothing
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: false, Mode: "current", Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := sudoForRequest(u.userID, connID, "scripts"); cfg != nil {
		t.Error("a disabled setting should give nothing")
	}
	// a user without sudo access gets nothing even when settings exist
	plain := newTestUser(t, srv, "sudo-forreq-plain", false)
	plainConn := plain.addConnection("sudo-forreq-plain-host", "example.com")
	if err := saveSudoConfig(db, &connectionSudo{ConnID: plainConn, Enabled: true, Mode: "current", Facilities: "scripts"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := sudoForRequest(plain.userID, plainConn, "scripts"); cfg != nil {
		t.Error("a user without sudo access should get nothing")
	}
}

func TestSudoForBackground(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	owner := newTestUser(t, srv, "sudo-bg-owner", false)
	if _, err := db.Exec(`UPDATE users SET sudo_access=1 WHERE id=?`, owner.userID); err != nil {
		t.Fatal(err)
	}
	connID := owner.addConnection("sudo-bg-host", "example.com")
	if err := saveSudoConfig(db, &connectionSudo{ConnID: connID, Enabled: true, Mode: "current", Facilities: "monitoring"}); err != nil {
		t.Fatal(err)
	}
	// the owner has sudo access → the poller can use it
	if cfg, pw := sudoForBackground(connID, "monitoring"); cfg == nil || pw != testSSHPass {
		t.Errorf("background flow for an owner with sudo access should resolve, got cfg=%v pw=%q", cfg, pw)
	}
	// the facility is not allowed → nothing
	if cfg, _ := sudoForBackground(connID, "ai"); cfg != nil {
		t.Error("a facility that is not allowed should give nothing")
	}
	// an owner without sudo access → nothing
	other := newTestUser(t, srv, "sudo-bg-other", false)
	otherConn := other.addConnection("sudo-bg-other-host", "example.com")
	if err := saveSudoConfig(db, &connectionSudo{ConnID: otherConn, Enabled: true, Mode: "current", Facilities: "monitoring"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := sudoForBackground(otherConn, "monitoring"); cfg != nil {
		t.Error("a background flow for an owner without sudo access should give nothing")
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
