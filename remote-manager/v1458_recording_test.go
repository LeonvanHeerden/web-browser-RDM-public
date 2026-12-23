package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// v1458Recordings turns recording on, with its files in a new folder. broken makes that folder a
// file, so that nothing can be created in it, also not by root.
func v1458Recordings(t *testing.T, level string, broken bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "recordings")
	if broken {
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WRM_RECORDINGS_DIR", dir)
	polSettings(t, map[string]string{"session_recording": "1", "audit_enabled": "1", "security_level": level, "recording_max_mb": "10"})
	return dir
}

func v1458Files(dir string) (files []string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	return files
}

type v1458Session struct {
	kind  string
	start func(user int) (recorded bool, err error)
}

// v1458Sessions starts each kind of session up to the point where it would work.
func v1458Sessions(t *testing.T) []v1458Session {
	req := httptest.NewRequest("GET", "/ws/ssh", nil)
	return []v1458Session{
		{"terminal", func(user int) (bool, error) {
			ta, err := startTerminalSession(req, &connAccess{UserID: user}, Connection{ID: 1, UserID: user, Name: "demo-ssh", Host: "h.example.com", Protocol: "SSH"})
			if err != nil {
				return false, err
			}
			defer ta.end("closed", nil)
			return ta.connected(80, 24, ""), nil
		}},
		{"desktop", func(user int) (bool, error) {
			ta, err := startDesktopSession(req, &connAccess{UserID: user}, Connection{ID: 1, UserID: user, Name: "demo-rdp", Host: "h.example.com", Protocol: "RDP"})
			if err != nil {
				return false, err
			}
			defer ta.desktopEnd("closed")
			return ta.desktopConnected("RDP", ""), nil
		}},
		{"ai", func(user int) (bool, error) {
			s := &aiSession{UID: randomToken(8), UserID: user, Username: fmt.Sprint("ai-user-", user), ConnID: 1, ConnName: "demo-ai"}
			if err := s.startRecording(req); err != nil {
				return false, err
			}
			defer s.finishRecording("closed")
			return s.rec != nil, nil
		}},
	}
}

// The folder of the recordings cannot be written. There is always an alert; from the level
// Business on nobody but a break-glass administrator gets a session.
func TestV1458RecordingNotWritable(t *testing.T) {
	user := polUser(t, "v1458-rec-user", false)
	glass := polUser(t, "v1458-rec-glass", true)
	polExec(t, `UPDATE users SET break_glass=1 WHERE id=?`, glass)
	for _, tc := range []struct {
		level   string
		user    int
		outcome string
	}{
		{"home", user, "not_recorded"}, {"business", user, "refused"}, {"enterprise", user, "refused"}, {"enterprise", glass, "break_glass"},
	} {
		t.Run(tc.level+" "+tc.outcome, func(t *testing.T) {
			v1458Recordings(t, tc.level, true)
			for _, s := range v1458Sessions(t) {
				alertFailures.Lock()
				clear(alertFailures.fired) // one alert an hour for each user
				alertFailures.Unlock()
				after := lastAuditID()
				recorded, err := s.start(tc.user)
				if recorded {
					t.Errorf("%s: recorded into nothing", s.kind)
				}
				if (err != nil) != (tc.outcome == "refused") {
					t.Errorf("%s: %v", s.kind, err)
				}
				if err != nil && (!isNotRecorded(err) || !strings.Contains(err.Error(), "cannot be recorded (the folder")) {
					t.Errorf("%s: the text does not say why: %v", s.kind, err)
				}
				a := waitAlert(t, "recording_failed", after)
				if !strings.Contains(detStr(a, "summary"), "("+s.kind+")") || detStr(a, "summary_hr") == "" {
					t.Errorf("%s: alert %v", s.kind, a)
				}
				var outcome string
				db.QueryRow(`SELECT details FROM audit_log WHERE action=? AND id>?`, recordingFailedAction, after).Scan(&outcome)
				if !strings.Contains(outcome, `"outcome":"`+tc.outcome+`"`) {
					t.Errorf("%s: audit %s", s.kind, outcome)
				}
				var status string
				db.QueryRow(`SELECT status FROM terminal_sessions ORDER BY id DESC LIMIT 1`).Scan(&status)
				if want := map[bool]string{true: "failed", false: "closed"}[err != nil]; status != want {
					t.Errorf("%s: the session is %q, want %q", s.kind, status, want)
				}
			}
		})
	}
}

