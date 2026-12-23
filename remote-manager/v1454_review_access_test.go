package main

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// Second round of the access rules: which server a connection really reaches (BMC, other
// spellings, new names), whose access counts behind a WRM tunnel proxy, and grants that end.

// ra54Terminal opens a terminal and reports whether a shell answered; out is what the page showed.
func ra54Terminal(t *testing.T, c *testClient, connID int, extra string) (ok bool, out string) {
	t.Helper()
	tc := c.openTerminalQ(connID, extra)
	defer tc.ws.Close()
	deadline := time.After(20 * time.Second)
	for {
		tc.mu.Lock()
		b, _ := json.Marshal(tc.ctl)
		text := tc.out.String()
		tc.mu.Unlock()
		if strings.Contains(text, "$ ") {
			return true, text
		}
		select {
		case <-tc.closed:
			tc.mu.Lock()
			defer tc.mu.Unlock()
			b, _ = json.Marshal(tc.ctl)
			return false, tc.out.String() + string(b)
		case <-deadline:
			return false, "timeout: " + text + string(b)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// ra54TunnelProxy makes a WRM tunnel proxy over the connection.
func ra54TunnelProxy(t *testing.T, owner *testClient, connID int) int {
	t.Helper()
	in := []map[string]interface{}{{"name": "ra54-socks", "kind": "dynamic", "bind_port": 0, "start_mode": "manual"}}
	if code := owner.jsonDo("PUT", j54Path(connID)+"/tunnels", in, nil); code != 200 {
		t.Fatalf("tunnel: %d", code)
	}
	t.Cleanup(func() { tunnelMgr.stopConn(connID, "test finished") })
	var p proxyDef
	if code := owner.jsonDo("POST", "/api/proxies", map[string]interface{}{"name": "ra54-via" + itoa(connID), "kind": "wrm_tunnel", "tunnel_id": loadTunnelDefs("conn_id=?", connID)[0].ID}, &p); code != 200 {
		t.Fatalf("proxy: %d", code)
	}
	return p.ID
}

// ra54Alias makes a connection to a test server under a name WRM has not seen yet.
func ra54Alias(t *testing.T, u *testClient, addr string) int {
	t.Helper()
	_, port, _ := net.SplitHostPort(addr)
	forget := func() { db.Exec(`DELETE FROM known_hosts WHERE host LIKE ?`, "%localhost:"+port) }
	forget()
	t.Cleanup(forget)
	return jitTestConn(t, u, "ra54 alias", "localhost:"+port, "", nil)
}

// ra54Known opens the connection once, so that its host key is known.
func ra54Known(t *testing.T, connID int) {
	t.Helper()
	cl, err := dialSSH(ltConn(t, connID).background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cl.Close()
}

func TestV1454ReviewBMCBelongsToTheRoute(t *testing.T) {
	j := newJ54(t, "rabmc")
	addr := startTestSSHServer(t)
	host, portS, _ := net.SplitHostPort(addr)
	var port int
	fmt.Sscan(portS, &port)
	prod := jitTestConn(t, j.user, "ra54 prod", addr, "", nil)
	ra54Known(t, prod)
	j.rule("connection", itoa(prod), nil)
	withBMC := func(name, connHost string, bmc map[string]interface{}) int {
		bmc["username"], bmc["password"] = testSSHUser, testSSHPass
		var v connView
		if code := j.user.jsonDo("POST", "/api/connections", map[string]interface{}{"name": name, "host": connHost, "bmc": bmc}, &v); code > 201 {
			t.Fatalf("%s: %d", name, code)
		}
		return v.ID
	}
	harmless := withBMC("ra54 harmless", "10.77.0.11", map[string]interface{}{"type": "redfish", "host": host, "ssh_port": port})
	j.mustRefuse("a connection whose BMC console is the protected server", harmless)
	if ok, out := ra54Terminal(t, j.user, harmless, "&console=bmc"); ok {
		t.Errorf("BMC console: shell on the protected server without a grant: %q", out)
	}

	// under a name WRM has not seen: caught when the server shows its host key
	ra54Alias(t, j.user, addr)
	alias := withBMC("ra54 bmc alias", "10.77.0.12", map[string]interface{}{"type": "redfish", "host": "localhost", "ssh_port": port})
	if ok, out := ra54Terminal(t, j.user, alias, "&console=bmc"); ok || !strings.Contains(out, "Just-in-time access is required") {
		t.Errorf("BMC console under a new name: ok=%v %q", ok, out)
	}

	// a grant for the connection opens it, and the console with it
	j.grant(harmless)
	if ok, out := ra54Terminal(t, j.user, harmless, "&console=bmc"); !ok {
		t.Errorf("BMC console with a grant: %q", out)
	}

	// the BMC of a protected server, copied to another connection
	ipmi := withBMC("ra54 ipmi", j54Host(970), map[string]interface{}{"type": "ipmi", "host": "10.77.1.5"})
	redfish := withBMC("ra54 redfish", j54Host(971), map[string]interface{}{"type": "redfish", "host": "10.77.1.6"})
	copyIPMI := withBMC("ra54 ipmi copy", j54Host(972), map[string]interface{}{"type": "ipmi", "host": "10.77.1.5:0623"})
	copyRedfish := withBMC("ra54 redfish copy", j54Host(973), map[string]interface{}{"type": "redfish", "host": "https://10.77.1.6/"})
	j.mustAllow("before the rules", copyIPMI)
	j.rule("connection", itoa(ipmi), nil)
	j.rule("connection", itoa(redfish), nil)
	j.mustRefuse("IPMI of a protected server", copyIPMI)
	j.mustRefuse("Redfish of a protected server", copyRedfish)

	// taking the BMC away from the protected connection would free it
	if code := j.user.jsonDo("PUT", j54Path(ipmi), map[string]interface{}{"name": "ra54 ipmi", "host": j54Host(970), "bmc": map[string]interface{}{"type": "none"}}, nil); code != 403 {
		t.Errorf("remove the BMC of a protected connection: %d", code)
	}
	if code := j.user.jsonDo("PUT", j54Path(ipmi), map[string]interface{}{"name": "ra54 renamed", "host": j54Host(970)}, nil); code != 200 {
		t.Errorf("rename a protected connection with a BMC: %d", code)
	}
}

// Every login is checked when the server shows a new key, not only terminals.
func TestV1454ReviewNewNameIsCaughtEverywhere(t *testing.T) {
	j := newJ54(t, "ranew")
	h := startFakeHost(t, testSSHUser, testSSHPass)
	prod := jitTestConn(t, j.user, "ra54 prod", h.addr, "", nil)
	ra54Known(t, prod)
	j.rule("connection", itoa(prod), nil)

	var k sshKey
	if code := j.user.jsonDo("POST", "/api/keys", map[string]interface{}{"name": "ra54", "generate": map[string]interface{}{"type": "ed25519"}}, &k); code != 200 {
		t.Fatal(code)
	}
	alias := ra54Alias(t, j.user, h.addr)
	var deployed interface{}
	j.user.jsonDo("POST", fmt.Sprintf("/api/keys/%d/deploy", k.ID), map[string]interface{}{"conn_ids": []int{alias}}, &deployed)
	if ak := h.authorizedKeys(); len(ak) > 0 {
		t.Errorf("a key was installed on the protected server under a new name: %v", deployed)
	}

	// as the jump host of a web interface and of a file transfer over FTP
	web := j.user.addConnectionVia("ra54 web", "10.77.0.12:8080", ra54Alias(t, j.user, h.addr))
	db.Exec(`UPDATE connections SET protocol='HTTP' WHERE id=?`, web)
	var out map[string]interface{}
	if code := j.user.jsonDo("POST", j54Path(web)+"/open-web", nil, &out); code == 200 {
		t.Errorf("web interface behind the protected server under a new name: %v", out)
	}
	c := ltConn(t, j.user.addConnectionVia("ra54 ftp", "10.77.0.12:21", ra54Alias(t, j.user, h.addr)))
	c.Protocol = "FTP"
	if _, _, err := dialFTP(c); err == nil || !strings.Contains(err.Error(), "Just-in-time") {
		t.Errorf("FTP behind it: %v", err)
	}
	// a login nobody marked is refused; work that WRM does by itself is not
	c = ltConn(t, ra54Alias(t, j.user, h.addr))
	if cl, err := dialSSH(c, nil); err == nil || !strings.Contains(err.Error(), "Just-in-time") {
		if cl != nil {
			cl.Close()
		}
		t.Errorf("a login without an acting person: %v", err)
	}
	c = ltConn(t, ra54Alias(t, j.user, h.addr))
	cl, err := dialSSH(c.background(), nil)
	if err != nil {
		t.Fatalf("background work: %v", err)
	}
	cl.Close()
}

// A break-glass administrator who gave the reason gets in although the key is new.
func TestV1454ReviewBreakGlassNewKey(t *testing.T) {
	j := newJ54(t, "rabg")
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, j.admin.userID)
	addr := startTestSSHServer(t)
	alias := ra54Alias(t, j.admin, addr)
	j.rule("connection", itoa(alias), map[string]interface{}{"applies_to_owner": true})
	if ok, out := ra54Terminal(t, j.admin, alias, ""); ok || !strings.Contains(out, "needs a reason") {
		t.Errorf("without a reason: %v %q", ok, out)
	}
	if ok, out := ra54Terminal(t, j.admin, alias, "&breakglass_reason=outage"); !ok {
		t.Errorf("with a reason: %q", out)
	}
	// a server that only turns out to be protected now asks for the reason first
	other := ra54Alias(t, j.admin, addr)
	db.Exec(`UPDATE connections SET host=? WHERE id=?`, addr, alias)
	ra54Known(t, alias)
	if ok, out := ra54Terminal(t, j.admin, other, ""); ok || !strings.Contains(out, "Just-in-time access is required") {
		t.Errorf("new name, no reason given: %v %q", ok, out)
	}
}

func TestV1454ReviewAddressSpellings(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.5:22": "10.0.0.5:22", "10.0.0.5:022": "10.0.0.5:22", "[::ffff:10.0.0.5]:22": "10.0.0.5:22", "[::FFFF:a00:5]:22": "10.0.0.5:22",
		"10.5:22": "10.0.0.5:22", "0x0a.0.0.5:22": "10.0.0.5:22", "167772165:22": "10.0.0.5:22", "012.0.0.5:22": "10.0.0.5:22",
		"[2001:DB8:0:0::1]:22": "[2001:db8::1]:22", "Srv.Example.com.:22": "srv.example.com:22", "10.example.com:22": "10.example.com:22",
		"1.2.3.4.5:22": "1.2.3.4.5:22", "10.0.0.256:22": "10.0.0.256:22", "0b11.example:22": "0b11.example:22", "srv:https": "srv:443", "no-port": "no-port",
	} {
		if got := normalizeHostKeyHost(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{"user-5://RDP://[::ffff:10.0.0.5]:03389": "user-5://rdp://10.0.0.5:3389", "ftps://a.example.com:21": "ftps://a.example.com:21"} {
		if got := normalizeKnownHost(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}

	j := newJ54(t, "raspell")
	rdp := jitTestConn(t, j.user, "ra54 rdp", "10.66.0.5:3389", "", nil)
	db.Exec(`UPDATE connections SET protocol='RDP' WHERE id=?`, rdp)
	j.rule("connection", itoa(rdp), nil)
	for _, h := range []string{"10.66.0.5", "[::ffff:10.66.0.5]:3389", "10.66.0.5:03389", "10.66.5"} {
		var v connView
		if code := j.user.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "ra54 " + h, "protocol": "RDP", "host": h}, &v); code > 201 {
			continue // not accepted as an address at all
		}
		j.mustRefuse("RDP "+h, v.ID)
	}
}

// Host keys stored under another spelling before the update are still found.
func TestV1454ReviewOldHostKeyNames(t *testing.T) {
	addr := startTestSSHServer(t)
	_, port, _ := net.SplitHostPort(addr)
	u := newTestUser(t, newTestServer(t), "ra54-oldkeys", false)
	old := jitTestConn(t, u, "ra54 old", "127.0.0.1:0"+port, "", nil)
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, addr)
	db.Exec(`INSERT INTO known_hosts (host, key_type, fingerprint, public_key, first_seen, last_seen) VALUES (?,'ssh-ed25519','SHA256:ra54old','bm90IHRoZSBrZXk=','','')`, "127.0.0.1:0"+port)
	db.Exec(`INSERT INTO known_hosts (host, key_type, fingerprint, public_key, first_seen, last_seen) VALUES ('[::ffff:10.66.9.1]:22','ssh-ed25519','SHA256:odd','b2Rk','','')`)
	db.Exec(`INSERT INTO known_hosts (host, key_type, fingerprint, public_key, first_seen, last_seen) VALUES ('10.66.9.1:22','ssh-ed25519','SHA256:normal','bm9ybWFs','','')`)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM known_hosts WHERE host LIKE '%10.66.9.1%' OR host IN (?,?)`, addr, "127.0.0.1:0"+port)
	})
	initHostKeySchema()
	if k, ok := lookupHostKey("10.66.9.1:22"); !ok || k.Fingerprint != "SHA256:normal" {
		t.Errorf("two spellings: %+v", k)
	}
	if _, err := dialSSH(ltConn(t, old), nil); asHostKeyError(err) == nil || asHostKeyError(err).Expected != "SHA256:ra54old" {
		t.Errorf("the key stored under the old spelling is not used: %v", err)
	}
}

func TestV1454ReviewTunnelProxyAccess(t *testing.T) {
	j := newJ54(t, "rapx")
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, j.admin.userID)
	owner := newTestUser(t, j.user.srv, "ra54-px-owner", false)
	gw := owner.addConnection("ra54 gw", startTestSSHServer(t))
	target := owner.addConnection("ra54 target", startTestSSHServer(t))
	px := ra54TunnelProxy(t, owner, gw)
	setProxy(target, px)
	share := ltShare(t, owner, target, "members", j.user)
	j.rule("connection", itoa(target), map[string]interface{}{"applies_to_owner": true})
	j.rule("connection", itoa(gw), map[string]interface{}{"applies_to_owner": true})
	key := "t" + itoa(loadTunnelDefs("conn_id=?", gw)[0].ID)

	// background work is never gated
	cl, err := dialSSH(ltConn(t, target).background(), nil)
	if err != nil {
		t.Fatalf("background work behind the tunnel proxy: %v", err)
	}
	cl.Close()
	// ... but its tunnel is no way around the gate: straight to its port nobody was checked
	_, port, _ := net.SplitHostPort(tunnelMgr.get(key).view().Listen)
	var n int
	fmt.Sscan(port, &n)
	if o := tunnelMgr.localListenerOwner(n); o == owner.userID || o == 0 {
		t.Errorf("the owner may use the port of a tunnel that runs for background work (%d)", o)
	}
	// the owner without a grant is refused, whoever keeps the tunnel up
	if _, code, _ := authorizeConnection(jitCookieReq(owner, "/ws/ssh"), target, PermTerminal); code != 403 {
		t.Errorf("owner without a grant: %d", code)
	}
	tunnelMgr.stop(key, 0, "test")

	// the tunnel starts for a share member with a grant, although the owner has none
	g := j.grant(target)
	tc := j.user.openTerminalQ(target, "&share_token="+share.Token)
	ltAlive(t, "member with a grant", tc)
	if by := tunnelMgr.get(key).by(); by.UserID != j.user.userID {
		t.Errorf("the tunnel runs for %+v", by)
	}
	// somebody else joins; the tunnel outlives the first one's access
	ltGrant(t, j.admin, owner, target)
	own := owner.openTerminalQ(target, "")
	ltAlive(t, "owner with a grant", own)
	if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", g.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatal(code)
	}
	ltEnded(t, "member after the grant was revoked", tc)
	ltAlive(t, "the owner through the same tunnel", own)
	if run := tunnelMgr.get(key); run == nil || run.by().UserID != owner.userID {
		t.Errorf("the tunnel was not handed over: %v", run)
	}
	// a stopped owner takes the tunnel along
	ltDisable(t, j.admin, owner.userID, true)
	if tunnelMgr.get(key) != nil {
		t.Error("the tunnel of a disabled account still runs")
	}
	own.ws.Close()

	// a break-glass administrator with a reason
	bgw := j.admin.addConnection("ra54 bg gw", startTestSSHServer(t))
	behind := j.admin.addConnection("ra54 bg target", startTestSSHServer(t))
	setProxy(behind, ra54TunnelProxy(t, j.admin, bgw))
	j.rule("connection", itoa(bgw), map[string]interface{}{"applies_to_owner": true})
	if ok, out := ra54Terminal(t, j.admin, behind, "&breakglass_reason=outage"); !ok {
		t.Errorf("break-glass behind a tunnel proxy: %q", out)
	}
}

// A grant for one tag does not open a connection of another rule that gets the tag later.
func TestV1454ReviewScopeGrantAnswersItsOwnRule(t *testing.T) {
	j := newJ54(t, "ratag")
	prod := jitTestConn(t, j.user, "ra54 prod", j54Host(901), "env:ra54prod", nil)
	dev := jitTestConn(t, j.user, "ra54 dev", j54Host(902), "env:ra54dev", nil)
	j.rule("tag", "env:ra54prod", nil)
	j.rule("tag", "env:ra54dev", nil)
	req := jitRequestAccess(t, j.user, map[string]interface{}{"scope_kind": "tag", "scope_value": "env:ra54dev", "reason": "dev work"})
	if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	j.mustAllow("dev", dev)
	if code := j.user.jsonDo("PUT", j54Path(prod), map[string]interface{}{"name": "ra54 prod", "host": j54Host(901), "tags": []string{"env:ra54prod", "env:ra54dev"}}, nil); code != 200 {
		t.Fatalf("add the tag: %d", code)
	}
	j.mustRefuse("prod with a grant for dev", prod)
	j.grant(prod)
	j.mustAllow("prod with its own grant", prod)
}

// What the requester and the audit log read is the name, not the addresses.
func TestV1454ReviewApprovalNamesTheConnection(t *testing.T) {
	j := newJ54(t, "ratext")
	conn := jitTestConn(t, j.user, "ra54 database", j54Host(960), "", nil)
	j.rule("connection", itoa(conn), nil)
	req := j.grant(conn)
	var target, body string
	db.QueryRow(`SELECT target FROM audit_log WHERE action='access.approve' ORDER BY id DESC LIMIT 1`).Scan(&target)
	db.QueryRow(`SELECT body FROM user_events WHERE user_id=? AND event='access.decided' ORDER BY id DESC LIMIT 1`, j.user.userID).Scan(&body)
	if target != "ra54 database" || !strings.Contains(body, "ra54 database") {
		t.Errorf("audit target %q, message %q", target, body)
	}
	var servers string
	db.QueryRow(`SELECT target FROM access_requests WHERE id=?`, req.ID).Scan(&servers)
	if servers != j54Host(960) {
		t.Errorf("servers of the grant: %q", servers)
	}
}

// Tunnels with start mode "always" come back in every case, except after a stop by hand.
func TestV1454ReviewAlwaysTunnelComesBack(t *testing.T) {
	j := newJ54(t, "raalw")
	state := func(d tunnelDef) string { s, _ := ltTunnelState(j.user, ltKey(d)); return s }
	want := func(what string, d tunnelDef, s string) {
		t.Helper()
		waitUntil(t, what, func() bool { return state(d) == s })
	}
	expire := func(g accessRequest) {
		db.Exec(`UPDATE access_requests SET expires_at=? WHERE id=?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), g.ID)
		jitExpireDue(time.Now())
	}

	// a renewed grant: neither the tunnel nor a terminal ends with the first one
	conn := j.user.addConnection("ra54 renew", startTestSSHServer(t))
	j.rule("connection", itoa(conn), nil)
	a := j.grant(conn)
	d := ltTunnels(t, j.user, conn, "always", 1)[0]
	tunnelMgr.startAlways()
	want("tunnel under the first grant", d, "up")
	tc := j.user.openTerminal(conn)
	ltAlive(t, "terminal under the first grant", tc)
	b := j.grant(conn)
	run := tunnelMgr.get(ltKey(d))
	expire(a)
	ltAlive(t, "terminal under the second grant", tc)
	if tunnelMgr.get(ltKey(d)) != run {
		t.Error("the tunnel ended with a grant that was renewed")
	}
	expire(b)
	ltEnded(t, "terminal after the last grant", tc)
	want("without a grant", d, "waiting")

	// a member ran it
	owner := newTestUser(t, j.user.srv, "ra54-alw-owner", false)
	shared := owner.addConnection("ra54 shared", startTestSSHServer(t))
	sd := ltTunnels(t, owner, shared, "always", 1)[0]
	share := ltShare(t, owner, shared, "members", j.user)
	if code := owner.jsonDo("PUT", fmt.Sprintf("/api/shares/%d", share.ID), map[string]interface{}{"allow_tunnels": true}, nil); code != 200 {
		t.Fatal(code)
	}
	j.rule("connection", itoa(shared), nil)
	tunnelMgr.startAlways()
	ownerState := func() string { s, _ := ltTunnelState(owner, ltKey(sd)); return s }
	waitUntil(t, "the owner waits", func() bool { return ownerState() == "waiting" })
	g := j.grant(shared)
	if code := j.user.jsonDo("POST", "/api/share-team/"+share.Token+"/tunnels/"+ltKey(sd)+"/start", nil, nil); code != 200 {
		t.Fatalf("member start: %d", code)
	}
	expire(g)
	waitUntil(t, "the owner waits again", func() bool { return ownerState() == "waiting" })

	// an edit leads to a protected server
	prodAddr := startTestSSHServer(t)
	prod := j.user.addConnection("ra54 prod", prodAddr)
	free := j.user.addConnection("ra54 free", startTestSSHServer(t))
	j.rule("connection", itoa(prod), nil)
	fd := ltTunnels(t, j.user, free, "always", 1)[0]
	tunnelMgr.startAlways()
	want("before the edit", fd, "up")
	if code := j.user.jsonDo("PUT", j54Path(free), map[string]interface{}{"name": "ra54 free", "host": prodAddr, "protocol": "SSH", "username": testSSHUser, "password": testSSHPass, "auth_method": "PASSWORD"}, nil); code != 200 {
		t.Fatal(code)
	}
	want("after the edit", fd, "waiting")
	j.grant(prod)
	liveRecheck()
	want("with a grant", fd, "up")

	// stopped by hand stays stopped
	if code := j.user.jsonDo("POST", "/api/tunnels/"+ltKey(fd)+"/stop", nil, nil); code != 200 {
		t.Fatal(code)
	}
	liveRecheck()
	if s := state(fd); s != "stopped" {
		t.Errorf("stopped by hand: %s", s)
	}
}

