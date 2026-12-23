package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func ltTunnelState(c *testClient, key string) (state, why string) {
	for _, v := range tunnelsForUser(c.userID) {
		if v.Key == key {
			return v.State, v.Error
		}
	}
	return "", ""
}

// TestV1454LifetimeMemberTunnel (A17): a share member starts, edits and stops the owner's
// tunnels when the share allows it, and the tunnel ends with the member's access.
func TestV1454LifetimeMemberTunnel(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-mt-admin", true)
	owner := newTestUser(t, srv, "lt-mt-owner", false)
	member := newTestUser(t, srv, "lt-mt-member", false)
	connID := owner.addConnection("lt-mt", startTestSSHServer(t))
	share := ltShare(t, owner, connID, "members", member)
	def := ltTunnels(t, owner, connID, "manual", 1)[0]
	key, base := ltKey(def), "/api/share-team/"+share.Token
	start := func() int { return member.jsonDo("POST", base+"/tunnels/"+key+"/start", nil, nil) }
	setShare := func(body map[string]interface{}) {
		t.Helper()
		if code := owner.jsonDo("PUT", fmt.Sprintf("/api/shares/%d", share.ID), body, nil); code != 200 {
			t.Fatalf("share: %d", code)
		}
	}

	if code := start(); code != 403 {
		t.Fatalf("started without allow_tunnels: %d", code)
	}
	setShare(map[string]interface{}{"allow_tunnels": true, "allow_tunnel_edit": true})
	if code := start(); code != 200 {
		t.Fatalf("member start: %d", code)
	}
	run := tunnelMgr.get(key)
	if run == nil || run.ownerID != owner.userID || run.startedByID != member.userID {
		t.Fatalf("run: %+v", run)
	}
	// The certificate of WRM's SSH CA names who started it.
	if a := run.conn.caActor; a == nil || a.UserID != member.userID || !a.tunnelsAllowed() {
		t.Errorf("certificate actor: %+v", a)
	}

	// An edit restarts it, still under the member's access.
	edit := []map[string]interface{}{{"id": def.ID, "name": "demo-edited", "kind": "local", "target_host": "127.0.0.1", "target_port": 10}}
	if code := member.jsonDo("PUT", fmt.Sprintf("%s/connections/%d/tunnels", base, connID), edit, nil); code != 200 {
		t.Fatalf("member edit: %d", code)
	}
	waitUntil(t, "the edited tunnel", func() bool {
		r := tunnelMgr.get(key)
		return r != nil && r != run && r.view().State == "up" && r.view().TargetPort == 10
	})

	// Every way to lose the access stops it; the tunnels of the owner stay.
	for _, tc := range []struct {
		name          string
		take, restore func()
	}{
		{"tunnels no longer allowed", func() { setShare(map[string]interface{}{"allow_tunnels": false, "allow_tunnel_edit": false}) },
			func() { setShare(map[string]interface{}{"allow_tunnels": true, "allow_tunnel_edit": true}) }},
		{"share paused", func() { setShare(map[string]interface{}{"active": false}) }, func() { setShare(map[string]interface{}{"active": true}) }},
		{"member removed", func() {
			if code := owner.jsonDo("DELETE", fmt.Sprintf("/api/shares/%d/members/%d", share.ID, member.userID), nil, nil); code != 200 {
				t.Fatalf("remove: %d", code)
			}
		}, func() {
			db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, member.userID, RoleOperator)
		}},
		{"member disabled", func() { ltDisable(t, admin, member.userID, true) }, func() {
			ltDisable(t, admin, member.userID, false)
			*member = *ltSignIn(t, member)
		}},
		{"owner disabled", func() { ltDisable(t, admin, owner.userID, true) }, func() {
			ltDisable(t, admin, owner.userID, false)
			*owner = *ltSignIn(t, owner)
		}},
	} {
		if tunnelMgr.get(key) == nil {
			if code := start(); code != 200 {
				t.Fatalf("before %q: start %d", tc.name, code)
			}
		}
		tc.take()
		if tunnelMgr.get(key) != nil {
			t.Errorf("%s: the member's tunnel still runs", tc.name)
		}
		tc.restore()
	}
	if code := owner.jsonDo("POST", "/api/tunnels/"+key+"/start", nil, nil); code != 200 {
		t.Fatalf("owner start: %d", code)
	}
	setShare(map[string]interface{}{"allow_tunnels": false})
	if tunnelMgr.get(key) == nil {
		t.Error("the owner's own tunnel stopped with the share")
	}
	tunnelMgr.stop(key, 0, "test")
	setShare(map[string]interface{}{"allow_tunnels": true})

	// Just-in-time access is the member's own, for starting and for editing.
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": fmt.Sprint(connID), "approvers": "operators"})
	setSetting("jit_enabled", "1")
	ltGrant(t, admin, owner, connID)
	if code := start(); code != 403 {
		t.Errorf("started without a grant of the member: %d", code)
	}
	if code := member.jsonDo("PUT", fmt.Sprintf("%s/connections/%d/tunnels", base, connID), edit, nil); code != 403 {
		t.Errorf("edited without a grant of the member: %d", code)
	}
	grant := ltGrant(t, admin, member, connID)
	if code := start(); code != 200 {
		t.Fatalf("start with a grant: %d", code)
	}
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", grant.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if tunnelMgr.get(key) != nil {
		t.Error("the member's tunnel outlived the member's grant")
	}
}

