package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
)

func a58StartTunnel(c *testClient, d tunnelDef, reason string) (int, string) {
	var res struct {
		Error string `json:"error"`
	}
	path := "/api/tunnels/" + ltKey(d) + "/start"
	if reason != "" {
		path += "?breakglass_reason=" + reason
	}
	code := c.jsonDo("POST", path, nil, &res)
	return code, res.Error
}

// Whoever loses the role or the team that allows tunnels loses the running ones; an always-on
// tunnel waits and starts again with the right.
func TestV1458TunnelAfterRoleLoss(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "a58-tr-admin", true)
	user := newTestUser(t, srv, "a58-tr-user", false)
	conn := user.addConnection("a58-tr", startTestSSHServer(t))
	var team struct {
		ID int `json:"id"`
	}
	if code := admin.jsonDo("POST", "/api/admin/teams", map[string]interface{}{"name": "a58 tunnel team"}, &team); code != 200 {
		t.Fatalf("team: %d", code)
	}
	role := func(name string) func() {
		return func() {
			if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/users/%d", user.userID), map[string]interface{}{"role": name}, nil); code != 200 {
				t.Fatalf("role %s: %d", name, code)
			}
		}
	}
	members := func(list ...map[string]interface{}) func() {
		return func() {
			if list == nil {
				list = []map[string]interface{}{}
			}
			if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/teams/%d", team.ID), map[string]interface{}{"members": list}, nil); code != 200 {
				t.Fatalf("members: %d", code)
			}
		}
	}
	for _, tc := range []struct {
		name, policy string
		give, take   func()
	}{
		{"role", "operators", role("operator"), role("user")},
		{"team", "teams:a58 tunnel team", members(map[string]interface{}{"user_id": user.userID}), members()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			liveSet(t, "tunnel_users", tc.policy)
			tc.give()
			manual := ltTunnels(t, user, conn, "manual", 1)[0]
			if code, msg := a58StartTunnel(user, manual, ""); code != 200 {
				t.Fatalf("start: %d %s", code, msg)
			}
			always := manual
			always.StartMode = "always"
			db.Exec(`UPDATE connection_tunnels SET start_mode='always' WHERE id=?`, manual.ID)
			tunnelMgr.get(ltKey(manual)).def.StartMode = "always"

			// The desktop of a person who may not use tunnels goes through a hidden one.
			c := ltConn(t, conn)
			desktop, err := tunnelMgr.startEphemeral("g-a58-"+tc.name, tunnelDef{ConnID: conn, UserID: user.userID, Name: "desktop", Kind: "local",
				BindHost: "127.0.0.1", TargetHost: "127.0.0.1", TargetPort: 9, StartMode: "manual"}, c, ownLive(user.userID, conn), "desktop", jitCookieReq(user, "/ws/guac"))
			if err != nil {
				t.Fatalf("desktop: %v", err)
			}
			defer tunnelMgr.stop(desktop.key, 0, "test")

			select { // what earlier changes asked for
			case <-recheckWanted:
			default:
			}
			// A database that does not answer takes nobody's right away.
			if _, err := db.Exec(`ALTER TABLE users RENAME TO a58_hidden`); err != nil {
				t.Fatal(err)
			}
			tunnelMgr.applyPolicy()
			if _, err := db.Exec(`ALTER TABLE a58_hidden RENAME TO users`); err != nil {
				t.Fatal(err)
			}
			if tunnelMgr.get(ltKey(always)) == nil {
				t.Fatal("the tunnel ended because the database could not be read")
			}

			tc.take()
			select {
			case <-recheckWanted:
			default:
				t.Error("the change does not wake the check")
			}
			liveRecheck()
			if tunnelMgr.get(ltKey(always)) != nil {
				t.Fatal("the tunnel runs without the right to tunnels")
			}
			if st, why := ltTunnelState(user, ltKey(always)); st != "waiting" || !strings.Contains(why, "limited to") {
				t.Errorf("the always-on tunnel: %s %q", st, why)
			}
			if tunnelMgr.get(desktop.key) == nil {
				t.Error("the way to a remote desktop was closed with the tunnels")
			}
			tc.give()
			liveRecheck()
			waitUntil(t, "the always-on tunnel to come back", func() bool { st, _ := ltTunnelState(user, ltKey(always)); return st == "up" })
			db.Exec(`DELETE FROM connection_tunnels WHERE conn_id=?`, conn)
			tunnelMgr.stopConn(conn, "test")
		})
	}
}

