package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// keepJIT saves the JIT/step-up settings and removes the rules and requests a test
// created, so tests do not leak into each other.
func keepJIT(t *testing.T) {
	t.Helper()
	keys := []string{"jit_enabled", "jit_max_minutes", "jit_default_minutes", "jit_require_reason", "require_step_up", "security_level"}
	vals := map[string]string{}
	had := map[string]bool{}
	for _, k := range keys {
		vals[k] = getSetting(k)
		settingsStore.RLock()
		_, had[k] = settingsStore.values[k]
		settingsStore.RUnlock()
	}
	var maxRule, maxReq int
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM access_rules`).Scan(&maxRule)
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM access_requests`).Scan(&maxReq)
	t.Cleanup(func() {
		for _, k := range keys {
			if had[k] {
				setSetting(k, vals[k])
				continue
			}
			settingsStore.Lock()
			delete(settingsStore.values, k)
			settingsStore.Unlock()
			db.Exec(`DELETE FROM app_settings WHERE key=?`, k)
		}
		db.Exec(`DELETE FROM access_rules WHERE id > ?`, maxRule)
		db.Exec(`DELETE FROM access_requests WHERE id > ?`, maxReq)
		db.Exec(`DELETE FROM terminal_sessions WHERE grant_id > 0`)
	})
}

func jitTestFolder(t *testing.T, userID int, name string, parent *int) int {
	t.Helper()
	res, err := db.Exec(`INSERT INTO folders (name, user_id, parent_id) VALUES (?,?,?)`, name, userID, parent)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return int(id)
}

func jitTestConn(t *testing.T, c *testClient, name, host, tags string, folderID *int) int {
	t.Helper()
	id := c.addConnection(name, host)
	if tags != "" {
		db.Exec(`UPDATE connections SET tags=? WHERE id=?`, tagsString(strings.Split(tags, ",")), id)
	}
	if folderID != nil {
		db.Exec(`UPDATE connections SET folder_id=? WHERE id=?`, *folderID, id)
	}
	return id
}

func jitCreateRule(t *testing.T, admin *testClient, body map[string]interface{}) accessRule {
	t.Helper()
	var rule accessRule
	if code := admin.jsonDo("POST", "/api/admin/access-rules", body, &rule); code != http.StatusOK || rule.ID <= 0 {
		t.Fatalf("create rule: %d %+v", code, rule)
	}
	return rule
}

func jitRequestAccess(t *testing.T, u *testClient, body map[string]interface{}) accessRequest {
	t.Helper()
	var req accessRequest
	if code := u.jsonDo("POST", "/api/access/requests", body, &req); code != http.StatusOK || req.ID <= 0 || req.Status != jitStatusPending {
		t.Fatalf("request access: %d %+v", code, req)
	}
	return req
}

func jitCookieReq(c *testClient, path string) *http.Request {
	req := httptest.NewRequest("GET", path, nil)
	req.AddCookie(c.cookie)
	return req
}

