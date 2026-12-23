package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"time"
)

// ─── SIGNED ENDS OF THE AUDIT LOG (v14.54.0) ─────────
//
// The hash chain ties every entry to the one before it, but nothing in it says where the log
// ends, and entries from before v13.14.5 carry a hash that needs no key. Somebody who can
// write to the database, but does not have the key, could therefore remove the newest entries,
// or replace the whole log with one in the old form.
//
// The mark closes both. It is one value in app_settings, signed with the key of the chain,
// that names the oldest and the newest entry and the first id at which every entry must be
// keyed. It moves in the same transaction as the entry it names.
//
//   - A log that does not reach its mark was cut off. The next entry then links to the missing
//     one, so the gap stays visible in the chain for good, and security.audit_broken (with an
//     alert) says when it was noticed.
//   - Entries after the mark are fine when the chain accepts them: an older version, which does
//     not know the mark, wrote them.
//   - The process keeps the newest mark in memory, so putting back an older database together
//     with its older mark is noticed while WRM runs. Across a restart only a copy elsewhere
//     (SIEM, the manifest of a backup) can tell.
//   - Retention: only entries older than audit_retention_days may be missing at the start.
//
// Without a mark (a database of an older version) the check works as before. The first write
// makes one and says so with security.audit_mark_created; a second such entry means that the
// mark was removed from the database.

const auditMarkSetting = "audit_mark"

type auditMark struct {
	FirstID   int    `json:"first_id"`
	FirstTS   string `json:"first_ts"`
	LastID    int    `json:"last_id"` // the newest signed entry, its time and hash
	LastTS    string `json:"last_ts"`
	Hash      string `json:"hash"`
	KeyedFrom int    `json:"keyed_from"` // from this id on, every hash needs the key
	MAC       string `json:"mac"`
}