// A serial console ends with the right to the serial ports of the WRM server.
func TestV1458SerialConsoleAfterRoleLoss(t *testing.T) {
	srv := newTestServer(t)
	user := newTestUser(t, srv, "a58-serial", false)
	conn := user.addConnection("a58-serial", "ttyUSB9")
	liveSet(t, "serial_ports", "operators")
	setRole(t, user.userID, userRoleOperator)
	l := ownLive(user.userID, conn)
	l.policy = "serial_ports"
	if why, err := l.refused(); why != "" || err != nil {
		t.Fatalf("operator: %q %v", why, err)
	}
	setRole(t, user.userID, "user")
	if why, _ := l.refused(); !strings.Contains(why, "serial_ports") {
		t.Errorf("after the loss of the role: %q", why)
	}
}

// A tunnel that leads to a protected server needs the same access as a connection to it.
func TestV1458TunnelToProtectedServer(t *testing.T) {
	j := newJ54(t, "a58tun")
	jump := jitTestConn(t, j.user, "a58 tun jump", startTestSSHServer(t), "", nil)
	target := startTestSSHServer(t)
	_, port, _ := net.SplitHostPort(target)
	prod := jitTestConn(t, j.user, "a58 tun prod", target, "", nil)
	save := func(kind, host, port, mode string) tunnelDef {
		t.Helper()
		d := map[string]interface{}{"name": "x", "kind": kind, "start_mode": mode}
		if kind != "dynamic" {
			d["target_host"], d["target_port"] = host, atoiOr(port, 0)
		}
		if code := j.user.jsonDo("PUT", fmt.Sprintf("/api/connections/%d/tunnels", jump), []map[string]interface{}{d}, nil); code != 200 {
			t.Fatalf("save %s %s: %d", kind, host, code)
		}
		return loadTunnelDefs("conn_id=?", jump)[0]
	}
	t.Cleanup(func() { tunnelMgr.stopConn(jump, "test") })

	// The tunnel that ran before the rule ends with the next check.
	d := save("local", "localhost", port, "manual")
	if code, msg := a58StartTunnel(j.user, d, ""); code != 200 {
		t.Fatalf("before the rule: %d %s", code, msg)
	}
	j.rule("connection", itoa(prod), nil)
	liveRecheck()
	if tunnelMgr.get(ltKey(d)) != nil {
		t.Error("the tunnel outlived the new rule")
	}

	liveSet(t, "tunnel_remote_forward", "all")
	for _, tc := range []struct{ kind, host string }{{"local", "127.0.0.1"}, {"local", "localhost"}, {"local", "0.0.0.0"}, {"local", "::ffff:127.0.0.1"}, {"remote", "127.0.0.1"}} {
		if code, msg := a58StartTunnel(j.user, save(tc.kind, tc.host, port, "manual"), ""); code != http.StatusForbidden || !strings.Contains(msg, "Just-in-time access is required for a58 tun prod") {
			t.Errorf("%s tunnel to %s without access: %d %q", tc.kind, tc.host, code, msg)
		}
	}
	if code, msg := a58StartTunnel(j.user, save("local", "127.0.0.1", "9", "manual"), ""); code != 200 {
		t.Errorf("tunnel to another port: %d %s", code, msg)
	}
	if code, msg := a58StartTunnel(j.user, save("dynamic", "", "", "manual"), ""); code != 200 {
		t.Errorf("SOCKS tunnel: %d %s", code, msg)
	}

	// With a grant for the server it starts, and it ends with the grant.
	d = save("local", "127.0.0.1", port, "always")
	tunnelMgr.startOneAlways(d) // as at the start of WRM
	if st, why := ltTunnelState(j.user, ltKey(d)); st != "waiting" || !strings.Contains(why, "Just-in-time") {
		t.Errorf("always-on tunnel without access: %s %q", st, why)
	}
	grant := j.grant(prod)
	liveRecheck()
	waitUntil(t, "the tunnel to start with the grant", func() bool { st, _ := ltTunnelState(j.user, ltKey(d)); return st == "up" })
	if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", grant.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if tunnelMgr.get(ltKey(d)) != nil {
		t.Error("the tunnel outlived the grant")
	}
}

