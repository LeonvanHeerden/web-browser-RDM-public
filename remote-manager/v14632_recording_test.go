package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"math/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A recording that reaches recording_max_mb is never silent. At the level Home it ends there and
// the person in the session hears of it; from the level Business on it goes on.
func TestV14632RecordingAtItsLimit(t *testing.T) {
	user := 0
	noise := make([]byte, 128<<10)
	for i := range noise {
		noise[i] = byte('0' + rand.Intn(75))
	}
	type kind struct {
		name  string
		start func() (write func([]byte), end func(), stopped func() bool, id int64)
	}
	term := func(protocol string) (*termAudit, *atomic.Bool) {
		ta, err := startTerminalSession(httptest.NewRequest("GET", "/ws/ssh", nil), &connAccess{UserID: user},
			Connection{ID: 1, UserID: user, Name: "demo-" + protocol, Host: "h.example.com", Protocol: protocol})
		if err != nil {
			t.Fatal(err)
		}
		told := new(atomic.Bool)
		ta.recStopped = func() { told.Store(true) }
		return ta, told
	}
	kinds := []kind{
		{"terminal", func() (func([]byte), func(), func() bool, int64) {
			ta, told := term("SSH")
			ta.connected(80, 24, "")
			return ta.output, func() { ta.end("closed", nil) }, told.Load, ta.ID
		}},
		{"desktop", func() (func([]byte), func(), func() bool, int64) {
			ta, told := term("RDP")
			ta.desktopConnected("RDP", "")
			return ta.desktopOutput, func() { ta.desktopEnd("closed") }, told.Load, ta.ID
		}},
		{"ai", func() (func([]byte), func(), func() bool, int64) {
			s := &aiSession{UID: randomToken(8), UserID: user, Username: usernameOf(user), ConnID: 1, ConnName: "demo-ai"}
			if err := s.startRecording(httptest.NewRequest("GET", "/", nil)); err != nil {
				t.Fatal(err)
			}
			return s.rec.Output, func() { s.finishRecording("closed") }, func() bool { return false }, s.termID
		}},
	}
	for _, level := range []string{"home", "business", "enterprise"} {
		dir := v1458Recordings(t, level, false)
		polSettings(t, map[string]string{"session_recording": "1", "audit_enabled": "1", "security_level": level, "recording_max_mb": "1"})
		for _, k := range kinds {
			user = polUser(t, "v14632-rec-"+level+"-"+k.name, false) // each user has one alert an hour
			after := lastAuditID()
			write, end, stopped, id := k.start()
			write([]byte("THE-FIRST-LINE\r\n"))
			for i := 0; i < 24; i++ { // about 3 MB
				write(noise)
			}
			write([]byte("THE-LAST-LINE\r\n"))
			want := map[bool]string{true: "limit_stopped", false: "limit_passed"}[level == "home"]
			waitUntil(t, level+": the alert about the "+k.name, func() bool {
				var n int
				db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND id>? AND details LIKE ? AND details LIKE '%granic%'`, after, "%size limit%("+k.name+")%1 MB%").Scan(&n)
				return n > 0
			})
			if k.name != "ai" {
				if level == "home" {
					waitUntil(t, "the word to the browser", stopped)
				} else if stopped() {
					t.Errorf("%s %s: the browser is told that the recording ended", level, k.name)
				}
			}
			end()
			var entries, others int
			db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND session_id=? AND details LIKE ?`, recordingFailedAction, id, `%"outcome":"`+want+`"%`).Scan(&entries)
			db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND session_id=?`, recordingFailedAction, id).Scan(&others)
			if entries < 1 || entries != others || (level == "home" && entries != 1) || entries > 4 {
				t.Errorf("%s %s: %d entries %s of %d", level, k.name, entries, want, others)
			}
			var truncated int
			var rel string
			if err := db.QueryRow(`SELECT truncated, path FROM session_recordings WHERE session_id=?`, id).Scan(&truncated, &rel); err != nil {
				t.Fatal(err)
			}
			if (truncated == 1) != (level == "home") {
				t.Errorf("%s %s: truncated %d", level, k.name, truncated)
			}
			text := v14632Unzip(t, filepath.Join(dir, filepath.FromSlash(rel)))
			if !strings.Contains(text, "THE-FIRST-LINE") || strings.Contains(text, "THE-LAST-LINE") == (level == "home") {
				t.Errorf("%s %s: the recording of %d bytes does not hold what it should", level, k.name, len(text))
			}
		}
	}
}

func v14632Unzip(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
