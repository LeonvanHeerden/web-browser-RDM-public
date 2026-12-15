package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// v14.20.0: destructive approvals stay in WRM's UI, host calls hash their complete input,
// automatic-mode limits and storage policies are server-side, and kept approvals die with
// a revocation/kill.
func TestAIPlanNeedsHumanAndHostKey(t *testing.T) {
	cases := []struct {
		name string
		pl   *aiPlanned
		want bool
	}{
		{"destructive", &aiPlanned{Act: aiAction{Kind: "command", Command: "rm -rf /"}, Rule: "rm_root"}, true},
		{"ordinary", &aiPlanned{Act: aiAction{Kind: "command", Command: "touch ~/x"}, Rule: "ask"}, false},
		{"full access destructive", &aiPlanned{Act: aiAction{Kind: "command", Command: "rm -rf /"}, Rule: "full_access", BaseRule: "rm_root"}, true},
		{"full access admin pattern", &aiPlanned{Act: aiAction{Kind: "command", Command: "touch ~/blocked-ok"}, Rule: "full_access", BaseRule: "admin_pattern"}, false},
		{"sensitive read", &aiPlanned{Act: aiAction{Kind: "read", Path: "/etc/shadow"}, Rule: "sensitive_read"}, false},
		{"host change", &aiPlanned{Host: &aiToolInput{Instance: "one"}, Rule: "addons.manage"}, true},
	}
	for _, c := range cases {
		if got := aiPlanNeedsHuman(c.pl); got != c.want {
			t.Errorf("%s: aiPlanNeedsHuman = %v, want %v", c.name, got, c.want)
		}
	}

	a := &aiPlanned{Host: &aiToolInput{Instance: "one", Params: map[string]interface{}{"id": "1"}, Body: json.RawMessage(`{"force":false}`), Reason: "first"}}
	b := &aiPlanned{Host: &aiToolInput{Instance: "one", Params: map[string]interface{}{"id": "1"}, Body: json.RawMessage(`{"force":true}`), Reason: "first"}}
	c := &aiPlanned{Host: &aiToolInput{Instance: "two", Params: map[string]interface{}{"id": "1"}, Body: json.RawMessage(`{"force":false}`), Reason: "first"}}
	sameReason := &aiPlanned{Host: &aiToolInput{Instance: "one", Params: map[string]interface{}{"id": "1"}, Body: json.RawMessage(`{"force":false}`), Reason: "other"}}
	ka := aiApprovalKey("addon_x_restart", a)
	if ka == aiApprovalKey("addon_x_restart", b) || ka == aiApprovalKey("addon_x_restart", c) {
		t.Fatal("the host approval key does not include the body/instance")
	}
	if ka != aiApprovalKey("addon_x_restart", sameReason) {
		t.Fatal("the human reason changed the approval key")
	}
}

func TestMCPElicitationCannotApproveDestructive(t *testing.T) {
	newTestServer(t) // database for usernameOf/audit in resolveVia
	s := &aiSession{UserID: 1, Transport: "mcp", pending: map[string]*aiApproval{}}
	destructive := &aiApproval{ID: "a1", pl: &aiPlanned{Act: aiAction{Kind: "command", Command: "rm -rf /"}, Rule: "rm_root"}, ch: make(chan aiApprovalResult, 1)}
	s.pending[destructive.ID] = destructive
	if err := s.resolveVia(destructive.ID, 1, true, nil, nil, "", "mcp"); err == nil {
		t.Fatal("an MCP elicitation approved a destructive rule")
	}
	if s.pending[destructive.ID] == nil {
		t.Fatal("the destructive approval was removed by the refused elicitation")
	}

	ordinary := &aiApproval{ID: "a2", pl: &aiPlanned{Act: aiAction{Kind: "command", Command: "touch ~/x"}, Rule: "ask"}, ch: make(chan aiApprovalResult, 1)}
	s.pending[ordinary.ID] = ordinary
	if err := s.resolveVia(ordinary.ID, 1, true, nil, nil, "", "mcp"); err != nil {
		t.Fatalf("an ordinary MCP approval: %v", err)
	}
	if r := <-ordinary.ch; !r.Approved || r.Outcome != "approved" {
		t.Fatalf("ordinary decision: %+v", r)
	}
}

func TestKeptLaterLifecycle(t *testing.T) {
	mcp := &aiSession{Transport: "mcp", UserID: 2, TokenID: 7}
	if !aiSessionKeepsLater(mcp, 2, "closed by the MCP client") || !aiSessionKeepsLater(mcp, 0, "idle for more than 1h0m0s") {
		t.Fatal("normal MCP close/idle must keep later approvals")
	}
	for _, c := range []struct {
		s      *aiSession
		by     int
		reason string
	}{
		{mcp, 0, "the AI connection was revoked"},
		{mcp, 0, "the AI assistant is stopped by the administrator (kill switch)"},
		{mcp, 2, "AI connection permissions changed; reopen the session"},
		{mcp, 3, "killed by an administrator"},
		{&aiSession{Transport: "panel", UserID: 2}, 2, "closed by the MCP client"},
	} {
		if aiSessionKeepsLater(c.s, c.by, c.reason) {
			t.Errorf("%q (by %d) kept a later approval", c.reason, c.by)
		}
	}
	if aiLaterKey(3, 2, 1, "ask\x00p1", "k") == aiLaterKey(4, 2, 1, "ask\x00p1", "k") ||
		aiLaterKey(3, 2, 1, "ask\x00p1", "k") == aiLaterKey(3, 2, 1, "ask\x00p2", "k") {
		t.Fatal("stored later approval keys ignore the AI connection or its policy")
	}
}

