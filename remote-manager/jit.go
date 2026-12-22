package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ─── JUST-IN-TIME ACCESS FOR PEOPLE (v14.47.0, plan A1)
// The gate itself is jitAllows / jitCheckReq in jit.go. authorizeConnection (shares.go) is the
// gate for terminals, desktops, files, bookmarks, the AI API and server-to-server transfers;
// the interactive call sites that use a connection directly (tunnels, web open, proxy test,
// BMC, secret reveal, hostname, WinRM certificate, network tools, addon apps, Git files and
// runs, Medium deploys, SSH key deploy/revoke) call jitRequire / jitAllows themselves.
// Background monitoring, status, chains checks and Git checks stay ungated.
//
// ─── JUST-IN-TIME ACCESS FOR PEOPLE (v14.47.0, plan A1) ──────────────
//
// An access rule protects a connection (directly, through a folder subtree or through a
// tag). When `jit_enabled` is on, a person who matches a rule needs an approved request
// whose expiry is in the future before authorizeConnection (and the interactive entry
// points that use a connection directly) lets them use it. Requests are approved by the
// rule's approvers (a who-value), never by the requester (also not when an administrator).
// Approval and revocation use requireStepUp. grants expire by themselves (30 s loop) and
// revoke early; both close the live sessions opened under that grant (by grant_id).
//
// Break-glass administrators may bypass a rule after giving a reason; every bypass is
// audited (access.break_glass), raises a security alert and notifies administrators.
// During a lockdown new requests and approvals are refused.

const (
	jitStatusPending   = "pending"
	jitStatusApproved  = "approved"
	jitStatusDenied    = "denied"
	jitStatusCancelled = "cancelled"
	jitStatusExpired   = "expired"
	jitStatusRevoked   = "revoked"
)

const (
	jitScopeConnection = "connection"
	jitScopeFolder     = "folder"
	jitScopeTag        = "tag"
)

type accessRule struct {
	ID             int    `json:"id"`
	ScopeKind      string `json:"scope_kind"`
	ScopeValue     string `json:"scope_value"`
	OwnerID        int    `json:"owner_id"`
	Approvers      string `json:"approvers"`
	MaxMinutes     int    `json:"max_minutes"`
	DefaultMinutes int    `json:"default_minutes"`
	RequireReason  bool   `json:"require_reason"`
	AppliesToOwner bool   `json:"applies_to_owner"`
	CreatedBy      int    `json:"created_by"`
	CreatedAt      string `json:"created_at"`
	Covered        int    `json:"covered,omitempty"`
}

type accessRequest struct {
	ID               int                      `json:"id"`
	UserID           int                      `json:"user_id"`
	Username         string                   `json:"username,omitempty"`
	ConnID           int                      `json:"conn_id,omitempty"`
	ConnName         string                   `json:"connection,omitempty"`
	ConnHost         string                   `json:"host,omitempty"`
	ScopeKind        string                   `json:"scope_kind"`
	ScopeValue       string                   `json:"scope_value"`
	Reason           string                   `json:"reason,omitempty"`
	Ticket           string                   `json:"ticket,omitempty"`
	Minutes          int                      `json:"minutes"`
	Status           string                   `json:"status"`
	RequestedAt      string                   `json:"requested_at"`
	DecidedBy        int                      `json:"decided_by,omitempty"`
	DecidedByUser    string                   `json:"decided_by_username,omitempty"`
	DecidedAt        string                   `json:"decided_at,omitempty"`
	DecisionNote     string                   `json:"decision_note,omitempty"`
	StartsAt         string                   `json:"starts_at,omitempty"`
	ExpiresAt        string                   `json:"expires_at,omitempty"`
	RevokedBy        int                      `json:"revoked_by,omitempty"`
	RevokedAt        string                   `json:"revoked_at,omitempty"`
	RuleID           int                      `json:"rule_id,omitempty"`
	Approvers        string                   `json:"approvers,omitempty"`
	MaxMinutes       int                      `json:"max_minutes,omitempty"`
	UsedAt           string                   `json:"used_at,omitempty"`
	ExpiringNotified bool                     `json:"-"`
	RemainingSeconds int                      `json:"remaining_seconds,omitempty"`
	RecentGrants     []map[string]interface{} `json:"recent_grants,omitempty"`
}

const accessRuleCols = `id, scope_kind, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner, created_by, created_at`
const accessRequestCols = `id, user_id, COALESCE(conn_id,0), scope_kind, scope_value, reason, ticket, minutes, status, requested_at,
	COALESCE(decided_by,0), decided_at, decision_note, starts_at, expires_at, COALESCE(revoked_by,0), revoked_at,
	COALESCE(rule_id,0), approvers, max_minutes, used_at, expiring_notified`

// initJITSchema creates the additive tables of the JIT feature (called from initDB).
func initJITSchema() {
	ensureTable("access_rules", `CREATE TABLE IF NOT EXISTS access_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		scope_kind TEXT NOT NULL DEFAULT 'connection',
		scope_value TEXT NOT NULL DEFAULT '',
		owner_id INTEGER NOT NULL DEFAULT 0,
		approvers TEXT NOT NULL DEFAULT '',
		max_minutes INTEGER NOT NULL DEFAULT 480,
		default_minutes INTEGER NOT NULL DEFAULT 60,
		require_reason INTEGER NOT NULL DEFAULT 1,
		applies_to_owner INTEGER NOT NULL DEFAULT 1,
		created_by INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT '')`,
		"id", "scope_kind", "scope_value", "owner_id", "approvers", "max_minutes", "default_minutes", "require_reason",
		"applies_to_owner", "created_by", "created_at")
	ensureTable("access_requests", `CREATE TABLE IF NOT EXISTS access_requests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		conn_id INTEGER DEFAULT NULL,
		scope_kind TEXT NOT NULL DEFAULT 'connection',
		scope_value TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		ticket TEXT NOT NULL DEFAULT '',
		minutes INTEGER NOT NULL DEFAULT 60,
		status TEXT NOT NULL DEFAULT 'pending',
		requested_at TEXT NOT NULL DEFAULT '',
		decided_by INTEGER DEFAULT NULL,
		decided_at TEXT NOT NULL DEFAULT '',
		decision_note TEXT NOT NULL DEFAULT '',
		starts_at TEXT NOT NULL DEFAULT '',
		expires_at TEXT NOT NULL DEFAULT '',
		revoked_by INTEGER DEFAULT NULL,
		revoked_at TEXT NOT NULL DEFAULT '',
		rule_id INTEGER DEFAULT NULL,
		approvers TEXT NOT NULL DEFAULT '',
		max_minutes INTEGER NOT NULL DEFAULT 0,
		used_at TEXT NOT NULL DEFAULT '',
		expiring_notified INTEGER NOT NULL DEFAULT 0)`,
		"id", "user_id", "conn_id", "scope_kind", "scope_value", "reason", "ticket", "minutes", "status",
		"requested_at", "decided_by", "decided_at", "decision_note", "starts_at", "expires_at", "revoked_by",
		"revoked_at", "rule_id", "approvers", "max_minutes", "used_at", "expiring_notified")
	for _, q := range []string{
		`CREATE INDEX IF NOT EXISTS ix_access_req_user_status_exp ON access_requests(user_id, status, expires_at)`,
		`CREATE INDEX IF NOT EXISTS ix_access_req_conn ON access_requests(conn_id, status)`,
		`CREATE INDEX IF NOT EXISTS ix_access_rules_scope ON access_rules(scope_kind, scope_value)`,
	} {
		if _, err := db.Exec(q); err != nil {
			logJIT("index: " + err.Error())
		}
	}
}