// With a folder that works every kind is recorded, and an attempt that never connects leaves
// no file behind.
func TestV1458RecordingFiles(t *testing.T) {
	user := polUser(t, "v1458-rec-files", false)
	dir := v1458Recordings(t, "enterprise", false)
	for _, s := range v1458Sessions(t) {
		if recorded, err := s.start(user); !recorded || err != nil {
			t.Errorf("%s: %v %v", s.kind, recorded, err)
		}
	}
	files := v1458Files(dir)
	if len(files) != 3 {
		t.Fatalf("files: %v", files)
	}
	for _, protocol := range []string{"SSH", "RDP"} {
		ta, err := startTerminalSession(httptest.NewRequest("GET", "/ws/ssh", nil), &connAccess{UserID: user}, Connection{ID: 1, UserID: user, Name: "x", Host: "h.example.com", Protocol: protocol})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(v1458Files(dir)); n != 4 {
			t.Fatalf("%s: the file is not made before WRM connects (%d files)", protocol, n)
		}
		ta.failed("no answer")
		if n := len(v1458Files(dir)); n != 3 {
			t.Errorf("%s: a failed attempt left a file (%d files)", protocol, n)
		}
	}
}

// The file stops taking data in the middle: an alert, and the session goes on.
func TestV1458RecordingStops(t *testing.T) {
	user := polUser(t, "v1458-rec-stops", false)
	v1458Recordings(t, "enterprise", false)
	noise := make([]byte, 256<<10) // does not compress, so it reaches the file at once
	rand.Read(noise)
	start := func(protocol string) *termAudit {
		ta, err := startTerminalSession(httptest.NewRequest("GET", "/ws/ssh", nil), &connAccess{UserID: user},
			Connection{ID: 1, UserID: user, Name: "demo-" + protocol, Host: "h.example.com", Protocol: protocol})
		if err != nil {
			t.Fatal(err)
		}
		return ta
	}
	for _, tc := range []struct {
		protocol string
		run      func(ta *termAudit)
	}{
		{"SSH", func(ta *termAudit) {
			ta.connected(80, 24, "")
			ta.rec.Load().file.Close()
			ta.output(noise)
			waitUntil(t, "the alert while the session runs", func() bool { return ta.ended.Load() || v1458Stopped(ta) })
			ta.output([]byte("goes on"))
			if ta.ended.Load() {
				t.Error("the session was ended")
			}
			ta.end("closed", nil)
		}},
		{"RDP", func(ta *termAudit) {
			ta.desktopConnected("RDP", "")
			v, _ := desktopRecs.Load(ta.UID)
			v.(*guacRecorder).file.Close()
			ta.desktopOutput(noise)
			if !v1458Stopped(ta) {
				t.Error("no word while the session runs")
			}
			ta.desktopOutput([]byte("goes on"))
			ta.desktopEnd("closed")
		}},
	} {
		alertFailures.Lock()
		clear(alertFailures.fired)
		alertFailures.Unlock()
		after := lastAuditID()
		ta := start(tc.protocol)
		tc.run(ta)
		if a := waitAlert(t, "recording_failed", after); !strings.Contains(detStr(a, "summary"), "running session stopped") {
			t.Errorf("%s: alert %v", tc.protocol, a)
		}
		var n, rows int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND session_id=?`, recordingFailedAction, ta.ID).Scan(&n)
		db.QueryRow(`SELECT COUNT(*) FROM session_recordings WHERE session_id=?`, ta.ID).Scan(&rows)
		if n != 1 || rows != 1 {
			t.Errorf("%s: %d audit entries, %d recordings kept", tc.protocol, n, rows)
		}
	}
}

func v1458Stopped(ta *termAudit) bool {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND session_id=?`, recordingFailedAction, ta.ID).Scan(&n)
	return n > 0
}

func TestV1458RecordingDiskFullText(t *testing.T) {
	err := errNotRecorded{&os.PathError{Op: "write", Path: "/data/recordings/x", Err: syscall.ENOSPC}}
	if !strings.Contains(err.Error(), "disk of the WRM server is full") || strings.Contains(err.Error(), "/data") || !errors.Is(err, syscall.ENOSPC) {
		t.Fatal(err)
	}
}