// The rules are read once per recheck and once per import, not once per live thing or row.
func TestV1454ReviewRulesAreReadOnce(t *testing.T) {
	j := newJ54(t, "raonce")
	const n = 1500
	im := func() *importer {
		im := newImporter(j.user.userID)
		im.update = true
		for i := range n {
			im.items = append(im.items, &importItem{c: Connection{Name: fmt.Sprintf("ra54 inv %d", i), Protocol: "SSH", Host: fmt.Sprintf("ra54-%d.example.com:22", i), Username: "x", AuthMethod: "PASSWORD"}, extID: fmt.Sprintf("ra54:%d", i)})
		}
		return im
	}
	if err := im().commit(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM connections WHERE name LIKE 'ra54 inv %'`) })
	refresh := func() (time.Duration, *importer) {
		x := im()
		start := time.Now()
		if err := x.commit(); err != nil || x.res.Updated == 0 {
			t.Fatalf("refresh: %v %+v", err, x.res)
		}
		return time.Since(start), x
	}
	plain, _ := refresh()
	var conn int
	db.QueryRow(`SELECT id FROM connections WHERE name='ra54 inv 5'`).Scan(&conn)
	j.rule("connection", itoa(jitTestConn(t, j.user, "ra54 elsewhere", j54Host(950), "", nil)), nil)
	// Measured against one reading, so that the machine does not matter: 1500 of them would be
	// far above the limit.
	start := time.Now()
	for range 5 {
		if _, err := jitAllows(j.user.userID, conn, "test"); err != nil {
			t.Fatal(err)
		}
	}
	one := time.Since(start) / 5
	if took, _ := refresh(); took > plain*3+one*200 {
		t.Errorf("refresh of %d connections: %v, without a rule %v, one check %v", n, took, plain, one)
	}
	for i := range 300 {
		ts := &termSession{ID: fmt.Sprintf("ra54perf%d", i), UserID: j.user.userID, ConnID: conn, access: ownLive(j.user.userID, conn), kill: func(string) { t.Error("ended") }}
		registerTerminal(ts)
		defer unregisterTerminal(ts.ID)
	}
	start = time.Now()
	liveRecheck()
	if took := time.Since(start); took > one*100+time.Second {
		t.Errorf("recheck of 300 terminals: %v, one check %v", took, one)
	}

	// the import still guards every single change
	j.rule("connection", itoa(conn), nil)
	x := im()
	x.items[5].c.Host = "ra54-elsewhere.example.com:22"
	if err := x.commit(); err != nil || x.res.Updated != n-1 {
		t.Errorf("address of a protected connection: %v, %d updated, %v", err, x.res.Updated, x.res.Skipped)
	}
	j.grant(conn)
	x = im()
	x.items[5].c.Host = "ra54-elsewhere.example.com:22"
	if err := x.commit(); err != nil || x.res.Updated != n {
		t.Errorf("with a grant: %v, %d updated", err, x.res.Updated)
	}
}

// The credential of a connection that is not saved counts like that of a saved one.
func TestV1454ReviewCredentialOwnerOfUnsaved(t *testing.T) {
	j := newJ54(t, "racred")
	boss := newTestUser(t, j.user.srv, "ra54-cred-boss", false)
	prod := jitTestConn(t, boss, "ra54 boss prod", j54Host(980), "env:ra54boss", nil)
	j.rule("tag", "env:ra54boss", nil)
	var cr credential
	if code := boss.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "ra54 login", "username": "x", "password": "y", "hosts": "*.example.com"}, &cr); code != 200 {
		t.Fatal(code)
	}
	ix, err := loadJITIndex()
	if err != nil {
		t.Fatal(err)
	}
	c := Connection{UserID: j.user.userID, Protocol: "SSH", Host: j54Host(980)}
	if needs := ix.needs(j.user.userID, ix.meta(c)); len(needs) != 0 {
		t.Errorf("own login: %v", needs)
	}
	c.AuthMethod, c.CredentialID = "CREDENTIAL", &cr.ID
	if needs := ix.needs(j.user.userID, ix.meta(c)); len(needs) != 1 || needs[0].conn.ID != prod {
		t.Errorf("login of the credential's owner: %v", needs)
	}
}