func TestV1447JitSettingsDefaultsAndOldDatabase(t *testing.T) {
	keepJIT(t)
	// Missing settings fall back to the documented defaults: JIT is off.
	for _, k := range []string{"jit_enabled", "jit_max_minutes", "jit_default_minutes", "jit_require_reason"} {
		settingsStore.Lock()
		delete(settingsStore.values, k)
		settingsStore.Unlock()
		db.Exec(`DELETE FROM app_settings WHERE key=?`, k)
	}
	if getSetting("jit_enabled") != "0" || getSetting("jit_max_minutes") != "480" ||
		getSetting("jit_default_minutes") != "60" || getSetting("jit_require_reason") != "1" {
		t.Fatalf("JIT defaults: enabled=%q max=%q default=%q reason=%q", getSetting("jit_enabled"), getSetting("jit_max_minutes"),
			getSetting("jit_default_minutes"), getSetting("jit_require_reason"))
	}
	// WRM_JIT_ENABLED forces the setting like every other setting.
	t.Run("forced", func(t *testing.T) {
		t.Setenv("WRM_JIT_ENABLED", "1")
		if !settingBool("jit_enabled") {
			t.Fatal("WRM_JIT_ENABLED=1 did not turn JIT on")
		}
	})
	// Invalid values are refused by the settings API.
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit-settings-admin", true)
	if code := admin.jsonDo("PUT", "/api/admin/settings", map[string]interface{}{"jit_max_minutes": 5}, nil); code != http.StatusBadRequest {
		t.Fatalf("jit_max_minutes below the minimum accepted: %d", code)
	}
	if code := admin.jsonDo("PUT", "/api/admin/settings", map[string]interface{}{"jit_enabled": true, "jit_default_minutes": 30}, nil); code != http.StatusOK {
		t.Fatalf("saving JIT settings: %d", code)
	}
	if !settingBool("jit_enabled") || settingInt("jit_default_minutes") != 30 {
		t.Fatal("JIT settings not saved")
	}

	// Migration: initDB on a fresh database (and again after restart) creates the
	// additive tables and column without setting any table aside.
	saved := db
	defer func() { db = saved }()
	dir := t.TempDir()
	t.Setenv("DB_PATH", dir+"/jit-restart.db")
	initDB()
	res, err := db.Exec(`INSERT INTO access_rules (scope_kind, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner, created_by, created_at)
		VALUES ('connection','1',0,'operators',60,30,1,1,0,'2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	rid, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO access_requests (user_id, conn_id, scope_kind, scope_value, reason, minutes, status, requested_at) VALUES (1,1,'connection','1','demo',30,'pending','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO terminal_sessions (uid, user_id, username, conn_id, started_at, status, grant_id) VALUES ('jit-mig-uid',1,'jit-mig','1','2026-01-01T00:00:00Z','closed',7)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	initDB()
	defer db.Close()
	var scope string
	if err := db.QueryRow(`SELECT scope_value FROM access_rules WHERE id=?`, rid).Scan(&scope); err != nil || scope != "1" {
		t.Fatalf("rule lost after second start: %q %v", scope, err)
	}
	var grant int
	if err := db.QueryRow(`SELECT grant_id FROM terminal_sessions WHERE uid='jit-mig-uid'`).Scan(&grant); err != nil || grant != 7 {
		t.Fatalf("terminal_sessions.grant_id lost: %d %v", grant, err)
	}
	var moved int
	db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE '%\_old\_%' ESCAPE '\'`).Scan(&moved)
	if moved > 0 {
		t.Fatalf("second start set %d table(s) aside", moved)
	}
}

