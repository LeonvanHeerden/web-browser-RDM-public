package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// v1454Log is an audit log in a database of its own, written the way WRM writes it. known is
// what the running process remembers; restart forgets it.
type v1454Log struct {
	t     *testing.T
	d     *sql.DB
	key   []byte
	known auditMark
	own   []string // actions WRM added on its own
}

func newV1454Log(t *testing.T) *v1454Log {
	t.Helper()
	e := newV1452Env(t)
	d, err := sql.Open("sqlite", e.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return &v1454Log{t: t, d: d, key: v1452Random(32)}
}

func (l *v1454Log) restart() { l.known = auditMark{} }

func (l *v1454Log) write(rows ...auditRow) {
	l.t.Helper()
	next, own, err := auditAdd(context.Background(), l.d, l.key, l.known, rows...)
	if err != nil {
		l.t.Fatal(err)
	}
	l.known = next
	for _, e := range own {
		l.own = append(l.own, e.action)
	}
}

func v1454Row(i int) auditRow {
	return auditRow{ts: nowRFC(), userID: 1, username: "v1454-ana", action: "test.v1454", target: fmt.Sprint(i), details: `{"n":1}`}
}

func (l *v1454Log) fill(n int) {
	l.t.Helper()
	for i := 0; i < n; i++ {
		l.write(v1454Row(i))
	}
}

// old adds an entry the way an older version did: without the mark; form is "plain" (before
// v13.14.5), "keyed" or "cli" (wrm -lockdown before v14.53.0).
func (l *v1454Log) old(form, ts string) {
	l.t.Helper()
	var prev string
	l.d.QueryRow(`SELECT hash FROM audit_log WHERE hash != '' ORDER BY id DESC LIMIT 1`).Scan(&prev)
	e := v1454Row(0)
	e.ts = ts
	h := ""
	switch form {
	case "plain":
		h = auditHash(prev, e.ts, e.userID, e.username, e.ip, e.action, e.target, e.details, 0, 0)
	case "keyed":
		h = e.hash(auditChainKeyOf(l.key), prev)
	case "cli":
		e.userID, e.username, e.action = 0, "cli", "security.lockdown_on"
		h = e.hash(auditChainKeyOf(nil), prev)
	}
	if _, err := e.insert(context.Background(), l.d, prev, h); err != nil {
		l.t.Fatal(err)
	}
}

func (l *v1454Log) exec(q string, args ...interface{}) {
	l.t.Helper()
	for _, tr := range []string{"audit_log_no_update", "audit_log_no_delete"} { // the attacker has the file
		v1452Exec(l.t, l.d, `DROP TRIGGER IF EXISTS `+tr)
	}
	v1452Exec(l.t, l.d, q, args...)
}

func (l *v1454Log) mark() (v string) {
	l.d.QueryRow(`SELECT value FROM app_settings WHERE key='_audit_mark'`).Scan(&v)
	return v
}

// rewrite replaces every hash with the old form, which needs no key.
func (l *v1454Log) rewrite() {
	l.t.Helper()
	rows, err := l.d.Query(`SELECT id, ts, COALESCE(user_id,0), username, ip, action, target, details FROM audit_log ORDER BY id`)
	if err != nil {
		l.t.Fatal(err)
	}
	ids, list := []int{}, []auditRow{}
	for rows.Next() {
		var id int
		var e auditRow
		if err := rows.Scan(&id, &e.ts, &e.userID, &e.username, &e.ip, &e.action, &e.target, &e.details); err != nil {
			l.t.Fatal(err)
		}
		ids, list = append(ids, id), append(list, e)
	}
	rows.Close()
	prev := ""
	for i, e := range list {
		h := auditHash(prev, e.ts, e.userID, e.username, e.ip, e.action, e.target, e.details, 0, 0)
		l.exec(`UPDATE audit_log SET prev_hash=?, hash=? WHERE id=?`, prev, h, ids[i])
		prev = h
	}
}

func (l *v1454Log) want(what string, ok bool, reason string) {
	l.t.Helper()
	r := verifyAuditChainFrom(context.Background(), l.d, l.key, l.known)
	if r.OK != ok || !strings.Contains(r.Reason, reason) {
		l.t.Errorf("%s: %+v, want ok=%v %q", what, r, ok, reason)
	}
}

// v1454Setting changes a policy for one test.
func v1454Setting(t *testing.T, key, value string) {
	t.Helper()
	settingsStore.RLock()
	old, had := settingsStore.values[key]
	settingsStore.RUnlock()
	mustSetSetting(t, key, value)
	t.Cleanup(func() {
		if had {
			setSetting(key, old)
			return
		}
		db.Exec(`DELETE FROM app_settings WHERE key=?`, key)
		settingsStore.Lock()
		delete(settingsStore.values, key)
		settingsStore.Unlock()
	})
}

const v1454Last = `(SELECT MAX(id) FROM audit_log)`

// A15: what somebody with write access to the database, but without the key, can do.
func TestV1454AuditTampering(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tamper func(l *v1454Log)
		reason string
		alert  bool // noticed when the next entry is written, not only by the check
	}{
		{"newest entries removed", func(l *v1454Log) { l.exec(`DELETE FROM audit_log WHERE id > ` + v1454Last + `-3`) }, "newest entries", true},
		{"everything removed", func(l *v1454Log) { l.exec(`DELETE FROM audit_log`) }, "newest entries", true},
		{"one entry changed", func(l *v1454Log) { l.exec(`UPDATE audit_log SET target='x' WHERE id=` + v1454Last + `-2`) }, "this entry was changed", false},
		{"the newest entry replaced with an unsigned one", func(l *v1454Log) { l.exec(`UPDATE audit_log SET target='x', hash='' WHERE id=` + v1454Last) }, "newest entries", true},
		{"all rewritten without the key", func(l *v1454Log) { l.rewrite() }, "this entry was changed", true},
		{"the mark forged", func(l *v1454Log) {
			l.exec(`DELETE FROM audit_log WHERE id = ` + v1454Last)
			l.exec(`UPDATE app_settings SET value=json_set(value,'$.last_id',(SELECT MAX(id) FROM audit_log),'$.hash',(SELECT hash FROM audit_log ORDER BY id DESC LIMIT 1)) WHERE key='_audit_mark'`)
		}, "ends of the log was changed", true},
		{"the oldest entries removed", func(l *v1454Log) { l.exec(`DELETE FROM audit_log WHERE id < 4`) }, "oldest entries", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newV1454Log(t)
			l.fill(10)
			l.want("before", true, "")
			tc.tamper(l)
			l.want("while WRM runs", false, "")
			l.restart()
			l.want("after a restart", false, tc.reason)
			// The next entries must not cover it up, for a WRM that ran on and after a restart.
			l.write(v1454Row(11))
			l.fill(2)
			l.want("with new entries on top", false, "")
			l.restart()
			l.write()
			l.want("and later", false, "")
			if want := map[bool]string{true: "[security.audit_broken]", false: "[]"}[tc.alert]; fmt.Sprint(l.own) != want {
				t.Errorf("entries of its own: %v, want %s", l.own, want)
			}
		})
	}
}

