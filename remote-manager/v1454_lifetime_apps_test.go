package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ltApp is an addon app instance on its own origin (a sub-domain, so no port is opened).
type ltApp struct {
	t     *testing.T
	addr  string // of the WRM test server
	id    string
	iid   int
	admin *testClient
	conf  map[string]interface{}
}

func (a *ltApp) base() string { return fmt.Sprintf("/api/addons/%s/instances/%d/app", a.id, a.iid) }

func (a *ltApp) save(change map[string]interface{}) {
	a.t.Helper()
	for k, v := range change {
		a.conf[k] = v
	}
	if code := a.admin.jsonDo("PUT", a.base(), a.conf, nil); code != 200 {
		a.t.Fatalf("configure the app: %d", code)
	}
}

func newLTApp(t *testing.T, admin *testClient, id string, connID int, identity bool, operators ...string) *ltApp {
	t.Helper()
	old := getSetting("addon_app_domain")
	if _, err := setSetting("addon_app_domain", "lt-apps.example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("addon_app_domain", old) })
	port, _ := fakeInternalApp(t)
	zip := addonZip(t, map[string]string{"addon.json": fmt.Sprintf(`{"apiVersion":2,"id":%q,"name":"Demo app","version":"1.0.0","capabilities":["app.proxy"],"distribution":"private",
		"app":{"port":%d,"path":"/","websocket":true,"identity":%v},"ui":{"title":"Demo app"}}`, id, port, identity)})
	if r := addonPost(admin, "/api/addons/install", zip); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", "/api/addons/"+id+"/enable", ""); r.Code != 200 {
		t.Fatalf("enable: %d %s", r.Code, r.Raw)
	}
	in := addonReq(admin, "POST", "/api/addons/"+id+"/instances", `{"name":"Demo","shared":true}`)
	if in.Code != 200 {
		t.Fatalf("instance: %d %s", in.Code, in.Raw)
	}
	a := &ltApp{t: t, addr: strings.TrimPrefix(admin.srv.URL, "http://"), id: id, iid: int(in.Body["id"].(float64)), admin: admin, conf: map[string]interface{}{"conn_id": connID}}
	t.Cleanup(func() { addonAppStop(a.iid, "") })
	a.save(map[string]interface{}{"admins": []string{"role:admin"}, "operators": operators})
	return a
}

// socket opens the app in WRM as c and its WebSocket; status is the answer to the handshake.
func (a *ltApp) socket(c *testClient) (*websocket.Conn, int) {
	a.t.Helper()
	open := addonReq(c, "POST", a.base()+"/open", "{}")
	if open.Code != 200 {
		a.t.Fatalf("open: %d %s", open.Code, open.Raw)
	}
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, a.addr)
	}
	jar, _ := cookiejar.New(nil)
	b := &http.Client{Jar: jar, Transport: &http.Transport{DialContext: dial}, Timeout: 20 * time.Second}
	resp, err := b.Get(open.Body["url"].(string))
	if err != nil || resp.StatusCode != 200 {
		a.t.Fatalf("enter: %v %v", resp, err)
	}
	resp.Body.Close()
	d := websocket.Dialer{Jar: jar, NetDialContext: dial, HandshakeTimeout: 10 * time.Second}
	ws, resp, err := d.Dial("ws"+strings.TrimPrefix(open.Body["origin"].(string), "http")+"/ws", nil)
	if err != nil {
		if resp == nil {
			a.t.Fatal(err)
		}
		return nil, resp.StatusCode
	}
	a.t.Cleanup(func() { ws.Close() })
	return ws, resp.StatusCode
}

func ltEcho(ws *websocket.Conn, text string) bool {
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	if ws.WriteMessage(websocket.TextMessage, []byte(text)) != nil {
		return false
	}
	_, msg, err := ws.ReadMessage()
	return err == nil && string(msg) == "echo:"+text
}