func logJIT(msg string) {
	log.Printf("jit: %s", msg) // #nosec G706 -- only fixed prefixes and SQLite index error text
}

func scanAccessRule(sc interface{ Scan(...interface{}) error }) (accessRule, error) {
	var r accessRule
	var req, app int
	err := sc.Scan(&r.ID, &r.ScopeKind, &r.ScopeValue, &r.OwnerID, &r.Approvers, &r.MaxMinutes, &r.DefaultMinutes, &req, &app, &r.CreatedBy, &r.CreatedAt)
	r.RequireReason, r.AppliesToOwner = req == 1, app == 1
	return r, err
}

func scanAccessRequest(sc interface{ Scan(...interface{}) error }) (accessRequest, error) {
	var r accessRequest
	var expNotif int
	err := sc.Scan(&r.ID, &r.UserID, &r.ConnID, &r.ScopeKind, &r.ScopeValue, &r.Reason, &r.Ticket, &r.Minutes, &r.Status,
		&r.RequestedAt, &r.DecidedBy, &r.DecidedAt, &r.DecisionNote, &r.StartsAt, &r.ExpiresAt, &r.RevokedBy, &r.RevokedAt,
		&r.RuleID, &r.Approvers, &r.MaxMinutes, &r.UsedAt, &expNotif)
	r.ExpiringNotified = expNotif == 1
	return r, err
}

func loadAccessRules() []accessRule {
	out := []accessRule{}
	rows, err := db.Query(`SELECT ` + accessRuleCols + ` FROM access_rules ORDER BY id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		if r, err := scanAccessRule(rows); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func loadAccessRule(id int) (accessRule, error) {
	return scanAccessRule(db.QueryRow(`SELECT `+accessRuleCols+` FROM access_rules WHERE id=?`, id))
}

func loadAccessRequest(id int) (accessRequest, error) {
	return scanAccessRequest(db.QueryRow(`SELECT `+accessRequestCols+` FROM access_requests WHERE id=?`, id))
}

// ─── MATCHING ────────────────────────────────────────

type jitConnMeta struct {
	ID       int
	Name     string
	Host     string
	UserID   int
	FolderID *int
	Tags     []string
}

func loadJitConnMeta(id int) (jitConnMeta, error) {
	var m jitConnMeta
	var tags string
	err := db.QueryRow(`SELECT id, COALESCE(name,''), COALESCE(host,''), COALESCE(user_id,0), folder_id, COALESCE(tags,'') FROM connections WHERE id=?`, id).
		Scan(&m.ID, &m.Name, &m.Host, &m.UserID, &m.FolderID, &tags)
	if err != nil {
		return m, fmt.Errorf("connection not found")
	}
	m.Tags = parseTags(tags)
	return m, nil
}

func allJitConnMeta() []jitConnMeta {
	out := []jitConnMeta{}
	rows, err := db.Query(`SELECT id, COALESCE(name,''), COALESCE(host,''), COALESCE(user_id,0), folder_id, COALESCE(tags,'') FROM connections ORDER BY id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m jitConnMeta
		var tags string
		if rows.Scan(&m.ID, &m.Name, &m.Host, &m.UserID, &m.FolderID, &tags) == nil {
			m.Tags = parseTags(tags)
			out = append(out, m)
		}
	}
	return out
}

func jitConnInFolder(meta jitConnMeta, folderID int) bool {
	if folderID <= 0 || meta.FolderID == nil {
		return false
	}
	cur := *meta.FolderID
	for n := 0; n < 64 && cur > 0; n++ {
		if cur == folderID {
			return true
		}
		var parent *int
		if db.QueryRow(`SELECT parent_id FROM folders WHERE id=? AND user_id=?`, cur, meta.UserID).Scan(&parent) != nil || parent == nil || *parent <= 0 {
			return false
		}
		cur = *parent
	}
	return false
}

func jitTagMatch(tags []string, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, t := range tags {
		if strings.EqualFold(t, value) {
			return true
		}
	}
	return false
}

func jitRuleCovers(rule accessRule, meta jitConnMeta) bool {
	if rule.OwnerID > 0 && meta.UserID != rule.OwnerID {
		return false
	}
	switch rule.ScopeKind {
	case jitScopeConnection:
		id, _ := strconv.Atoi(strings.TrimSpace(rule.ScopeValue))
		return id > 0 && id == meta.ID
	case jitScopeFolder:
		id, _ := strconv.Atoi(strings.TrimSpace(rule.ScopeValue))
		return id > 0 && jitConnInFolder(meta, id)
	case jitScopeTag:
		return jitTagMatch(meta.Tags, rule.ScopeValue)
	}
	return false
}

// jitRulesForConn returns the rules that apply to the connection for this actor. A rule
// with applies_to_owner=0 lets the connection's own owner keep standing access.
func jitRulesForConn(meta jitConnMeta, actorID int) []accessRule {
	out := []accessRule{}
	for _, r := range loadAccessRules() {
		if meta.UserID == actorID && !r.AppliesToOwner {
			continue
		}
		if jitRuleCovers(r, meta) {
			out = append(out, r)
		}
	}
	return out
}

type jitEffective struct {
	MaxMinutes     int
	DefaultMinutes int
	RequireReason  bool
	Approvers      string
	Rule           accessRule
}

func jitEffectiveFor(rules []accessRule) jitEffective {
	e := jitEffective{MaxMinutes: settingInt("jit_max_minutes"), DefaultMinutes: settingInt("jit_default_minutes"),
		RequireReason: settingBool("jit_require_reason"), Approvers: "operators"}
	if e.MaxMinutes <= 0 {
		e.MaxMinutes = 480
	}
	if e.DefaultMinutes <= 0 {
		e.DefaultMinutes = 60
	}
	if len(rules) == 0 {
		return e
	}
	e.Rule = rules[0]
	e.Approvers = rules[0].Approvers
	if e.Approvers == "" {
		e.Approvers = "operators"
	}
	if rules[0].MaxMinutes > 0 && rules[0].MaxMinutes < e.MaxMinutes {
		e.MaxMinutes = rules[0].MaxMinutes
	}
	if rules[0].DefaultMinutes > 0 {
		e.DefaultMinutes = rules[0].DefaultMinutes
	}
	for _, r := range rules[1:] {
		if r.MaxMinutes > 0 && r.MaxMinutes < e.MaxMinutes {
			e.MaxMinutes = r.MaxMinutes
		}
		if r.DefaultMinutes > 0 && r.DefaultMinutes < e.DefaultMinutes {
			e.DefaultMinutes = r.DefaultMinutes
		}
		if r.RequireReason {
			e.RequireReason = true
		}
	}
	if e.DefaultMinutes > e.MaxMinutes {
		e.DefaultMinutes = e.MaxMinutes
	}
	if e.DefaultMinutes <= 0 {
		e.DefaultMinutes = 1
	}
	return e
}

// ─── GATE ────────────────────────────────────────────

type jitError struct {
	code int
	msg  string
}

func (e *jitError) Error() string { return e.msg }

func jitBreakGlassReason(r *http.Request) string {
	if r == nil {
		return ""
	}
	v := strings.TrimSpace(r.Header.Get("X-WRM-BreakGlass-Reason"))
	if v == "" {
		v = strings.TrimSpace(r.URL.Query().Get("breakglass_reason"))
	}
	if len(v) > 300 {
		v = truncateStr(v, 300)
	}
	return v
}

