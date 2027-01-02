package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── AUDIT LOG ───────────────────────────────────────
//
// Security-relevant events (sign-ins, account and policy changes, connections, shares,
// terminals, file transfers, collaboration moderation) are written to the audit_log table
// and to the server log as a single "AUDIT" line, so they can also be shipped to a SIEM
// via journald/syslog.
//
// The audit trail is append-only:
//   - database triggers refuse UPDATE of audit_log, file_transfers, file_edits and session_recordings,
//     and DELETE of entries younger than the minimum retention (7 days);
//   - only the retention job removes old entries;
//   - every entry carries the keyed hash of the previous one (hash chain) and a signed mark
//     records where the log starts and ends, so a changed or removed entry is detected by
//     Admin → Audit log → Verify integrity.
//
// audit_enabled = 0 stops recording normal events; administrator actions (admin.*) and
// security events (security.*: alerts, lockdown) are
// always recorded, including the change of that setting itself.

const auditMinRetentionDays = 7

// auditChain.last is the newest mark this process wrote: a copy of the end of the log outside
// the database file.
var auditChain = struct {
	sync.Mutex
	loaded bool
	last   auditMark
}{}

// auditRef links an audit entry to a connection and/or a terminal session.
type auditRef struct {
	ConnID    int
	SessionID int
}

func auditLog(r *http.Request, userID int, action, target string, details interface{}) {
	username := ""
	if userID > 0 {
		if err := db.QueryRow(`SELECT username FROM users WHERE id=?`, userID).Scan(&username); err != nil && !errors.Is(err, sql.ErrNoRows) {
			username = "#" + strconv.Itoa(userID) // the entry is stored later, and still says who
		}
	}
	auditWrite(r, userID, username, action, target, details, auditRef{})
}

func auditLogAs(r *http.Request, userID int, username, action, target string, details interface{}) {
	auditWrite(r, userID, username, action, target, details, auditRef{})
}

func auditLogRef(r *http.Request, userID int, username, action, target string, details interface{}, ref auditRef) {
	auditWrite(r, userID, username, action, target, details, ref)
}

// secretKeys are never written to the audit log, whatever a caller passes in.
var secretKeys = []string{"password", "passwd", "secret", "private_key", "passphrase", "token", "credential", "totp"}

func secretKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range secretKeys {
		if k == s || strings.HasSuffix(k, "_"+s) || strings.HasPrefix(k, s+"_") {
			return true
		}
	}
	return false
}

// urlUser finds the user part of an address: for the web it can be a token by itself.
var urlUser = regexp.MustCompile(`(?i)\b((?:https?|socks[45]?h?|wss?|ftps?)://)[^/?#\s"'\\]*@|\b([a-z][a-z0-9+.-]*://[^:/?#\s"'\\@]*:)[^/?#\s"'\\]*@`)

// redactDetails returns the details of an entry as plain JSON values without secrets, at any
// depth: values under a key of secretKeys, passwords in addresses, and both of these in a text
// that is itself JSON (a setting such as ice_servers).
func redactDetails(details interface{}) interface{} {
	b, err := json.Marshal(details)
	if err != nil {
		return nil
	}
	v, _ := redactJSON(b)
	return v
}

func redactJSON(b []byte) (v interface{}, changed bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil, false
	}
	return redactValue(v)
}

func redactValue(v interface{}) (interface{}, bool) {
	changed := false
	switch d := v.(type) {
	case map[string]interface{}:
		for k, e := range d {
			_, flag := e.(bool) // true or false is no secret
			if secretKey(k) && !flag && e != nil {
				d[k], changed = "[redacted]", true
			} else if n, c := redactValue(e); c {
				d[k], changed = n, true
			}
		}
	case []interface{}:
		for i, e := range d {
			if n, c := redactValue(e); c {
				d[i], changed = n, true
			}
		}
	case string:
		if t := strings.TrimSpace(d); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
			if n, c := redactJSON([]byte(t)); c {
				return string(jsonMarshal(n)), true
			}
		}
		if n := redactURLs(d); n != d {
			return n, true
		}
	}
	return v, changed
}