func (m auditMark) mac(key []byte) string {
	h := hmac.New(sha256.New, key)
	b, _ := json.Marshal([]interface{}{"wrm-audit-mark", m.FirstID, m.FirstTS, m.LastID, m.LastTS, m.Hash, m.KeyedFrom})
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// signedBy: a version that does not know the mark may have rotated the encryption key since, so
// the key of the range its last entry lies in is accepted as well.
func (m auditMark) signedBy(current []byte, earlier []auditChainKey) bool {
	for _, k := range earlier {
		if m.LastID <= k.UntilID {
			return hmac.Equal([]byte(m.MAC), []byte(m.mac(k.key))) || hmac.Equal([]byte(m.MAC), []byte(m.mac(current)))
		}
	}
	return hmac.Equal([]byte(m.MAC), []byte(m.mac(current)))
}

// readAuditMark returns nil when there is none. A value that is not a mark comes back as one
// that no key signed.
func readAuditMark(ctx context.Context, d dbHandle) (*auditMark, error) {
	v, err := readInternalSetting(ctx, d, auditMarkSetting)
	if err != nil || v == "" {
		return nil, err
	}
	var m auditMark
	if json.Unmarshal([]byte(v), &m) != nil {
		m = auditMark{}
	}
	return &m, nil
}

// auditExpiry is the time before which the retention job of a database removes entries.
func auditExpiry(ctx context.Context, d dbHandle) string {
	const key = "audit_retention_days"
	spec, _ := settingSpecFor(key)
	days, _ := strconv.Atoi(spec.Default)
	stored := ""
	if ok, err := hasTable(ctx, d, "app_settings"); err == nil && ok {
		d.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key=?`, key).Scan(&stored)
	}
	env, _ := settingEnv(key)
	for _, v := range []string{stored, env} {
		if v, err := validateSetting(spec, v); err == nil {
			days, _ = strconv.Atoi(v)
		}
	}
	return time.Now().UTC().AddDate(0, 0, -max(days, auditMinRetentionDays)).Format(time.RFC3339)
}

// startMoved returns whether the log may start at entry firstID although the mark names another.
func (m auditMark) startMoved(firstID int, expiry string) bool {
	return firstID == m.FirstID || m.FirstTS < expiry && (firstID == 0 || firstID > m.FirstID)
}

type auditMarkState int

const (
	auditMarkNone    auditMarkState = iota // a new log, or one of an older version
	auditMarkGood                          // signed
	auditMarkForged                        // there, but not signed by a key of this log
	auditMarkRemoved                       // this process knows a newer one than the database has
)

// auditMarkNow finds the mark to continue from. known is the one this process remembers.
func auditMarkNow(ctx context.Context, d dbHandle, current []byte, earlier func() ([]auditChainKey, error), known auditMark) (auditMark, auditMarkState, error) {
	m, err := readAuditMark(ctx, d)
	if err != nil {
		return auditMark{}, auditMarkNone, err
	}
	state := auditMarkGood
	switch {
	case m == nil:
		m, state = &auditMark{}, auditMarkNone
	case !m.signedBy(current, nil):
		if list, err := earlier(); err != nil || !m.signedBy(current, list) {
			state = auditMarkForged
		}
	}
	if known.LastID > 0 && (state != auditMarkGood || m.LastID < known.LastID) {
		return known, auditMarkRemoved, nil
	}
	return *m, state, nil
}

// auditExtend adds entries at the end of the log and signs its new mark with key. It belongs to
// a transaction that holds the write lock. Besides the mark it returns the entries it added on
// its own.
func auditExtend(ctx context.Context, d dbHandle, key []byte, mark auditMark, state auditMarkState, entries ...auditRow) (auditMark, []auditRow, error) {
	fail := func(err error) (auditMark, []auditRow, error) { return auditMark{}, nil, err }
	none := func(err error) error {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	var now auditMark // what is there
	if err := none(d.QueryRowContext(ctx, `SELECT id, ts FROM audit_log ORDER BY id LIMIT 1`).Scan(&now.FirstID, &now.FirstTS)); err != nil {
		return fail(err)
	}
	if err := none(d.QueryRowContext(ctx, `SELECT id, ts, hash FROM audit_log WHERE hash != '' ORDER BY id DESC LIMIT 1`).Scan(&now.LastID, &now.LastTS, &now.Hash)); err != nil {
		return fail(err)
	}
	next, prev := now, now.Hash
	var own []auditRow
	add := func(action string, details map[string]interface{}) {
		own = append(own, auditRow{ts: nowRFC(), username: "system", action: action, details: string(jsonMarshal(details))})
	}
	broken := func(what string) {
		add("security.audit_broken", map[string]interface{}{"what": what, "last_known_entry": mark.LastID, "last_entry": now.LastID})
	}
	if state == auditMarkNone || state == auditMarkForged {
		var total, old int
		if err := d.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN hash != '' AND substr(hash,1,3) != 'h2:' THEN 1 ELSE 0 END),0), COALESCE(MAX(CASE WHEN hash != '' AND substr(hash,1,3) != 'h2:' THEN id END),0)+1 FROM audit_log`).Scan(&total, &old, &next.KeyedFrom); err != nil {
			return fail(err)
		}
		if state == auditMarkForged {
			prev = "forged" // the link cannot match, so the check reports this place
			broken("the signed record of the ends of the log was changed")
		} else if total > 0 {
			add("security.audit_mark_created", map[string]interface{}{"entries": total, "entries_without_key": old})
		}
	} else {
		expiry := auditExpiry(ctx, d)
		var h string
		err := d.QueryRowContext(ctx, `SELECT hash FROM audit_log WHERE id=?`, mark.LastID).Scan(&h)
		if none(err) != nil {
			return fail(err)
		}
		switch there := h == mark.Hash || err != nil && mark.LastTS < expiry; {
		case !there:
			prev = mark.Hash // the link to the missing entry keeps the gap visible
			broken("the newest entries were removed or changed")
		case state == auditMarkRemoved:
			broken("the signed record of the ends of the log was removed or replaced with an older one")
		}
		next.KeyedFrom = mark.KeyedFrom
		if !mark.startMoved(now.FirstID, expiry) {
			next.FirstID, next.FirstTS = mark.FirstID, mark.FirstTS
		}
	}
	if len(own)+len(entries) == 0 {
		return mark, nil, nil
	}
	for _, e := range append(own[:len(own):len(own)], entries...) {
		h := e.hash(key, prev)
		id, err := e.insert(ctx, d, prev, h)
		if err != nil {
			return fail(err)
		}
		if next.FirstID == 0 {
			next.FirstID, next.FirstTS = id, e.ts
		}
		next.LastID, next.LastTS, next.Hash = id, e.ts, h
		prev = h
	}
	next.MAC = next.mac(key)
	return next, own, writeInternalSetting(ctx, d, auditMarkSetting, string(jsonMarshal(next)))
}

