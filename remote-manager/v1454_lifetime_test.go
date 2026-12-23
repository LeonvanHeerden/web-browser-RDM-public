package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// v14.54.0: when access is withdrawn, everything that this access opened ends (live_access.go).

// ltSignIn is another browser of the same account, with a sign-in session of its own.
func ltSignIn(t *testing.T, c *testClient) *testClient {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), c.userID, ""); err != nil {
		t.Fatal(err)
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName {
			return &testClient{t: t, srv: c.srv, cookie: ck, userID: c.userID}
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func ltSessionID(t *testing.T, c *testClient) int {
	t.Helper()
	s, err := lookupSession(jitCookieReq(c, "/"))
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// ltShare shares a connection; the members are operators.
func ltShare(t *testing.T, owner *testClient, connID int, mode string, members ...*testClient) ShareLink {
	t.Helper()
	share := mustShare(t, owner.userID, mode, RoleOperator, "")
	db.Exec(`INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, share.ID, connID)
	for _, m := range members {
		db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, m.userID, RoleOperator)
	}
	return share
}

// ltEnded waits until WRM closed the terminal.
func ltEnded(t *testing.T, what string, tc *termConn) {
	t.Helper()
	select {
	case <-tc.closed:
	case <-time.After(10 * time.Second):
		t.Errorf("%s: the terminal is still open", what)
	}
}

// ltAlive proves that the terminal still works.
func ltAlive(t *testing.T, what string, tc *termConn) {
	t.Helper()
	word := "alive-" + randomToken(4)
	tc.send(word + "\r")
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		tc.mu.Lock()
		ok := strings.Contains(tc.out.String(), "you typed: "+word)
		tc.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-tc.closed:
			t.Errorf("%s: a terminal that should stay was closed", what)
			return
		default:
		}
	}
	t.Errorf("%s: a terminal that should stay does not answer", what)
}

// ltServer is a WRM server that knows when its file requests are done, also those whose browser
// left or was cut off.
func ltServer(t *testing.T) (srv *httptest.Server, fileRequestsDone func()) {
	t.Helper()
	var running sync.WaitGroup
	router := newRouter()
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/remote/") {
			running.Add(1)
			defer running.Done()
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, running.Wait
}

// ltGate is an SSH server whose connections stay in the middle of the login until open is called.
type ltGate struct {
	addr    string
	reached chan struct{} // one value per connection that waits
	gate    chan struct{}
}

func newLTGate(t *testing.T) *ltGate {
	t.Helper()
	target := startTestSSHServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	g := &ltGate{addr: ln.Addr().String(), reached: make(chan struct{}, 16), gate: make(chan struct{})}
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(g.addr))
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				g.reached <- struct{}{}
				<-g.gate
				up, err := net.Dial("tcp", target)
				if err != nil {
					c.Close()
					return
				}
				testPipe(c, up)
			}()
		}
	}()
	return g
}

func (g *ltGate) open() { close(g.gate) }

func (g *ltGate) wait(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(15 * time.Second):
		t.Fatal("no login reached the server")
	}
}

// ltTry is do without t.Fatal, for requests that WRM may cut.
func ltTry(ctx context.Context, c *testClient, method, path string) (int, error) {
	req, _ := http.NewRequestWithContext(ctx, method, c.srv.URL+path, nil)
	req.AddCookie(c.cookie)
	req.Header.Set("Origin", c.srv.URL)
	req.Header.Set("X-WRM-Request", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, err
}

func ltGrant(t *testing.T, admin, user *testClient, connID int) accessRequest {
	t.Helper()
	req := jitRequestAccess(t, user, map[string]interface{}{"conn_id": connID, "reason": "maintenance"})
	if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	return req
}

func ltDisable(t *testing.T, admin *testClient, userID int, disabled bool) {
	t.Helper()
	if code := admin.jsonDo("PUT", "/api/admin/users/"+strconv.Itoa(userID), map[string]interface{}{"disabled": disabled}, nil); code != 200 {
		t.Fatalf("disabled=%v: %d", disabled, code)
	}
}

func ltTunnels(t *testing.T, c *testClient, connID int, mode string, n int) []tunnelDef {
	t.Helper()
	in := []map[string]interface{}{}
	for i := 0; i < n; i++ {
		in = append(in, map[string]interface{}{"name": fmt.Sprintf("demo-%d", i), "kind": "local", "bind_port": 0, "target_host": "127.0.0.1", "target_port": 9, "start_mode": mode})
	}
	var defs []tunnelDef
	if code := c.jsonDo("PUT", fmt.Sprintf("/api/connections/%d/tunnels", connID), in, &defs); code != 200 || len(defs) != n {
		t.Fatalf("save tunnels: %d %v", code, defs)
	}
	t.Cleanup(func() { tunnelMgr.stopConn(connID, "test finished") })
	return loadTunnelDefs("conn_id=?", connID)
}

func ltKey(d tunnelDef) string { return "t" + strconv.Itoa(d.ID) }

// TestV1454LifetimeSignInEndsWhatItOpened (A8): on every path that ends a sign-in session, its
// terminals and tunnels end with it; those of a session that stays, stay.
func TestV1454LifetimeSignInEndsWhatItOpened(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-signin-admin", true)
	sshAddr := startTestSSHServer(t)

	want := func(c *testClient, method, path string, body interface{}, code int) {
		t.Helper()
		if got := c.jsonDo(method, path, body, nil); got != code {
			t.Fatalf("%s %s: %d, want %d", method, path, got, code)
		}
	}
	userPath := func(c *testClient, action string) string {
		return fmt.Sprintf("/api/admin/users/%d/%s", c.userID, action)
	}
	for i, tc := range []struct {
		name  string
		keeps bool // the session "kept" survives
		end   func(name string, kept, gone *testClient)
	}{
		{"own password change", true, func(name string, kept, gone *testClient) {
			want(kept, "POST", "/api/auth/password", map[string]string{"current_password": "pw-" + name + "-123456", "new_password": "New-demo-Pass-42!"}, 200)
		}},
		{"sign out everywhere else", true, func(_ string, kept, gone *testClient) {
			want(kept, "DELETE", "/api/auth/sessions", nil, 200)
		}},
		{"one session signed out", true, func(_ string, kept, gone *testClient) {
			want(kept, "DELETE", "/api/auth/sessions/"+strconv.Itoa(ltSessionID(t, gone)), nil, 200)
		}},
		{"sign-out", true, func(_ string, kept, gone *testClient) {
			want(gone, "POST", "/api/auth/logout", nil, 200)
		}},
		{"too many wrong unlocks", true, func(_ string, kept, gone *testClient) {
			old := getSetting("screen_lock_max_failures")
			setSetting("screen_lock_max_failures", "1")
			defer setSetting("screen_lock_max_failures", old)
			want(gone, "POST", "/api/auth/lock", map[string]string{}, 200)
			want(gone, "POST", "/api/auth/lock/verify", map[string]string{"password": "wrong"}, 401)
		}},
		{"expired sign-in", true, func(_ string, kept, gone *testClient) {
			db.Exec(`UPDATE auth_sessions SET expires_at=? WHERE id=?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), ltSessionID(t, gone))
			liveRecheck()
		}},
		{"password reset by an administrator", false, func(_ string, kept, gone *testClient) {
			want(admin, "POST", userPath(kept, "reset-password"), map[string]string{"password": "New-demo-Pass-42!"}, 200)
		}},
		{"2FA reset by an administrator", false, func(_ string, kept, gone *testClient) {
			want(admin, "POST", userPath(kept, "reset-2fa"), nil, 200)
		}},
		{"signed out by an administrator", false, func(_ string, kept, gone *testClient) {
			want(admin, "POST", userPath(kept, "revoke-sessions"), nil, 200)
		}},
		{"password set with a mail link", false, func(_ string, kept, gone *testClient) {
			// An invitation link: the same code as "Forgot password", without a mail server.
			tok := authLinkCreate(kept.userID, authLinkActivate, "", time.Hour, "")
			want(kept, "POST", "/api/auth/reset", map[string]string{"token": tok, "password": "New-demo-Pass-42!"}, 200)
		}},
		{"wrm -reset-password", false, func(_ string, kept, gone *testClient) {
			// Another process: the running server notices in its next round.
			u, err := loadUser("id=?", kept.userID)
			if err != nil {
				t.Fatal(err)
			}
			if err := cliDoReset(u, false); err != nil {
				t.Fatal(err)
			}
			liveRecheck()
		}},
		{"security level applied now", false, func(_ string, kept, gone *testClient) {
			want(admin, "POST", "/api/admin/security/level", map[string]interface{}{"level": "home", "apply_now": true}, 200)
		}},
	} {
		name := fmt.Sprintf("lt-signin-%d", i)
		kept := newTestUser(t, srv, name, false)
		gone := ltSignIn(t, kept)
		connID := kept.addConnection(name, sshAddr)
		defs := ltTunnels(t, kept, connID, "manual", 2)
		clients := []*testClient{kept, gone}
		terminals := []*termConn{kept.openTerminal(connID), gone.openTerminal(connID)}
		for i, c := range clients {
			terminals[i].waitFor("$ ")
			want(c, "POST", "/api/tunnels/"+ltKey(defs[i])+"/start", nil, 200)
		}
		tc.end(name, kept, gone)
		ltEnded(t, tc.name, terminals[1])
		if tunnelMgr.get(ltKey(defs[1])) != nil {
			t.Errorf("%s: the tunnel of the ended session still runs", tc.name)
		}
		if tc.keeps {
			ltAlive(t, tc.name, terminals[0])
			if tunnelMgr.get(ltKey(defs[0])) == nil {
				t.Errorf("%s: the tunnel of the other session was stopped", tc.name)
			}
			continue
		}
		ltEnded(t, tc.name, terminals[0])
		if tunnelMgr.get(ltKey(defs[0])) != nil {
			t.Errorf("%s: a tunnel still runs", tc.name)
		}
	}
}