// With the mark removed as well, only the running process knows. After a restart the log looks
// like one of an old version; what remains is the entry that says when the mark was made.
func TestV1454AuditMarkRemoved(t *testing.T) {
	l := newV1454Log(t)
	l.fill(5)
	older := l.mark()
	l.fill(3)

	l.exec(`DELETE FROM app_settings WHERE key='_audit_mark'`)
	l.want("mark removed", false, "ends of the log was removed")
	l.write(v1454Row(9))
	if len(l.own) != 1 || l.own[0] != "security.audit_broken" {
		t.Errorf("mark removed: %v", l.own)
	}

	l.own = nil
	l.exec(`DELETE FROM audit_log WHERE id > 5`)
	l.exec(`UPDATE app_settings SET value=? WHERE key='_audit_mark'`, older)
	l.want("older state put back", false, "older state")
	l.write(v1454Row(10))
	l.restart()
	l.want("older state put back, then a new entry", false, "removed or changed")

	l = newV1454Log(t)
	l.fill(4)
	l.rewrite()
	l.exec(`DELETE FROM app_settings WHERE key='_audit_mark'`)
	l.want("all rewritten, no mark", false, "ends of the log was removed")
	l.restart()
	l.write()
	var det string
	l.d.QueryRow(`SELECT details FROM audit_log WHERE action='security.audit_mark_created'`).Scan(&det)
	if det != `{"entries":4,"entries_without_key":4}` {
		t.Errorf("details: %q", det)
	}
}