// jitAllows is the gate described in the plan: no matching rule means allowed; a matching
// rule needs an approved grant for that user whose expires_at is in the future. Break-glass
// bypass is handled by jitCheck (which needs the request to read and audit the reason).
func jitAllows(userID, connID int, purpose string) (int, error) {
	if !settingBool("jit_enabled") || connID <= 0 {
		return 0, nil
	}
	meta, err := loadJitConnMeta(connID)
	if err != nil {
		return 0, nil
	}
	rules := jitRulesForConn(meta, userID)
	if len(rules) == 0 {
		return 0, nil
	}
	if g, ok := jitFindActiveGrant(userID, meta); ok {
		return g.ID, nil
	}
	return 0, &jitError{code: http.StatusForbidden, msg: "Just-in-time access is required for " + meta.Name + ". Request access and wait for approval."}
}

// jitCheckReq applies jitAllows and handles the break-glass bypass for a request.
func jitCheckReq(r *http.Request, userID, connID int, purpose string) (int, error) {
	grantID, err := jitAllows(userID, connID, purpose)
	if err == nil {
		if grantID > 0 {
			jitRecordUse(r, userID, grantID, connID, purpose)
		}
		return grantID, nil
	}
	if userID > 0 && userIsBreakGlass(userID) {
		meta, merr := loadJitConnMeta(connID)
		if merr != nil {
			return 0, err
		}
		reason := jitBreakGlassReason(r)
		if reason == "" {
			return 0, &jitError{code: http.StatusForbidden, msg: "Break-glass access to " + meta.Name + " needs a reason. Confirm it in the break-glass dialog and try again."}
		}
		jitAuditBreakGlass(r, userID, meta, purpose, reason)
		return 0, nil
	}
	return 0, err
}

func jitRecordUse(r *http.Request, userID, grantID, connID int, purpose string) {
	res, err := db.Exec(`UPDATE access_requests SET used_at=? WHERE id=? AND (used_at='' OR used_at IS NULL)`, nowRFC(), grantID)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n <= 0 {
		return
	}
	var name string
	db.QueryRow(`SELECT COALESCE(name,'') FROM connections WHERE id=?`, connID).Scan(&name)
	auditLogRef(r, userID, usernameOf(userID), "access.use", name, map[string]interface{}{
		"request_id": grantID, "grant_id": grantID, "conn_id": connID, "purpose": purpose,
	}, auditRef{ConnID: connID})
}

func jitAuditBreakGlass(r *http.Request, userID int, meta jitConnMeta, purpose, reason string) {
	auditLogRef(r, userID, usernameOf(userID), "access.break_glass", meta.Name, map[string]interface{}{
		"conn_id": meta.ID, "purpose": purpose, "reason": truncateStr(reason, 300), "break_glass": true,
	}, auditRef{ConnID: meta.ID})
}

// jitFindActiveGrant finds an approved, unexpired grant for the user that covers meta.
func jitFindActiveGrant(userID int, meta jitConnMeta) (accessRequest, bool) {
	if userID <= 0 {
		return accessRequest{}, false
	}
	now := time.Now().UTC()
	rows, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE user_id=? AND status='approved' AND expires_at > ? ORDER BY id DESC`, userID, now.Format(time.RFC3339))
	if err != nil {
		return accessRequest{}, false
	}
	defer rows.Close()
	for rows.Next() {
		req, err := scanAccessRequest(rows)
		if err != nil {
			continue
		}
		if st, ok := parseTS(req.StartsAt); ok && st.After(now) {
			continue
		}
		if ex, ok := parseTS(req.ExpiresAt); !ok || !ex.After(now) {
			continue
		}
		if req.ConnID > 0 {
			if req.ConnID == meta.ID {
				return req, true
			}
			continue
		}
		switch req.ScopeKind {
		case jitScopeConnection:
			if id, _ := strconv.Atoi(req.ScopeValue); id == meta.ID {
				return req, true
			}
		case jitScopeFolder:
			if id, _ := strconv.Atoi(req.ScopeValue); id > 0 && jitConnInFolder(meta, id) {
				return req, true
			}
		case jitScopeTag:
			if jitTagMatch(meta.Tags, req.ScopeValue) {
				return req, true
			}
		}
	}
	return accessRequest{}, false
}

// jitActiveGrantID is used to tag sessions/tunnels opened under an approved grant so an
// expiry or revocation ends only those sessions.
func jitActiveGrantID(userID, connID int) int {
	if !settingBool("jit_enabled") || userID <= 0 || connID <= 0 {
		return 0
	}
	meta, err := loadJitConnMeta(connID)
	if err != nil {
		return 0
	}
	if g, ok := jitFindActiveGrant(userID, meta); ok {
		return g.ID
	}
	return 0
}

// jitRequire is the HTTP-handler form of the gate: it writes the JSON error and returns
// false when the caller may not use the connection without an approved grant.
func jitRequire(w http.ResponseWriter, r *http.Request, userID, connID int, purpose string) (int, bool) {
	grantID, err := jitCheckReq(r, userID, connID, purpose)
	if err != nil {
		code := http.StatusForbidden
		if je, ok := err.(*jitError); ok && je.code > 0 {
			code = je.code
		}
		jsonError(w, err.Error(), code)
		return 0, false
	}
	return grantID, true
}

// ─── ENDING LIVE SESSIONS ────────────────────────────

func jitEndGrantSessions(grantID int, reason string) map[string]int {
	out := map[string]int{}
	if grantID <= 0 {
		return out
	}
	out["terminals_ended"] = killTerminals(func(t *termSession) bool { return t.GrantID == grantID }, reason)
	out["tunnels_stopped"] = tunnelMgr.stopWhere(func(t *tunnelRun) bool { return t.grantID == grantID }, reason)
	out["ai_sessions_ended"] = aiKillWhere(func(s *aiSession) bool { return s.GrantID == grantID }, 0, reason)
	out["file_sessions_ended"] = sftpPoolDropGrant(grantID)
	return out
}

// ─── EXPIRY LOOP ─────────────────────────────────────

func jitLoop() {
	for {
		jitExpireDue(time.Now())
		time.Sleep(30 * time.Second)
	}
}

// jitExpireDue marks grants whose expiry has passed, ends their live sessions, and sends
// the 10-minute warning before expiry. It is also called directly by tests.
func jitExpireDue(now time.Time) int {
	if !settingBool("jit_enabled") {
		return 0
	}
	now = now.UTC()
	nowStr := now.Format(time.RFC3339)
	rows, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE status='approved' AND expires_at != '' AND expires_at <= ? ORDER BY id`, nowStr)
	if err != nil {
		return 0
	}
	var due []accessRequest
	for rows.Next() {
		if req, err := scanAccessRequest(rows); err == nil {
			due = append(due, req)
		}
	}
	rows.Close()
	expired := 0
	for _, req := range due {
		res, err := db.Exec(`UPDATE access_requests SET status=? WHERE id=? AND status=?`, jitStatusExpired, req.ID, jitStatusApproved)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n <= 0 {
			continue
		}
		expired++
		target := jitRequestTarget(req)
		ended := jitEndGrantSessions(req.ID, "Just-in-time access expired")
		details := map[string]interface{}{"request_id": req.ID, "grant_id": req.ID, "conn_id": req.ConnID, "minutes": req.Minutes,
			"expires_at": req.ExpiresAt, "user_id": req.UserID}
		for k, v := range ended {
			details[k] = v
		}
		auditLogRef(nil, req.UserID, usernameOf(req.UserID), "access.expire", target, details, auditRef{ConnID: req.ConnID})
		notifyUser(req.UserID, "access.decided", func(lang string) (string, string) {
			if lang == "hr" {
				return "Pristup je istekao", "Tvoj just-in-time pristup za " + target + " je istekao."
			}
			return "Access expired", "Your just-in-time access to " + target + " has expired."
		})
		hub.sendTo(req.UserID, []byte(`{"type":"access_changed"}`))
	}
	// 10 minutes before expiry (at most once per grant).
	soon := now.Add(10 * time.Minute).Format(time.RFC3339)
	rows2, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE status='approved' AND expiring_notified=0 AND expires_at > ? AND expires_at <= ?`, nowStr, soon)
	if err == nil {
		var list []accessRequest
		for rows2.Next() {
			if req, err := scanAccessRequest(rows2); err == nil {
				list = append(list, req)
			}
		}
		rows2.Close()
		for _, req := range list {
			res, err := db.Exec(`UPDATE access_requests SET expiring_notified=1 WHERE id=? AND expiring_notified=0`, req.ID)
			if err != nil {
				continue
			}
			if n, _ := res.RowsAffected(); n <= 0 {
				continue
			}
			target := jitRequestTarget(req)
			notifyUser(req.UserID, "access.expiring", func(lang string) (string, string) {
				if lang == "hr" {
					return "Pristup uskoro istječe", "Tvoj just-in-time pristup za " + target + " istječe za manje od 10 minuta."
				}
				return "Access expiring", "Your just-in-time access to " + target + " expires in less than 10 minutes."
			})
		}
	}
	return expired
}

func jitRequestTarget(req accessRequest) string {
	if req.ConnID > 0 {
		var name string
		if db.QueryRow(`SELECT COALESCE(name,'') FROM connections WHERE id=?`, req.ConnID).Scan(&name) == nil && name != "" {
			return name
		}
		return "connection #" + strconv.Itoa(req.ConnID)
	}
	switch req.ScopeKind {
	case jitScopeFolder:
		return "folder #" + req.ScopeValue
	case jitScopeTag:
		return "tag " + req.ScopeValue
	case jitScopeConnection:
		return "connection #" + req.ScopeValue
	}
	return "connection"
}

// ─── VIEWS & NOTIFICATIONS ───────────────────────────

func accessRequestView(req accessRequest) map[string]interface{} {
	out := map[string]interface{}{
		"id": req.ID, "user_id": req.UserID, "username": req.Username, "conn_id": req.ConnID,
		"connection": req.ConnName, "host": req.ConnHost, "scope_kind": req.ScopeKind, "scope_value": req.ScopeValue,
		"reason": req.Reason, "ticket": req.Ticket, "minutes": req.Minutes, "status": req.Status,
		"requested_at": req.RequestedAt, "decided_at": req.DecidedAt, "decision_note": req.DecisionNote,
		"starts_at": req.StartsAt, "expires_at": req.ExpiresAt, "revoked_at": req.RevokedAt,
		"rule_id": req.RuleID, "approvers": req.Approvers, "used_at": req.UsedAt,
	}
	if req.DecidedBy > 0 {
		out["decided_by"] = req.DecidedBy
		out["decided_by_username"] = usernameOf(req.DecidedBy)
	}
	if req.RevokedBy > 0 {
		out["revoked_by"] = req.RevokedBy
	}
	if req.RemainingSeconds > 0 {
		out["remaining_seconds"] = req.RemainingSeconds
	}
	if len(req.RecentGrants) > 0 {
		out["recent_grants"] = req.RecentGrants
	}
	return out
}

func jitEnrichRequest(req *accessRequest) {
	if req.ConnID > 0 {
		var name, host string
		if db.QueryRow(`SELECT COALESCE(name,''), COALESCE(host,'') FROM connections WHERE id=?`, req.ConnID).Scan(&name, &host) == nil {
			req.ConnName, req.ConnHost = name, host
		}
	}
	if req.UserID > 0 {
		req.Username = usernameOf(req.UserID)
	}
}

func jitRecentGrantsFor(userID int) []map[string]interface{} {
	out := []map[string]interface{}{}
	rows, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE user_id=? ORDER BY id DESC LIMIT 5`, userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanAccessRequest(rows)
		if err != nil {
			continue
		}
		jitEnrichRequest(&r)
		out = append(out, map[string]interface{}{"id": r.ID, "connection": r.ConnName, "status": r.Status, "minutes": r.Minutes,
			"requested_at": r.RequestedAt, "expires_at": r.ExpiresAt, "reason": r.Reason, "decision_note": r.DecisionNote})
	}
	return out
}

