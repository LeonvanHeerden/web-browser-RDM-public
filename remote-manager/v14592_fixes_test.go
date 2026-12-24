package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Regression tests for v14.59.2: the medium findings of the review of v14.59.0.

// A command that the user edits in a request kept for later runs as edited, and the AI is told.
func TestV14592LaterApprovalKeepsTheEdit(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.open("demo-api")
	s := mcpSessionOf(sid)
	cmd := "echo ran >> ~/original.txt"
	a, _ := mcpDeferredCall(t, s, cmd)
	url := fmt.Sprintf("/api/ai/sessions/%d/approvals/%s", s.ID, a.ID)
	if code, v := e.user.aiDo("POST", url, map[string]interface{}{"decision": "approve", "command": "  "}); code == 200 {
		t.Fatalf("an empty command was accepted: %v", v)
	}
	if p := pendingOf(s); p == nil || p.ID != a.ID {
		t.Fatal("a refused edit must leave the request open")
	}
	if code, v := e.user.aiDo("POST", url, map[string]interface{}{"decision": "approve", "command": "echo ran >> ~/edited.txt"}); code != 200 {
		t.Fatalf("approve later with an edit: %d %v", code, v)
	}
	aiWaitUntil(t, "the edited command to run", 20*time.Second, func() bool { return hostLines(t, e.host, "edited.txt") == 1 })
	if hostLines(t, e.host, "original.txt") != 0 {
		t.Fatal("the original command ran")
	}
	if mcpAuditCount("ai.approved", "edited.txt") == 0 {
		t.Error("the audit entry does not say what the user changed")
	}
	text, isErr := c.call("run_command", map[string]interface{}{"session_id": sid, "command": cmd, "reason": "test"})
	if isErr || !strings.Contains(text, "changed this call before approving it") || !strings.Contains(text, "edited.txt") || hostLines(t, e.host, "original.txt") != 0 {
		t.Fatalf("the repeated call must return the output of the edited one: %v %s", isErr, text)
	}
}

// The AI also hears of an edit when it was still waiting.
func TestV14592EditedApprovalIsNamed(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	s := mcpSessionOf(c.open("demo-api"))
	in, _ := json.Marshal(map[string]string{"command": "touch ~/one", "reason": "test"})
	done := make(chan aiToolResult, 1)
	go func() {
		done <- s.CallTool(context.Background(), aiToolCall{ID: "x1", Name: "run_command", Input: in})
	}()
	a := (&aiEnv{t: t}).waitApproval(s)
	two := "echo two; touch ~/two"
	if err := s.Resolve(a.ID, s.UserID, true, &two, nil, ""); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.IsError || !strings.Contains(res.Content, "changed this call before approving it") || !strings.Contains(res.Content, "touch ~/two") {
		t.Fatalf("result of an edited call: %+v", res)
	}
}

// Another command is another decision: what the user writes into a request needs the same
// confirmation as if the AI had asked for it, and what WRM blocks is refused at once.
func TestV14592EditedApprovalIsDecidedAgain(t *testing.T) {
	e := newMCPEnv(t)
	t.Setenv("WRM_AI_ALLOW_POWER", "ask")
	t.Setenv("WRM_REQUIRE_STEP_UP", "1")
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	s := mcpSessionOf(c.open("demo-api"))
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.user.userID)
	edited, blocked := mcpAuditCount("ai.approved", "edited_command"), mcpAuditCount("ai.approved", "mkfs")
	waiting := func(cmd string) *aiApproval {
		in, _ := json.Marshal(map[string]string{"command": cmd, "reason": "test"})
		go s.CallTool(context.Background(), aiToolCall{ID: "w-" + randomToken(4), Name: "run_command", Input: in})
		return (&aiEnv{t: t}).waitApproval(s)
	}
	for name, later := range map[string]bool{"while the AI waits": false, "kept for later": true} {
		cmd := "touch ~/decided-" + strconv.FormatBool(later)
		var a *aiApproval
		if later {
			a, _ = mcpDeferredCall(t, s, cmd)
		} else {
			a = waiting(cmd)
		}
		url := fmt.Sprintf("/api/ai/sessions/%d/approvals/%s", s.ID, a.ID)
		post := func(command string) (int, string) {
			code, v := e.user.aiDo("POST", url, map[string]interface{}{"decision": "approve", "command": command})
			return code, fmt.Sprint(v)
		}
		if code, v := post("false && reboot"); code != 403 {
			t.Errorf("%s: a power command written by the user needs the confirmation: %d %s", name, code, v)
		}
		if code, v := post("false && mkfs.ext4 /dev/sda"); code != 409 || !strings.Contains(v, "still open") {
			t.Errorf("%s: a blocked command: %d %s", name, code, v)
		}
		if p := pendingOf(s); p == nil || p.ID != a.ID {
			t.Fatalf("%s: a refused change must leave the request open", name)
		}
		if n := mcpAuditCount("ai.approved", "mkfs"); n != blocked {
			t.Errorf("%s: the audit log calls the refused change approved", name)
		}
		if code, v := post(cmd + "\r\n"); code != 200 {
			t.Errorf("%s: the unchanged command with another line end: %d %s", name, code, v)
		}
		aiWaitUntil(t, "the request to be closed", 10*time.Second, func() bool { return pendingOf(s) == nil })
	}
	if n := mcpAuditCount("ai.approved", "edited_command"); n != edited {
		t.Errorf("an unchanged command counts as edited (%d)", n-edited)
	}
}

// A policy that changes between the approval and the run: the AI must not hear that it ran.
func TestV14592LaterRunDenied(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.open("demo-api")
	s := mcpSessionOf(sid)
	cmd := "touch ~/denied-later"
	a, _ := mcpDeferredCall(t, s, cmd)
	since := mcpLastSeq(s)
	b := *a
	pl := *a.pl
	pl.Act.Command = "mkfs.ext4 /dev/sda" // as if a new rule refused it
	b.pl = &pl
	s.runLater(&b, "demo", false)
	aiWaitUntil(t, "the refusal to be shown", 10*time.Second, func() bool {
		evs, _, _ := s.eventsSince(since)
		for _, ev := range evs {
			if ev.Type == "tool_result" && strings.Contains(fmt.Sprint(ev.Data), "Denied by WRM") {
				return true
			}
		}
		return false
	})
	text, isErr := c.call("run_command", map[string]interface{}{"session_id": sid, "command": cmd, "reason": "test"})
	if !isErr || !strings.Contains(text, "WRM did not run it") || strings.Contains(text, "This is its output") {
		t.Errorf("the AI hears: %v %s", isErr, text)
	}
}

// A file with Windows line ends that comes back from a browser is unchanged, and keeps them after a change.
func TestV14592EditKeepsLineEnds(t *testing.T) {
	a := &aiApproval{Path: "/srv/app/run.cmd", Content: "one\r\ntwo\r\n"}
	same, changed := "one\ntwo\n", "one\nthree\n"
	if r, err := a.edit(nil, &same); err != nil || r.Edited {
		t.Errorf("unchanged content: %+v %v", r, err)
	}
	if r, err := a.edit(nil, &changed); err != nil || !r.Edited || r.Content != "one\r\nthree\r\n" {
		t.Errorf("changed content: %+v %v", r, err)
	}
	a.NoEdit = true
	if r, err := a.edit(nil, &same); err != nil || r.Edited {
		t.Errorf("unchanged content of a fixed request: %+v %v", r, err)
	}
	nul := "ls\x00 -l"
	if _, err := (&aiApproval{Command: "ls"}).edit(&nul, nil); err == nil {
		t.Error("a command with a NUL byte passes")
	}
	if _, err := a.edit(nil, &changed); err == nil {
		t.Error("a fixed request was changed")
	}
}

// Where an approval only lets the AI repeat its own call, an edit is refused instead of ignored.
func TestV14592RepeatPolicyRefusesAnEdit(t *testing.T) {
	t.Setenv("WRM_AI_MCP_LATER_APPROVAL", "repeat")
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	s := mcpSessionOf(c.open("demo-api"))
	a, _ := mcpDeferredCall(t, s, "touch ~/repeat-original")
	url := fmt.Sprintf("/api/ai/sessions/%d/approvals/%s", s.ID, a.ID)
	edit := map[string]interface{}{"decision": "approve", "command": "touch ~/repeat-edited"}
	if code, v := e.user.aiDo("POST", url, edit); code == 200 || !strings.Contains(fmt.Sprint(v), "approve it unchanged") {
		t.Fatalf("edit with the repeat policy: %d %v", code, v)
	}
	if p := pendingOf(s); p == nil || p.ID != a.ID {
		t.Fatal("the request must stay open")
	}
	// the same after the AI app has closed its session
	s.Kill(s.UserID, "closed by the MCP client")
	if code, v := e.user.aiDo("POST", url, edit); code == 200 || !strings.Contains(fmt.Sprint(v), "approve it unchanged") {
		t.Fatalf("edit after the end of the session: %d %v", code, v)
	}
	if code, v := e.user.aiDo("POST", url, map[string]interface{}{"decision": "approve", "command": "touch ~/repeat-original"}); code != 200 {
		t.Fatalf("unchanged approval after the end of the session: %d %v", code, v)
	}
}