// TestV1454LifetimeAppSockets (A11): an open WebSocket of an addon app ends with the access.
func TestV1454LifetimeAppSockets(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-app-admin", true)
	approver := newTestUser(t, srv, "lt-app-approver", true)
	connID := admin.addConnection("lt-app", startTestSSHServer(t))
	other := newTestUser(t, srv, "lt-app-other", false)
	app := newLTApp(t, admin, "lt.app", connID, true, "user:lt-app-other")

	for i, tc := range []struct {
		name string
		all  bool // ends everybody's
		end  func(c *testClient)
	}{
		{"stop user", false, func(c *testClient) {
			if code := admin.jsonDo("POST", fmt.Sprintf("/api/admin/users/%d/stop", c.userID), map[string]string{"reason": "test"}, nil); code != 200 {
				t.Fatalf("stop: %d", code)
			}
		}},
		{"sign-out", false, func(c *testClient) { c.jsonDo("POST", "/api/auth/logout", nil, nil) }},
		{"screen lock", false, func(c *testClient) {
			c.jsonDo("POST", "/api/auth/lock", map[string]string{}, nil)
			liveRecheck()
		}},
		{"role changed", false, func(c *testClient) {
			app.save(map[string]interface{}{"admins": []string{"role:admin", "user:" + usernameOf(c.userID)}})
			liveRecheck()
		}},
		{"lockdown", true, func(c *testClient) {
			setLockdown(true, "test", "test", "test")
			defer setLockdown(false, "test", "test", "test")
			lockdownApply(nil, 0, "test")
		}},
	} {
		c := newTestUser(t, srv, fmt.Sprintf("lt-app-%d", i), false)
		ws, _ := app.socket(c)
		stays, _ := app.socket(other)
		if ws == nil || stays == nil || !ltEcho(ws, "before") || !ltEcho(stays, "before") {
			t.Fatalf("%s: no WebSocket", tc.name)
		}
		tc.end(c)
		// The proxy closes the socket after the end was asked for, so an echo can still come back.
		ended := func(ws *websocket.Conn) func() bool { return func() bool { return !ltEcho(ws, "after") } }
		waitUntil(t, tc.name+": the end of the WebSocket", ended(ws))
		if tc.all {
			waitUntil(t, tc.name+": the end of the WebSocket of somebody else", ended(stays))
		} else if !ltEcho(stays, "after") {
			t.Errorf("%s: the WebSocket of somebody else ended too", tc.name)
		}
	}

	// Just-in-time access to the server behind the app: the owner of the connection opens it.
	*admin = *ltSignIn(t, admin) // the lockdown signed everybody out
	*approver = *ltSignIn(t, approver)
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": fmt.Sprint(connID), "approvers": "operators"})
	setSetting("jit_enabled", "1")
	grant := ltGrant(t, approver, admin, connID)
	ws, code := app.socket(admin)
	if ws == nil || !ltEcho(ws, "with a grant") {
		t.Fatalf("no WebSocket with a grant: %d", code)
	}
	if code := approver.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", grant.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if ltEcho(ws, "after the grant") {
		t.Error("the WebSocket outlived the just-in-time grant")
	}
}

// A viewer gets a WebSocket only when the app learns the role: WRM cannot tell a reading
// message from a writing one.
func TestV1454LifetimeAppViewerSocket(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "lt-view-admin", true)
	viewer := newTestUser(t, srv, "lt-view-viewer", false)
	operator := newTestUser(t, srv, "lt-view-operator", false)
	connID := admin.addConnection("lt-view", startTestSSHServer(t))
	blind := newLTApp(t, admin, "lt.blind", connID, false, "user:lt-view-operator")
	if ws, code := blind.socket(viewer); ws != nil || code != 403 {
		t.Errorf("viewer on an app that does not know roles: %d", code)
	}
	if ws, code := blind.socket(operator); ws == nil {
		t.Errorf("operator refused: %d", code)
	}
	knows := newLTApp(t, admin, "lt.knows", connID, true, "user:lt-view-operator")
	if ws, code := knows.socket(viewer); ws == nil {
		t.Errorf("viewer on an app that gets the role: %d", code)
	}
}