func jitApproverAllowed(userID int, req accessRequest) bool {
	if userID <= 0 || req.UserID == userID {
		return false
	}
	role := userRole(userID)
	if role == "" || role == userRoleAuditor {
		return false
	}
	who := req.Approvers
	if who == "" && req.RuleID > 0 {
		if r, err := loadAccessRule(req.RuleID); err == nil {
			who = r.Approvers
		}
	}
	if who == "" {
		return isAdminUser(userID)
	}
	return policyAllows(userID, who)
}

func jitNotifyApprovers(approvers string, requesterID int, req accessRequest, event string) []int {
	target := jitRequestTarget(req)
	ids := []int{}
	rows, err := db.Query(`SELECT id FROM users WHERE disabled=0 ORDER BY id`)
	if err != nil {
		return ids
	}
	all := []int{}
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			all = append(all, id)
		}
	}
	rows.Close()
	for _, id := range all {
		if id == requesterID {
			continue
		}
		role := userRole(id)
		if role == "" || role == userRoleAuditor {
			continue
		}
		allowed := false
		if approvers == "" {
			allowed = isAdminUser(id)
		} else {
			allowed = policyAllows(id, approvers)
		}
		if !allowed {
			continue
		}
		ids = append(ids, id)
		notifyUser(id, event, func(lang string) (string, string) {
			var requester string
			db.QueryRow(`SELECT COALESCE(username,'') FROM users WHERE id=?`, requesterID).Scan(&requester)
			if lang == "hr" {
				return "Novi zahtjev za pristup", requester + " traži just-in-time pristup za " + target + " (" + strconv.Itoa(req.Minutes) + " min)."
			}
			return "New access request", requester + " requested just-in-time access to " + target + " (" + strconv.Itoa(req.Minutes) + " min)."
		})
		hub.sendTo(id, []byte(`{"type":"access_changed"}`))
	}
	return ids
}

func jitNotifyRequester(req accessRequest, title, body, titleHR, bodyHR string) {
	if req.UserID <= 0 {
		return
	}
	notifyUser(req.UserID, "access.decided", func(lang string) (string, string) {
		if lang == "hr" {
			return titleHR, bodyHR
		}
		return title, body
	})
	hub.sendTo(req.UserID, []byte(`{"type":"access_changed"}`))
}

// ─── RULE VALIDATION / API ───────────────────────────

type accessRuleInput struct {
	ID             int    `json:"id"`
	ScopeKind      string `json:"scope_kind"`
	ScopeValue     string `json:"scope_value"`
	OwnerID        *int   `json:"owner_id"`
	Approvers      string `json:"approvers"`
	MaxMinutes     *int   `json:"max_minutes"`
	DefaultMinutes *int   `json:"default_minutes"`
	RequireReason  *bool  `json:"require_reason"`
	AppliesToOwner *bool  `json:"applies_to_owner"`
}