// The app stops waiting in the moment in which the user approves a change: what the user approved
// runs once, and the original call is not approved instead. A refused approval stays open.
func TestV14592ApprovalWhileTheAppLeaves(t *testing.T) {
	t.Setenv("WRM_AI_MCP_LATER_APPROVAL", "repeat")
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	s := mcpSessionOf(c.open("demo-api"))
	ran := filepath.Join(t.TempDir(), "ran")
	approved := 0
	for i := range 60 {
		edited := fmt.Sprintf("echo %d >> %s", i, ran)
		ctx, cancel := context.WithCancel(t.Context())
		in, _ := json.Marshal(map[string]string{"command": "touch ~/original", "reason": "test"})
		done := make(chan aiToolResult, 1)
		go func() {
			done <- s.CallTool(ctx, aiToolCall{ID: fmt.Sprintf("race-%d", i), Name: "run_command", Input: in})
		}()
		a := (&aiEnv{t: t}).waitApproval(s)
		go func() { time.Sleep(time.Duration(i*25) * time.Microsecond); cancel() }()
		err := s.Resolve(a.ID, s.UserID, true, &edited, nil, "")
		<-done
		s.mu.Lock()
		if _, original := s.approvedLater[a.key]; original {
			t.Error("the call of the assistant was approved instead of the changed one")
		}
		if open := s.pending[a.ID] != nil; open == (err == nil) {
			t.Errorf("answer %v, still open: %v", err, open)
		}
		lr := s.laterRuns[a.key]
		delete(s.laterRuns, a.key)
		delete(s.approvedLater, a.key)
		delete(s.pending, a.ID)
		s.mu.Unlock()
		if lr != nil {
			<-lr.done
		}
		if err == nil {
			approved++
		}
		if b, _ := os.ReadFile(ran); strings.Count(string(b), "\n") != approved || approved > 0 && err == nil && !strings.HasSuffix(string(b), fmt.Sprintf("%d\n", i)) {
			t.Fatalf("round %d (answer %v): %d approved, ran: %q", i, err, approved, b)
		}
	}
	t.Logf("%d of 60 approved", approved)
}

// An app that stops waiting for a running approved command finds its output the next time.
func TestV14592LaterRunOutputIsNotLost(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.open("demo-api")
	s := mcpSessionOf(sid)
	cmd := "sleep 2; echo ran >> ~/slow.txt; echo finished-slowly"
	a, _ := mcpDeferredCall(t, s, cmd)
	if code, v := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/approvals/%s", s.ID, a.ID), map[string]interface{}{"decision": "approve"}); code != 200 {
		t.Fatalf("approve later: %d %v", code, v)
	}
	in, _ := json.Marshal(map[string]string{"command": cmd, "reason": "test"})
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		res := s.CallTool(ctx, aiToolCall{ID: fmt.Sprint("early-", i), Name: "run_command", Input: in})
		cancel()
		if !strings.Contains(res.Content, "Not finished yet") {
			t.Fatalf("call %d while the command runs: %s", i, res.Content)
		}
	}
	text, isErr := c.call("run_command", map[string]interface{}{"session_id": sid, "command": cmd, "reason": "test"})
	if isErr || !strings.Contains(text, "finished-slowly") || hostLines(t, e.host, "slow.txt") != 1 {
		t.Fatalf("the output was lost: %v %s", isErr, text)
	}
	if p := pendingOf(s); p != nil {
		t.Fatalf("WRM asked again for a command that had run: %+v", p)
	}
}