// TestV1454LifetimeAISessionThroughShare (A24): an automatic turn stops when the share it works
// through is withdrawn between two tool calls.
func TestV1454LifetimeAISessionThroughShare(t *testing.T) {
	var e *aiEnv
	var share ShareLink
	var member *testClient
	withdraw := func() {
		if code := e.user.jsonDo("DELETE", fmt.Sprintf("/api/shares/%d/members/%d", share.ID, member.userID), nil, nil); code != 200 {
			t.Errorf("remove the member: %d", code)
		}
	}
	e = newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		file := "first"
		if n > 0 {
			if n == 1 {
				withdraw()
			}
			file = "second"
		}
		if n > 1 {
			return fakeTurn{Text: "done"}
		}
		return fakeTurn{Calls: []fakeCall{{"run_command", fmt.Sprintf(`{"command":"touch %s/%s","reason":"r"}`, e.host.home, file)}}}
	})
	member = newTestUser(t, e.user.srv, "lt-ai-member", false)
	share = ltShare(t, e.user, e.connID, "members", member)
	start := func() *aiSession {
		t.Helper()
		code, v := member.aiDo("POST", "/api/ai/sessions?share_token="+share.Token, map[string]interface{}{"conn_id": e.connID, "provider_id": e.provID,
			"mode": "auto", "confirm_auto": true, "auto": map[string]interface{}{"allow": []string{"touch " + e.host.home + "/*"}, "minutes": 5, "max_actions": 5}})
		if code != 200 {
			t.Fatalf("start: %d %v", code, v)
		}
		return aiGet(int64(asMap(v)["id"].(float64)))
	}
	s := start()
	b, _ := json.Marshal(map[string]string{"text": "go"})
	resp := member.do("POST", fmt.Sprintf("/api/ai/sessions/%d/prompt?share_token=%s", s.ID, share.Token), bytes.NewReader(b), "application/json")
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("prompt: %d", resp.StatusCode)
	}
	e.waitIdle(s)
	if !aiFileExists(filepath.Join(e.host.home, "first")) {
		t.Fatal("the first command did not run")
	}
	if aiFileExists(filepath.Join(e.host.home, "second")) {
		t.Error("a command ran after the share was withdrawn")
	}
	if aiGet(s.ID) != nil {
		t.Error("the AI session goes on after the share was withdrawn")
	}

	// The check before every tool call sees it too, without any event.
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, member.userID, RoleOperator)
	s = start()
	if ok, why := s.userAllowed(); !ok {
		t.Fatalf("refused while the share is given: %s", why)
	}
	db.Exec(`UPDATE share_members SET role=? WHERE share_id=? AND user_id=?`, RoleViewer, share.ID, member.userID)
	if ok, _ := s.userAllowed(); ok {
		t.Error("a viewer of the share may go on with the AI session")
	}
	// An event ends it at once, also while it does nothing.
	revalidateShare(share.ID)
	if aiGet(s.ID) != nil {
		t.Error("the idle AI session outlived the access")
	}
}

// A browser that signed out stops following an AI session of the account; the session itself
// belongs to another sign-in and goes on.
func TestV1454LifetimeAIEventsEndWithSignIn(t *testing.T) {
	e := newAIEnv(t, func(int, map[string]interface{}) fakeTurn { return fakeTurn{Text: "done"} })
	code, v := e.user.aiDo("POST", "/api/ai/sessions", map[string]interface{}{"conn_id": e.connID, "provider_id": e.provID, "mode": "ask"})
	if code != 200 {
		t.Fatalf("start: %d %v", code, v)
	}
	id := int64(asMap(v)["id"].(float64))
	for _, path := range []string{fmt.Sprintf("/api/ai/events?s=%d:0", id), fmt.Sprintf("/api/ai/sessions/%d/events", id)} {
		other := ltSignIn(t, e.user)
		req, _ := http.NewRequest("GET", e.user.srv.URL+path, nil)
		req.AddCookie(other.cookie)
		resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, resp, err)
		}
		if code := other.jsonDo("POST", "/api/auth/logout", nil, nil); code != 200 {
			t.Fatalf("sign out: %d", code)
		}
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Errorf("%s goes on after the sign-out: %v", path, err)
		}
		resp.Body.Close()
		if aiGet(id) == nil {
			t.Fatalf("%s: the AI session of the other sign-in ended", path)
		}
	}
}