func TestV1447JitRulesGateAndLifecycle(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit-admin", true)
	alice := newTestUser(t, srv, "jit-alice", false)
	other := newTestUser(t, srv, "jit-other", false)

	folder := jitTestFolder(t, alice.userID, "Prod folder", nil)
	child := jitTestFolder(t, alice.userID, "Child", &folder)
	cDirect := jitTestConn(t, alice, "jit-direct", "127.0.0.1", "", nil)
	cFolder := jitTestConn(t, alice, "jit-folder", "127.0.0.1", "", &child)
	cTag := jitTestConn(t, alice, "jit-tag", "127.0.0.1", "Env:Prod,team:core", nil)
	cFree := jitTestConn(t, alice, "jit-free", "127.0.0.2", "", nil) // another server: a rule covers every connection to its server

	// Non-administrators cannot manage rules.
	if code := alice.jsonDo("GET", "/api/admin/access-rules", nil, nil); code != http.StatusForbidden {
		t.Fatalf("non-admin read rules: %d", code)
	}
	if code := alice.jsonDo("POST", "/api/admin/access-rules", map[string]interface{}{"scope_kind": "connection", "scope_value": fmt.Sprint(cDirect)}, nil); code != http.StatusForbidden {
		t.Fatalf("non-admin create rule: %d", code)
	}
	// Invalid rules are refused.
	for _, bad := range []map[string]interface{}{
		{"scope_kind": "connection", "scope_value": strconvItoa(999999)},
		{"scope_kind": "tag", "scope_value": ""},
		{"scope_kind": "bogus", "scope_value": "x"},
		{"scope_kind": "connection", "scope_value": strconvItoa(cDirect), "approvers": "teams:no-such-team"},
		{"scope_kind": "connection", "scope_value": strconvItoa(cDirect), "max_minutes": 10, "default_minutes": 20},
	} {
		if code := admin.jsonDo("POST", "/api/admin/access-rules", bad, nil); code != http.StatusBadRequest {
			t.Errorf("invalid rule accepted: %v → %d", bad, code)
		}
	}

	rDirect := jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(cDirect), "approvers": "operators", "max_minutes": 60, "default_minutes": 30})
	rFolder := jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "folder", "scope_value": strconvItoa(folder), "approvers": "operators"})
	rTag := jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "tag", "scope_value": "Env:Prod", "approvers": "operators"})
	if rTag.ScopeValue != "env:prod" {
		t.Fatalf("tag rule not normalised: %+v", rTag)
	}
	if rDirect.Approvers != "operators" || rDirect.MaxMinutes != 60 || rDirect.DefaultMinutes != 30 || !rDirect.AppliesToOwner || !rDirect.RequireReason {
		t.Fatalf("rule defaults: %+v", rDirect)
	}
	// Preview lists the covered connections.
	var preview struct {
		Count       int                      `json:"count"`
		Connections []map[string]interface{} `json:"connections"`
	}
	if code := admin.jsonDo("GET", "/api/admin/access-rules/preview?scope_kind=folder&scope_value="+strconvItoa(folder), nil, &preview); code != http.StatusOK || preview.Count != 1 {
		t.Fatalf("folder preview: %d %+v", code, preview)
	}

	// With jit_enabled off nothing changes (old behaviour).
	if _, err := jitAllows(alice.userID, cDirect, "terminal"); err != nil {
		t.Fatalf("JIT off refused access: %v", err)
	}
	if a, code, _ := authorizeConnection(jitCookieReq(alice, "/ws/ssh"), cDirect, PermTerminal); a == nil || code != 0 {
		t.Fatalf("JIT off authorizeConnection refused: %d", code)
	}
	if _, err := setSetting("jit_enabled", "1"); err != nil {
		t.Fatal(err)
	}

	// Tree/list state: protected connections carry the JIT fields.
	var views []connView
	alice.jsonDo("GET", "/api/connections", nil, &views)
	byID := map[int]connView{}
	for _, v := range views {
		byID[v.ID] = v
	}
	if !byID[cDirect].JITProtected || !byID[cFolder].JITProtected || !byID[cTag].JITProtected || byID[cFree].JITProtected {
		t.Fatalf("protected flags: direct=%v folder=%v tag=%v free=%v", byID[cDirect].JITProtected, byID[cFolder].JITProtected, byID[cTag].JITProtected, byID[cFree].JITProtected)
	}
	if byID[cDirect].JITMaxMinutes != 60 || byID[cDirect].JITDefaultMinutes != 30 || !byID[cDirect].JITRequireReason {
		t.Fatalf("JIT view fields: %+v", byID[cDirect])
	}

	// Rules match directly, through a folder subtree and through a tag; no rule = allowed.
	for _, cid := range []int{cDirect, cFolder, cTag} {
		if gid, err := jitAllows(alice.userID, cid, "terminal"); err == nil || gid != 0 {
			t.Errorf("protected connection %d allowed without grant: %d %v", cid, gid, err)
		}
		if a, code, _ := authorizeConnection(jitCookieReq(alice, "/ws/ssh"), cid, PermTerminal); a != nil || code != http.StatusForbidden {
			t.Errorf("authorizeConnection allowed protected %d without grant: %v %d", cid, a != nil, code)
		}
	}
	if gid, err := jitAllows(alice.userID, cFree, "terminal"); err != nil || gid != 0 {
		t.Fatalf("unprotected connection refused: %d %v", gid, err)
	}
	if code := alice.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": cFree, "reason": "x"}, nil); code != http.StatusBadRequest {
		t.Fatalf("request for unprotected connection: %d", code)
	}
	if code := alice.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": cDirect, "minutes": 120, "reason": "x"}, nil); code != http.StatusBadRequest {
		t.Fatalf("request above max_minutes accepted: %d", code)
	}
	if code := alice.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": cDirect, "minutes": 30}, nil); code != http.StatusBadRequest {
		t.Fatalf("request without required reason accepted: %d", code)
	}
	if code := other.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": cDirect, "reason": "x"}, nil); code != http.StatusNotFound {
		t.Fatalf("request for a connection the user cannot reach: %d", code)
	}

	// Alice requests access; operators (administrators) see it in the inbox and badge.
	req := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cDirect, "minutes": 30, "reason": "deploy fix", "ticket": "CHG-1"})
	if req.ConnID != cDirect || req.Minutes != 30 || req.Approvers != "operators" || req.RuleID != rDirect.ID {
		t.Fatalf("stored request: %+v", req)
	}
	var pending struct {
		Pending []map[string]interface{} `json:"pending"`
	}
	admin.jsonDo("GET", "/api/access/pending", nil, &pending)
	found := false
	for _, p := range pending.Pending {
		if int(p["id"].(float64)) == req.ID {
			found = true
			if p["reason"] != "deploy fix" || p["ticket"] != "CHG-1" || p["recent_grants"] == nil {
				t.Fatalf("pending view missing requester context: %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("request %d not in admin's pending inbox: %+v", req.ID, pending.Pending)
	}
	var me map[string]interface{}
	admin.jsonDo("GET", "/api/auth/me", nil, &me)
	if me["jit_enabled"] != true || int(me["pending_approvals"].(float64)) < 1 {
		t.Fatalf("mePayload JIT fields: jit_enabled=%v pending=%v", me["jit_enabled"], me["pending_approvals"])
	}
	// Alice is a plain user, not an approver.
	alice.jsonDo("GET", "/api/access/pending", nil, &pending)
	for _, p := range pending.Pending {
		if int(p["id"].(float64)) == req.ID {
			t.Fatal("plain user saw a request in the approver inbox")
		}
	}

	// Still refused while pending.
	if _, err := jitAllows(alice.userID, cDirect, "terminal"); err == nil {
		t.Fatal("pending request allowed access")
	}
	// Approve: grant becomes active; the first use is audited once.
	var approved accessRequest
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{"minutes": 20, "note": "ok"}, &approved); code != http.StatusOK || approved.Status != jitStatusApproved {
		t.Fatalf("approve: %d %+v", code, approved)
	}
	var grants struct {
		Grants []map[string]interface{} `json:"grants"`
	}
	alice.jsonDo("GET", "/api/access/grants", nil, &grants)
	if len(grants.Grants) != 1 || int(grants.Grants[0]["id"].(float64)) != req.ID || int(grants.Grants[0]["remaining_seconds"].(float64)) <= 0 {
		t.Fatalf("active grants: %+v", grants.Grants)
	}
	acc, code, msg := authorizeConnection(jitCookieReq(alice, "/ws/ssh"), cDirect, PermTerminal)
	if acc == nil || code != 0 || acc.GrantID != req.ID {
		t.Fatalf("approved grant not accepted: %v %d %s", acc, code, msg)
	}
	if acc2, _, _ := authorizeConnection(jitCookieReq(alice, "/ws/ssh"), cDirect, PermTerminal); acc2 == nil || acc2.GrantID != req.ID {
		t.Fatal("second use of grant failed")
	}
	var useCount int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='access.use' AND details LIKE ?`, fmt.Sprintf(`%%"grant_id":%d%%`, req.ID)).Scan(&useCount)
	if useCount != 1 {
		t.Fatalf("access.use count = %d, want 1 (first use per grant)", useCount)
	}

	// Deny path: pending request for a folder-protected connection.
	req2 := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cFolder, "reason": "folder access"})
	var denied accessRequest
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/deny", req2.ID), map[string]interface{}{"note": "not now"}, &denied); code != http.StatusOK || denied.Status != jitStatusDenied {
		t.Fatalf("deny: %d %+v", code, denied)
	}
	if _, err := jitAllows(alice.userID, cFolder, "terminal"); err == nil {
		t.Fatal("denied request allowed access")
	}
	// Cancel own pending request; another user cannot cancel it.
	req3 := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cTag, "reason": "tag access"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/cancel", req3.ID), nil, nil); code != http.StatusForbidden {
		t.Fatalf("other user cancelled request: %d", code)
	}
	if code := alice.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/cancel", req3.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("cancel own request: %d", code)
	}
	if _, err := jitAllows(alice.userID, cTag, "terminal"); err == nil {
		t.Fatal("cancelled request allowed access")
	}

	// No self-approval, also for an administrator.
	selfConn := jitTestConn(t, admin, "jit-self", "127.0.0.1", "", nil)
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(selfConn), "approvers": "admins"})
	selfReq := jitRequestAccess(t, admin, map[string]interface{}{"conn_id": selfConn, "reason": "self test"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", selfReq.ID), map[string]interface{}{}, nil); code != http.StatusForbidden {
		t.Fatalf("admin self-approved own request: %d", code)
	}
	if r, _ := loadAccessRequest(selfReq.ID); r.Status != jitStatusPending {
		t.Fatalf("self request status changed to %q", r.Status)
	}
	admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/cancel", selfReq.ID), nil, nil)

	// Approve and revoke need step-up when the policy is on.
	if _, err := setSetting("require_step_up", "1"); err != nil {
		t.Fatal(err)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	req4 := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cTag, "reason": "step-up test"})
	rec := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req4.ID), map[string]interface{}{}, nil)
	if rec != http.StatusForbidden {
		t.Fatalf("approve without step-up: %d", rec)
	}
	resp := admin.do("POST", fmt.Sprintf("/api/access/requests/%d/approve", req4.ID), strings.NewReader("{}"), "application/json")
	var stepBody map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&stepBody)
	resp.Body.Close()
	if stepBody["step_up"] != true {
		t.Fatalf("approve without step-up body: %+v", stepBody)
	}
	if r, _ := loadAccessRequest(req4.ID); r.Status != jitStatusPending {
		t.Fatalf("approve without step-up changed status to %q", r.Status)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req4.ID), map[string]interface{}{}, nil); code != http.StatusOK {
		t.Fatalf("approve with step-up: %d", code)
	}
	// Revoke also needs step-up.
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", req4.ID), map[string]interface{}{}, nil); code != http.StatusForbidden {
		t.Fatalf("revoke without step-up: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	var revoked accessRequest
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", req4.ID), map[string]interface{}{}, &revoked); code != http.StatusOK || revoked.Status != jitStatusRevoked {
		t.Fatalf("revoke with step-up: %d %+v", code, revoked)
	}
	if _, err := jitAllows(alice.userID, cTag, "terminal"); err == nil {
		t.Fatal("revoked grant still allowed")
	}
	if _, err := setSetting("require_step_up", "0"); err != nil {
		t.Fatal(err)
	}

	// Expiry: an approved grant past expires_at is refused and marked expired.
	db.Exec(`UPDATE access_requests SET expires_at=? WHERE id=?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), req.ID)
	if _, err := jitAllows(alice.userID, cDirect, "terminal"); err == nil {
		t.Fatal("expired grant still allowed")
	}
	if n := jitExpireDue(time.Now()); n < 1 {
		t.Fatalf("jitExpireDue expired %d grants, want at least 1", n)
	}
	if r, _ := loadAccessRequest(req.ID); r.Status != jitStatusExpired {
		t.Fatalf("expired grant status = %q", r.Status)
	}
	for _, act := range []string{"access.rule_set", "access.request", "access.approve", "access.deny", "access.cancel", "access.revoke", "access.expire", "access.use"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, act).Scan(&n)
		if n == 0 {
			t.Errorf("no audit entry %s", act)
		}
	}

	// Rule update and delete are audited; rules are deleted by id.
	var updated accessRule
	if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/access-rules/%d", rDirect.ID), map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(cDirect), "approvers": "operators", "max_minutes": 45, "default_minutes": 15, "applies_to_owner": true}, &updated); code != http.StatusOK || updated.MaxMinutes != 45 {
		t.Fatalf("update rule: %d %+v", code, updated)
	}
	if code := admin.jsonDo("DELETE", fmt.Sprintf("/api/admin/access-rules/%d", rFolder.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("delete rule: %d", code)
	}
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='access.rule_delete'`).Scan(&useCount)
	if useCount == 0 {
		t.Fatal("access.rule_delete not audited")
	}
	// Audit rows never contain secret-like keys.
	var bad int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'access.%' AND (details LIKE '%password%' OR details LIKE '%token%' OR details LIKE '%private_key%' OR details LIKE '%credential%')`).Scan(&bad)
	if bad > 0 {
		t.Fatal("access audit details contain forbidden keys")
	}
}

