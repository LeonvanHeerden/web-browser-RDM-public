package main

import (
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
