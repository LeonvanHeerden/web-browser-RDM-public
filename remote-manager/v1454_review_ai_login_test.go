package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// reviewShells are the login shells of this computer; sh and bash are on every Linux.
func reviewShells(t *testing.T) map[string][]string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	out := map[string][]string{}
	for _, n := range []string{"sh", "bash", "dash", "zsh", "ksh", "mksh", "fish", "tcsh", "csh"} {
		if p, err := exec.LookPath(n); err == nil {
			out[n] = []string{p, "-c"}
		}
	}
	return out
}

func reviewRun(t *testing.T, shell []string, dir, line string) string {
	t.Helper()
	c := exec.Command(shell[0], append(append([]string{}, shell[1:]...), line)...)
	c.Dir = dir
	c.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8", "LD_LIBRARY_PATH=" + os.Getenv("LD_LIBRARY_PATH")}
	out, _ := c.CombinedOutput()
	return string(out)
}

// A line that WRM checked does the same in every login shell: it is sent to /bin/sh in a form
// that none of them reads in its own way.
func TestV1454ReviewLoginShells(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".docker"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".docker", "config.json"), []byte("SECRET\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`echo 'a\' 'b; touch RAN_FISH #'`,
		`echo "a\"; touch RAN_CSH; echo '"\'`,
		`cd ~/.docker && cat $=PWD/config.json`,
		`cd ~/.docker && cat $~PWD/config.json`,
		`cat ~/.dock{er}/config.json`,
		`echo 'x & touch RAN_CMD & rem '`,
		"echo 'two\nlines!' \"it's\" 100% \\\\ \\0101 `true` ~ é ’ \t end",
		`printf '%s|' "a  b" '!x' "!!" -n; echo $((1+2)) "$HOME"`,
		`ls /nonexistent-wrm &>/dev/null && echo yes || echo no`,
		`ls /nonexistent-wrm |& wc -l`,
		`cat <<'X'
here $doc \n
X`,
	}
	safe := regexp.MustCompile(`^exec /bin/sh -c 'eval "\$\(printf %b "\$1"\)"' sh '[A-Za-z0-9 ./_:=,@+\\-]*'$`)
	for _, l := range lines {
		sent := shCommand(shPlain(l))
		if !safe.MatchString(sent) || strings.Contains(strings.ReplaceAll(sent, `\0`, ""), `\`) {
			t.Fatalf("not safe for every shell: %s", sent)
		}
		want := reviewRun(t, []string{"/bin/sh", "-c"}, dir, shPlain(l))
		if strings.Contains(want, "SECRET") {
			t.Fatalf("sh itself prints the file: %s", l)
		}
		for name, sh := range reviewShells(t) {
			if got := reviewRun(t, sh, dir, sent); strings.TrimPrefix(got, name) != want && !strings.Contains(want, "not found") {
				t.Errorf("%s: %s\n got %q\nwant %q", name, l, got, want)
			}
			if got := reviewRun(t, sh, dir, "printf '%s' "+shellQuote(l)); got != l && !strings.Contains(l, "\n") {
				t.Errorf("%s: shellQuote(%q) gives %q", name, l, got)
			}
		}
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "RAN*")); len(m) > 0 {
		t.Fatalf("a hidden command ran: %v", m)
	}
}

// &> and |& are written for plain sh: there "a &>file" would start a in the background.
func TestV1454ReviewPlainShell(t *testing.T) {
	for in, want := range map[string]string{
		"ls -la":                       "ls -la",
		"command -v x &>/dev/null":     "command -v x  >/dev/null 2>&1",
		"a &> /dev/null && b |& c":     "a  > /dev/null 2>&1 && b  2>&1 | c",
		"a &>>x|& b":                   "a  >>x 2>&1 2>&1 | b",
		"echo '&>x' \"|& \" \\&\\>x a": "echo '&>x' \"|& \" \\&\\>x a",
		"echo é &>/dev/null; b":        "echo é  >/dev/null 2>&1; b",
		"a 2>&1 | b":                   "a 2>&1 | b",
	} {
		if got := shPlain(in); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}

// A server without /bin/sh: nothing is read-only there, and only a person or "*" lets a command run.
func TestV1454ReviewNoShell(t *testing.T) {
	now := time.Now()
	act := aiAction{Kind: "command", Command: "echo 'x & whoami & rem '", NoShell: "no shell"}
	auto := func(allow ...string) *aiAutoLimits {
		return &aiAutoLimits{Allow: allow, Until: now.Add(time.Hour), MaxActions: 5}
	}
	for _, c := range []struct {
		mode string
		auto *aiAutoLimits
		want string
	}{{aiModeReadOnly, nil, aiDeny}, {aiModeAsk, nil, aiApprove}, {aiModeAuto, nil, aiApprove}, {aiModeAuto, auto("echo *"), aiApprove}, {aiModeAuto, auto("*"), aiAllow}} {
		if d := aiEvaluate(c.mode, c.auto, act, "", now); d.Action != c.want || d.ReadOnly {
			t.Errorf("%s %v: %+v, want %s", c.mode, c.auto, d, c.want)
		}
	}
	act.NoShell = ""
	if d := aiEvaluate(aiModeReadOnly, nil, act, "", now); d.Action != aiAllow {
		t.Errorf("with a shell: %+v", d)
	}
	s := &aiSession{}
	s.gatherDone("'exec' is not recognized as an internal or external command", nil)
	if !s.withoutShell() || s.home != "" {
		t.Error("the answer of cmd.exe does not count as a missing shell")
	}
}

// What WRM lets run on its own goes to /bin/sh; what a person approved goes to the login shell
// as they saw it. The page and the audit log show the command itself in both cases.
func TestV1454ReviewShellOfASession(t *testing.T) {
	const reads, changes = `grep -c 'a\' /etc/hostname`, `touch -c 'x\'y`
	calls := []string{reads, changes, reads}
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		if n%2 == 1 {
			return fakeTurn{Text: "ok"}
		}
		return fakeTurn{Calls: []fakeCall{{"run_command", fmt.Sprintf(`{"command":%q,"reason":"test"}`, calls[n/2])}}}
	})
	var mu sync.Mutex
	var lines []string
	posix := true
	hook := func(line string) string {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
		if !posix && strings.HasPrefix(line, "exec ") {
			return "echo \"'exec' is not recognized\"; exit 1"
		}
		return line
	}
	sent := func(line string) bool {
		mu.Lock()
		defer mu.Unlock()
		return oneOf(line, lines...)
	}
	e.host.onExec.Store(&hook)
	s := e.start("ask", nil)
	e.prompt(s, "one")
	e.waitIdle(s)
	if !sent(shCommand(reads)) || sent(reads) {
		t.Fatalf("a command that ran without a question must be sent to /bin/sh: %q", lines)
	}
	e.prompt(s, "two")
	e.decide(s, e.waitApproval(s), map[string]interface{}{"decision": "approve"})
	e.waitIdle(s)
	if !sent(changes) {
		t.Fatalf("an approved command must reach the login shell as it is: %q", lines)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE details LIKE ? AND details LIKE '%printf \%b%' ESCAPE '\'`, fmt.Sprintf(`%%"ai_session":%d%%`, s.ID)).Scan(&n)
	if n != 0 || aiAuditCount("ai.tool_result", s.ID) != 2 {
		t.Fatalf("the audit log shows the wrapper (%d) or misses a result", n)
	}
	// a server without /bin/sh: the same read asks, and runs as written once it is approved
	mu.Lock()
	posix, lines = false, nil
	mu.Unlock()
	s = e.start("ask", nil)
	e.prompt(s, "three")
	a := e.waitApproval(s)
	if sent(reads) || !strings.Contains(a.Why, "/bin/sh") {
		t.Fatalf("without /bin/sh the command must ask: %q %q", a.Why, lines)
	}
	e.decide(s, a, map[string]interface{}{"decision": "approve"})
	e.waitIdle(s)
	if !sent(reads) {
		t.Fatalf("the approved command did not run: %q", lines)
	}
}
