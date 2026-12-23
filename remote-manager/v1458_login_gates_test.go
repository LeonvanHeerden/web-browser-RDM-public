package main

import (
	"strings"
	"testing"
)

// a58AuditOf counts the entries of an action about a connection.
func a58AuditOf(action string, connID int) (n int) {
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND conn_id=?`, action, connID).Scan(&n)
	return n
}

// Looking at servers for a chain is a login that a person starts: it needs their access, and it
// leaves an entry.
func TestV1458ChainDiscoveryNeedsAccess(t *testing.T) {
	j := newJ54(t, "a58disc")
	locked := jitTestConn(t, j.user, "a58 disc locked", startTestSSHServer(t), "", nil)
	open := jitTestConn(t, j.user, "a58 disc open", startTestSSHServer(t), "", nil)
	j.rule("connection", itoa(locked), nil)
	look := func() map[int]chainServerFacts {
		t.Helper()
		var out struct {
			Servers []chainServerFacts `json:"servers"`
		}
		if code := j.user.jsonDo("POST", "/api/chains/discover", map[string]interface{}{"conn_ids": []int{locked, open}}, &out); code != 200 || len(out.Servers) != 2 {
			t.Fatalf("discover: %d %+v", code, out)
		}
		return map[int]chainServerFacts{out.Servers[0].ConnID: out.Servers[0], out.Servers[1].ConnID: out.Servers[1]}
	}
	const needs = "Just-in-time access is required"
	got := look()
	if !strings.Contains(got[locked].Error, needs) || strings.Contains(got[open].Error, needs) {
		t.Errorf("without access: %+v", got)
	}
	if n, m := a58AuditOf("chain.discover", locked), a58AuditOf("chain.discover", open); n != 0 || m != 1 {
		t.Errorf("audit entries: %d for the refused server, %d for the other one, want 0 and 1", n, m)
	}
	var draft map[string]interface{}
	if code := j.user.jsonDo("POST", "/api/chains/ai-draft", map[string]interface{}{"name": "a58 draft", "description": "demo", "conn_ids": []int{locked}}, &draft); code != 200 {
		t.Errorf("a draft without access: %d", code)
	}
	if n := a58AuditOf("chain.discover", locked); n != 0 {
		t.Error("the draft logged in to the protected server")
	}
	j.grant(locked)
	if got = look(); strings.Contains(got[locked].Error, needs) || a58AuditOf("chain.discover", locked) != 1 {
		t.Errorf("with access: %+v, %d entries", got[locked], a58AuditOf("chain.discover", locked))
	}
}

// Installing the SSH CA on a server and trying its login are logins of the administrator.
func TestV1458SSHCALoginsNeedAccess(t *testing.T) {
	j := newJ54(t, "a58ca")
	id := jitTestConn(t, j.admin, "a58 ca", "127.0.0.1:1", "", nil)
	j.rule("connection", itoa(id), nil)
	for _, path := range []string{"install", "test-login"} {
		var out struct{ Error string }
		if code := j.admin.jsonDo("POST", "/api/admin/ssh-ca/"+path, map[string]int{"conn_id": id}, &out); code != 403 || !strings.Contains(out.Error, "Just-in-time access is required") {
			t.Errorf("%s without access: %d %q", path, code, out.Error)
		}
	}
}