func TestV1447JitAppliesToOwnerAndOwnerFilter(t *testing.T) {
	keepJIT(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit-owner-admin", true)
	alice := newTestUser(t, srv, "jit-owner-alice", false)
	bob := newTestUser(t, srv, "jit-owner-bob", false)
	c := jitTestConn(t, alice, "jit-owner-conn", "127.0.0.1", "", nil)

	// applies_to_owner=0 keeps the owner's standing access but still protects other approvers? Test owner only.
	rule := jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(c), "approvers": "operators", "applies_to_owner": false})
	if rule.AppliesToOwner {
		t.Fatalf("applies_to_owner=false not stored: %+v", rule)
	}
	setSetting("jit_enabled", "1")
	if _, err := jitAllows(alice.userID, c, "terminal"); err != nil {
		t.Fatalf("owner with applies_to_owner=0 refused: %v", err)
	}
	// A rule with owner_id scoped to another owner does not cover alice's connection.
	db.Exec(`UPDATE access_rules SET applies_to_owner=1, owner_id=? WHERE id=?`, bob.userID, rule.ID)
	if _, err := jitAllows(alice.userID, c, "terminal"); err != nil {
		t.Fatalf("rule scoped to another owner gated alice: %v", err)
	}
	db.Exec(`UPDATE access_rules SET owner_id=0 WHERE id=?`, rule.ID)
	if _, err := jitAllows(alice.userID, c, "terminal"); err == nil {
		t.Fatal("owner with applies_to_owner=1 was not gated")
	}
	// Validation of tags and approvers.
	if code := admin.jsonDo("POST", "/api/admin/access-rules", map[string]interface{}{"scope_kind": "tag", "scope_value": "env:prod,other"}, nil); code != http.StatusBadRequest {
		t.Fatalf("multi-tag scope accepted: %d", code)
	}
}