func TestMCPChainConnectionsAllowed(t *testing.T) {
	def := chainDef{Nodes: []chainNode{{ID: "a", Kind: "server", ConnID: 5}, {ID: "b", Kind: "server", ConnID: 6}, {ID: "e", Kind: "external"}}}
	if bad, ok := mcpChainConnectionsAllowed(def, []int{5}); ok || bad != 6 {
		t.Fatalf("outside connection: %d %v", bad, ok)
	}
	if _, ok := mcpChainConnectionsAllowed(def, []int{5, 6}); !ok {
		t.Fatal("both granted connections were refused")
	}
}

func TestMCPAutoLimitsServerComputed(t *testing.T) {
	e := newMCPEnv(t)
	before := time.Now()
	auto := map[string]interface{}{
		"allow": []string{"*"}, "minutes": 30, "max_actions": 3,
		"used": -100000, "until": time.Now().Add(1000 * time.Hour).Format(time.RFC3339),
	}
	_, gid := e.pat("auto", []string{"read_logs", "run_with_approval"}, map[string]interface{}{"confirm_auto": true, "auto": auto})
	g, err := loadGrant(gid)
	if err != nil || g.Auto == nil {
		t.Fatalf("grant: %v %+v", err, g)
	}
	if g.Auto.Used != 0 || g.Auto.MaxActions != 3 {
		t.Fatalf("counters from the request were kept: %+v", g.Auto)
	}
	if g.Auto.Until.Before(before.Add(29*time.Minute)) || g.Auto.Until.After(time.Now().Add(31*time.Minute)) {
		t.Fatalf("window not computed by the server: %v", g.Auto.Until)
	}
}

func TestMCPDefaultScopesReadOnly(t *testing.T) {
	if mcpDefaultScopes != "read_logs,run_readonly" {
		t.Fatalf("default MCP scopes: %q", mcpDefaultScopes)
	}
	if oneOf("run_with_approval", splitPatterns(mcpDefaultScopes)...) || oneOf("addons.manage", splitPatterns(mcpDefaultScopes)...) {
		t.Fatal("write/addon scopes are in the default MCP scopes")
	}
	spec, ok := settingSpecFor("ai_mcp_elicitation")
	if !ok || spec.Default != "0" {
		t.Fatalf("MCP elicitation default: %+v %v", spec, ok)
	}
}

func TestMCPStoragePolicyServerBudget(t *testing.T) {
	newTestServer(t)
	raw, _ := json.Marshal(&aiAutoLimits{Allow: []string{"storage_write backups *"}, Minutes: 30, MaxActions: 1, Until: time.Now().Add(time.Hour)})
	res, err := db.Exec(`INSERT INTO mcp_tokens (user_id, name, mode, auto_limits, expires_at) VALUES (0,?,?,?,?)`,
		"storage-policy-test", aiModeAuto, string(raw), time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	defer db.Exec(`DELETE FROM mcp_tokens WHERE id=?`, id)
	g := &mcpGrant{ID: id, UserID: 0, Mode: aiModeAuto, ExpiresAt: time.Now().Add(time.Hour)}
	if err := mcpStoragePolicyAllow(g, "storage_write", "other", "a.json"); err == nil {
		t.Fatal("a storage write outside the allow list passed")
	}
	if err := mcpStoragePolicyAllow(g, "storage_write", "backups", "a.json"); err != nil {
		t.Fatalf("allowed storage write: %v", err)
	}
	var stored string
	db.QueryRow(`SELECT auto_limits FROM mcp_tokens WHERE id=?`, id).Scan(&stored)
	var got aiAutoLimits
	if json.Unmarshal([]byte(stored), &got) != nil || got.Used != 1 {
		t.Fatalf("storage action was not counted in the connection budget: %q", stored)
	}
	if err := mcpStoragePolicyAllow(g, "storage_write", "backups", "b.json"); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("the storage action budget was not enforced: %v", err)
	}
}

func TestMCPTokenStepUpAndPasswordReset(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("read_only", []string{"read_logs"}, nil)
	t.Setenv("WRM_REQUIRE_STEP_UP", "1")
	// A fresh sign-in counts as one step-up; clear it to simulate a session outside the window.
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, e.user.userID)
	code, v := e.user.aiDo("POST", "/api/mcp/grants", map[string]interface{}{
		"name": "stolen", "conn_ids": []int{e.connID}, "mode": "read_only", "scopes": []string{"read_logs"}})
	if code != 403 || asMap(v)["step_up"] != true {
		t.Fatalf("a PAT was created without step-up: %d %v", code, v)
	}
	t.Setenv("WRM_REQUIRE_STEP_UP", "0")
	uname := usernameOf(e.user.userID)
	code, v = e.user.aiDo("POST", "/api/auth/password", map[string]string{
		"current_password": "pw-" + uname + "-123456", "new_password": "changed-password-123456"})
	if code != 200 {
		t.Fatalf("password change: %d %v", code, v)
	}
	if _, why := mcpLookupBearer(tok); why == "" {
		t.Fatal("an MCP token survived the password change")
	}
}