// The protected connection is the administrator's: a connection of one's own to the same server
// is what a person asks access for.
func TestV1458TunnelToServerOfAnotherOwner(t *testing.T) {
	j := newJ54(t, "a58tun2")
	jump := jitTestConn(t, j.user, "a58 tun2 jump", startTestSSHServer(t), "", nil)
	target := startTestSSHServer(t)
	_, port, _ := net.SplitHostPort(target)
	j.rule("connection", itoa(jitTestConn(t, j.admin, "a58 tun2 prod", target, "", nil)), nil)
	d := ltTunnels(t, j.user, jump, "manual", 1)[0]
	db.Exec(`UPDATE connection_tunnels SET target_port=? WHERE id=?`, atoiOr(port, 0), d.ID)
	if code, msg := a58StartTunnel(j.user, d, ""); code != http.StatusForbidden || !strings.Contains(msg, "Save the server as a connection") {
		t.Errorf("no connection to the server: %d %q", code, msg)
	}
	own := jitTestConn(t, j.user, "a58 tun2 own", target, "", nil)
	if code, msg := a58StartTunnel(j.user, d, ""); code != http.StatusForbidden || !strings.Contains(msg, "a58 tun2 own") {
		t.Errorf("own connection without access: %d %q", code, msg)
	}
	j.grant(own)
	if code, msg := a58StartTunnel(j.user, d, ""); code != 200 {
		t.Errorf("with access to the own connection: %d %s", code, msg)
	}

	// A break-glass administrator gives a reason, as for a connection.
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, j.admin.userID)
	jumpA := jitTestConn(t, j.admin, "a58 tun2 admin jump", startTestSSHServer(t), "", nil)
	da := ltTunnels(t, j.admin, jumpA, "manual", 1)[0]
	db.Exec(`UPDATE connection_tunnels SET target_port=? WHERE id=?`, atoiOr(port, 0), da.ID)
	if code, msg := a58StartTunnel(j.admin, da, ""); code != http.StatusForbidden || !strings.Contains(msg, "needs a reason") {
		t.Errorf("break-glass without a reason: %d %q", code, msg)
	}
	if code, msg := a58StartTunnel(j.admin, da, "outage"); code != 200 {
		t.Errorf("break-glass with a reason: %d %s", code, msg)
	}
	liveRecheck()
	if tunnelMgr.get(ltKey(da)) == nil || a58AuditOf("access.break_glass", jumpA) != 1 {
		t.Errorf("break-glass tunnel: runs=%v, entries=%d", tunnelMgr.get(ltKey(da)) != nil, a58AuditOf("access.break_glass", jumpA))
	}
}

func TestV1458ForwardTargets(t *testing.T) {
	ix := &jitIndex{conns: map[int]jitConnMeta{
		1: {ID: 1, Host: "Gate.Example.com", Protocol: "SSH"},
		2: {ID: 2, Host: "localhost:2222", Protocol: "SSH", JumpID: 1},
	}}
	for _, tc := range []struct {
		kind, host string
		conn       int
		want       string
	}{
		{"local", "Db.Example.com.", 1, "db.example.com:3389"},
		{"local", "localhost", 1, "gate.example.com:3389"},
		{"local", "", 1, "gate.example.com:3389"},
		{"local", "::", 1, "gate.example.com:3389"},
		{"local", "127.0.0.1", 2, "gate.example.com:3389"},
		{"local", "10.1", 1, "10.0.0.1:3389"},
		{"remote", "db.example.com", 1, "db.example.com:3389"},
	} {
		m, ok := ix.forwardTarget(tunnelDef{Kind: tc.kind, ConnID: tc.conn, TargetHost: tc.host, TargetPort: 3389})
		if got := ix.server(m); !ok || got != tc.want {
			t.Errorf("%s %q over %d: %q, want %q", tc.kind, tc.host, tc.conn, got, tc.want)
		}
	}
	if _, ok := ix.forwardTarget(tunnelDef{Kind: "dynamic", ConnID: 1}); ok {
		t.Error("a SOCKS tunnel has no known target")
	}
}