func normalizeAccessRuleInput(in accessRuleInput, actorID int) (accessRule, error) {
	r := accessRule{ID: in.ID, CreatedBy: actorID, CreatedAt: nowRFC()}
	kind := strings.ToLower(strings.TrimSpace(in.ScopeKind))
	if kind == "" {
		kind = jitScopeConnection
	}
	if kind != jitScopeConnection && kind != jitScopeFolder && kind != jitScopeTag {
		return r, fmt.Errorf("scope_kind must be connection, folder or tag")
	}
	r.ScopeKind = kind
	v := strings.TrimSpace(in.ScopeValue)
	if v == "" {
		return r, fmt.Errorf("scope_value is required (connection/folder id or a tag such as env:prod)")
	}
	switch kind {
	case jitScopeConnection, jitScopeFolder:
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			return r, fmt.Errorf("scope_value must be a positive id")
		}
		if kind == jitScopeConnection {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM connections WHERE id=?`, id).Scan(&n)
			if n == 0 {
				return r, fmt.Errorf("connection %d does not exist", id)
			}
		} else {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM folders WHERE id=?`, id).Scan(&n)
			if n == 0 {
				return r, fmt.Errorf("folder %d does not exist", id)
			}
		}
		r.ScopeValue = strconv.Itoa(id)
	case jitScopeTag:
		tags := normalizeTags([]string{v})
		if len(tags) != 1 {
			return r, fmt.Errorf("use one tag such as env:prod")
		}
		r.ScopeValue = tags[0]
	}
	if in.OwnerID != nil {
		if *in.OwnerID < 0 {
			return r, fmt.Errorf("owner_id must be 0 (any owner) or a user id")
		}
		r.OwnerID = *in.OwnerID
		if r.OwnerID > 0 {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM users WHERE id=? AND disabled=0`, r.OwnerID).Scan(&n)
			if n == 0 {
				return r, fmt.Errorf("owner %d does not exist", r.OwnerID)
			}
		}
	}
	who := strings.TrimSpace(in.Approvers)
	if who == "" {
		who = "operators"
	}
	if strings.EqualFold(who, "admins") {
		r.Approvers = "admins"
	} else {
		w, err := validateWhoValue(who)
		if err != nil {
			return r, fmt.Errorf("approvers: %v", err)
		}
		r.Approvers = w
	}
	maxMin := settingInt("jit_max_minutes")
	if in.MaxMinutes != nil {
		maxMin = *in.MaxMinutes
	}
	if maxMin < 1 || maxMin > 1440 {
		return r, fmt.Errorf("max_minutes must be between 1 and 1440")
	}
	r.MaxMinutes = maxMin
	defMin := settingInt("jit_default_minutes")
	if in.DefaultMinutes != nil {
		defMin = *in.DefaultMinutes
	}
	if defMin < 1 || defMin > 1440 {
		return r, fmt.Errorf("default_minutes must be between 1 and 1440")
	}
	if defMin > r.MaxMinutes {
		return r, fmt.Errorf("default_minutes (%d) cannot be longer than max_minutes (%d)", defMin, r.MaxMinutes)
	}
	r.DefaultMinutes = defMin
	req := settingBool("jit_require_reason")
	if in.RequireReason != nil {
		req = *in.RequireReason
	}
	r.RequireReason = req
	ownerApplies := true
	if in.AppliesToOwner != nil {
		ownerApplies = *in.AppliesToOwner
	}
	r.AppliesToOwner = ownerApplies
	return r, nil
}

func apiAdminAccessRulesHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/access-rules"), "/")
	if rest == "preview" {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		var in accessRuleInput
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			in.ScopeKind, in.ScopeValue = q.Get("scope_kind"), q.Get("scope_value")
			if v := q.Get("owner_id"); v != "" {
				if n, err := strconv.Atoi(v); err == nil {
					in.OwnerID = &n
				}
			}
		} else if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&in) != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		// validate only the scope part; previews may be incomplete while editing
		kind := strings.ToLower(strings.TrimSpace(in.ScopeKind))
		if kind == "" {
			kind = jitScopeConnection
		}
		probe := accessRule{ScopeKind: kind, ScopeValue: strings.TrimSpace(in.ScopeValue)}
		if in.OwnerID != nil && *in.OwnerID > 0 {
			probe.OwnerID = *in.OwnerID
		}
		if kind == jitScopeTag {
			if tags := normalizeTags([]string{probe.ScopeValue}); len(tags) == 1 {
				probe.ScopeValue = tags[0]
			}
		}
		list := []map[string]interface{}{}
		for _, meta := range allJitConnMeta() {
			if jitRuleCovers(probe, meta) {
				list = append(list, map[string]interface{}{"id": meta.ID, "name": meta.Name, "host": meta.Host, "owner_id": meta.UserID,
					"owner": usernameOf(meta.UserID), "tags": meta.Tags})
			}
		}
		jsonOK(w, map[string]interface{}{"connections": list, "count": len(list)})
		return
	}
	if rest == "" {
		switch r.Method {
		case http.MethodGet:
			rules := loadAccessRules()
			metas := allJitConnMeta()
			for i := range rules {
				n := 0
				for _, m := range metas {
					if jitRuleCovers(rules[i], m) {
						n++
					}
				}
				rules[i].Covered = n
			}
			jsonOK(w, rules)
		case http.MethodPost, http.MethodPut:
			if !requireStepUp(w, r, "access.rule") {
				return
			}
			var in accessRuleInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
				jsonError(w, "Bad JSON", 400)
				return
			}
			rule, err := normalizeAccessRuleInput(in, adminID)
			if err != nil {
				jsonError(w, err.Error(), 400)
				return
			}
			if rule.ID > 0 {
				old, err := loadAccessRule(rule.ID)
				if err != nil {
					jsonError(w, "Rule not found", 404)
					return
				}
				rule.CreatedBy, rule.CreatedAt = old.CreatedBy, old.CreatedAt
				if _, err := db.Exec(`UPDATE access_rules SET scope_kind=?, scope_value=?, owner_id=?, approvers=?, max_minutes=?, default_minutes=?, require_reason=?, applies_to_owner=? WHERE id=?`,
					rule.ScopeKind, rule.ScopeValue, rule.OwnerID, rule.Approvers, rule.MaxMinutes, rule.DefaultMinutes, boolToInt(rule.RequireReason), boolToInt(rule.AppliesToOwner), rule.ID); err != nil {
					jsonError(w, "Server error", 500)
					return
				}
			} else {
				res, err := db.Exec(`INSERT INTO access_rules (scope_kind, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
					rule.ScopeKind, rule.ScopeValue, rule.OwnerID, rule.Approvers, rule.MaxMinutes, rule.DefaultMinutes, boolToInt(rule.RequireReason), boolToInt(rule.AppliesToOwner), adminID, rule.CreatedAt)
				if err != nil {
					jsonError(w, "Server error", 500)
					return
				}
				id, _ := res.LastInsertId()
				rule.ID = int(id)
			}
			details := map[string]interface{}{"rule_id": rule.ID, "scope_kind": rule.ScopeKind, "scope_value": rule.ScopeValue,
				"owner_id": rule.OwnerID, "approvers": rule.Approvers, "max_minutes": rule.MaxMinutes,
				"default_minutes": rule.DefaultMinutes, "require_reason": rule.RequireReason, "applies_to_owner": rule.AppliesToOwner}
			auditLog(r, adminID, "access.rule_set", rule.ScopeKind+":"+rule.ScopeValue, details)
			jsonOK(w, rule)
		case http.MethodDelete:
			if !requireStepUp(w, r, "access.rule") {
				return
			}
			id, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("id")))
			if id <= 0 {
				var in struct {
					ID int `json:"id"`
				}
				json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
				id = in.ID
			}
			if id <= 0 {
				jsonError(w, "Rule id is required", 400)
				return
			}
			rule, err := loadAccessRule(id)
			if err != nil {
				jsonError(w, "Rule not found", 404)
				return
			}
			if _, err := db.Exec(`DELETE FROM access_rules WHERE id=?`, id); err != nil {
				jsonError(w, "Server error", 500)
				return
			}
			auditLog(r, adminID, "access.rule_delete", rule.ScopeKind+":"+rule.ScopeValue, map[string]interface{}{
				"rule_id": id, "scope_kind": rule.ScopeKind, "scope_value": rule.ScopeValue, "owner_id": rule.OwnerID,
				"approvers": rule.Approvers, "max_minutes": rule.MaxMinutes, "default_minutes": rule.DefaultMinutes,
				"require_reason": rule.RequireReason, "applies_to_owner": rule.AppliesToOwner})
			jsonOK(w, map[string]bool{"ok": true})
		default:
			jsonError(w, "Method not allowed", 405)
		}
		return
	}
	id, err := strconv.Atoi(strings.SplitN(rest, "/", 2)[0])
	if err != nil || id <= 0 {
		jsonError(w, "Bad ID", 400)
		return
	}
	switch r.Method {
	case http.MethodPut, http.MethodPost:
		if !requireStepUp(w, r, "access.rule") {
			return
		}
		var in accessRuleInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		in.ID = id
		rule, err := normalizeAccessRuleInput(in, adminID)
		if err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		old, err := loadAccessRule(id)
		if err != nil {
			jsonError(w, "Rule not found", 404)
			return
		}
		rule.CreatedBy, rule.CreatedAt = old.CreatedBy, old.CreatedAt
		if _, err := db.Exec(`UPDATE access_rules SET scope_kind=?, scope_value=?, owner_id=?, approvers=?, max_minutes=?, default_minutes=?, require_reason=?, applies_to_owner=? WHERE id=?`,
			rule.ScopeKind, rule.ScopeValue, rule.OwnerID, rule.Approvers, rule.MaxMinutes, rule.DefaultMinutes, boolToInt(rule.RequireReason), boolToInt(rule.AppliesToOwner), id); err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		auditLog(r, adminID, "access.rule_set", rule.ScopeKind+":"+rule.ScopeValue, map[string]interface{}{
			"rule_id": id, "scope_kind": rule.ScopeKind, "scope_value": rule.ScopeValue, "owner_id": rule.OwnerID,
			"approvers": rule.Approvers, "max_minutes": rule.MaxMinutes, "default_minutes": rule.DefaultMinutes,
			"require_reason": rule.RequireReason, "applies_to_owner": rule.AppliesToOwner})
		jsonOK(w, rule)
	case http.MethodDelete:
		if !requireStepUp(w, r, "access.rule") {
			return
		}
		rule, err := loadAccessRule(id)
		if err != nil {
			jsonError(w, "Rule not found", 404)
			return
		}
		if _, err := db.Exec(`DELETE FROM access_rules WHERE id=?`, id); err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		auditLog(r, adminID, "access.rule_delete", rule.ScopeKind+":"+rule.ScopeValue, map[string]interface{}{
			"rule_id": id, "scope_kind": rule.ScopeKind, "scope_value": rule.ScopeValue, "owner_id": rule.OwnerID,
			"approvers": rule.Approvers, "max_minutes": rule.MaxMinutes, "default_minutes": rule.DefaultMinutes,
			"require_reason": rule.RequireReason, "applies_to_owner": rule.AppliesToOwner})
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// ─── ACCESS API (user) ───────────────────────────────

func apiAccessHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/access"), "/")
	switch {
	case rest == "requests":
		switch r.Method {
		case http.MethodGet:
			apiAccessListRequests(w, r, userID)
		case http.MethodPost:
			apiAccessCreateRequest(w, r, userID)
		default:
			jsonError(w, "Method not allowed", 405)
		}
	case rest == "pending" && r.Method == http.MethodGet:
		apiAccessPendingHandler(w, r, userID)
	case rest == "grants" && r.Method == http.MethodGet:
		apiAccessGrantsHandler(w, r, userID)
	case strings.HasPrefix(rest, "requests/"):
		parts := strings.Split(strings.TrimPrefix(rest, "requests/"), "/")
		if len(parts) == 2 && r.Method == http.MethodPost {
			id, err := strconv.Atoi(parts[0])
			if err != nil || id <= 0 {
				jsonError(w, "Bad ID", 400)
				return
			}
			apiAccessDecision(w, r, userID, id, parts[1])
			return
		}
		jsonError(w, "Not found", 404)
	default:
		jsonError(w, "Not found", 404)
	}
}