// TestV1454LifetimeAlwaysTunnelWaits (A19): start mode "always" is no way around just-in-time
// access. The tunnel waits, starts with the access and waits again after it.
func TestV1454LifetimeAlwaysTunnelWaits(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-always-admin", true)
	owner := newTestUser(t, srv, "lt-always-owner", false)
	connID := owner.addConnection("lt-always", startTestSSHServer(t))
	def := ltTunnels(t, owner, connID, "always", 1)[0]
	key := ltKey(def)
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": fmt.Sprint(connID), "approvers": "operators"})
	setSetting("jit_enabled", "1")
	t.Cleanup(func() { db.Exec(`DELETE FROM connection_tunnels WHERE conn_id=?`, connID); liveRecheck() })
	up := func() bool { s, _ := ltTunnelState(owner, key); return s == "up" }
	waiting := func(when string) {
		t.Helper()
		if s, why := ltTunnelState(owner, key); s != "waiting" || !strings.Contains(why, "Just-in-time") {
			t.Fatalf("%s: state %q (%s), want waiting", when, s, why)
		}
		if tunnelMgr.get(key) != nil {
			t.Fatalf("%s: the tunnel runs", when)
		}
	}

	tunnelMgr.startOneAlways(def) // as at the start of WRM
	waiting("start without a grant")
	// A SOCKS proxy over it is refused the same way.
	if _, err := tunnelMgr.start(key, def, ltConn(t, connID), owner.userID, "proxy", nil); err == nil || !strings.Contains(err.Error(), "Just-in-time") {
		t.Fatalf("started for a proxy: %v", err)
	}
	tunnelMgr.startOneAlways(def)
	liveRecheck()
	waiting("next round without a grant")

	grant := ltGrant(t, admin, owner, connID)
	liveRecheck()
	waitUntil(t, "the tunnel to start with the grant", up)
	if g := tunnelMgr.get(key).access.GrantID; g != grant.ID {
		t.Fatalf("grant of the tunnel: %d", g)
	}
	db.Exec(`UPDATE access_requests SET expires_at=? WHERE id=?`, time.Now().Add(-time.Second).UTC().Format(time.RFC3339), grant.ID)
	jitExpireDue(time.Now())
	waiting("after the grant")

	// The same for a disabled account.
	setSetting("jit_enabled", "0")
	liveRecheck()
	waitUntil(t, "the tunnel without the rule", up)
	ltDisable(t, admin, owner.userID, true)
	if s, _ := ltTunnelState(owner, key); s != "waiting" {
		t.Fatalf("disabled owner: state %q", s)
	}
	ltDisable(t, admin, owner.userID, false)
	liveRecheck()
	waitUntil(t, "the tunnel of the enabled owner", up)
}

func ltConn(t *testing.T, id int) Connection {
	t.Helper()
	c, err := loadConnection(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A tunnel that is stopped while it connects leaves neither a listener nor an SSH connection.
func TestV1454LifetimeTunnelStoppedWhileConnecting(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-connecting-admin", true)
	owner := newTestUser(t, srv, "lt-connecting-owner", false)
	g := newLTGate(t)
	connID := owner.addConnection("lt-connecting", g.addr)
	key := ltKey(ltTunnels(t, owner, connID, "manual", 1)[0])
	answer := make(chan int, 1)
	go func() {
		code, _ := ltTry(context.Background(), owner, "POST", "/api/tunnels/"+key+"/start")
		answer <- code
	}()
	g.wait(t)
	run := tunnelMgr.get(key)
	if run == nil {
		t.Fatal("a tunnel that connects is not registered")
	}
	ltDisable(t, admin, owner.userID, true)
	g.open()
	if code := <-answer; code == http.StatusOK {
		t.Error("the start answered 200 after the withdrawal")
	}
	if tunnelMgr.get(key) != nil {
		t.Error("the tunnel is registered")
	}
	if run.currentClient() != nil {
		t.Error("the tunnel kept its SSH connection")
	}
	if addr := run.view().Listen; addr != "" {
		if c, err := net.DialTimeout("tcp", addr, 5*time.Second); err == nil {
			c.Close()
			t.Error("the tunnel still listens")
		}
	}
}

// Tunnels that start with a terminal keep running for another terminal of the same connection,
// also when the sign-in that opened the first one ends.
func TestV1454LifetimeConnectTunnelFollowsTerminals(t *testing.T) {
	grace := tunnelConnectGrace
	tunnelConnectGrace = 0
	t.Cleanup(func() { tunnelConnectGrace = grace })
	srv := newTestServer(t)
	first := newTestUser(t, srv, "lt-connect", false)
	second := ltSignIn(t, first)
	connID := first.addConnection("lt-connect", startTestSSHServer(t))
	key := ltKey(ltTunnels(t, first, connID, "connect", 1)[0])
	a := first.openTerminal(connID)
	a.waitFor("$ ")
	waitUntil(t, "the tunnel", func() bool { s, _ := ltTunnelState(first, key); return s == "up" })
	b := second.openTerminal(connID)
	b.waitFor("$ ")
	if code := first.jsonDo("POST", "/api/auth/logout", nil, nil); code != 200 {
		t.Fatalf("sign out: %d", code)
	}
	ltEnded(t, "signed-out terminal", a)
	ltAlive(t, "other sign-in", b)
	if tunnelMgr.get(key) == nil {
		t.Error("the tunnel stopped although a terminal is open")
	}
	b.ws.Close()
	waitUntil(t, "the tunnel to stop with the last terminal", func() bool { return tunnelMgr.get(key) == nil })
}