// redactURLs is narrow on purpose: an audit entry keeps the rest of the text.
func redactURLs(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return urlUser.ReplaceAllString(s, "$1$2***@")
}

func auditEnabled(action string) bool {
	return settingBool("audit_enabled") || strings.HasPrefix(action, "admin.") || strings.HasPrefix(action, "security.")
}

// auditWrite writes the entry to the program log at once and to the audit log now, or as soon as
// the database takes it (pending_writes.go).
func auditWrite(r *http.Request, userID int, username, action, target string, details interface{}, ref auditRef) {
	if !auditEnabled(action) {
		return
	}
	ip := ""
	if r != nil {
		ip = clientIP(r)
	}
	det := ""
	if details != nil {
		if s, ok := details.(string); ok {
			det = redactURLs(s)
		} else if b, err := json.Marshal(redactDetails(details)); err == nil && string(b) != "null" && string(b) != "{}" {
			det = string(b)
		}
	}
	if len(det) > 4000 {
		det = strings.ToValidUTF8(det[:4000], "") // not in the middle of a character
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	extra := ""
	if ref.ConnID > 0 {
		extra += " conn=" + strconv.Itoa(ref.ConnID)
	}
	if ref.SessionID > 0 {
		extra += " session=" + strconv.Itoa(ref.SessionID)
	}
	// One audit event is one log line: line breaks in any field cannot start a fake entry.
	line := fmt.Sprintf("AUDIT action=%s user=%q ip=%s target=%q%s %s", action, username, ip, target, extra, det)
	line = strings.ReplaceAll(line, "\n", " ")
	line = strings.ReplaceAll(line, "\r", " ")
	log.Print(line)
	keepWrite("Audit entry "+action, func() error {
		if err := auditAppend(ts, userID, username, ip, action, target, det, ref); err != nil {
			return err
		}
		alertObserve(action, username, ip, target, det)
		siemNotify()
		return nil
	})
}

// auditRow is one entry to write.
type auditRow struct {
	ts                                    string
	userID                                int
	username, ip, action, target, details string
	ref                                   auditRef
}

func (e auditRow) hash(key []byte, prev string) string {
	return auditHashWith(key, prev, e.ts, e.userID, e.username, e.ip, e.action, e.target, e.details, e.ref.ConnID, e.ref.SessionID)
}

func (e auditRow) insert(ctx context.Context, d dbHandle, prev, hash string) (int, error) {
	null := func(n int) interface{} {
		if n > 0 {
			return n
		}
		return nil
	}
	res, err := d.ExecContext(ctx, `INSERT INTO audit_log (ts, user_id, username, ip, action, target, details, conn_id, session_id, prev_hash, hash) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		e.ts, null(e.userID), e.username, e.ip, e.action, e.target, e.details, null(e.ref.ConnID), null(e.ref.SessionID), prev, hash)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// auditAppend adds one entry to the hash chain and moves the mark at its end, in one
// transaction. Another process may write to the same database: wrm -lockdown and
// wrm -reset-password are made for a running WRM. The end is therefore read from the database
// each time, under the write lock.
func auditAppend(ts string, userID int, username, ip, action, target, det string, ref auditRef) error {
	// The same bytes are hashed and stored, in SQLite and in PostgreSQL.
	e := auditRow{ts, userID, pgText(username), pgText(ip), pgText(action), pgText(target), pgText(det), ref}
	if len(encryptionKey) == 0 {
		// Never sign with a key anybody can derive: the check reports the entry as unsigned.
		_, err := e.insert(context.Background(), db, "", "")
		return err
	}
	return auditUpdate(e)
}

// auditHash is the chain hash of one entry: SHA-256 over the previous hash and the fields.
func auditHash(prev, ts string, userID int, username, ip, action, target, details string, connID, sessionID int) string {
	b, _ := json.Marshal([]interface{}{prev, ts, userID, username, ip, action, target, details, connID, sessionID})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// auditChainKeyOf derives the signing key of the audit chain from a data key.
func auditChainKeyOf(dataKey []byte) []byte {
	material := append(append([]byte{}, dataKey...), []byte("wrm-audit-chain")...)
	key := sha256.Sum256(material)
	return key[:]
}

// auditHashWith is the current chain hash: HMAC-SHA256 with a key derived from the
// installation's encryption key. A copied database (or SQL write access) can no longer
// recompute the chain without the key. The "h2:" prefix keeps old chains verifiable; from
// where on it is required says the mark (audit_mark.go).
func auditHashWith(key []byte, prev, ts string, userID int, username, ip, action, target, details string, connID, sessionID int) string {
	mac := hmac.New(sha256.New, key)
	b, _ := json.Marshal([]interface{}{prev, ts, userID, username, ip, action, target, details, connID, sessionID})
	mac.Write(b)
	return "h2:" + hex.EncodeToString(mac.Sum(nil))
}

// ─── signing keys of earlier entries ─────────────────
//
// A rotation of the encryption key (keyrotation.go) changes the signing key, but audit rows
// are never rewritten. The earlier signing keys are therefore kept, each with the last entry
// it signed and that entry's hash. An entry is checked only with the key of its own range,
// so whoever knows an old key cannot sign new entries with it, and changing an old entry
// with that key breaks the recorded hash. The list is one value encrypted (and thereby
// authenticated) with the current data key: without that key the ranges cannot be changed.
// It holds only the derived signing keys, which decrypt nothing.

const auditChainKeysSetting = "audit_chain_keys"

type auditChainKey struct {
	UntilID int    `json:"until_id"` // the last audit entry this key signed
	Head    string `json:"head"`     // the hash of the last signed entry at that time
	Key     string `json:"key"`      // hex
	key     []byte
}

func loadAuditChainKeys(ctx context.Context, d dbHandle, dataKey []byte) ([]auditChainKey, error) {
	enc, err := readInternalSetting(ctx, d, auditChainKeysSetting)
	if err != nil || enc == "" {
		return nil, err
	}
	if !strings.HasPrefix(enc, encPrefix) {
		return nil, errors.New("the record is not encrypted")
	}
	plain, err := decryptWith(dataKey, enc)
	if err != nil {
		return nil, err
	}
	var list []auditChainKey
	if err := json.Unmarshal([]byte(plain), &list); err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].key, err = hex.DecodeString(list[i].Key); err != nil || len(list[i].key) != sha256.Size || i > 0 && list[i].UntilID <= list[i-1].UntilID {
			return nil, errors.New("the record is not valid")
		}
	}
	return list, nil
}

// auditKeyRotated belongs to the transaction of a key rotation, after the encrypted values
// were converted: it keeps the previous signing key for the entries so far and adds the entry
// security.key_rotated, the first one signed with the new key. That entry carries the hash of
// the last old one, which ties the two parts of the chain together.
func auditKeyRotated(ctx context.Context, d dbHandle, oldKey, newKey []byte, details map[string]interface{}) error {
	list, err := loadAuditChainKeys(ctx, d, newKey)
	if err != nil {
		return fmt.Errorf("the record of the earlier audit keys: %w", err)
	}
	// Checked before the range of the old key is closed: a log that was cut off stays noticeable.
	mark, state, err := auditMarkNow(ctx, d, auditChainKeyOf(oldKey), func() ([]auditChainKey, error) { return list, nil }, auditMark{})
	if err != nil {
		return err
	}
	var last int
	var head string
	if err := d.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM audit_log`).Scan(&last); err != nil {
		return err
	}
	if err := d.QueryRowContext(ctx, `SELECT hash FROM audit_log WHERE hash != '' ORDER BY id DESC LIMIT 1`).Scan(&head); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if last > 0 {
		list = append(list, auditChainKey{UntilID: last, Head: head, Key: hex.EncodeToString(auditChainKeyOf(oldKey))})
		enc, err := encryptWith(newKey, string(jsonMarshal(list)))
		if err != nil {
			return err
		}
		if err := writeInternalSetting(ctx, d, auditChainKeysSetting, enc); err != nil {
			return err
		}
	}
	_, _, err = auditExtend(ctx, d, auditChainKeyOf(newKey), mark, state,
		auditRow{ts: nowRFC(), username: "cli", action: "security.key_rotated", details: string(jsonMarshal(redactDetails(details)))})
	return err
}

var appendOnlyTables = []struct{ table, tsCol string }{
	{"audit_log", "ts"}, {"file_transfers", "ts"}, {"session_recordings", "created_at"}, {"file_edits", "ts"},
}

// createAppendOnlyTriggers makes the audit tables append-only at the database level.
// Rows younger than auditMinRetentionDays cannot be deleted at all; older ones only by
// the retention job (which is the only code that deletes from these tables).
func createAppendOnlyTriggers() {
	if dbPostgres {
		if err := createPGTriggers(db); err != nil {
			logLine("Trigger warning: %v", err)
		}
		return
	}
	for _, q := range appendOnlyTriggerSQL() {
		if _, err := db.Exec(q); err != nil {
			logLine("Trigger warning: %v", err)
		}
	}
}

// appendOnlyTriggerSQL is SQLite's form of the triggers.
func appendOnlyTriggerSQL() []string {
	cutoff := `strftime('%Y-%m-%dT%H:%M:%SZ','now','-` + strconv.Itoa(auditMinRetentionDays) + ` days')`
	var out []string
	for _, t := range appendOnlyTables {
		out = append(out,
			`CREATE TRIGGER IF NOT EXISTS `+t.table+`_no_update BEFORE UPDATE ON `+t.table+
				` BEGIN SELECT RAISE(ABORT, '`+t.table+` is append-only'); END`,
			`CREATE TRIGGER IF NOT EXISTS `+t.table+`_no_delete BEFORE DELETE ON `+t.table+
				` WHEN OLD.`+t.tsCol+` > `+cutoff+
				` BEGIN SELECT RAISE(ABORT, '`+t.table+` is append-only: recent entries cannot be deleted'); END`)
	}
	return out
}

// cleanupAuditLog is the retention job: the only place that deletes audit data.
func cleanupAuditLog() {
	days := settingInt("audit_retention_days")
	if days < auditMinRetentionDays {
		days = auditMinRetentionDays
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339)
	ctx := pgLong(context.Background())
	if err := auditTrim(ctx, db, encryptionKey, cutoff); err != nil {
		log.Printf("audit retention: %v", err)
	}
	db.ExecContext(ctx, `DELETE FROM collab_messages WHERE ts < ?`, cutoff)
	db.ExecContext(ctx, `DELETE FROM file_transfers WHERE ts < ?`, cutoff)
	db.ExecContext(ctx, `DELETE FROM file_edits WHERE ts < ?`, cutoff)
	// Session metadata is kept as long as the audit log, but never while it still has a recording.
	db.ExecContext(ctx, `DELETE FROM terminal_sessions WHERE started_at < ? AND ended_at != ''
		AND id NOT IN (SELECT session_id FROM session_recordings)`, cutoff)
}

// ─── QUERY & EXPORT ──────────────────────────────────

type auditEntry struct {
	ID        int    `json:"id"`
	TS        string `json:"ts"`
	UserID    *int   `json:"user_id"`
	Username  string `json:"username"`
	IP        string `json:"ip"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Details   string `json:"details"`
	ConnID    *int   `json:"conn_id"`
	SessionID *int   `json:"session_id"`
	Hash      string `json:"hash"`
}

func queryAudit(r *http.Request, limit int) ([]auditEntry, error) {
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []interface{}{}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where = append(where, "(action LIKE ? OR target LIKE ? OR details LIKE ? OR username LIKE ? OR ip LIKE ?)")
		like := "%" + s + "%"
		args = append(args, like, like, like, like, like)
	}
	action := strings.TrimSpace(q.Get("action"))
	if action == "" {
		action = strings.TrimSpace(q.Get("type"))
	}
	if action != "" {
		where = append(where, "action LIKE ?")
		args = append(args, action+"%")
	}
	if s := strings.TrimSpace(q.Get("user")); s != "" {
		where = append(where, "username = ?")
		args = append(args, s)
	}
	if n, err := strconv.Atoi(q.Get("conn")); err == nil && n > 0 {
		where = append(where, "conn_id = ?")
		args = append(args, n)
	}
	if n, err := strconv.Atoi(q.Get("session")); err == nil && n > 0 {
		where = append(where, "session_id = ?")
		args = append(args, n)
	}
	if s := strings.TrimSpace(q.Get("from")); s != "" {
		where = append(where, "ts >= ?")
		args = append(args, normalizeTimeBound(s, false))
	}
	if s := strings.TrimSpace(q.Get("to")); s != "" {
		where = append(where, "ts <= ?")
		args = append(args, normalizeTimeBound(s, true))
	}
	if before, err := strconv.Atoi(q.Get("before_id")); err == nil && before > 0 {
		where = append(where, "id < ?")
		args = append(args, before)
	}
	args = append(args, limit)
	rows, err := db.Query(`SELECT id, ts, user_id, username, ip, action, target, details, conn_id, session_id, hash FROM audit_log WHERE `+
		strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []auditEntry{}
	for rows.Next() {
		var e auditEntry
		var uid, cid, sid sql.NullInt64
		if err := rows.Scan(&e.ID, &e.TS, &uid, &e.Username, &e.IP, &e.Action, &e.Target, &e.Details, &cid, &sid, &e.Hash); err != nil {
			return nil, err
		}
		e.UserID, e.ConnID, e.SessionID = nullIntPtr(uid), nullIntPtr(cid), nullIntPtr(sid)
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullIntPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// normalizeTimeBound accepts "2026-10-01" or an RFC 3339 time and returns a value that
// compares correctly with stored RFC 3339 UTC timestamps. A bare date as upper bound
// includes that whole day.
func normalizeTimeBound(s string, upper bool) string {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		if upper {
			t = t.Add(24*time.Hour - time.Second)
		}
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse("2006-01-02T15:04", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

// GET /api/admin/audit?q&action|type&user&conn&session&from&to&before_id&limit   (JSON)
// GET /api/admin/audit?format=csv                                                  (CSV download)
// GET /api/admin/audit/verify                                                      (hash chain check)
func apiAdminAuditHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAuditRead(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/verify") {
		res := verifyAuditChain()
		auditLog(r, adminID, "admin.audit_verify", "", map[string]interface{}{"ok": res.OK, "checked": res.Checked, "broken_at": res.BrokenAt})
		jsonOK(w, res)
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		entries, err := queryAudit(r, 100000)
		if err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		auditLog(r, adminID, "admin.audit_export", "", map[string]interface{}{"rows": len(entries)})
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", attachmentHeader("wrm-audit-"+time.Now().Format("20060102-150405")+".csv"))
		cw := csv.NewWriter(w)
		cw.Write([]string{"id", "time_utc", "user", "ip", "action", "target", "details", "connection_id", "session_id", "hash"})
		for _, e := range entries {
			cw.Write([]string{strconv.Itoa(e.ID), e.TS, csvSafe(e.Username), csvSafe(e.IP), csvSafe(e.Action), csvSafe(e.Target), csvSafe(e.Details),
				intPtrStr(e.ConnID), intPtrStr(e.SessionID), e.Hash})
		}
		cw.Flush()
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	entries, err := queryAudit(r, limit)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, entries)
}

func intPtrStr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

// ─── INTEGRITY CHECK ─────────────────────────────────

type auditVerifyResult struct {
	OK       bool   `json:"ok"`
	Checked  int    `json:"checked"`
	FirstID  int    `json:"first_id"`
	LastID   int    `json:"last_id"`
	Unsigned int    `json:"unsigned"` // entries written without a hash (before v10.1, or without the key)
	Weak     int    `json:"weak"`     // command line entries of a version before v14.53.0, see auditCLIRun
	Keyed    int    `json:"-"`        // entries whose hash needs the installation's encryption key
	Head     string `json:"-"`        // hash of the last entry
	BrokenAt int    `json:"broken_at,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// verifyAuditChain recomputes every hash. The oldest remaining entry is accepted as the
// start of the chain (older entries may have been removed by the retention job).
func verifyAuditChain() auditVerifyResult {
	auditChain.Lock()
	known := auditKnown() // before the mark in the database is read, which can only be newer
	auditChain.Unlock()
	return verifyAuditChainFrom(context.Background(), db, encryptionKey, known)
}

// verifyAuditChainIn checks the chain of any database (a restored backup). Without a key the
// links between all entries and the older, unkeyed hashes are still checked; the caller must
// say that the Keyed entries themselves were not.
func verifyAuditChainIn(ctx context.Context, d dbHandle, dataKey []byte) auditVerifyResult {
	return verifyAuditChainFrom(ctx, d, dataKey, auditMark{})
}

// verifyAuditChainFrom also compares the log with the mark this process remembers (audit_mark.go).
func verifyAuditChainFrom(ctx context.Context, d dbHandle, dataKey []byte, known auditMark) auditVerifyResult {
	res := auditVerifyResult{OK: true}
	haveKey := len(dataKey) > 0
	var earlier []auditChainKey
	if haveKey {
		// Read before the rows: the ranges of the signing keys used before a key rotation.
		var err error
		if earlier, err = loadAuditChainKeys(ctx, d, dataKey); err != nil {
			return auditVerifyResult{Reason: "the signing keys of the entries before a key rotation cannot be read: " + err.Error()}
		}
	}
	current := auditChainKeyOf(dataKey)
	mark, err := readAuditMark(ctx, d) // read before the rows, so the log can only be longer
	if err != nil {
		return auditVerifyResult{Reason: err.Error()}
	}
	markSigned := mark != nil && (!haveKey || mark.signedBy(current, earlier))
	expiry := auditExpiry(ctx, d)
	rows, err := d.QueryContext(ctx, `SELECT id, ts, user_id, username, ip, action, target, details, conn_id, session_id, prev_hash, hash
		FROM audit_log ORDER BY id`)
	if err != nil {
		return auditVerifyResult{Reason: err.Error()}
	}
	defer rows.Close()
	prevHash := ""
	started := false
	var cli auditCLIRun
	part := 0 // earlier[part] is the key of the current range; len(earlier) = the current key
	firstRow, endFound, endHash := 0, false, ""
	for rows.Next() {
		var id int
		var ts, username, ip, action, target, details, prev, h string
		var uid, cid, sid sql.NullInt64
		if err := rows.Scan(&id, &ts, &uid, &username, &ip, &action, &target, &details, &cid, &sid, &prev, &h); err != nil {
			return auditVerifyResult{Reason: err.Error()}
		}
		if firstRow == 0 {
			firstRow = id
		}
		if mark != nil && id == mark.LastID {
			endFound, endHash = true, h
		}
		if h == "" {
			if started {
				res.Unsigned++
			}
			continue
		}
		if res.FirstID == 0 {
			res.FirstID = id
		}
		for ; part < len(earlier) && id > earlier[part].UntilID; part++ {
			if started && prevHash != earlier[part].Head {
				res.OK, res.BrokenAt, res.Reason = false, id, "the entries before the key rotation are not the ones that were there then"
				return res
			}
		}
		if started && prev != prevHash {
			if cli.n == 0 || prev != cli.before {
				res.OK, res.BrokenAt, res.Reason = false, id, "an entry before this one was removed or changed"
				break
			}
			res.Weak += cli.n - cli.weak
			cli.weak = cli.n
		}
		want, unkeyed := "", false
		switch {
		case strings.HasPrefix(h, "h2:"):
			res.Keyed++
			if !haveKey {
				want = h
				break
			}
			key := current
			if part < len(earlier) {
				key = earlier[part].key
			}
			keyed := func(key []byte) string {
				return withoutNUL(h, func(text func(string) string) string {
					return auditHashWith(key, prev, ts, int(uid.Int64), text(username), text(ip), text(action), text(target), text(details), int(cid.Int64), int(sid.Int64))
				})
			}
			want = keyed(key)
			if want != h && username == "cli" && strings.HasPrefix(action, "security.lockdown_o") &&
				h == keyed(auditChainKeyOf(nil)) {
				want, unkeyed = h, true
			}
		case part == 0 && (!markSigned || id < mark.KeyedFrom):
			want = withoutNUL(h, func(text func(string) string) string {
				return auditHash(prev, ts, int(uid.Int64), text(username), text(ip), text(action), text(target), text(details), int(cid.Int64), int(sid.Int64))
			})
		}
		// Where every entry must be keyed, after a key rotation and from mark.KeyedFrom on, a hash
		// without the key (want "") is not accepted.
		if want != h {
			res.OK, res.BrokenAt, res.Reason = false, id, "this entry was changed"
			break
		}
		cli.add(username, prevHash, unkeyed)
		if unkeyed {
			res.Weak++
		}
		started = true
		prevHash = h
		res.Checked++
		res.LastID, res.Head = id, h
	}
	if err := rows.Err(); err != nil {
		return auditVerifyResult{Reason: err.Error()}
	}
	// A rotation always writes an entry of its own, so older entries are never the last ones.
	if res.OK && started && part < len(earlier) {
		res.OK, res.BrokenAt, res.Reason = false, res.LastID, "the entries after the key rotation were removed"
	}
	if res.OK {
		if reason := mark.check(markSigned, known, firstRow, endFound, endHash, expiry); reason != "" {
			res.OK, res.BrokenAt, res.Reason = false, res.LastID, reason
		}
	}
	if res.OK && res.Unsigned > 0 {
		res.Reason = "entries without a hash were added after the chain started (written by an older WRM version, or by wrm -lockdown while the encryption key could not be read)"
	} else if res.OK && res.Weak > 0 {
		res.Reason = "wrm commands of a version before v14.53.0 wrote entries the chain does not fully protect"
	}
	return res
}

// withoutNUL returns the hash of an entry. Versions before v14.56.0 could store a NUL character,
// for example from the name of a failed sign-in. PostgreSQL cannot hold it, so a database moved
// there has ␀ in its place (pgText), and the entry must still match its hash.
//
// An entry can also hold a ␀ that somebody typed next to one that was a NUL. Which of them were
// is tried out, as long as there are few.
func withoutNUL(stored string, hash func(text func(string) string) string) string {
	marks := 0
	h := hash(func(s string) string { marks += strings.Count(s, "␀"); return s })
	if h == stored || marks == 0 {
		return h
	}
	matches := func(wasNUL func(mark int) bool) bool {
		i := 0
		return stored == hash(func(s string) string {
			var b strings.Builder
			for n, part := range strings.Split(s, "␀") {
				if n > 0 {
					b.WriteString(map[bool]string{true: "\x00", false: "␀"}[wasNUL(i)])
					i++
				}
				b.WriteString(part)
			}
			return b.String()
		})
	}
	if matches(func(int) bool { return true }) {
		return stored
	}
	if marks <= maxNULMarks {
		for set := 1; set < 1<<marks-1; set++ {
			if matches(func(i int) bool { return set>>i&1 == 1 }) {
				return stored
			}
		}
	}
	return h
}

const maxNULMarks = 12 // 4096 hashes for one entry

// auditCLIRun follows the entries of wrm commands (user "cli"), which versions before v14.53.0
// did not fit into the chain in two ways. wrm -lockdown signed its entry without the key of the
// installation, and a running WRM linked its next entry to the last one it had written itself,
// past the entries of the command. Neither is tampering: the check accepts exactly these two
// shapes and counts the entries in Weak. Entries of this version have neither.
type auditCLIRun struct {
	before  string // hash of the entry before the run
	n, weak int
}

func (c *auditCLIRun) add(username, prevHash string, unkeyed bool) {
	if username != "cli" {
		*c = auditCLIRun{}
		return
	}
	if c.n == 0 {
		c.before = prevHash
	}
	c.n++
	if unkeyed {
		c.weak++
	}
}

// csvSafe neutralises values that spreadsheet programs would interpret as formulas.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