// The user approves in the moment in which the app stops waiting: the call runs once, or the
// approval that comes after the app has left waits for the AI to repeat it. None gets lost.
func TestV14592ApprovedWhileTheAppLeaves(t *testing.T) {
	for _, setting := range []string{"run", "repeat"} {
		t.Run(setting, func(t *testing.T) {
			t.Setenv("WRM_AI_MCP_LATER_APPROVAL", setting)
			e := newMCPEnv(t)
			tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
			c := e.client(tok)
			c.initialize(false)
			s := mcpSessionOf(c.open("demo-api"))
			watched, seen := make(chan struct{}), make(chan struct{})
			go func() { // the browser shows the open requests all the time
				defer close(seen)
				for {
					select {
					case <-watched:
						return
					default:
						json.Marshal(s.view())
					}
				}
			}()
			defer func() { close(watched); <-seen }()
			for i := range 24 {
				ctx, cancel := context.WithCancel(t.Context())
				file, edited := fmt.Sprintf("crossing-%d", i), i%2 == 1
				cmd := "echo ran >> ~/" + file
				in, _ := json.Marshal(map[string]string{"command": cmd, "reason": "test"})
				done := make(chan aiToolResult, 1)
				go func() {
					done <- s.CallTool(ctx, aiToolCall{ID: "c-" + file, Name: "run_command", Input: in})
				}()
				a := (&aiEnv{t: t}).waitApproval(s)
				var change *string
				if edited {
					other := cmd + " # changed"
					change = &other
				}
				var err error
				if i < 12 || setting == "repeat" {
					cancel()
					err = s.Resolve(a.ID, s.UserID, true, change, nil, "")
				} else { // between the approval and the start
					err = s.Resolve(a.ID, s.UserID, true, change, nil, "")
					time.Sleep(time.Duration(i-12) * 50 * time.Microsecond)
					cancel()
				}
				res := <-done
				if setting == "repeat" {
					s.mu.Lock()
					_, kept := s.approvedLater[a.key]
					open := s.pending[a.ID] != nil
					delete(s.pending, a.ID)
					s.mu.Unlock()
					lr, want := s.laterRun(a.key), 0
					if lr != nil { // approved while WRM still counted the app as waiting
						<-lr.done
						want = 1
					}
					// Otherwise it was approved later. A changed command cannot be repeated by the
					// AI, so that request stays open.
					if n := hostLines(t, e.host, file); n != want || lr == nil && (edited != (err != nil) || edited != open || edited == kept) || lr != nil && (err != nil || open || kept) {
						t.Fatalf("%s: %v, kept %v, open %v, ran %d of %d", file, err, kept, open, n, want)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", file, err)
				}
				if s.laterRun(a.key) == nil {
					if i < 12 || strings.Contains(res.Content, "Not") {
						t.Fatalf("%s: the AI cannot get the output: %+v", file, res)
					}
					continue // it had started, and ended with the call
				}
				aiWaitUntil(t, "the approved call to run", 10*time.Second, func() bool { return hostLines(t, e.host, file) > 0 })
				if i < 2 {
					if res := s.CallTool(t.Context(), aiToolCall{ID: "again", Name: "run_command", Input: in}); res.IsError || strings.Contains(res.Content, "changed this call") != edited {
						t.Errorf("%s: the repeated call: %+v", file, res)
					}
				}
				if n := hostLines(t, e.host, file); n != 1 {
					t.Fatalf("%s ran %d times", file, n)
				}
			}
		})
	}
}

// A change that the AI app cannot show completely says so and is approved only in WRM.
func TestV14592LongDiffIsApprovedInWRM(t *testing.T) {
	e := newMCPEnv(t)
	t.Setenv("WRM_AI_MCP_ELICITATION", "1")
	tok, _ := e.pat("ask", []string{"read_logs", "edit_file_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(true)
	sid := c.open("demo-api")
	s := mcpSessionOf(sid)
	var asked string
	c.onRequest = func(method string, params map[string]interface{}) map[string]interface{} {
		if method != "elicitation/create" {
			return nil
		}
		asked, _ = params["message"].(string)
		return map[string]interface{}{"action": "accept", "content": map[string]interface{}{"decision": "approve"}}
	}
	write := func(name string, lines int) string {
		text, _ := c.call("write_file", map[string]interface{}{"session_id": sid, "path": "~/" + name, "content": strings.Repeat("an ordinary line of the file\n", lines) + "the last line\n", "reason": "test"})
		return text
	}
	if text := write("short.txt", 3); !strings.Contains(asked, "the last line") || strings.Contains(asked, "NOT COMPLETE") || !aiFileExists(filepath.Join(e.host.home, "short.txt")) {
		t.Fatalf("a short change is approved in the app: %s\n%s", text, asked)
	}
	text := write("long.txt", 1000)
	if !strings.Contains(asked, "NOT COMPLETE") || !strings.Contains(asked, "of 1004 lines") || len(asked) > mcpMaxDiffInApp+2000 {
		t.Fatalf("the question does not say that it is cut: %.200s … %s", asked, asked[max(0, len(asked)-700):])
	}
	if aiFileExists(filepath.Join(e.host.home, "long.txt")) || !strings.Contains(text, "Not run yet") {
		t.Fatalf("a change that nobody saw completely was written: %s", text)
	}
	if p := pendingOf(s); p == nil || !p.Later {
		t.Fatalf("the request must stay open in WRM: %+v", p)
	}
}

// Files and commands that show a secret without its name ask, and more ways to write a secret
// are hidden in what an assistant reads.
func TestV14592SecretsInWhatAnAssistantReads(t *testing.T) {
	newTestServer(t)
	for cmd, readOnly := range map[string]bool{
		"env": true, "printenv": true, "env | sort": true, "env | grep -i node | head -n 5": true, "printenv PATH": true, "printenv NODE_ENV LANG": true,
		"printenv DB_PASSWORD": false, "printenv PGPASSWORD": false, "printenv SMTP_PWD": false, "printenv ENCRYPTION_KEY": false, "printenv API_TOKEN HOME": false,
		"env | cut -d= -f2-": false, "env | awk -F= '{print $2}'": false, "env | grep -o '=.*'": false, "env | tail -c 40": false, "printenv | sort | sed 's/.*=//'": false,
		"env | nl": true, "env | nl -sX -w1": false, "env | grep --color=always TOK": false, "env | grep --colour=always TOK": false, "env | grep --color=never -i node": true,
		"env | cut -d= -f1 | sort": true, "env | cut -f1 -d=": true, "env | cut -d= -f1,2": false, "printenv PGPASS": false, "printenv SLACK_TOKENS": false, "printenv MY_PASSCODE": false, "printenv PWD OLDPWD": true,
		"cat /srv/app/*.xml": true, "grep -rn --include=*.xml version /srv/app": true, "grep -rn --include=*.xml version /srv/app | head -n 20": true,
		"grep -rhoP '(?<=<password>)[^<]+' --include=*.xml /home/ci": false, "grep -rhoE '[^=]*$' --include=*.properties /srv/app": false, "grep -rh --include=*.xml password /srv/app | cut -d'>' -f2": false,
		"find /srv/app -name '*.xml' -print0 | xargs -0 grep -n version": true, "find /srv/app -name '*.xml' -print0 | xargs -0 grep -ohP 'password>\\K[^<]*'": false,
		"grep -rn --include=*.properties port /etc": true, "cat /srv/app/settings*.xml": false, "cat ~/.m2/*.xml": false,
		"cat ~/.*/*.xml": false, "cat ~/.gradle/*.properties": false, "grep -rn --include=*.xml server ~/.m2": false, "grep -rn --include=settings.xml server /home": false, "cd ~/.m2 && cat *.xml": false,
		"cat ~/.m2/settings.xml": false, "cat /home/ci/.m2/settings-security.xml": false, "cat /etc/wpa_supplicant/wpa_supplicant.conf": false,
		"cat /etc/wpa_supplicant/wpa_supplicant-wlan0.conf": false, "cat ~/.gradle/gradle.properties": false, "cat /etc/msmtprc": false,
		"cat /etc/sssd/sssd.conf": false, "cat /etc/snmp/snmpd.conf": false, "cat /etc/hostapd/hostapd.conf": false, "cat ~/.config/composer/auth.json": false, "cat /opt/app/release.jks": false,
		"cat settings.xml": true, "cat gradle.properties": true, "cat /etc/hosts": true, "cat docs/secrets.md": true, "grep -rn --include=*.conf listen /etc": true, "cat /etc/nginx/*.conf": true,
	} {
		if v := classifyReadOnly(cmd); v.ReadOnly != readOnly {
			t.Errorf("%s: read-only %v (%s), want %v", cmd, v.ReadOnly, v.Reason, readOnly)
		}
	}
	for in, secret := range map[string]string{
		"SMTP_PWD=hunter2x": "hunter2x", "MYSQL_PWD: hunter2x": "hunter2x", "PGPASSWORD=hunter2x": "hunter2x", "dbPassword: hunter2x": "hunter2x",
		"clientSecret = 'hunter2x'": "hunter2x", `"accessToken": "hunter2x"`: "hunter2x", "psk=hunter2x": "hunter2x", `	psk="my long wifi phrase"`: "wifi", "wpa_passphrase=hunter2x": "hunter2x",
		"Server=db;Uid=app;Pwd=hunter2x;Database=x": "hunter2x", "<password>hunter2x</password>": "hunter2x", "<server><id>x</id><password>{abc}</password></server>": "{abc}",
		`<db.password type="x">hunter2x</db.password>`: "hunter2x", "ENCRYPTION_KEY=hunter2x": "hunter2x", "ldap_default_authtok = hunter2x": "hunter2x", "rootpw hunter2x\nrootpw=hunter3x": "hunter3x",
		"DB_PW=hunter2x": "hunter2x", "APP_KEY=base64:aGVsbG8=": "aGVsbG8",
		"\x1b[01;31m\x1b[KTOK\x1b[m\x1b[KEN=hunter2x": "hunter2x", "DB_PASS\x1b[01;31m\x1b[KWORD\x1b[m\x1b[K=hunter2x": "hunter2x", "PGPASS=hunter2x": "hunter2x", "<master>{hunter2x}</master>": "hunter2x",
		"aHVudGVyMnhodW50ZXIyeA==\nc29tZXRoaW5nZWxzZQ==\n-----END RSA PRIVATE KEY-----": "aHVudGVy",
		"    aHVudGVyMnhodW50ZXIyeA\n    c29tZXRoaW5n\n    -----END PRIVATE KEY-----":   "aHVudGVy", "aHVudGVyMnhodW50ZXIyeA\nab==\n-----END PRIVATE KEY-----": "aHVudGVy",
		"GET /cb?token=hunter2x&user_id=42 HTTP/1.1": "hunter2x", "GET /v1/items?api_key=hunter2x&page_size=50 HTTP/1.1": "hunter2x", "password=hunter2x&user_id=7": "hunter2x",
		"-----BEGIN RSA PRIVATE KEY-----\naHVudGVyMnhodW50ZXIyeA\nssl_session_timeout: 300": "aHVudGVy",
		"redis://:hunter2x@127.0.0.1:6379/0":                                                "hunter2x", "<password>\n  hunter2x\n</password>": "hunter2x", "DB_PASS\x1b(B\x1b[mWORD=hunter2x": "hunter2x",
		"\x1b[\x1b[31m\x1b[mTOKEN=hunter2x": "hunter2x",
		"mysql -u root -phunter2x app":      "hunter2x", "mysqldump --single-transaction -p'hunter 2x' app > x.sql": "hunter", "sshpass -p hunter2x ssh demo@demo-api": "hunter2x", "sshpass -phunter2x scp a b": "hunter2x",
		"redis-cli -h 127.0.0.1 -a hunter2x info": "hunter2x", "docker login registry.example.com -u demo -p hunter2x": "hunter2x", `psql -c "ALTER USER demo PASSWORD 'hunter2x'"`: "hunter2x",
		"CREATE USER 'demo'@'%' IDENTIFIED BY 'hunter2x';": "hunter2x", "IDENTIFIED WITH mysql_native_password BY 'hunter2x'": "hunter2x", "echo 'root:hunter2x' | sudo chpasswd": "hunter2x", `printf "demo:hunter2x\n" | chpasswd`: "hunter2x",
		"echo hunter2x | passwd --stdin demo": "hunter2x", "requirepass hunter2x": "hunter2x", "port 6379\nmasterauth hunter2x\n": "hunter2x",
		"USER: demo\nPASS: Test-hunter2x": "hunter2x", "--- PASS: Test-hunter2x": "hunter2x", "redis-server --requirepass hunter2x --port 6379": "hunter2x", "redis-cli CONFIG SET requirepass hunter2x": "hunter2x",
		"1) \"requirepass\"\n2) \"hunter2x\"": "hunter2x", `command: ["redis-server", "--requirepass", "hunter2x"]`: "hunter2x", "mysql \\\n  -u root \\\n  -phunter2x app": "hunter2x",
		"mysql_upgrade -u root -phunter2x": "hunter2x", "/opt/mysql/bin/mysql -p\\$hunter2x": "hunter2x", "docker login \\\n -u demo \\\n -p hunter2x": "hunter2x", "chpasswd <<< 'root:hunter2x'": "hunter2x",
		"chpasswd <<EOF\nroot:hunter2x\ndemo:hunter3x\nEOF\nls": "hunter3x", "echo 'root:a&hunter2x' | chpasswd": "hunter2x", "echo root:hunter2x|sudo -S chpasswd": "hunter2x", `echo "root:hunter2x" | chroot /mnt /usr/sbin/chpasswd`: "hunter2x",
		`echo -e "hunter2x\nhunter2x" | passwd demo`: "hunter2x", `CREATE USER demo IDENTIFIED BY "hunter2x"`: "hunter2x", "ALTER USER demo IDENTIFIED BY hunter2x;": "hunter2x", "SET PASSWORD FOR 'demo'@'%' = 'hunter2x'": "hunter2x",
		"SET PASSWORD FOR 'demo'@'%' = PASSWORD('hunter2x')": "hunter2x", `mysql -e "ALTER USER demo IDENTIFIED BY \"hunter2x\""`: "hunter2x", "sshpass -v -P word -p hunter2x ssh demo-api": "hunter2x",
		"db.example.com:5432:app:demo:hunter2x":  "hunter2x",
		"db.example.com:15432:app:demo:hunter2x": "hunter2x", "echo hunter2x | sudo passwd --stdin demo": "hunter2x", `echo -e "hunter2x\nhunter2x" | sudo passwd demo`: "hunter2x", "echo hunter2x | doas /usr/bin/passwd demo": "hunter2x",
		`echo -e "hunter2x\nhunter2x" | passwd; id`: "hunter2x", `sh -c "echo hunter2x | passwd"`: "hunter2x", "$(echo hunter2x | passwd)": "hunter2x", "echo hunter2x | LANG=C passwd demo": "hunter2x",
		"echo hunter2x | timeout 5 passwd demo": "hunter2x", "echo hunter2x | lxc-attach -n x -- passwd demo": "hunter2x", "echo hunter2x \\\n | passwd demo": "hunter2x", "(echo hunter2x; echo hunter2x) | sudo smbpasswd -s demo": "hunter2x",
		"root:abcdefhunter2x:19000:0:99999:7:::": "hunter2x", "sshpass  -v  -p hunter2x ssh demo-api": "hunter2x", `printf '%s:%s\n' root hunter2x | chpasswd`: "hunter2x", `echo $(id -un):hunter2x 2>/dev/null | chpasswd`: "hunter2x",
		`sh -c "echo \"root:hunter2x\" | chpasswd"`: "hunter2x", "mysql\n-uroot\n-phunter2x\napp": "hunter2x", "redis-cli\n-a\nhunter2x\nPING": "hunter2x", "sshpass\n-p\nhunter2x\nssh": "hunter2x",
		"requirepass\nmy hunter2x": "hunter2x", "mysql -uroot -pdebug": "debug", "docker exec db mysql -p1234:5678 app": "1234", "docker run --rm mysql:8 mysql -h db -perr": "-perr", "demo:!abcdefhunter2x::0:99999:7:::": "hunter2x", "root:$6$salt$hunter2x:19000:0:::": "hunter2x",
	} {
		if out, n := redactSecrets(in); strings.Contains(out, secret) || n == 0 {
			t.Errorf("not redacted: %q → %q", in, out)
		}
	}
	for _, keep := range []string{"PWD=/root", "OLDPWD=/home/deploy", "PATH=/usr/bin:/bin", "<version>1.2</version>", "max_tokens: 100", "primary_key: id", "keyboard=us",
		"PasswordAuthentication no", "public_key_file: /etc/x.pub", "pskov=1", "<passwordPolicy>strict</passwordPolicy>", "compass=north", "shipwreck=3", "tokenizer: fast",
		"deploy ALL=(ALL) NOPASSWD: /usr/bin/systemctl restart app", "%ops ALL=(ALL:ALL) NOPASSWD:ALL", "session_key_length = 32", "app_key_count: 3", "master_key_id=5", "token_ttl: 3600", "\x1b[32mok\x1b[0m",
		"progress \x1b[", "PS1='\x1b[\n", "key 5", "Password authentication:", "https://example.com:8443/@home", "pgdata:/var/lib/postgresql/data:rw",
		"vol1:/var/lib/data:rw", "server.go:GetConnectionByName: x", "--- PASS: TestDemo (0.00s)", "mysql -P 3306 -u root --port 3306 -p", "mysql -h db -p app", "mkdir -p /srv/mysql -pv", "docker login -u demo --password-stdin",
		"    --- PASS: TestDemo/sub_test (1.25s)", "docker run -d --name mysql -p3306:3306 mysql:8", "docker run --name mysql -p127.0.0.1:3306:3306/tcp mysql", "journalctl -u mysql -p3 -n 50", "journalctl -u mysql -perr", "tar -C /srv mysql -pxf x.tar",
		"docker run -d \\\n  --name mysql \\\n  -p3306:3306 \\\n  mysql:8", "docker compose run --rm mysql -p3306:3306", "find / -name mysql -print", "nmap mysql -p3306", "echo hello | grep passwd", "echo hello | sudo tee /srv/passwd.txt",
		"redis-cli -a\nport 6379", "Usage: docker login -u USER -p\nThe next line", "sshpass -p\nssh demo", "# the password '\nport 3306\nit's", "The user is identified by mail", "requirepass\n",
		"docker run -p 80:80 nginx", "redis-cli info", "echo hello | grep x /etc/passwd", "127.0.0.1:8080:80:tcp:open", "node-1.example.com:9100:job:node:healthy", "ssh -p 22 demo@demo-api"} {
		if out, _ := redactSecrets(keep); out != keep {
			t.Errorf("over-redacted: %q → %q", keep, out)
		}
	}
	line := strings.Repeat("Ab1/", 16)
	if out, n := redactEnv("HOME=/root\n" + line + "\n     7\t" + line + "\nPATH=/usr/bin"); n != 2 || strings.Contains(out, line) || !strings.Contains(out, "PATH=/usr/bin") {
		t.Errorf("lines of a key in the environment: %d %q", n, out)
	}
	for _, l := range []string{"12:" + line, "(standard input):7:" + line, "123-" + line, "      1 " + line, line + "$", line + "^M$"} {
		if out, n := redactEnv("PATH=/bin\n" + l + "\nX=1"); n != 1 || strings.Contains(out, line) {
			t.Errorf("a line of a key in the environment: %d %q", n, out)
		}
	}
	if out, n := redactEnv("A=1\n\n123\n456\n" + line + "\nB=2"); n != 1 || !strings.Contains(out, "\n123\n456\n") {
		t.Errorf("the lines before the one of a key: %d %q", n, out)
	}
	for cmd, shows := range map[string]bool{"env>&2": true, `\env`: true, "printenv >/tmp/x": true, "env": true, "/usr/bin/env | sort": true, "sh -c 'printenv'": true, "docker exec app env": true, "sudo env;id": true,
		"docker run -d --env TZ=UTC nginx": false, "docker compose --env-file prod.env ps -q": false, "cd /srv/env && git rev-parse HEAD": false, "cat .env": false} {
		if reEnvCommand.MatchString(cmd) != shows {
			t.Errorf("%s: prints the environment: %v", cmd, !shows)
		}
	}
}

// ─── installing the service again (finding 11) ───────

func v14592Env(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return parseEnvFile(string(data))
}

// v14592NoEnv: what the machine of the test sets must not reach the environment file.
func v14592NoEnv(t *testing.T) {
	for _, n := range append([]string{"DB_PATH", "DB_URL", "PORT", "LISTEN_ADDR"}, serviceEnvNames...) {
		t.Setenv(n, "")
	}
	for _, kv := range os.Environ() { // the installer takes over every WRM_ setting, also those of the test run
		if n, _, _ := strings.Cut(kv, "="); strings.HasPrefix(n, "WRM_") {
			t.Setenv(n, "")
		}
	}
}

func TestV14592InstallKeepsServiceSettings(t *testing.T) {
	v14592NoEnv(t)
	base := t.TempDir()
	data, empty := filepath.Join(base, "data"), filepath.Join(base, "download")
	for _, d := range []string{data, empty} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	envFile := filepath.Join(data, "wrm_test.env")
	had := "# my notes\nENCRYPTION_KEY=" + demoKey + "\nDB_URL=postgres://wrm@db.example.com/wrm\nLISTEN_ADDR=127.0.0.1:443\n" +
		"HTTPS_CERT_FILE=/etc/ssl/wrm.pem\nHTTPS_KEY_FILE=/etc/ssl/wrm.key\nWRM_SESSION_HOURS=4\nTUNNELS_ENABLED=0\nMY_OWN=x\nDB_PATH=" + filepath.Join(data, "wrm.db") + "\n"
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(had)
	t.Chdir(empty)
	opts := serviceOptions{Name: "wrm_test", DataDir: data}

	// Nothing is set in this terminal: the file stays as it is, with its comments.
	s, err := buildServiceSpec(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(envFile); string(got) != had {
		t.Fatalf("the environment file changed:\n%s", got)
	}
	if s.DBPath != filepath.Join(data, "wrm.db") || s.moving() || !s.LowPort {
		t.Fatalf("spec: %+v", s)
	}

	// What the terminal sets wins, also over the variables that belong to it.
	t.Setenv("PORT", "8443")
	t.Setenv("WRM_TUNNELS_ENABLED", "1")
	if s, err = buildServiceSpec(opts); err != nil {
		t.Fatal(err)
	}
	env := v14592Env(t, envFile)
	for k, v := range map[string]string{"PORT": "8443", "LISTEN_ADDR": "", "WRM_TUNNELS_ENABLED": "1", "TUNNELS_ENABLED": "", "ENCRYPTION_KEY": demoKey,
		"DB_URL": "postgres://wrm@db.example.com/wrm", "HTTPS_CERT_FILE": "/etc/ssl/wrm.pem", "WRM_SESSION_HOURS": "4", "MY_OWN": "x", "DB_PATH": filepath.Join(data, "wrm.db")} {
		if env[k] != v {
			t.Errorf("%s=%q, want %q", k, env[k], v)
		}
	}
	if s.LowPort {
		t.Error("port 8443 is not below 1024")
	}
	if got, _ := os.ReadFile(envFile + ".old"); string(got) != had {
		t.Errorf("the file as it was: %q", got)
	}

	// The elevated installer gets only what was set here, not a default port or database.
	t.Setenv("PORT", "")
	p, err := writeInstallEnvFile(s)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	if env := v14592Env(t, p); env["PORT"] != "" || env["DB_PATH"] != "" {
		t.Errorf("defaults for the elevated installer: %v", env)
	}

	// A file that cannot be read is not replaced.
	if err := os.Remove(envFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(envFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := buildServiceSpec(opts); err == nil || !strings.Contains(err.Error(), "would be lost") {
		t.Errorf("unreadable environment file: %v", err)
	}
}

// Another database is installed over the settings of a removed service: its key must not be used
// for that database. A service on PostgreSQL is not turned into one on SQLite silently.
func TestV14592InstallOtherDatabase(t *testing.T) {
	v14592NoEnv(t)
	base := t.TempDir()
	data, old := filepath.Join(base, "data"), filepath.Join(base, "old")
	os.MkdirAll(data, 0o700)
	os.MkdirAll(old, 0o700)
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	d, err := sql.Open("sqlite", filepath.Join(old, "remote_manager.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	envFile := filepath.Join(data, "wrm_test.env")
	os.WriteFile(envFile, []byte("ENCRYPTION_KEY="+demoKey+"\nWRM_SESSION_HOURS=4\nDB_PATH="+filepath.Join(data, "remote_manager.db")+"\n"), 0o600)
	t.Chdir(old)
	s, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	endMove(s)
	if env := v14592Env(t, envFile); env["ENCRYPTION_KEY"] != "" || env["WRM_SESSION_HOURS"] != "4" || env["PORT"] != "8080" {
		t.Errorf("env: %v", env)
	}

	os.Remove(filepath.Join(data, "remote_manager.db"))
	os.WriteFile(envFile, []byte("DB_URL=postgres://wrm@db.example.com/wrm\nDB_PATH="+filepath.Join(data, "remote_manager.db")+"\n"), 0o600)
	if s, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: data}); err != nil || s.moving() {
		t.Errorf("a SQLite file next to the program: %+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(data, "remote_manager.db")); err == nil {
		t.Error("the SQLite file was copied to a service on PostgreSQL")
	}
	t.Setenv("DB_PATH", filepath.Join(old, "remote_manager.db"))
	if _, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: data}); err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
		t.Errorf("DB_PATH against DB_URL: %v", err)
	}
}

// ─── deleting the old copies (finding 12) ────────────

func TestV14592OldCopiesOnlyWhatWasCopied(t *testing.T) {
	v14592NoEnv(t)
	base := t.TempDir()
	data, old := filepath.Join(base, "data"), filepath.Join(base, "old")
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	for p, content := range map[string]string{
		filepath.Join(old, "recordings", "2026", "mine.cast.gz"):        "only here",
		filepath.Join(data, "recordings", "2025", "earlier.cast.gz"):    "of an earlier installation",
		filepath.Join(old, "remote_manager.db.addons", "a", "x.json"):   "{}",
		filepath.Join(old, "remote_manager.db.key"):                     strings.Repeat("ab", 32),
		filepath.Join(old, "keys", "wrm.key"):                           strings.Repeat("cd", 32), // another key
		filepath.Join(old, "remote_manager.db.key"+keyFileOldInfix+"1"): "old key",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := sql.Open("sqlite", filepath.Join(old, "remote_manager.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	t.Setenv("DB_PATH", filepath.Join(old, "remote_manager.db"))
	s, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	var m movedData
	if err := json.Unmarshal([]byte(v1459Setting(t, s.DBPath, movedDataSetting)), &m); err != nil {
		t.Fatal(err)
	}
	want := []string{"remote_manager.db", "remote_manager.db.addons", "remote_manager.db.key", "remote_manager.db.key" + keyFileOldInfix + "1"}
	slices.Sort(m.Files)
	if !slices.Equal(m.Files, want) || !m.Exact {
		t.Fatalf("old copies: %v (exact %v), want %v", m.Files, m.Exact, want)
	}
	t.Setenv("DB_PATH", s.DBPath)

	// The list of v14.59 named the recordings as well.
	m.Exact, m.Files = false, append(m.Files, "recordings")
	if left := oldDataLeft(&m); slices.Contains(left, filepath.Join(old, "recordings")) || !slices.Contains(left, filepath.Join(old, "remote_manager.db.addons")) {
		t.Errorf("offered for deletion: %v", left)
	}
	if err := deleteOldData(&m); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(old, "recordings", "2026", "mine.cast.gz"), filepath.Join(old, "keys", "wrm.key")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a file that was never copied is gone: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(old, "remote_manager.db.addons")); err == nil {
		t.Error("the copied addons are still in the old folder")
	}
}

// ─── scheduled Git runs (findings 14 and 15) ─────────

// outdated makes an installation that is one version behind, with a unit to restart.
func (e *deployEnv) outdated(t *testing.T) gitInstall {
	t.Helper()
	writeFile(t, e.dir+"/run.py", runV19)
	writeFile(t, e.dir+"/lib/util.py", utilV1)
	if code := e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil); code != 200 {
		t.Fatalf("add install: %d", code)
	}
	in := e.check(t)
	if in.State != "update" || len(in.Units) != 1 {
		t.Fatalf("install: %+v", in)
	}
	return in
}

func TestV14592RestartWaitsForItsUpdate(t *testing.T) {
	e := newDeployEnv(t, "f592-restart")
	in := e.outdated(t)
	at := time.Now().Add(90 * time.Second)
	row := func(id int) (state, msg string) {
		t.Helper()
		if err := db.QueryRow(`SELECT state, message FROM git_runs WHERE id=?`, id).Scan(&state, &msg); err != nil {
			t.Fatal(err)
		}
		return
	}
	add := func(kind, state string, parent int, sched string) int {
		t.Helper()
		p := gitRunParams{Kind: kind, Items: []*gitRunItem{{InstallID: in.ID, ConnID: e.conn, ConnName: "app-01", App: "demo-api", Path: e.dir, Units: in.Units}}}
		return polExec(t, `INSERT INTO git_runs (user_id, kind, state, label, parent_id, params, created_at, scheduled_at) VALUES (?,?,?,'l',?,?,?,?)`,
			e.u.userID, kind, state, parent, string(jsonMarshal(p)), nowStamp(), sched)
	}
	restarts := func() bool {
		b, _ := os.ReadFile(e.sysLog)
		return strings.Contains(string(b), "restart")
	}
	stamp := at.UTC().Format(time.RFC3339)
	for _, state := range []string{"interrupted", "failed", "cancelled", "skipped"} {
		parent := add("update", state, 0, "")
		timed, delayed := add("restart", "scheduled", parent, stamp), add("restart", "scheduled", parent, "")
		gitSchedulerTick(time.Now())
		for _, id := range []int{timed, delayed} {
			if got, msg := row(id); got != "skipped" || !strings.Contains(msg, state) {
				t.Errorf("the restart after an update that is %s: %s %q", state, got, msg)
			}
		}
	}
	// The update still works when the time of the restart comes.
	parent := add("update", "running", 0, "")
	child := add("restart", "scheduled", parent, stamp)
	gitSchedulerTick(at.Add(time.Second))
	if got, _ := row(child); got != "scheduled" || restarts() {
		t.Errorf("the restart did not wait for the update: %s", got)
	}
	changed := string(jsonMarshal([]*gitRunItem{{InstallID: in.ID, State: "ok", Written: []string{"run.py"}}}))
	db.Exec(`UPDATE git_runs SET state='done', result=? WHERE id=?`, changed, parent)
	gitSchedulerTick(at.Add(2 * time.Second))
	if v := e.wait(t, child); v.State != "done" || !restarts() {
		t.Errorf("the restart after the update: %s %s", v.State, v.Message)
	}
	// The update took longer than a scheduled run may be late: that is not the fault of the restart.
	parent = add("update", "running", 0, "")
	child = add("restart", "scheduled", parent, stamp)
	end := at.Add(45 * time.Minute)
	gitSchedulerTick(end)
	db.Exec(`UPDATE git_runs SET state='done', ended_at=?, result=? WHERE id=?`, end.UTC().Format(time.RFC3339), changed, parent)
	gitSchedulerTick(end.Add(2 * time.Second))
	if got, _ := row(child); got != "scheduled" {
		t.Errorf("the restart did not wait until somebody looked at what the update changed: %s", got)
	}
	gitSchedulerTick(end.Add(2 * time.Minute))
	if v := e.wait(t, child); v.State != "done" {
		t.Errorf("the restart after an update of 45 minutes: %s %s", v.State, v.Message)
	}
	// WRM stopped after the update was done and before its restart had a time.
	parent = add("update", "done", 0, "")
	p := gitRunParams{Kind: "update", Items: []*gitRunItem{{InstallID: in.ID, State: "ok", Written: []string{"run.py"}}}}
	db.Exec(`UPDATE git_runs SET ended_at=?, result=? WHERE id=?`, nowStamp(), string(jsonMarshal(p.Items)), parent)
	child = add("restart", "scheduled", parent, "")
	p = gitRunParams{Kind: "restart", Items: []*gitRunItem{{InstallID: in.ID, ConnID: e.conn, ConnName: "app-01", App: "demo-api", Path: e.dir, Units: in.Units}}}
	p.Restart.Mode, p.Restart.DelayMinutes = "delay", 5
	db.Exec(`UPDATE git_runs SET params=? WHERE id=?`, string(jsonMarshal(p)), child)
	gitSchedulerTick(time.Now().Add(2 * time.Minute))
	var sched string
	db.QueryRow(`SELECT scheduled_at FROM git_runs WHERE id=?`, child).Scan(&sched)
	if got, msg := row(child); got != "scheduled" || sched == "" {
		t.Errorf("a restart that never got its time: %s %q %q", got, msg, sched)
	}
	db.Exec(`UPDATE git_runs SET state='cancelled' WHERE id=?`, child)

	// The same, but months ago, and an update that changed nothing: no restart.
	os.Remove(e.sysLog)
	for name, c := range map[string]struct{ ended, result, mode, says string }{
		"forgotten long ago": {time.Now().Add(-90 * 24 * time.Hour).UTC().Format(time.RFC3339), changed, "delay", "was not running"},
		"nothing changed":    {time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339), `[]`, "at", "nothing was changed"},
	} {
		parent = add("update", "done", 0, "")
		db.Exec(`UPDATE git_runs SET ended_at=?, result=? WHERE id=?`, c.ended, c.result, parent)
		child = add("restart", "scheduled", parent, map[string]string{"at": nowStamp()}[c.mode])
		p.Restart.Mode = c.mode
		db.Exec(`UPDATE git_runs SET params=? WHERE id=?`, string(jsonMarshal(p)), child)
		gitSchedulerTick(time.Now().Add(time.Second))
		gitSchedulerTick(time.Now().Add(6 * time.Minute))
		if got, msg := row(child); got != "skipped" || !strings.Contains(msg, c.says) || restarts() {
			t.Errorf("%s: %s %q, restarted %v", name, got, msg, restarts())
		}
	}
}

func TestV14592ScheduledRunStaysAtItsServer(t *testing.T) {
	e := newDeployEnv(t, "f592-server")
	in := e.outdated(t)
	other := startFakeHost(t, testSSHUser, testSSHPass)
	schedule := func() int {
		t.Helper()
		var v gitRunView
		if code := e.u.jsonDo("POST", "/api/git/runs", map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}},
			"schedule_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "confirm": map[string]string{strconv.Itoa(in.ID): "app-01"}}, &v); code != 200 {
			t.Fatalf("schedule: %d", code)
		}
		return v.ID
	}
	id := schedule()
	before := readFile(t, e.dir+"/run.py")
	if _, err := db.Exec(`UPDATE connections SET host=? WHERE id=?`, other.addr, e.conn); err != nil {
		t.Fatal(err)
	}
	gitSchedulerTick(time.Now().Add(time.Hour + time.Second))
	if v := e.wait(t, id); v.State != "failed" || !strings.Contains(v.Message, "now it leads to") {
		t.Errorf("a changed address: %s %q", v.State, v.Message)
	}
	if other.pwLogins.Load() != 0 {
		t.Error("the run logged in to the other server")
	}
	db.Exec(`UPDATE connections SET host=? WHERE id=?`, e.h.addr, e.conn)
	jump := e.u.addConnection("another way", other.addr)
	id = schedule()
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jump, e.conn)
	gitSchedulerTick(time.Now().Add(time.Hour + time.Second))
	if v := e.wait(t, id); v.State != "failed" || !strings.Contains(v.Message, "now it leads to") {
		t.Errorf("a changed jump host: %s %q", v.State, v.Message)
	}
	db.Exec(`UPDATE connections SET jump_conn_id=NULL WHERE id=?`, e.conn)
	if readFile(t, e.dir+"/run.py") != before {
		t.Error("a refused run changed the files")
	}
	id = schedule()
	gitSchedulerTick(time.Now().Add(time.Hour + time.Second))
	if v := e.wait(t, id); v.State != "done" || readFile(t, e.dir+"/run.py") == before {
		t.Errorf("an unchanged connection: %s %q", v.State, v.Message)
	}
}

// Linking a directory account hands the sign-in over to the directory: WRM refuses when the
// directory's rules would then keep the account out, or take its administrator role.
func TestV14592DirectoryLinkKeepsAccess(t *testing.T) {
	keepRoleSettings(t)
	keepDirectorySettings(t)
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "f592-ldap-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	ops, admins := f.group("WRM Operators"), f.group("WRM Admins")
	f.user("dora", "pw-dora")
	did := newLDAPDirectory(t, admin, f, nil)
	link := func(c *testClient) (int, string) {
		t.Helper()
		resetLoginLimiter()
		var out map[string]interface{}
		code := c.jsonDo("POST", "/api/me/ldap", map[string]interface{}{"directory": did, "username": "dora", "password": "pw-dora"}, &out)
		msg, _ := out["error"].(string)
		return code, msg
	}
	stillLocal := func(step string) {
		t.Helper()
		resetLoginLimiter()
		if code, _, _ := passwordLogin(t, srv, "f592-ldap-admin", "pw-f592-ldap-admin-123456"); code != 200 {
			t.Errorf("%s: the administrator cannot sign in any more: %d", step, code)
		}
		if id, _ := loadLDAPIdentity(`user_id=?`, admin.userID); id != nil {
			t.Errorf("%s: the account is linked", step)
		}
	}
	if code, msg := link(admin); code != 403 || !strings.Contains(msg, "not in a group") {
		t.Errorf("no rule matches: %d %q", code, msg)
	}
	stillLocal("no rule matches")
	dn := "CN=dora,OU=Users," + fakeLDAPBase
	for _, e := range f.entries {
		if strings.Contains(strings.ToLower(e.dn), "cn=dora") {
			dn = e.dn
		}
	}
	f.addMember(ops, dn)
	if code, msg := link(admin); code != 403 || !strings.Contains(msg, "stop being an administrator") {
		t.Errorf("the rules give a lower role: %d %q", code, msg)
	}
	stillLocal("the rules give a lower role")
	f.addMember(admins, dn)
	if code, msg := link(admin); code != 200 {
		t.Fatalf("the rules give the admin role: %d %q", code, msg)
	}
	// An administrator is told that a password of its own does not work for a linked account.
	other := newTestUser(t, srv, "f592-ldap-other", true)
	var out map[string]interface{}
	if code := other.jsonDo("POST", fmt.Sprintf("/api/admin/users/%d/reset-password", admin.userID), map[string]interface{}{}, &out); code != 409 {
		t.Errorf("reset in the admin panel: %d %v", code, out)
	}
	if u := v1454User(t, "f592-ldap-admin"); !u.SSOOnly || u.Hash != "!sso" {
		t.Error("the refused reset changed the account")
	}
	// The group is taken away: only the server itself lets the administrator in again.
	f.removeMember(ops, dn)
	f.removeMember(admins, dn)
	resetLoginLimiter()
	if code, _, _ := passwordLogin(t, srv, "f592-ldap-admin", "pw-dora"); code != 403 {
		t.Fatalf("sign-in without a group: %d", code)
	}
	v1454Setting(t, "cli_password_reset", "alert")
	text, err := quietCLI(t, func() error { return resetPasswordCLI("f592-ldap-admin", false) })
	if err != nil || !strings.Contains(text, "That link is removed") || strings.Contains(text, "local_login") {
		t.Fatalf("reset on the server: %v %q", err, text)
	}
	_, rest, _ := strings.Cut(text, "f592-ldap-admin: ")
	pw, _, _ := strings.Cut(rest, "\n")
	resetLoginLimiter()
	if code, me, _ := passwordLogin(t, srv, "f592-ldap-admin", pw); code != 200 || me["is_admin"] != true {
		t.Errorf("sign-in with the new password: %d %v", code, me)
	}
	if u := v1454User(t, "f592-ldap-admin"); u.SSOOnly {
		t.Error("the account still signs in only through the directory")
	}
	v1454Setting(t, "local_login", "break_glass")
	if text, err := quietCLI(t, func() error { return resetPasswordCLI("f592-ldap-admin", false) }); err != nil || !strings.Contains(text, "WRM_LOCAL_LOGIN=all") {
		t.Errorf("local passwords are limited: %v %q", err, text)
	}
}

// A connection is changed as a whole or not at all, and every change is in the audit log.
func TestV14592ConnectionChangeIsAudited(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f592-conn", false)
	id := u.addConnection("f592-a", "192.0.2.10:22")
	path := fmt.Sprintf("/api/connections/%d", id)
	long := strings.Repeat("x", maxNotesLength+1)
	entries := func() (n int, last string) {
		t.Helper()
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE user_id=? AND action='connection.updated'`, u.userID).Scan(&n)
		db.QueryRow(`SELECT details FROM audit_log WHERE user_id=? AND action='connection.updated' ORDER BY id DESC LIMIT 1`, u.userID).Scan(&last)
		return n, last
	}
	put := func(m map[string]interface{}) int {
		t.Helper()
		body := map[string]interface{}{"name": "f592-a", "protocol": "SSH", "host": "192.0.2.10:22", "username": "root", "auth_method": "PASSWORD"}
		for k, v := range m {
			body[k] = v
		}
		return u.jsonDo("PUT", path, body, nil)
	}
	stored := func() (host, notes, opts, bmc string) {
		db.QueryRow(`SELECT host, notes, COALESCE(options,''), COALESCE(bmc,'') FROM connections WHERE id=?`, id).Scan(&host, &notes, &opts, &bmc)
		return
	}
	put(nil)
	start, _ := entries()
	for name, m := range map[string]map[string]interface{}{
		"notes": {"host": "203.0.113.9:22", "notes": long},
		"bmc":   {"host": "203.0.113.9:22", "notes": "short", "bmc": map[string]interface{}{"type": "redfish", "host": "not a host"}},
	} {
		if code := put(m); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
		if host, notes, _, _ := stored(); host != "192.0.2.10:22" || notes != "" {
			t.Errorf("%s: an answer with an error changed the connection: %s %q", name, host, notes)
		}
	}
	// A database that takes only a part of the change takes none of it.
	if _, err := db.Exec(`CREATE TRIGGER f592_notes BEFORE UPDATE OF notes ON connections WHEN NEW.notes='refuse' BEGIN SELECT RAISE(ABORT, 'no'); END`); err == nil {
		if code := put(map[string]interface{}{"host": "203.0.113.9:22", "notes": "refuse"}); code != 503 {
			t.Errorf("a refused write: %d", code)
		}
		db.Exec(`DROP TRIGGER f592_notes`)
		if host, _, _, _ := stored(); host != "192.0.2.10:22" {
			t.Errorf("a refused write changed the address to %s", host)
		}
	}
	if n, last := entries(); n != start {
		t.Errorf("refused changes are in the audit log: %d, %s", n-start, last)
	}
	for i, c := range []struct {
		body map[string]interface{}
		want string
	}{
		{map[string]interface{}{"notes": "a note"}, `"notes"`},
		{map[string]interface{}{"protocol": "RDP", "options": map[string]string{"security": "tls"}}, `"protocol"`},
		{map[string]interface{}{"protocol": "RDP", "options": map[string]string{"security": "any"}}, `"options":["security"]`},
		{nil, `"protocol"`},
		{map[string]interface{}{"monitor": false}, `"monitor"`},
		{map[string]interface{}{"bmc": map[string]interface{}{"type": "redfish", "host": "192.0.2.11", "username": "root", "password": "Demo-Bmc-1"}}, `"bmc"`},
		{map[string]interface{}{"host": "203.0.113.9:22"}, `"host"`},
		{map[string]interface{}{"host": "203.0.113.9:22", "label": map[string]string{"color": "#112233"}}, `"label"`},
	} {
		if code := put(c.body); code != 200 {
			t.Errorf("%s: %d", c.want, code)
		}
		if n, last := entries(); n != start+i+1 || !strings.Contains(last, c.want) || strings.Contains(last, "Demo-Bmc-1") {
			t.Errorf("%s: %d entries, last %s", c.want, n-start, last)
		}
	}
	n, _ := entries()
	if code := put(map[string]interface{}{"host": "203.0.113.9:22", "notes": "a note", "monitor": false, "label": map[string]string{"color": "#112233"},
		"bmc": map[string]interface{}{"type": "redfish", "host": "192.0.2.11", "username": "root"}}); code != 200 {
		t.Errorf("the same again: %d", code)
	}
	if again, last := entries(); again != n {
		t.Errorf("nothing changed, but the audit log says %s", last)
	}
	if code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "f592-long", "protocol": "SSH", "host": "192.0.2.12", "username": "root", "auth_method": "PASSWORD", "notes": long}, nil); code != 400 {
		t.Errorf("a new connection with notes that are too long: %d", code)
	}
	// BMC settings that a policy refuses by now are stored already: the connection can still be changed.
	t.Setenv("WRM_EGRESS_POLICY", "public_only")
	bmc := map[string]interface{}{"type": "redfish", "host": "192.0.2.11", "username": "root"}
	if err := guardEgressHost("10.0.0.5"); err == nil {
		t.Fatal("the policy has no effect")
	}
	db.Exec(`UPDATE connections SET bmc=REPLACE(bmc, '192.0.2.11', '10.0.0.5') WHERE id=?`, id)
	bmc["host"] = "10.0.0.5"
	if code := put(map[string]interface{}{"host": "203.0.113.10:22", "bmc": bmc}); code != 200 {
		t.Errorf("a change beside the stored BMC settings: %d", code)
	}
	bmc["host"] = "10.0.0.6"
	if code := put(map[string]interface{}{"host": "203.0.113.11:22", "bmc": bmc}); code != 400 {
		t.Errorf("another BMC address that the policy refuses: %d", code)
	}
}

// A connection that cannot be created as asked leaves nothing behind.
func TestV14592NewConnectionIsAllOrNothing(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f592-new", false)
	count := func(q string, args ...interface{}) (n int) {
		db.QueryRow(q, args...).Scan(&n)
		return n
	}
	post := func(m map[string]interface{}) (int, map[string]interface{}) {
		body := map[string]interface{}{"name": "f592-new", "protocol": "SSH", "host": "192.0.2.20", "username": "root", "auth_method": "PASSWORD", "label": map[string]string{"color": "#445566"}}
		for k, v := range m {
			body[k] = v
		}
		var out map[string]interface{}
		return u.jsonDo("POST", "/api/connections", body, &out), out
	}
	nothing := func(step string) {
		t.Helper()
		if n := count(`SELECT COUNT(*) FROM connections WHERE user_id=?`, u.userID) + count(`SELECT COUNT(*) FROM visual_labels WHERE user_id=?`, u.userID); n != 0 {
			t.Errorf("%s: %d rows stayed", step, n)
		}
	}
	if code, out := post(map[string]interface{}{"bmc": map[string]interface{}{"type": "redfish", "host": "not a host"}}); code != 400 || !strings.HasPrefix(fmt.Sprint(out["error"]), "BMC: ") {
		t.Errorf("a BMC address that is none: %d %v", code, out)
	}
	nothing("a refused BMC")
	if _, err := db.Exec(`CREATE TRIGGER f592_new BEFORE INSERT ON visual_labels WHEN NEW.color='#445566' BEGIN SELECT RAISE(ABORT, 'no'); END`); err == nil {
		code, _ := post(nil)
		db.Exec(`DROP TRIGGER f592_new`)
		if code != 503 {
			t.Errorf("a refused write: %d", code)
		}
		nothing("a refused label")
	}
	code, out := post(map[string]interface{}{"notes": "a note", "monitor": false, "tags": []string{"demo"}, "options": map[string]string{"keepalive": "30"},
		"bmc": map[string]interface{}{"type": "redfish", "host": "192.0.2.21", "username": "root", "password": "Demo-Bmc-1"}})
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	c, err := loadConnectionRaw(int(out["id"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	b, ok, _ := readBMC(c.ID)
	if !ok || b.Password != "Demo-Bmc-1" || loadNotes(c.ID) != "a note" || count(`SELECT monitor FROM connections WHERE id=?`, c.ID) != 0 || loadVisualLabel("connection", c.ID) == nil {
		t.Errorf("the new connection: %+v, BMC %v %+v", c, ok, b)
	}
}

// A small workbook that unpacks to a lot is read in little memory or refused.
func TestV14592WorkbookBombs(t *testing.T) {
	const mb = 1 << 20
	names := strings.Repeat(`<definedName name="_xlnm.Print_Area" localSheetId="1">'A longer name of a sheet'!$A$1:$K$90</definedName>`, 20000)
	parts := func(workbook, rels, sheet, shared string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, body := range map[string]string{
			"xl/workbook.xml":            workbook,
			"xl/_rels/workbook.xml.rels": rels,
			"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + sheet + `</sheetData></worksheet>`,
			"xl/worksheets/data.xml":     `<worksheet><sheetData>` + sheet + `</sheetData></worksheet>`,
			"xl/sharedStrings.xml":       `<sst>` + shared + `</sst>`,
		} {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			w.Write([]byte(body))
		}
		zw.Close()
		return buf.Bytes()
	}
	book := func(sheet, shared string) []byte {
		return parts(`<workbook xmlns:r="x"><sheets><sheet name="S" sheetId="7" r:id="rId3"/></sheets><definedNames>`+names+`</definedNames></workbook>`,
			`<Relationships><Relationship Id="rId3" Target="worksheets/data.xml"/></Relationships>`, sheet, shared)
	}
	for name, c := range map[string]struct {
		data []byte
		rows int // -1: refused
	}{
		"empty cells":      {book(`<row>`+strings.Repeat(`<c/>`, 8*mb/4)+`</row>`, ""), 1},
		"one text for all": {book(strings.Repeat(`<row>`+strings.Repeat(`<c t="s"><v>0</v></c>`, 200)+`</row>`, 200), `<si><t>`+strings.Repeat("x", 900<<10)+`</t></si>`), -1},
		"attributes":       {book(`<row`+strings.Repeat(` a=""`, 8*mb/5)+`/>`, ""), -1},
		"empty texts":      {book(`<row/>`, strings.Repeat(`<si/>`, xlsxMaxTexts+1)), -1},
		"only formatted":   {book(strings.Repeat(`<row>`+strings.Repeat(`<c s="4"/>`, 150)+`<c><v>1</v></c></row>`, 15), ""), 15},
		"formatted sheet":  {book(strings.Repeat(`<row><c><v>1</v></c>`+strings.Repeat(`<c s="12"/>`, 160)+`</row>`, 5000), ""), 5000},
		"far cells":        {book(strings.Repeat(`<row><c r="GR1"><v>1</v></c></row>`, 20000), ""), -1},
		"a lot of rows":    {book(strings.Repeat(`<row><c><v>7.0</v></c></row>`, 30000), ""), maxInventoryRows},
		"cut off":          {book(`<row><c><v>1</v></c></row><row>`, ""), -1},
		"long names":       {parts(`<workbook><sheets>`+strings.Repeat(`<sheet name="`+strings.Repeat("a", 1000<<10)+`"/>`, 20)+`</sheets></workbook>`, ``, `<row/>`, ``), 1},
		"every part":       {parts(`<workbook><sheets><sheet name="S"/></sheets>`+strings.Repeat(`<a/>`, mb)+`</workbook>`, `<R>`+strings.Repeat(`<a/>`, mb)+`</R>`, strings.Repeat(`<a/>`, mb), ``), -1},
	} {
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		var peak atomic.Uint64
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			for {
				var now runtime.MemStats
				runtime.ReadMemStats(&now)
				peak.Store(max(peak.Load(), now.HeapAlloc))
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
		}()
		start := time.Now()
		limit := xlsxMaxBytes
		if name == "every part" { // 4 MB each: together they are more than a smaller limit
			xlsxMaxBytes = 10 * mb
		}
		tf, err := parseTableFile("bomb.xlsx", c.data, "")
		xlsxMaxBytes = limit
		if took := time.Since(start); took > 30*time.Second {
			t.Errorf("%s: %s", name, took)
		}
		t.Logf("%s: %s", name, time.Since(start))
		if err == nil && len(strings.Join(tf.Sheets, "")) > mb {
			t.Errorf("%s: names of %d bytes", name, len(strings.Join(tf.Sheets, "")))
		}
		close(stop)
		<-stopped
		if used := int64(peak.Load()) - int64(before.HeapAlloc); used > 150*mb {
			t.Errorf("%s: %d bytes took %d MB", name, len(c.data), used/mb)
		}
		if c.rows < 0 {
			if err == nil {
				t.Errorf("%s: accepted with %d rows", name, len(tf.rows))
			}
		} else if err != nil || len(tf.rows) != c.rows {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What a formula makes of a text stays as it is; a number loses only its .0.
func TestV14592FormulaTexts(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("xl/workbook.xml")
	io.WriteString(w, `<workbook><sheets><sheet name="S"/></sheets></workbook>`)
	w, _ = zw.Create("xl/worksheets/sheet1.xml")
	io.WriteString(w, `<worksheet><sheetData><row><c t="str"><f>TEXT(7,"000")</f><v>007</v></c><c t="str"><v>+385911234567</v></c><c><v>22.0</v></c><c t="str"><v>1.0</v></c></row></sheetData></worksheet>`)
	zw.Close()
	tf, err := parseTableFile("formula.xlsx", buf.Bytes(), "")
	if err != nil || len(tf.rows) != 1 || strings.Join(tf.rows[0], "|") != "007|+385911234567|22|1.0" {
		t.Errorf("%v %v", tf, err)
	}
}

// Hook names that nobody created leave nothing in memory, however many are tried.
func TestV14592UnknownHooksLeaveNoTrace(t *testing.T) {
	srv := newTestServer(t)
	keys := func() (n int) {
		mcpRate.Lock()
		defer mcpRate.Unlock()
		for k := range mcpRate.m {
			if strings.HasPrefix(k, "git-hook") {
				n++
			}
		}
		return n
	}
	mcpRate.Lock()
	clear(mcpRate.m)
	mcpRate.Unlock()
	limited := 0
	for i := 0; i < gitHookRatePerMin+20; i++ {
		switch code, _ := postHook(t, srv.URL, fmt.Sprintf("/api/hooks/git/made-up-%d-%s", i, strings.Repeat("x", 2000)), nil, nil); code {
		case 429:
			limited++
		case 404:
		default:
			t.Errorf("an unknown hook: %d", code)
		}
	}
	if limited != 20 || keys() != 1 {
		t.Errorf("%d requests refused, %d keys remembered", limited, keys())
	}
	mcpRate.Lock()
	clear(mcpRate.m)
	mcpRate.Unlock()
	ev, now := gitHookEvent{Delivery: strings.Repeat("d", 100000)}, time.Now()
	if hookSeen(-1, ev, now) || !hookSeen(-1, ev, now) {
		t.Error("a long delivery ID is not recognised again")
	}
	gitHookState.Lock()
	defer gitHookState.Unlock()
	for k := range gitHookState.seen {
		if len(k) > 200 {
			t.Errorf("a key of %d bytes is kept", len(k))
		}
		if strings.HasPrefix(k, "-1|") {
			delete(gitHookState.seen, k)
		}
	}
}