func TestV1447JitExpiryClosesGrantSessionsOnly(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	sshAddr := startTestSSHServer(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit-exp-admin", true)
	alice := newTestUser(t, srv, "jit-exp-alice", false)
	cGrant := jitTestConn(t, alice, "jit-exp-grant", sshAddr, "", nil)
	cOther := jitTestConn(t, alice, "jit-exp-other", startTestSSHServer(t), "", nil)
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(cGrant), "approvers": "operators"})
	setSetting("jit_enabled", "1")
	req := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cGrant, "reason": "maintenance"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != http.StatusOK {
		t.Fatalf("approve: %d", code)
	}
	// Open one terminal under the grant and one unrelated terminal.
	tc := alice.openTerminal(cGrant)
	tc.waitFor("$ ")
	other := alice.openTerminal(cOther)
	other.waitFor("$ ")
	var grantSID, otherSID int64
	if err := db.QueryRow(`SELECT id FROM terminal_sessions WHERE conn_id=? AND grant_id=? AND status='active'`, cGrant, req.ID).Scan(&grantSID); err != nil {
		t.Fatalf("grant terminal session not tagged with grant_id: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM terminal_sessions WHERE conn_id=? AND grant_id=0 AND status='active'`, cOther).Scan(&otherSID); err != nil {
		t.Fatalf("unrelated terminal not active: %v", err)
	}
	_ = otherSID

	// Expiry closes only the terminal opened under the grant.
	db.Exec(`UPDATE access_requests SET expires_at=? WHERE id=?`, time.Now().Add(-time.Second).UTC().Format(time.RFC3339), req.ID)
	jitExpireDue(time.Now())
	select {
	case <-tc.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("grant terminal did not close on expiry")
	}
	waitUntil(t, "grant terminal session ended", func() bool {
		var status string
		db.QueryRow(`SELECT status FROM terminal_sessions WHERE id=?`, grantSID).Scan(&status)
		return status != "active" && status != "connecting" && status != ""
	})
	select {
	case <-other.closed:
		t.Fatal("unrelated terminal closed by grant expiry")
	case <-time.After(300 * time.Millisecond):
	}
	var active int
	db.QueryRow(`SELECT COUNT(*) FROM terminal_sessions WHERE conn_id=? AND status='active'`, cOther).Scan(&active)
	if active != 1 {
		t.Fatalf("unrelated terminal sessions active = %d, want 1", active)
	}
	// Audit entry names the ended session count.
	var details string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='access.expire' ORDER BY id DESC LIMIT 1`).Scan(&details)
	if !strings.Contains(details, `"terminals_ended":1`) {
		t.Fatalf("access.expire details: %s", details)
	}
	other.send("exit\r")
	select {
	case <-other.closed:
	case <-time.After(10 * time.Second):
		other.ws.Close()
	}

	// Revoke closes live sessions immediately.
	req2 := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": cGrant, "reason": "second"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req2.ID), map[string]interface{}{}, nil); code != http.StatusOK {
		t.Fatalf("approve 2: %d", code)
	}
	tc2 := alice.openTerminal(cGrant)
	tc2.waitFor("$ ")
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", req2.ID), map[string]interface{}{}, nil); code != http.StatusOK {
		t.Fatalf("revoke: %d", code)
	}
	select {
	case <-tc2.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("grant terminal did not close on revoke")
	}
}

func TestV1447JitBreakGlassAlertAndLockdown(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	bg := newTestUser(t, srv, "jit-bg-admin", true)
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, bg.userID)
	alice := newTestUser(t, srv, "jit-bg-alice", false)
	c := jitTestConn(t, bg, "jit-bg-conn", "127.0.0.1", "", nil)
	jitCreateRule(t, bg, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(c), "approvers": "operators"})
	var _ = alice
	setSetting("jit_enabled", "1")

	// Break-glass without a reason is refused.
	if _, code, msg := authorizeConnection(jitCookieReq(bg, "/ws/ssh"), c, PermTerminal); code != http.StatusForbidden || !strings.Contains(strings.ToLower(msg), "reason") {
		t.Fatalf("break-glass without reason: %d %q", code, msg)
	}
	var before int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='access.break_glass'`).Scan(&before)
	req := jitCookieReq(bg, "/ws/ssh")
	req.Header.Set("X-WRM-BreakGlass-Reason", "incident-42 investigation")
	acc, code, msg := authorizeConnection(req, c, PermTerminal)
	if acc == nil || code != 0 || acc.GrantID != 0 {
		t.Fatalf("break-glass with reason refused: %d %s", code, msg)
	}
	var after int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='access.break_glass' AND target='jit-bg-conn'`).Scan(&after)
	if after <= before {
		t.Fatal("access.break_glass not audited")
	}
	var details string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='access.break_glass' ORDER BY id DESC LIMIT 1`).Scan(&details)
	if !strings.Contains(details, "incident-42 investigation") {
		t.Fatalf("break-glass reason not in audit: %s", details)
	}
	// Break-glass raises a security alert and notifies administrators.
	waitUntil(t, "break-glass security alert", func() bool {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND target='access_break_glass' AND details LIKE '%jit-bg-conn%'`).Scan(&n)
		return n > 0
	})
	waitUntil(t, "break-glass notification", func() bool {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='security.alert'`, bg.userID).Scan(&n)
		return n > 0
	})
	// The same reason works on the query string (WebSocket path).
	reqQ := jitCookieReq(bg, "/ws/ssh?breakglass_reason=ws-reason")
	if a, code, msg := authorizeConnection(reqQ, c, PermTerminal); a == nil || code != 0 {
		t.Fatalf("break-glass query reason refused: %d %s", code, msg)
	}

	// Lockdown refuses new requests and approvals.
	user := newTestUser(t, srv, "jit-bg-user", false)
	c2 := jitTestConn(t, user, "jit-bg-user-conn", "127.0.0.1", "", nil)
	jitCreateRule(t, bg, map[string]interface{}{"scope_kind": "connection", "scope_value": strconvItoa(c2), "approvers": "operators"})
	pending := jitRequestAccess(t, user, map[string]interface{}{"conn_id": c2, "reason": "before lockdown"})
	t.Setenv("WRM_LOCKDOWN", "1")
	if code := bg.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": c, "reason": "during lockdown"}, nil); code != http.StatusForbidden {
		t.Fatalf("request during lockdown: %d", code)
	}
	if code := bg.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", pending.ID), map[string]interface{}{}, nil); code != http.StatusForbidden {
		t.Fatalf("approval during lockdown: %d", code)
	}
	if r, _ := loadAccessRequest(pending.ID); r.Status != jitStatusPending {
		t.Fatalf("request decided during lockdown: %s", r.Status)
	}
	t.Setenv("WRM_LOCKDOWN", "0")
	// After lockdown the request can still be decided.
	var approved accessRequest
	if code := bg.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", pending.ID), map[string]interface{}{}, &approved); code != http.StatusOK {
		t.Fatalf("approve after lockdown: %d", code)
	}
}