// A long download through a share stops when the share is withdrawn.
func TestV1454LifetimeTransferEnds(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "lt-transfer-owner", false)
	member := newTestUser(t, srv, "lt-transfer-member", false)
	connID := owner.addConnection("lt-transfer", startTestSSHServer(t))
	share := ltShare(t, owner, connID, "members", member)
	const size = 256 << 20 // more than any socket buffer holds
	big := filepath.Join(t.TempDir(), "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(size)
	f.Close()
	resp := member.do("GET", fmt.Sprintf("/api/remote/download?id=%d&path=%s&share_token=%s", connID, big, share.Token), nil, "")
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("download: %d", resp.StatusCode)
	}
	if _, err := io.CopyN(io.Discard, resp.Body, 1<<20); err != nil {
		t.Fatal(err)
	}
	if code := owner.jsonDo("DELETE", fmt.Sprintf("/api/shares/%d", share.ID), nil, nil); code != 200 {
		t.Fatalf("delete the share: %d", code)
	}
	if n, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Errorf("the download went on to its end (%d bytes after the withdrawal)", n)
	}
}

// A copy between two servers does not start when the access ended while it was signing in.
func TestV1454LifetimeServerCopyWithdrawnDuringLogin(t *testing.T) {
	srv, fileRequestsDone := ltServer(t)
	user := newTestUser(t, srv, "lt-copy", false)
	g := newLTGate(t)
	src := user.addConnection("lt-copy-src", startTestSSHServer(t))
	dst := user.addConnection("lt-copy-dst", g.addr)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "made-after-the-withdrawal")
	if err := os.WriteFile(filepath.Join(from, "demo.txt"), []byte("demo"), 0o600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]interface{}{"source_conn_id": src, "dest_conn_id": dst, "source_files": []string{filepath.Join(from, "demo.txt")}, "dest_path": to})
	req, _ := http.NewRequest("POST", srv.URL+"/api/remote/transfer", bytes.NewReader(body))
	req.AddCookie(user.cookie)
	req.Header.Set("Origin", srv.URL)
	req.Header.Set("X-WRM-Request", "1")
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	g.wait(t)
	if code := user.jsonDo("POST", "/api/auth/logout", nil, nil); code != 200 {
		t.Fatalf("sign-out: %d", code)
	}
	g.open()
	<-done
	fileRequestsDone()
	if _, err := os.Stat(to); err == nil {
		t.Error("the copy went on after the sign-out")
	}
}

// A Git run over several servers stops before the next one when the account was stopped.
func TestV1454LifetimeGitRunStopsBeforeNextServer(t *testing.T) {
	srv := newTestServer(t)
	user := newTestUser(t, srv, "lt-git", false)
	connID := user.addConnection("lt-git", startTestSSHServer(t))
	db.Exec(`INSERT INTO git_installs (user_id, conn_id, app, path, env, state, data, checked_at, discovered_at) VALUES (?,?,'demo-api','/srv/demo-api','test','ok','{}',?,?)`, user.userID, connID, nowRFC(), nowRFC())
	installs := loadGitInstalls(user.userID, false, "i.conn_id=?", connID)
	if len(installs) != 1 {
		t.Fatalf("installs: %d", len(installs))
	}
	run := &gitRun{UserID: user.userID}
	next := func() (errs [2]error) {
		c := itemCtx{run, &gitRunItem{InstallID: installs[0].ID}}
		_, s, err := c.openInstall()
		if errs[0] = err; err == nil {
			s.cl.Close()
		}
		_, cl, err := c.dial(connID, "connect")
		if errs[1] = err; err == nil {
			cl.Close()
		}
		return errs
	}
	for i, err := range next() {
		if err != nil {
			t.Fatalf("login %d of an active account: %v", i, err)
		}
	}
	db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, user.userID)
	for i, err := range next() {
		if err == nil || !strings.Contains(err.Error(), "may no longer use WRM") {
			t.Errorf("login %d after the account was stopped: %v", i, err)
		}
	}
}