// Everything older versions, the retention and a second writer do is not tampering.
func TestV1454AuditNoFalseAlarm(t *testing.T) {
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339) }
	cutoff := func(days int) string { return ago(days) }

	t.Run("old entries of every form, then the update", func(t *testing.T) {
		l := newV1454Log(t)
		l.old("", ago(30)) // before v10.1: no hash
		l.old("plain", ago(20))
		l.old("plain", ago(19))
		l.old("keyed", ago(10))
		l.old("plain", ago(9)) // rolled back to a version before v13.14.5 for a day
		l.old("keyed", ago(8))
		l.old("cli", ago(8))
		l.old("keyed", ago(8))
		l.want("before the first write", true, "before v14.53.0")
		l.write()
		l.fill(2)
		l.want("after it", true, "before v14.53.0")
		if fmt.Sprint(l.own) != "[security.audit_mark_created]" {
			t.Errorf("entries of its own: %v", l.own)
		}
		l.restart()
		l.fill(1)
		l.want("after a restart", true, "")
		// The old form is over: an entry that uses it now was not written by WRM.
		l.old("plain", nowRFC())
		l.want("an old form entry added", false, "this entry was changed")
	})
	t.Run("a new log", func(t *testing.T) {
		l := newV1454Log(t)
		l.want("empty", true, "")
		l.write()
		l.want("empty after a start", true, "")
		l.fill(1)
		l.want("one entry", true, "")
		if len(l.own) != 0 {
			t.Errorf("entries of its own: %v", l.own)
		}
	})
	t.Run("rolled back and updated again", func(t *testing.T) {
		l := newV1454Log(t)
		l.fill(2)
		l.old("keyed", nowRFC())
		l.old("keyed", nowRFC())
		l.restart()
		l.want("before the first write", true, "")
		l.fill(1)
		l.want("after it", true, "")
	})
	t.Run("a second writer", func(t *testing.T) {
		l := newV1454Log(t)
		l.fill(2)
		cli := *l
		cli.restart()
		cli.fill(1)
		l.want("the server checks", true, "")
		l.fill(1)
		cli.fill(1)
		l.fill(1)
		l.want("after more entries", true, "")
		if len(l.own)+len(cli.own) != 0 {
			t.Errorf("entries of their own: %v %v", l.own, cli.own)
		}
		// A command without the key leaves an entry without a hash.
		e := v1454Row(1)
		if _, err := e.insert(context.Background(), l.d, "", ""); err != nil {
			t.Fatal(err)
		}
		l.want("an entry without a hash", true, "without a hash")
		l.fill(1)
		l.want("and one after it", true, "without a hash")
	})
	t.Run("retention", func(t *testing.T) {
		l := newV1454Log(t)
		for _, d := range []int{500, 450, 400, 200, 100} {
			l.old("keyed", ago(d))
		}
		l.old("keyed", ago(450)) // the clock was wrong for a while
		l.old("keyed", ago(90))
		l.write()
		l.fill(1)
		trim := func(what string, days, first int) {
			t.Helper()
			if err := auditTrim(context.Background(), l.d, l.key, cutoff(days)); err != nil {
				t.Fatal(err)
			}
			var got int
			l.d.QueryRow(`SELECT MIN(id) FROM audit_log`).Scan(&got)
			if got != first {
				t.Errorf("%s: the log starts at %d, want %d", what, got, first)
			}
			l.want(what, true, "")
			l.fill(1)
			l.want(what+", then an entry", true, "")
		}
		trim("365 days", 365, 4)
		trim("150 days", 150, 5) // shorter than the setting the check reads: the new start is signed
		trim("again", 150, 5)
		trim("95 days", 95, 7) // also the entry that is dated back
	})
	t.Run("retention of an older version", func(t *testing.T) {
		l := newV1454Log(t)
		l.old("keyed", ago(364))
		l.old("keyed", ago(363))
		l.write()
		l.fill(1)
		// A day later, after a rollback: the old job knows no mark.
		l.exec(`UPDATE app_settings SET value='363' WHERE key='audit_retention_days'`)
		l.exec(`INSERT OR IGNORE INTO app_settings (key, value) VALUES ('audit_retention_days','363')`)
		l.exec(`DELETE FROM audit_log WHERE id=1`)
		l.restart()
		l.want("before the first write", true, "")
		l.fill(1)
		l.want("after it", true, "")
	})
	t.Run("everything expired", func(t *testing.T) {
		l := newV1454Log(t)
		l.write(auditRow{ts: ago(400), username: "v1454-ana", action: "test.v1454"})
		l.write(auditRow{ts: ago(399), username: "v1454-ana", action: "test.v1454"})
		if err := auditTrim(context.Background(), l.d, l.key, cutoff(365)); err != nil {
			t.Fatal(err)
		}
		l.want("the newest entry stays", true, "")
		l.exec(`DELETE FROM audit_log`) // the job of an older version leaves none
		l.want("none left", true, "")
		l.fill(1)
		l.restart()
		l.want("then an entry", true, "")
	})
}