// auditKnown returns the mark this process remembers. The caller holds auditChain.
func auditKnown() auditMark {
	if !auditChain.loaded {
		return auditMark{}
	}
	return auditChain.last
}

// auditUpdate adds entries to the live log. Without entries it only reads the mark into memory,
// or makes the first one.
func auditUpdate(entries ...auditRow) error {
	auditChain.Lock()
	defer auditChain.Unlock()
	mark, own, err := auditAdd(context.Background(), db, encryptionKey, auditKnown(), entries...)
	if err != nil {
		return err
	}
	auditChain.last, auditChain.loaded = mark, mark.LastID > 0
	for _, e := range own {
		log.Printf("AUDIT action=%s user=%q %s", e.action, e.username, e.details)
		alertObserve(e.action, e.username, e.ip, e.target, e.details)
	}
	return nil
}

// auditMarkAtStart runs before anybody can use WRM.
func auditMarkAtStart() {
	if err := auditUpdate(); err != nil {
		log.Printf("audit: %v", err)
	}
}

// auditAdd is auditUpdate for any database, key and remembered mark.
func auditAdd(ctx context.Context, d *sql.DB, dataKey []byte, known auditMark, entries ...auditRow) (next auditMark, own []auditRow, err error) {
	err = auditTx(ctx, d, func(tx *sql.Tx) error {
		mark, state, err := auditMarkNow(ctx, tx, auditChainKeyOf(dataKey), func() ([]auditChainKey, error) { return loadAuditChainKeys(ctx, tx, dataKey) }, known)
		if err == nil {
			next, own, err = auditExtend(ctx, tx, auditChainKeyOf(dataKey), mark, state, entries...)
		}
		return err
	})
	return next, own, err
}

// auditTx runs f in a transaction that holds the write lock from the start: another process may
// write to the same database, and what f reads must still be true when it writes.
func auditTx(ctx context.Context, d *sql.DB, f func(tx *sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE app_settings SET value=value WHERE key=?`, "_"+auditMarkSetting); err != nil {
		return err
	}
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// auditTrim removes the entries older than cutoff and signs the new start of the log.
//
// The newest entry stays, so the log always has an end. An entry that is dated back (the clock
// was wrong for a while) stays until the newer entries before it go: a gap in the middle would
// look like tampering.
func auditTrim(ctx context.Context, d *sql.DB, dataKey []byte, cutoff string) error {
	return auditTx(ctx, d, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM audit_log WHERE ts < ? AND id < COALESCE(
			(SELECT MIN(id) FROM audit_log WHERE ts >= ? AND ts <= ?), (SELECT MAX(id) FROM audit_log))`,
			cutoff, cutoff, time.Now().UTC().AddDate(0, 0, 1).Format(time.RFC3339)); err != nil || len(dataKey) == 0 {
			return err
		}
		key := auditChainKeyOf(dataKey)
		mark, state, err := auditMarkNow(ctx, tx, key, func() ([]auditChainKey, error) { return loadAuditChainKeys(ctx, tx, dataKey) }, auditMark{})
		if err != nil || state != auditMarkGood {
			return err
		}
		var first int
		var ts string
		if err := tx.QueryRowContext(ctx, `SELECT id, ts FROM audit_log ORDER BY id LIMIT 1`).Scan(&first, &ts); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if first <= mark.FirstID || !mark.startMoved(first, cutoff) {
			return nil
		}
		mark.FirstID, mark.FirstTS = first, ts
		mark.MAC = mark.mac(key)
		return writeInternalSetting(ctx, tx, auditMarkSetting, string(jsonMarshal(mark)))
	})
}

// check compares a log with its mark after the chain itself was found intact: the first id of
// any entry, and whether and with which hash the entry the mark names was found.
func (m *auditMark) check(signed bool, known auditMark, firstID int, endFound bool, endHash, expiry string) string {
	switch {
	case m == nil && known.LastID == 0:
		return ""
	case m == nil:
		return "the signed record of the ends of the log was removed"
	case !signed:
		return "the signed record of the ends of the log was changed"
	case m.LastID < known.LastID:
		return "an older state of the log was put back; the newest entries are missing"
	case endHash != m.Hash && (endFound || m.LastTS >= expiry):
		return "the newest entries were removed or changed"
	case !m.startMoved(firstID, expiry):
		return "the oldest entries are not the ones that were there; they are younger than the retention"
	}
	return ""
}