func TestV1447JitExpiringNotificationAndPosture(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit-post-admin", true)
	alice := newTestUser(t, srv, "jit-post-alice", false)
	prod := jitTestConn(t, alice, "jit-prod", "127.0.0.1", "env:prod", nil)
	prod2 := jitTestConn(t, alice, "jit-prod2", "127.0.0.1", "env:production", nil)
	t.Cleanup(func() { db.Exec(`DELETE FROM connections WHERE id IN (?,?)`, prod, prod2) })

	if _, err := setSetting("security_level", "business"); err != nil {
		t.Fatal(err)
	}
	preq := httptest.NewRequest("GET", "/api/admin/security", nil)
	preq.RemoteAddr = "127.0.0.1:5555"
	post := securityPosture(preq)
	checks := post["checks"].([]postureCheck)
	find := func(id string) postureCheck {
		for _, c := range checks {
			if c.ID == id {
				return c
			}
		}
		return postureCheck{}
	}
	jc := find("jit_production")
	if jc.Status != "warn" || jc.Count < 2 {
		t.Fatalf("jit_production posture before rules: %+v (want at least our 2 connections)", jc)
	}
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "tag", "scope_value": "env:prod", "approvers": "operators"})
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "tag", "scope_value": "env:production", "approvers": "operators"})
	preq = httptest.NewRequest("GET", "/api/admin/security", nil)
	preq.RemoteAddr = "127.0.0.1:5555"
	checks = securityPosture(preq)["checks"].([]postureCheck)
	for _, c := range checks {
		if c.ID == "jit_production" && (c.Status != "ok" || c.Count != 0) {
			t.Fatalf("jit_production posture after tag rules: %+v", c)
		}
	}
	// Home level does not show the production coverage check.
	setSetting("security_level", "home")
	preq = httptest.NewRequest("GET", "/api/admin/security", nil)
	preq.RemoteAddr = "127.0.0.1:5555"
	for _, c := range securityPosture(preq)["checks"].([]postureCheck) {
		if c.ID == "jit_production" {
			t.Fatal("jit_production posture shown at Home")
		}
	}
	_ = prod

	// 10-minute expiry warning is queued once (in-app event list).
	setSetting("jit_enabled", "1")
	req := jitRequestAccess(t, alice, map[string]interface{}{"conn_id": prod, "reason": "check warning"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != http.StatusOK {
		t.Fatalf("approve: %d", code)
	}
	soon := time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339)
	db.Exec(`UPDATE access_requests SET expires_at=?, expiring_notified=0 WHERE id=?`, soon, req.ID)
	if n := jitExpireDue(time.Now()); n != 0 {
		t.Fatalf("jitExpireDue expired %d grants too early", n)
	}
	var updates int
	db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='access.expiring'`, alice.userID).Scan(&updates)
	if updates != 1 {
		t.Fatalf("access.expiring notifications = %d, want 1", updates)
	}
	var notified int
	db.QueryRow(`SELECT expiring_notified FROM access_requests WHERE id=?`, req.ID).Scan(&notified)
	if notified != 1 {
		t.Fatal("expiring_notified not set")
	}
	jitExpireDue(time.Now())
	db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='access.expiring'`, alice.userID).Scan(&updates)
	if updates != 1 {
		t.Fatalf("access.expiring sent again: %d", updates)
	}
}

func strconvItoa(n int) string { return fmt.Sprintf("%d", n) }