// A version that does not know the mark rotates the key: the mark is still the one of the old key.
func TestV1454AuditMarkAcrossRotation(t *testing.T) {
	ctx := context.Background()
	l := newV1454Log(t)
	l.fill(3)
	oldMark, oldKey := l.mark(), l.key
	rotate := func(keepMark bool) {
		t.Helper()
		l.fill(1)
		if keepMark {
			oldMark = l.mark()
		}
		newKey := v1452Random(32)
		if enc, _ := readInternalSetting(ctx, l.d, auditChainKeysSetting); enc != "" { // the walk converts it
			plain, err := decryptWith(l.key, enc)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeInternalSetting(ctx, l.d, auditChainKeysSetting, v1452Encrypt(t, newKey, plain)); err != nil {
				t.Fatal(err)
			}
		}
		if err := auditKeyRotated(ctx, l.d, l.key, newKey, nil); err != nil {
			t.Fatal(err)
		}
		oldKey, l.key = l.key, newKey
		l.restart()
		if keepMark {
			l.exec(`UPDATE app_settings SET value=? WHERE key='_audit_mark'`, oldMark)
		}
	}
	rotate(false)
	l.want("rotated", true, "")
	l.fill(1)
	rotate(true)
	l.want("rotated by an older version", true, "")
	l.fill(1)
	l.want("and an entry after it", true, "")
	if len(l.own) != 0 {
		t.Errorf("entries of its own: %v", l.own)
	}
	// Somebody who knows the old key cannot sign a new mark with it.
	m, err := readAuditMark(ctx, l.d)
	if err != nil || m == nil {
		t.Fatal(m, err)
	}
	l.exec(`DELETE FROM audit_log WHERE id=` + v1454Last)
	l.d.QueryRow(`SELECT id, ts, hash FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&m.LastID, &m.LastTS, &m.Hash)
	m.MAC = m.mac(auditChainKeyOf(oldKey))
	l.exec(`UPDATE app_settings SET value=? WHERE key='_audit_mark'`, string(jsonMarshal(m)))
	l.want("a mark signed with the old key", false, "ends of the log was changed")

	// A log that was cut off before the rotation stays noticeable after it.
	l = newV1454Log(t)
	l.fill(4)
	l.exec(`DELETE FROM audit_log WHERE id=` + v1454Last)
	rotateKey := v1452Random(32)
	if err := auditKeyRotated(ctx, l.d, l.key, rotateKey, nil); err != nil {
		t.Fatal(err)
	}
	l.key = rotateKey
	l.restart()
	l.want("cut off, then rotated", false, "removed or changed")
}

// The log every other test writes to: the real functions, the real mark, and an alert text.
func TestV1454AuditMarkLive(t *testing.T) {
	auditLogAs(nil, 0, "v1454-live", "test.v1454_live", "", nil)
	auditChain.Lock()
	known := auditKnown()
	auditChain.Unlock()
	m, err := readAuditMark(context.Background(), db)
	if err != nil || m == nil || m.LastID < known.LastID || known.LastID == 0 {
		t.Fatalf("mark %+v, remembered %+v, %v", m, known, err)
	}
	if r := verifyAuditChain(); !r.OK {
		t.Errorf("%+v", r)
	}
	v1454Setting(t, "alert_audit_off", "1")
	alertCheck(alertInput{Action: "security.audit_broken", Username: "system", Details: map[string]interface{}{"what": "v1454 what", "last_known_entry": 12.0, "last_entry": 9.0}})
	var det string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='security.alert' AND target='audit_broken' ORDER BY id DESC LIMIT 1`).Scan(&det)
	if !strings.Contains(det, "v1454 what") || !strings.Contains(det, "12 / 9") {
		t.Errorf("alert: %s", det)
	}
}