func apiAccessListRequests(w http.ResponseWriter, r *http.Request, userID int) {
	rows, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE user_id=? ORDER BY id DESC LIMIT 200`, userID)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	defer rows.Close()
	list := []map[string]interface{}{}
	now := time.Now().UTC()
	for rows.Next() {
		req, err := scanAccessRequest(rows)
		if err != nil {
			continue
		}
		jitEnrichRequest(&req)
		if req.Status == jitStatusApproved {
			if ex, ok := parseTS(req.ExpiresAt); ok && ex.After(now) {
				req.RemainingSeconds = int(time.Until(ex).Seconds())
			}
		}
		if req.DecidedBy > 0 {
			req.DecidedByUser = usernameOf(req.DecidedBy)
		}
		list = append(list, accessRequestView(req))
	}
	jsonOK(w, map[string]interface{}{"requests": list, "jit_enabled": settingBool("jit_enabled")})
}

func apiAccessGrantsHandler(w http.ResponseWriter, r *http.Request, userID int) {
	rows, err := db.Query(`SELECT `+accessRequestCols+` FROM access_requests WHERE user_id=? AND status='approved' AND expires_at > ? ORDER BY expires_at`, userID, nowRFC())
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	defer rows.Close()
	list := []map[string]interface{}{}
	now := time.Now().UTC()
	for rows.Next() {
		req, err := scanAccessRequest(rows)
		if err != nil {
			continue
		}
		jitEnrichRequest(&req)
		if ex, ok := parseTS(req.ExpiresAt); ok && ex.After(now) {
			req.RemainingSeconds = int(time.Until(ex).Seconds())
		} else {
			continue
		}
		list = append(list, accessRequestView(req))
	}
	jsonOK(w, map[string]interface{}{"grants": list, "jit_enabled": settingBool("jit_enabled")})
}

func apiAccessPendingHandler(w http.ResponseWriter, r *http.Request, userID int) {
	list, err := jitPendingForUser(userID)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	jsonOK(w, map[string]interface{}{"pending": list, "jit_enabled": settingBool("jit_enabled")})
}

func jitPendingForUser(userID int) ([]map[string]interface{}, error) {
	rows, err := db.Query(`SELECT ` + accessRequestCols + ` FROM access_requests WHERE status='pending' ORDER BY requested_at, id`)
	if err != nil {
		return nil, err
	}
	var pending []accessRequest
	for rows.Next() {
		if req, err := scanAccessRequest(rows); err == nil {
			pending = append(pending, req)
		}
	}
	rows.Close()
	out := []map[string]interface{}{}
	for _, req := range pending {
		if !jitApproverAllowed(userID, req) {
			continue
		}
		jitEnrichRequest(&req)
		req.RecentGrants = jitRecentGrantsFor(req.UserID)
		out = append(out, accessRequestView(req))
	}
	return out, nil
}

func userReachableConn(userID int, meta jitConnMeta) bool {
	if userID > 0 && meta.UserID == userID {
		return true
	}
	if userID <= 0 {
		return false
	}
	rows, err := db.Query(`SELECT `+shareCols+` FROM share_links WHERE owner_id=? AND active=1 AND (
		id IN (SELECT share_id FROM share_members WHERE user_id=?)
		OR id IN (SELECT st.share_id FROM share_teams st JOIN team_members tm ON tm.team_id=st.team_id WHERE tm.user_id=?)
		OR (public=1 AND access_mode IN ('users','link')))`, meta.UserID, userID, userID)
	if err != nil {
		return false
	}
	var shares []ShareLink
	for rows.Next() {
		if s, err := scanShare(rows); err == nil && !s.expired() {
			shares = append(shares, s)
		}
	}
	rows.Close()
	for _, s := range shares {
		if shareHasConnection(s, meta.ID) {
			return true
		}
	}
	return false
}

func apiAccessCreateRequest(w http.ResponseWriter, r *http.Request, userID int) {
	if lockdownActive() {
		jsonError(w, lockdownMessage, 403)
		return
	}
	if !settingBool("jit_enabled") {
		jsonError(w, "Just-in-time access is turned off by the administrator", 409)
		return
	}
	if isAuditorUser(userID) {
		jsonError(w, "Security auditors cannot open connections", 403)
		return
	}
	var in struct {
		ConnID     *int   `json:"conn_id"`
		ScopeKind  string `json:"scope_kind"`
		ScopeValue string `json:"scope_value"`
		Reason     string `json:"reason"`
		Ticket     string `json:"ticket"`
		Minutes    *int   `json:"minutes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	scopeKind, scopeValue := jitScopeConnection, ""
	var meta jitConnMeta
	if in.ConnID != nil && *in.ConnID > 0 {
		var err error
		meta, err = loadJitConnMeta(*in.ConnID)
		if err != nil || !userReachableConn(userID, meta) {
			jsonError(w, "Connection not found", 404)
			return
		}
		scopeValue = strconv.Itoa(meta.ID)
		rules := jitRulesForConn(meta, userID)
		if len(rules) == 0 {
			jsonError(w, "This connection does not require a just-in-time request", 400)
			return
		}
		eff := jitEffectiveFor(rules)
		minutes := eff.DefaultMinutes
		if in.Minutes != nil && *in.Minutes > 0 {
			minutes = *in.Minutes
		}
		if minutes < 1 || minutes > eff.MaxMinutes {
			jsonError(w, fmt.Sprintf("This request allows between 1 and %d minutes", eff.MaxMinutes), 400)
			return
		}
		reason := truncateStr(strings.TrimSpace(in.Reason), 500)
		ticket := truncateStr(strings.TrimSpace(in.Ticket), 200)
		if eff.RequireReason && reason == "" {
			jsonError(w, "Write why you need access (a reason is required)", 400)
			return
		}
		now := nowRFC()
		res, err := db.Exec(`INSERT INTO access_requests (user_id, conn_id, scope_kind, scope_value, reason, ticket, minutes, status, requested_at, rule_id, approvers, max_minutes)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, userID, meta.ID, scopeKind, scopeValue, reason, ticket, minutes, jitStatusPending, now, eff.Rule.ID, eff.Approvers, eff.MaxMinutes)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		id, _ := res.LastInsertId()
		req, _ := loadAccessRequest(int(id))
		jitEnrichRequest(&req)
		auditLogRef(r, userID, usernameOf(userID), "access.request", meta.Name, map[string]interface{}{
			"request_id": req.ID, "conn_id": meta.ID, "minutes": minutes, "reason": reason, "ticket": ticket,
			"scope_kind": scopeKind, "scope_value": scopeValue, "approvers": eff.Approvers,
		}, auditRef{ConnID: meta.ID})
		jitNotifyApprovers(eff.Approvers, userID, req, "access.requested")
		jsonOK(w, accessRequestView(req))
		return
	}
	// Scope-wide request (no conn_id): scope must match a rule with no owner restriction.
	scopeKind = strings.ToLower(strings.TrimSpace(in.ScopeKind))
	scopeValue = strings.TrimSpace(in.ScopeValue)
	if scopeKind == jitScopeTag {
		if tags := normalizeTags([]string{scopeValue}); len(tags) == 1 {
			scopeValue = tags[0]
		}
	}
	if scopeKind != jitScopeConnection && scopeKind != jitScopeFolder && scopeKind != jitScopeTag || scopeValue == "" {
		jsonError(w, "conn_id or scope_kind and scope_value are required", 400)
		return
	}
	var matched []accessRule
	for _, rule := range loadAccessRules() {
		if rule.OwnerID == 0 && rule.ScopeKind == scopeKind && strings.EqualFold(rule.ScopeValue, scopeValue) {
			matched = append(matched, rule)
		}
	}
	if len(matched) == 0 {
		jsonError(w, "No access rule covers that scope", 400)
		return
	}
	eff := jitEffectiveFor(matched)
	minutes := eff.DefaultMinutes
	if in.Minutes != nil && *in.Minutes > 0 {
		minutes = *in.Minutes
	}
	if minutes < 1 || minutes > eff.MaxMinutes {
		jsonError(w, fmt.Sprintf("This request allows between 1 and %d minutes", eff.MaxMinutes), 400)
		return
	}
	reason := truncateStr(strings.TrimSpace(in.Reason), 500)
	ticket := truncateStr(strings.TrimSpace(in.Ticket), 200)
	if eff.RequireReason && reason == "" {
		jsonError(w, "Write why you need access (a reason is required)", 400)
		return
	}
	now := nowRFC()
	res, err := db.Exec(`INSERT INTO access_requests (user_id, conn_id, scope_kind, scope_value, reason, ticket, minutes, status, requested_at, rule_id, approvers, max_minutes)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, userID, nil, scopeKind, scopeValue, reason, ticket, minutes, jitStatusPending, now, eff.Rule.ID, eff.Approvers, eff.MaxMinutes)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	id, _ := res.LastInsertId()
	req, _ := loadAccessRequest(int(id))
	req.Username = usernameOf(userID)
	auditLog(r, userID, "access.request", scopeKind+":"+scopeValue, map[string]interface{}{
		"request_id": req.ID, "minutes": minutes, "reason": reason, "ticket": ticket,
		"scope_kind": scopeKind, "scope_value": scopeValue, "approvers": eff.Approvers,
	})
	jitNotifyApprovers(eff.Approvers, userID, req, "access.requested")
	jsonOK(w, accessRequestView(req))
}

func apiAccessDecision(w http.ResponseWriter, r *http.Request, userID, id int, action string) {
	req, err := loadAccessRequest(id)
	if err != nil {
		jsonError(w, "Request not found", 404)
		return
	}
	jitEnrichRequest(&req)
	target := jitRequestTarget(req)
	switch action {
	case "cancel":
		if req.UserID != userID {
			jsonError(w, "You can only cancel your own request", 403)
			return
		}
		if req.Status != jitStatusPending {
			jsonError(w, "Only a pending request can be cancelled", 409)
			return
		}
		if _, err := db.Exec(`UPDATE access_requests SET status=? WHERE id=? AND status=?`, jitStatusCancelled, id, jitStatusPending); err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		auditLogRef(r, userID, usernameOf(userID), "access.cancel", target, map[string]interface{}{
			"request_id": id, "conn_id": req.ConnID, "scope_kind": req.ScopeKind, "scope_value": req.ScopeValue,
		}, auditRef{ConnID: req.ConnID})
		hub.sendTo(req.UserID, []byte(`{"type":"access_changed"}`))
		req.Status = jitStatusCancelled
		jsonOK(w, accessRequestView(req))
		return
	case "revoke":
		if req.UserID != userID && !jitApproverAllowed(userID, req) {
			jsonError(w, "Only an approver or the requester can revoke this grant", 403)
			return
		}
		if req.Status != jitStatusApproved {
			jsonError(w, "Only an approved grant can be revoked", 409)
			return
		}
		if !requireStepUp(w, r, "access.revoke") {
			return
		}
		res, err := db.Exec(`UPDATE access_requests SET status=?, revoked_by=?, revoked_at=? WHERE id=? AND status=?`,
			jitStatusRevoked, nullableInt(userID), nowRFC(), id, jitStatusApproved)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		if n, _ := res.RowsAffected(); n <= 0 {
			jsonError(w, "This grant is no longer active", 409)
			return
		}
		ended := jitEndGrantSessions(id, "Just-in-time access was revoked")
		details := map[string]interface{}{"request_id": id, "grant_id": id, "conn_id": req.ConnID, "revoked_for": req.UserID,
			"scope_kind": req.ScopeKind, "scope_value": req.ScopeValue}
		for k, v := range ended {
			details[k] = v
		}
		auditLogRef(r, userID, usernameOf(userID), "access.revoke", target, details, auditRef{ConnID: req.ConnID})
		jitNotifyRequester(req, "Access revoked", "Your just-in-time access to "+target+" was revoked.", "Pristup opozvan",
			"Tvoj just-in-time pristup za "+target+" je opozvan.")
		req.Status = jitStatusRevoked
		req.RevokedBy = userID
		req.RevokedAt = nowRFC()
		jsonOK(w, accessRequestView(req))
		return
	case "approve", "deny":
		if req.Status != jitStatusPending {
			jsonError(w, "This request was already decided", 409)
			return
		}
		if req.UserID == userID {
			jsonError(w, "You cannot decide your own access request", 403)
			return
		}
		if !jitApproverAllowed(userID, req) {
			jsonError(w, "Only an approver of this rule can decide this request", 403)
			return
		}
		if action == "approve" && lockdownActive() {
			jsonError(w, lockdownMessage, 403)
			return
		}
		var in struct {
			Minutes int    `json:"minutes"`
			Note    string `json:"note"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in)
		}
		if action == "approve" {
			if !requireStepUp(w, r, "access.approve") {
				return
			}
			maxMin := req.MaxMinutes
			if cap := settingInt("jit_max_minutes"); cap > 0 && (maxMin <= 0 || cap < maxMin) {
				maxMin = cap
			}
			if maxMin <= 0 {
				maxMin = 480
			}
			minutes := req.Minutes
			if in.Minutes > 0 {
				minutes = in.Minutes
			}
			if minutes < 1 || minutes > maxMin {
				jsonError(w, fmt.Sprintf("Duration must be between 1 and %d minutes", maxMin), 400)
				return
			}
			now := time.Now().UTC()
			starts := now.Format(time.RFC3339)
			expires := now.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)
			res, err := db.Exec(`UPDATE access_requests SET status=?, decided_by=?, decided_at=?, decision_note=?, starts_at=?, expires_at=?, minutes=? WHERE id=? AND status=?`,
				jitStatusApproved, nullableInt(userID), starts, truncateStr(strings.TrimSpace(in.Note), 300), starts, expires, minutes, id, jitStatusPending)
			if err != nil {
				jsonError(w, "Server error", 500)
				return
			}
			if n, _ := res.RowsAffected(); n <= 0 {
				jsonError(w, "This request was already decided", 409)
				return
			}
			auditLogRef(r, userID, usernameOf(userID), "access.approve", target, map[string]interface{}{
				"request_id": id, "grant_id": id, "conn_id": req.ConnID, "requester": req.Username, "requester_id": req.UserID,
				"minutes": minutes, "expires_at": expires, "note": truncateStr(strings.TrimSpace(in.Note), 300),
				"scope_kind": req.ScopeKind, "scope_value": req.ScopeValue,
			}, auditRef{ConnID: req.ConnID})
			req.Status, req.DecidedBy, req.DecidedAt, req.DecisionNote = jitStatusApproved, userID, starts, truncateStr(strings.TrimSpace(in.Note), 300)
			req.StartsAt, req.ExpiresAt, req.Minutes = starts, expires, minutes
			jitNotifyRequester(req, "Access approved", "Your just-in-time access to "+target+" is active for "+strconv.Itoa(minutes)+" minutes.",
				"Pristup odobren", "Tvoj just-in-time pristup za "+target+" je aktivan "+strconv.Itoa(minutes)+" minuta.")
			jsonOK(w, accessRequestView(req))
			return
		}
		// deny
		now := nowRFC()
		res, err := db.Exec(`UPDATE access_requests SET status=?, decided_by=?, decided_at=?, decision_note=? WHERE id=? AND status=?`,
			jitStatusDenied, nullableInt(userID), now, truncateStr(strings.TrimSpace(in.Note), 300), id, jitStatusPending)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		if n, _ := res.RowsAffected(); n <= 0 {
			jsonError(w, "This request was already decided", 409)
			return
		}
		auditLogRef(r, userID, usernameOf(userID), "access.deny", target, map[string]interface{}{
			"request_id": id, "conn_id": req.ConnID, "requester": req.Username, "requester_id": req.UserID,
			"note": truncateStr(strings.TrimSpace(in.Note), 300), "scope_kind": req.ScopeKind, "scope_value": req.ScopeValue,
		}, auditRef{ConnID: req.ConnID})
		req.Status, req.DecidedBy, req.DecidedAt, req.DecisionNote = jitStatusDenied, userID, now, truncateStr(strings.TrimSpace(in.Note), 300)
		jitNotifyRequester(req, "Access denied", "Your request for just-in-time access to "+target+" was denied.",
			"Pristup odbijen", "Tvoj zahtjev za just-in-time pristup za "+target+" je odbijen.")
		jsonOK(w, accessRequestView(req))
		return
	}
	jsonError(w, "Not found", 404)
}

// jitPendingCount is exposed in mePayload for the approvals badge.
func jitPendingCount(userID int) int {
	list, err := jitPendingForUser(userID)
	if err != nil {
		return 0
	}
	return len(list)
}

func jitActiveGrantCount(userID int) int {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM access_requests WHERE user_id=? AND status='approved' AND expires_at > ?`, userID, nowRFC()).Scan(&n)
	return n
}

// jitConnViewInfo adds the protected/grant state of a connection for the signed-in owner.
func jitConnViewInfo(v *connView, userID int, c Connection) {
	if !settingBool("jit_enabled") || c.ID <= 0 {
		return
	}
	meta, err := loadJitConnMeta(c.ID)
	if err != nil {
		return
	}
	rules := jitRulesForConn(meta, userID)
	if len(rules) == 0 {
		return
	}
	eff := jitEffectiveFor(rules)
	v.JITProtected = true
	v.JITMaxMinutes = eff.MaxMinutes
	v.JITDefaultMinutes = eff.DefaultMinutes
	v.JITRequireReason = eff.RequireReason
	if g, ok := jitFindActiveGrant(userID, meta); ok {
		v.JITGrantExpires = g.ExpiresAt
	} else if userID > 0 && userIsBreakGlass(userID) {
		v.JITBreakGlass = true
	}
}

// jitPostureCheck counts production-tagged connections that no rule covers.
func jitProductionUncovered() int {
	rules := loadAccessRules()
	n := 0
	for _, meta := range allJitConnMeta() {
		isProd := false
		for _, t := range meta.Tags {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "env:prod" || t == "env:production" {
				isProd = true
				break
			}
		}
		if !isProd {
			continue
		}
		covered := false
		for _, r := range rules {
			if jitRuleCovers(r, meta) {
				covered = true
				break
			}
		}
		if !covered {
			n++
		}
	}
	return n
}