// The seat in a share's room and the page's stream of WRM events end with the sign-in too.
func TestV1454LifetimeSignOutClosesRoomAndEvents(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "lt-room-owner", false)
	share := ltShare(t, owner, owner.addConnection("lt-room", "demo-api.example.com"), "members")
	hdr := http.Header{"Origin": {srv.URL}, "Cookie": {owner.cookie.Name + "=" + owner.cookie.Value}}
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/share/"+share.Token, hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	waitUntil(t, "the seat", func() bool { return roomOnlineCount(share.ID) == 1 })
	page, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events", hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()

	if code := owner.jsonDo("POST", "/api/auth/logout", nil, nil); code != 200 {
		t.Fatalf("sign out: %d", code)
	}
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	for err = nil; err == nil; {
		_, _, err = ws.ReadMessage()
	}
	if !websocket.IsCloseError(err, 4011) {
		t.Errorf("the seat in the room did not end with the sign-in: %v", err)
	}
	page.SetReadDeadline(time.Now().Add(10 * time.Second))
	for err = nil; err == nil; {
		_, _, err = page.ReadMessage()
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Error("the page still gets WRM's events after the sign-out")
	}
}

// TestV1454LifetimeStoppedOwnerPausesShares (A4): a share gives access to its owner's servers
// only while the owner's account is active.
func TestV1454LifetimeStoppedOwnerPausesShares(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-owner-admin", true)
	member := newTestUser(t, srv, "lt-owner-member", false)
	sshAddr := startTestSSHServer(t)

	db.Exec(`INSERT INTO oidc_providers (name, issuer, client_id, created_at) VALUES ('lt-idp', 'https://idp.example.com/lt', 'wrm', ?)`, nowRFC())
	var provider int
	if err := db.QueryRow(`SELECT id FROM oidc_providers WHERE name='lt-idp'`).Scan(&provider); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM oidc_providers WHERE id=?`, provider) })

	for i, tc := range []struct {
		name          string
		stop, restart func(owner *testClient)
	}{
		{"disabled by an administrator",
			func(o *testClient) { ltDisable(t, admin, o.userID, true) },
			func(o *testClient) { ltDisable(t, admin, o.userID, false) }},
		{"refused by the directory",
			func(o *testClient) {
				res, err := db.Exec(`INSERT INTO user_identities (user_id, provider_id, subject, created_at) VALUES (?,?,?,?)`, o.userID, provider, "lt-owner", nowRFC())
				if err != nil {
					t.Fatal(err)
				}
				id, _ := res.LastInsertId()
				db.Exec(`UPDATE users SET sso_only=1 WHERE id=?`, o.userID)
				oidcEndIdentity(int(id), o.userID, "no longer assigned")
			},
			func(o *testClient) { db.Exec(`UPDATE user_identities SET revoked=0 WHERE user_id=?`, o.userID) }},
	} {
		owner := newTestUser(t, srv, fmt.Sprintf("lt-owner-%d", i), false)
		connID := owner.addConnection("lt-shared", sshAddr)
		share := ltShare(t, owner, connID, "link", member)
		open := func() *termConn { return member.openTerminalQ(connID, "&share_token="+share.Token) }
		running := open()
		running.waitFor("$ ")

		tc.stop(owner)
		ltEnded(t, tc.name, running)
		if acc, _, msg := authorizeConnection(jitCookieReq(member, "/ws/ssh?share_token="+share.Token), connID, PermTerminal); acc != nil || !strings.Contains(msg, "owner") {
			t.Errorf("%s: the share still opens the owner's server (%q)", tc.name, msg)
		}
		if _, d := resolveShareAccessCtx(share, accessCtx{GuestPKey: "g:0123456789"}); d == nil || d.Reason != "owner_disabled" {
			t.Errorf("%s: a guest is still let in: %+v", tc.name, d)
		}
		// The share itself is not changed: it works again when the owner is back.
		tc.restart(owner)
		again := open()
		again.waitFor("$ ")
		again.ws.Close()
	}
}

// TestV1454LifetimeExpiredShare (A18): the end of a share ends what runs through it.
func TestV1454LifetimeExpiredShare(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "lt-expiry-owner", false)
	member := newTestUser(t, srv, "lt-expiry-member", false)
	connID := owner.addConnection("lt-expiry", startTestSSHServer(t))
	share := ltShare(t, owner, connID, "members", member)
	db.Exec(`UPDATE share_links SET expires_at=? WHERE id=?`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), share.ID)
	own := owner.openTerminal(connID)
	own.waitFor("$ ")
	shared := member.openTerminalQ(connID, "&share_token="+share.Token)
	shared.waitFor("$ ")

	liveRecheck()
	ltAlive(t, "share not expired yet", shared)
	db.Exec(`UPDATE share_links SET expires_at=? WHERE id=?`, time.Now().Add(-time.Second).UTC().Format(time.RFC3339), share.ID)
	liveRecheck()
	ltEnded(t, "expired share", shared)
	ltAlive(t, "the owner's own terminal", own)
}

// TestV1454LifetimeWithdrawnDuringLogin (A5): a login that is still running when the access is
// withdrawn opens nothing.
func TestV1454LifetimeWithdrawnDuringLogin(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv, fileRequestsDone := ltServer(t)
	admin := newTestUser(t, srv, "lt-login-admin", true)
	type env struct {
		owner, member *testClient
		connID        int
		share         ShareLink
		grant         accessRequest
	}
	for i, tc := range []struct {
		name     string
		shared   bool
		withdraw func(e env)
	}{
		{"account disabled", false, func(e env) { ltDisable(t, admin, e.owner.userID, true) }},
		{"signed out", false, func(e env) { e.owner.jsonDo("POST", "/api/auth/logout", nil, nil) }},
		{"connection deleted", false, func(e env) {
			if code := e.owner.jsonDo("DELETE", fmt.Sprintf("/api/connections/%d", e.connID), nil, nil); code != 200 {
				t.Fatalf("delete: %d", code)
			}
		}},
		{"just-in-time grant revoked", false, func(e env) {
			if code := admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", e.grant.ID), map[string]interface{}{}, nil); code != 200 {
				t.Fatalf("revoke: %d", code)
			}
		}},
		{"share deleted", true, func(e env) {
			if code := e.owner.jsonDo("DELETE", fmt.Sprintf("/api/shares/%d", e.share.ID), nil, nil); code != 200 {
				t.Fatalf("delete: %d", code)
			}
		}},
		{"member removed", true, func(e env) {
			if code := e.owner.jsonDo("DELETE", fmt.Sprintf("/api/shares/%d/members/%d", e.share.ID, e.member.userID), nil, nil); code != 200 {
				t.Fatalf("remove: %d", code)
			}
		}},
		{"lockdown", false, func(e env) {
			setLockdown(true, "test", "test", "test")
			lockdownApply(nil, 0, "test")
		}},
	} {
		func() {
			g := newLTGate(t)
			e := env{owner: newTestUser(t, srv, fmt.Sprintf("lt-login-o%d", i), false)}
			e.connID = e.owner.addConnection(fmt.Sprintf("lt-login-%d", i), g.addr)
			if strings.HasPrefix(tc.name, "just-in-time") {
				jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": strconv.Itoa(e.connID), "approvers": "operators"})
				setSetting("jit_enabled", "1")
				defer setSetting("jit_enabled", "0")
				e.grant = ltGrant(t, admin, e.owner, e.connID)
			}
			c, query := e.owner, ""
			if tc.shared {
				e.member = newTestUser(t, srv, fmt.Sprintf("lt-login-m%d", i), false)
				e.share = ltShare(t, e.owner, e.connID, "members", e.member)
				c, query = e.member, "&share_token="+e.share.Token
			}
			dirs := t.TempDir()

			term := c.openTerminalQ(e.connID, query)
			g.wait(t)
			mkdir := func(ctx context.Context, name string) {
				ltTry(ctx, c, "POST", fmt.Sprintf("/api/remote/mkdir?id=%d&path=%s%s", e.connID, filepath.Join(dirs, name), query))
			}
			go mkdir(context.Background(), "browser-waits")
			g.wait(t)
			ctx, leave := context.WithCancel(context.Background())
			go mkdir(ctx, "browser-left")
			g.wait(t)
			leave()
			tc.withdraw(e)
			defer setLockdown(false, "test", "test", "test")
			g.open()

			ltEnded(t, tc.name, term)
			term.mu.Lock()
			if strings.Contains(term.out.String(), "Welcome") {
				t.Errorf("%s: the terminal showed the server", tc.name)
			}
			term.mu.Unlock()
			fileRequestsDone()
			made, _ := os.ReadDir(dirs)
			for _, d := range made {
				t.Errorf("%s: a file request changed the server after the withdrawal (%s)", tc.name, d.Name())
			}
		}()
	}
}

// A desktop is checked after the handshake with guacd as well.
func TestV1454LifetimeDesktopWithdrawnDuringHandshake(t *testing.T) {
	old := getSetting("guacd_address")
	t.Cleanup(func() { setSetting("guacd_address", old) })
	srv := newTestServer(t)
	user := newTestUser(t, srv, "lt-desktop", false)
	guacd := startFakeGuacd(t, false)
	// guacd answers through a gate, as a slow desktop server would.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	reached, gate := make(chan struct{}, 4), make(chan struct{})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				reached <- struct{}{}
				<-gate
				up, err := net.Dial("tcp", guacd.addr)
				if err != nil {
					c.Close()
					return
				}
				testPipe(c, up)
			}()
		}
	}()
	setSetting("guacd_address", ln.Addr().String())
	connID := user.addConnection("lt-desktop", "192.0.2.10:3389")
	db.Exec(`UPDATE connections SET protocol='RDP' WHERE id=?`, connID)
	dc := user.openDesktop(connID)
	select {
	case <-reached:
	case <-time.After(15 * time.Second):
		t.Fatal("guacd was not reached")
	}
	db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, user.userID)
	endUserAccess(nil, user.userID, 0, "test", func(*allOrNothing) {})
	close(gate)
	dc.wait(t)
	if out := dc.text(); !strings.Contains(out, "may no longer use WRM") || strings.Contains(out, "wrm-session") {
		t.Errorf("the desktop opened after the withdrawal: %q", out)
	}
}
