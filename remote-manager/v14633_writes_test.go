package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// SQLite has no queue for its write lock. A flood of audit entries took it back at once each time,
// and a setting or the state of a backup ended in "database is locked" after ten seconds.
func TestV14633AuditEntriesLeaveRoomForOtherWrites(t *testing.T) {
	newTestServer(t)
	count := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='test.v14633_flood'`).Scan(&n)
		return n
	}
	stop := auditWriters(t, 4, "test.v14633_flood")
	waitUntil(t, "the writers to start", func() bool { return count() > 20 })
	for range 40 {
		start := time.Now()
		if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES ('_v14633','1') ON CONFLICT(key) DO UPDATE SET value=excluded.value`); err != nil {
			t.Fatalf("after %s: %v", time.Since(start), err)
		}
		// With the breaks it is about a third of a second.
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("a write waited %s", d)
		}
		time.Sleep(30 * time.Millisecond) // or all of them fit into one break
	}
	stop()
	db.Exec(`DELETE FROM app_settings WHERE key='_v14633'`)
	if v := verifyAuditChain(); !v.OK {
		t.Fatalf("audit chain: %+v", v)
	}
}

func TestV14633WritePace(t *testing.T) {
	now := time.Now()
	w := writePace{busy: paceBusy, last: now}
	if d := w.wait(now.Add(10 * time.Millisecond)); d != paceBreak-10*time.Millisecond {
		t.Errorf("after a long series: %s", d)
	}
	if d := w.wait(now); d != 0 {
		t.Errorf("a break counts once: %s", d)
	}
	w = writePace{busy: paceBusy, last: now}
	if d := w.wait(now.Add(paceBreak)); d != 0 || w.busy != 0 {
		t.Errorf("after a pause: %s, busy %s", d, w.busy)
	}
	w = writePace{busy: paceBusy - 1, last: now}
	if d := w.wait(now); d != 0 {
		t.Errorf("a short series: %s", d)
	}
	w = writePace{}
	if d := w.wait(now); d != 0 {
		t.Errorf("the first write: %s", d)
	}
}

// When WRM ends it has five seconds for what waits, and nobody is left to make room for.
func TestV14633NoBreaksAtTheEnd(t *testing.T) {
	if dbPostgres {
		t.Skip("writers queue in PostgreSQL")
	}
	took := func() time.Duration {
		w := writePace{busy: paceBusy, last: time.Now()}
		start := time.Now()
		w.do(func() error { return nil })
		return time.Since(start)
	}
	if d := took(); d < paceBreak/2 {
		t.Errorf("no break after a long series: %s", d)
	}
	paceOff.Store(true)
	defer paceOff.Store(false)
	if d := took(); d >= paceBreak/2 {
		t.Errorf("a break while WRM ends: %s", d)
	}
}

// Nobody has signed in at the OAuth addresses of MCP, so what they write into the audit log is limited.
func TestV14633RefusedOriginsAreLimited(t *testing.T) {
	e := newMCPEnv(t)
	reset := func() { // the other tests come from the same address
		mcpRate.Lock()
		mcpRate.m = map[string]*rateWindow{}
		mcpRate.Unlock()
	}
	reset()
	t.Cleanup(reset)
	const origin = "https://v14633.evil.example.com"
	for _, path := range []string{"/oauth/register", "/oauth/token"} {
		for range 10 {
			req, _ := http.NewRequest("POST", e.srv+path, strings.NewReader(`{}`))
			req.Header.Set("Origin", origin)
			r, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
			if r.StatusCode != 403 {
				t.Fatalf("%s from a foreign origin: %d", path, r.StatusCode)
			}
		}
	}
	if n := mcpAuditCount("mcp.origin_refused", "v14633.evil"); n == 0 || n > 5 {
		t.Errorf("%d entries", n)
	}
}
