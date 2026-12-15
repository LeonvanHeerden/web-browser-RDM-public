package main

import (
	"fmt"
	"strings"
	"testing"
)

// An AI connection may include more than 50 servers; the limit is the policy
// ai_mcp_max_connections (default 1000).
func TestMCPMaxConnectionsPolicy(t *testing.T) {
	e := newMCPEnv(t)
	ids := []int{e.connID}
	for i := 1; i < 120; i++ {
		ids = append(ids, e.addConn(fmt.Sprintf("demo-web-%d", i)))
	}
	body := map[string]interface{}{"name": "many", "conn_ids": ids, "mode": "read_only", "scopes": []string{"read_logs"}}
	code, v := e.user.aiDo("POST", "/api/mcp/grants", body)
	if code != 200 {
		t.Fatalf("120 servers must be allowed by default: %d %v", code, v)
	}
	if n := len(asMap(asMap(v)["grant"])["connections"].([]interface{})); n != 120 {
		t.Fatalf("grant keeps %d servers, want 120", n)
	}
	t.Setenv("WRM_AI_MCP_MAX_CONNECTIONS", "100")
	code, v = e.user.aiDo("POST", "/api/mcp/grants", body)
	if code == 200 || !strings.Contains(fmt.Sprint(v), "at most 100 connections") {
		t.Fatalf("the policy must limit the servers: %d %v", code, v)
	}
}

// An MCP session WRM forgot (restart, long idle) continues under the same valid token, so AI
// apps keep their tools; an unknown id of the wrong shape or another token's live session
// is still refused.
func TestMCPResumeForgottenSession(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("read_only", []string{"read_logs"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.session
	mcpDropConns(func(*mcpConn) bool { return true }) // WRM restarted
	if names := strings.Join(c.toolNames(), ","); !strings.Contains(names, "list_connections") || c.session != sid {
		t.Fatalf("the forgotten session did not continue: %s", names)
	}
	if mcpAuditCount("mcp.resumed", "") == 0 {
		t.Error("the resumed session is not audited")
	}
	c.session = "short"
	if code, _, _ := c.post(map[string]interface{}{"jsonrpc": "2.0", "id": 9, "method": "tools/list"}); code != 404 {
		t.Fatalf("an invalid session id was accepted: %d", code)
	}
}
