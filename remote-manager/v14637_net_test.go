package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The listener of a tunnel is its owner's from the first moment on, also while the SSH login runs.
func TestV14637NetTunnelStartIsGuarded(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "net37-owner", false)
	other := newTestUser(t, srv, "net37-other", false)
	sshAddr := startTestSSHServer(t)
	slow, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	login := make(chan bool, 2) // true: pass the login on, false: end it
	go func() {
		for {
			c, err := slow.Accept()
			if err != nil {
				return
			}
			go func() {
				if !<-login {
					c.Close()
					return
				}
				out, err := net.Dial("tcp", sshAddr)
				if err != nil {
					c.Close()
					return
				}
				testPipe(c, out)
			}()
		}
	}()
	cid := owner.addConnection("slow", slow.Addr().String())
	c, err := loadConnection(cid)
	if err != nil {
		t.Fatal(err)
	}
	for _, works := range []bool{false, true} {
		free, _ := net.Listen("tcp", "127.0.0.1:0")
		port := free.Addr().(*net.TCPAddr).Port
		free.Close()
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		// Others knock all the time: none may get in, also between the listening and the note of it.
		stop := make(chan struct{})
		var wg sync.WaitGroup
		var refused, entered int
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				conn, err := net.DialTimeout("tcp", addr, time.Second)
				if err != nil {
					continue
				}
				if guardLocalTunnelConn(conn, other.userID) != nil {
					refused++
				} else if conn.LocalAddr().String() != conn.RemoteAddr().String() { // not a connection to itself
					entered++
				}
				conn.Close()
				time.Sleep(time.Millisecond)
			}
		}()
		def := tunnelDef{Kind: "local", BindHost: "127.0.0.1", BindPort: port, TargetHost: "127.0.0.1", TargetPort: 9, ConnID: cid}
		done := make(chan error, 1)
		go func() {
			_, err := tunnelMgr.startAs("net37", def, c, ownLive(owner.userID, cid), "manual", nil)
			done <- err
		}()
		waitUntil(t, "the tunnel to listen", func() bool { return tunnelMgr.localListenerOwner(port) == owner.userID })
		if conn, err := dialLocalForUser(owner.userID, "tcp", addr, time.Second); err != nil {
			t.Errorf("the owner is refused while the tunnel connects: %v", err)
		} else {
			conn.Close()
		}
		time.Sleep(50 * time.Millisecond)
		close(stop)
		wg.Wait()
		if entered > 0 || refused == 0 {
			t.Errorf("another user entered the tunnel %d times while it connected (refused %d times)", entered, refused)
		}
		login <- works
		if err := <-done; (err == nil) != works {
			t.Fatalf("tunnel (login works: %v): %v", works, err)
		}
		if !works {
			if o := tunnelMgr.localListenerOwner(port); o != 0 {
				t.Errorf("the port still belongs to user %d after the login failed", o)
			}
			continue
		}
		if conn, err := dialLocalForUser(other.userID, "tcp", addr, time.Second); err == nil {
			conn.Close()
			t.Error("the running tunnel is open to another user")
		}
		tunnelMgr.stopConn(cid, "end")
		if o := tunnelMgr.localListenerOwner(port); o != 0 {
			t.Errorf("the port still belongs to user %d after the tunnel stopped", o)
		}
	}
}

// Requests WRM makes itself enter a tunnel only for its owner.
func TestV14637NetEgressKeepsOutOfForeignTunnels(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "net37-eg-owner", false)
	other := newTestUser(t, srv, "net37-eg-other", false)
	admin := newTestUser(t, srv, "net37-eg-admin", true)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" && strings.HasPrefix(r.URL.Path, "/err") || r.URL.Query().Has("list-type") || r.URL.Query().Has("object-lock") {
			w.WriteHeader(400)
			io.WriteString(w, "OWNER-BODY")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"model-behind"}],"value":"OWNER-SECRET"}`)
	})
	inner := httptest.NewServer(handler)
	defer inner.Close()
	addr := strings.TrimPrefix(inner.URL, "http://")
	registerTestTunnelOwner(t, addr, owner.userID)

	chain := func(u *testClient, kind, target, key string) string {
		b, _ := json.Marshal(map[string]interface{}{"definition": map[string]interface{}{"name": "x",
			"nodes":  []map[string]interface{}{{"id": "n", "label": "n", "kind": "external"}},
			"checks": []map[string]interface{}{{"id": "c", "node": "n", "type": kind, "target": target, "key": key}}}})
		return addonReq(u, "POST", "/api/chains/test", string(b)).Raw
	}
	asks := []struct {
		name string
		ask  func(u *testClient) string
		mark string // in the answer of who gets through
	}{
		{"chain http", func(u *testClient) string { return chain(u, "http", inner.URL+"/v", "value") }, "OWNER-SECRET"},
		{"chain tcp", func(u *testClient) string { return chain(u, "tcp", addr, "") }, `"open"`},
		{"storage", func(u *testClient) string {
			return addonReq(u, "POST", "/api/storages/test", fmt.Sprintf(`{"name":"s","endpoint":%q,"bucket":"err","access_key":"a","secret":"b","path_style":true}`, inner.URL)).Raw
		}, "OWNER-BODY"},
		{"netbox", func(u *testClient) string {
			return addonReq(u, "POST", "/api/inventory/netbox/preview", fmt.Sprintf(`{"query":{"url":%q,"token":"t"}}`, inner.URL+"/err")).Raw
		}, "OWNER-BODY"},
		{"ports", func(u *testClient) string {
			_, port, _ := net.SplitHostPort(addr)
			p, _ := strconv.Atoi(port)
			return checkPorts(u.userID, nil, "127.0.0.1", []int{p})[0].State
		}, "open"},
		{"http tool", func(u *testClient) string {
			r, err := runHTTPCheck(u.userID, nil, inner.URL+"/v")
			return fmt.Sprint(r != nil && r.Status == 200, err)
		}, "true"},
		{"git source", func(u *testClient) string {
			p, err := newGitProvider(gitSource{Kind: "gitlab", URL: inner.URL, ViewerID: u.userID})
			if err != nil {
				return err.Error()
			}
			resp, err := p.get("/v", "")
			if err != nil {
				return err.Error()
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return string(b)
		}, "OWNER-SECRET"},
		{"zabbix api", func(u *testClient) string {
			return collectMonitor(context.Background(), Connection{UserID: u.userID, Host: "example.com"}, monitorConfig{Mode: "api", APIURL: inner.URL + "/v", APIToken: "t", APIHost: "1"}).Error
		}, "No supported items"},
		{"personal AI provider", func(u *testClient) string {
			l, err := aiListModels(context.Background(), aiProvider{Scope: "user", UserID: u.userID, Kind: "openai_compatible", BaseURL: inner.URL + "/v"})
			return fmt.Sprint(l, err)
		}, "model-behind"},
		{"OpenCode provider", func(u *testClient) string {
			return fmt.Sprint(ocProviderTunnel(aiProvider{Scope: "user", UserID: u.userID, BaseURL: inner.URL + "/v1"}))
		}, "<nil>"},
		{"live status", func(u *testClient) string {
			return statusMon.checkNow([]Connection{{ID: 1, UserID: u.userID, Host: addr, Protocol: "HTTP"}})["1"].State
		}, "up"},
	}
	for _, a := range asks {
		// The owner first and last: neither a kept connection nor a kept answer may help the others.
		for _, who := range []struct {
			u   *testClient
			may bool
		}{{owner, true}, {other, false}, {admin, false}, {owner, true}} {
			got := a.ask(who.u)
			if through := strings.Contains(got, a.mark); through != who.may {
				t.Errorf("%s, user %d: through the tunnel of user %d = %v, want %v: %s", a.name, who.u.userID, owner.userID, through, who.may, truncateStr(got, 400))
			}
		}
	}
	if conn, err := egressDialContext(context.Background(), "tcp", addr); err == nil {
		conn.Close()
		t.Error("a request without a user entered a tunnel")
	}

	// What administrators set up for everybody may use the tunnel of an administrator only.
	post := func(u string) error { return postBody(u, "text/plain", []byte("x"), nil) }
	if err := post(inner.URL + "/hook"); err == nil {
		t.Error("a notification channel entered the tunnel of an ordinary user")
	}
	own := httptest.NewServer(handler)
	defer own.Close()
	registerTestTunnelOwner(t, strings.TrimPrefix(own.URL, "http://"), admin.userID)
	if err := post(own.URL + "/hook"); err != nil {
		t.Errorf("a notification channel behind the tunnel of an administrator: %v", err)
	}
	if l, err := aiListModels(context.Background(), aiProvider{Scope: "org", Kind: "openai_compatible", BaseURL: own.URL + "/v"}); err != nil {
		t.Errorf("an organisation AI provider behind the tunnel of an administrator: %v %v", l, err)
	}
	plain := httptest.NewServer(handler) // no tunnel: as before for everybody
	defer plain.Close()
	if got := chain(other, "http", plain.URL+"/v", "value"); !strings.Contains(got, "OWNER-SECRET") {
		t.Errorf("a local service that is no tunnel: %s", got)
	}
}

// The background monitor shares one check between users, but not for the port of a tunnel.
func TestV14637NetStatusOfTunnelPorts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	key := func(user int) statusTarget {
		k, _ := statusKey(monConn{id: user, userID: user, proto: "HTTP", host: addr}, false)
		return k
	}
	if key(7001).key != key(7002).key {
		t.Error("an ordinary address is checked once for each user")
	}
	before := key(7002)
	registerTestTunnelOwner(t, addr, 7001)
	mine, theirs := key(7001), key(7002)
	got := (&statusMonitor{}).probeAll(map[string]statusTarget{mine.key: mine, theirs.key: theirs})
	if got[mine.key].State != "up" || got[theirs.key].State != "unknown" {
		t.Errorf("owner: %+v, another user: %+v", got[mine.key], got[theirs.key])
	}
	// The tunnel came up after the targets were listed.
	if r := (&statusMonitor{}).probeAll(map[string]statusTarget{before.key: before})[before.key]; r.State != "unknown" {
		t.Errorf("shared check of a tunnel: %+v", r)
	}
}

// "..;" and "..;x=1" are ".." to servers that drop path parameters.
func TestV14637NetPathParameters(t *testing.T) {
	rec := addonRecord{HTTP: &addonHTTP{Origins: []string{"https://app.example.com"}, Paths: []string{"/api/*"}}}
	grants := map[string]addonHTTPGrant{"https://app.example.com": {Origin: "https://app.example.com"}}
	for p, want := range map[string]bool{
		"/api/../admin": false, "/api/%2e%2e/admin": false, "/api/..;/admin": false, "/api/..;x=1/admin": false,
		"/api/%2e%2e;/admin": false, "/api/..%3b/admin": false, "/api/%2e%2e%3Bx/admin": false, "/api/.;/admin": false, "/api/..;": false,
		"/api/items;v=1/a": true, "/api/a..;b/c": true, "/api/...;/c": true, "/api/;a/c": true,
	} {
		u, err := url.Parse("https://app.example.com" + p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := addonHTTPCheckURL(rec, grants, u); (err == nil) != want {
			t.Errorf("http.paths, %s: %v, want allowed = %v", p, err, want)
		}
		if _, ok := addonAppDecodeRequestPath(p); ok != want {
			t.Errorf("app path, %s: %v, want %v", p, ok, want)
		}
	}
}

// A guest keeps the mark of a guest under every name: in the room, in a request for the keyboard
// and in the history that is read from the database.
func TestV14637NetGuestNames(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "net37-room-owner", false)
	boss := newTestUser(t, srv, "net37-room-boss", true)
	if _, err := db.Exec(`UPDATE users SET display_name=? WHERE id=?`, "Šefica  Žana", boss.userID); err != nil {
		t.Fatal(err)
	}
	share := mustShare(t, owner.userID, "link", "operator", "")
	req, _ := http.NewRequest("POST", srv.URL+"/api/share/access", strings.NewReader(`{"token":"`+share.Token+`"}`))
	req.Header.Set("X-WRM-Request", "1")
	req.Header.Set("Origin", srv.URL)
	rr, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rr.Body.Close()
	guestHdr := http.Header{"Origin": {srv.URL}}
	for _, c := range rr.Cookies() {
		guestHdr.Add("Cookie", c.Name+"="+c.Value)
	}
	join := func(path string, hdr http.Header) *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/share/"+path, hdr)
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	read := func(ws *websocket.Conn, typ string) map[string]interface{} {
		t.Helper()
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			var m map[string]interface{}
			if err := ws.ReadJSON(&m); err != nil {
				t.Fatalf("%s: %v", typ, err)
			}
			if m["type"] == typ {
				return m
			}
		}
	}
	byID := strconv.Itoa(share.ID) + "?share_id=" + strconv.Itoa(share.ID)
	sharer := join(share.Token, http.Header{"Origin": {srv.URL}, "Cookie": {owner.cookie.Name + "=" + owner.cookie.Value}})
	pid := read(sharer, "welcome")["pid"]
	guest := join(byID, guestHdr)
	read(guest, "welcome")
	for name, want := range map[string]string{
		"net37-room-boss": "net37-room-boss (guest)", "NET37-ROOM-BOSS": "NET37-ROOM-BOSS (guest)",
		"šefica žana": "šefica žana (guest)", "Visitor": "Visitor",
		"net37-\u200broom-boss": "net37-room-boss (guest)", "\u202enet37-room-boss\u2069": "net37-room-boss (guest)", // what shows nothing
		"net37-room-boss\ufe0f\u034f": "net37-room-boss (guest)", "Ana 👩\u200d💻": "Ana 👩💻", "דנה": "דנה",
	} {
		guest.WriteJSON(map[string]string{"type": "set-name", "name": name})
		if got := read(guest, "renamed")["name"]; got != want {
			t.Errorf("the guest asked for %q and is %q, want %q", name, got, want)
		}
	}
	guest.WriteJSON(map[string]string{"type": "set-name", "name": "\u200b\u202e"}) // nothing is left: no answer
	guest.WriteJSON(map[string]string{"type": "set-name", "name": "אבי"})
	if got := read(guest, "renamed")["name"]; got != "אבי" {
		t.Errorf("an invisible name: %q", got)
	}
	// The system messages keep the direction of a name inside it.
	for text := ""; !strings.HasSuffix(text, "is now \u2068אבי\u2069"); {
		text = fmt.Sprint(read(guest, "system")["text"])
	}
	sharer.WriteJSON(map[string]interface{}{"type": "screen", "action": "start", "sid": "w1", "title": "web"})
	read(guest, "screen")
	guest.WriteJSON(map[string]interface{}{"type": "control-request", "pid": pid, "sid": "w1"})
	if m := read(sharer, "control-request"); m["guest"] != true {
		t.Errorf("the request for the keyboard does not say that it comes from a guest: %v", m)
	}
	guest.WriteJSON(map[string]string{"type": "chat", "text": "from the guest"})
	read(guest, "chat")
	sharer.WriteJSON(map[string]string{"type": "chat", "text": "from the owner"})
	read(sharer, "chat")
	read(sharer, "chat")

	rm := &room{shareID: share.ID} // as after a restart
	rm.loadHistory()
	got := map[string]interface{}{}
	for _, m := range rm.history {
		got[fmt.Sprint(m["text"])] = m["guest"]
	}
	if got["from the guest"] != true || got["from the owner"] != false {
		t.Errorf("guest marks of the stored history: %v", got)
	}
	// A guest who comes back under the name of an account is marked too.
	guest.WriteJSON(map[string]string{"type": "set-name", "name": "net37-room-boss"})
	read(guest, "renamed")
	guest.Close()
	waitUntil(t, "the guest to leave", func() bool { return roomOnlineCount(share.ID) == 1 })
	guest = join(byID, guestHdr)
	if n := read(guest, "welcome")["name"]; n != "net37-room-boss (guest)" {
		t.Errorf("the guest came back as %q", n)
	}
	guest.Close()
	waitUntil(t, "the guest to leave", func() bool { return roomOnlineCount(share.ID) == 1 })
	db.Exec(`UPDATE share_participants SET name=? WHERE share_id=? AND name='net37-room-boss'`, "net37\u200d-room-boss", share.ID)
	guest = join(byID, guestHdr)
	if n := read(guest, "welcome")["name"]; n != "net37-room-boss (guest)" {
		t.Errorf("the guest with a stored name came back as %q", n)
	}
	guest.Close()
	sharer.Close()
}

// Only a real WebSocket request is without the limits of a request.
func TestV14637NetAppUpgradeHeader(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "net37-app-admin", true)
	type seen struct {
		n       int64
		upgrade string
	}
	got := make(chan seen, 4)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/up" {
			got <- seen{n, r.Header.Get("Upgrade")}
		}
	}))
	defer app.Close()
	au, _ := url.Parse(app.URL)
	port, _ := strconv.Atoi(au.Port())
	connID := admin.addConnection("net37-app", startTestSSHServer(t))
	setSetting("addon_app_ports", "42600-42650")
	t.Cleanup(func() { setSetting("addon_app_ports", "18780-18879") })
	if r := addonPost(admin, "/api/addons/install", addonAppZip(t, "net37.app", port, "")); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/net37.app/enable", "")
	in := addonReq(admin, "POST", "/api/addons/net37.app/instances", `{"name":"A","shared":true}`)
	iid := int(in.Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	base := fmt.Sprintf("/api/addons/net37.app/instances/%d/app", iid)
	if r := addonReq(admin, "PUT", base, fmt.Sprintf(`{"conn_id":%d,"admins":["role:admin"]}`, connID)); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	open := addonReq(admin, "POST", base+"/open", "{}")
	b := appBrowser(t)
	appGet(t, b, "GET", open.Body["url"].(string), nil)
	origin := open.Body["origin"].(string)
	for _, c := range []struct {
		method string
		hdr    map[string]string
	}{
		{"POST", nil},
		{"POST", map[string]string{"Upgrade": "websocket"}},
		{"POST", map[string]string{"Upgrade": "websocket", "Connection": "Upgrade"}},
		{"GET", map[string]string{"Upgrade": "websocket"}},
		{"GET", map[string]string{"Upgrade": "websocket", "Connection": "Upgrade"}},
	} {
		req, _ := http.NewRequest(c.method, origin+"/up", bytes.NewReader(make([]byte, 20<<20)))
		for k, v := range c.hdr {
			req.Header.Set(k, v)
		}
		if res, err := b.Do(req); err == nil {
			res.Body.Close()
		}
		select {
		case s := <-got:
			if s.n > addonAppBodyMax {
				t.Errorf("%s %v: %d bytes reached the app, the limit is %d", c.method, c.hdr, s.n, addonAppBodyMax)
			}
			if s.upgrade != "" && c.hdr["Connection"] == "" {
				t.Errorf("%s %v: the app got the Upgrade header", c.method, c.hdr)
			}
		case <-time.After(time.Second): // the request never got there as a whole
		}
	}
	req, _ := http.NewRequest("POST", origin+"/up", strings.NewReader("small"))
	res, err := b.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if s := <-got; res.StatusCode != 200 || s.n != 5 {
		t.Errorf("an ordinary request: HTTP %d, %d bytes", res.StatusCode, s.n)
	}
}

// An administrator disables an addon while its update runs: it stays disabled.
func TestV14637NetDisableDuringUpdate(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "net37-inst-admin", true)
	user := newTestUser(t, srv, "net37-inst-user", false)
	old := getSetting("addon_personal")
	setSetting("addon_personal", "on")
	t.Cleanup(func() { setSetting("addon_personal", old) })
	pack := func(v string) []byte {
		files := map[string]string{"panel.html": "<p>x</p>", "addon.json": fmt.Sprintf(`{"apiVersion":2,"id":"net37.mine","name":"x","version":%q,"capabilities":["ui.panel"],"ui":{"panel":"panel.html"}}`, v)}
		for i := 0; i < 150; i++ {
			files[fmt.Sprintf("f%d.txt", i)] = strings.Repeat(v, 20000)
		}
		return addonZip(t, files)
	}
	if r := addonPost(user, "/api/addons/install", pack("1.0.0")); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	if r := addonReq(user, "POST", "/api/addons/~net37.mine/enable", ""); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	dir := filepath.Dir(addonRefDir(addonRef{Owner: user.userID, ID: "net37.mine"}))
	done := make(chan addonResp, 1)
	zip2 := pack("1.0.1")
	go func() { done <- addonPost(user, "/api/addons/install", zip2) }()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Microsecond) {
		if m, _ := filepath.Glob(filepath.Join(dir, ".install-*")); len(m) > 0 {
			break
		}
	}
	d := addonReq(admin, "POST", fmt.Sprintf("/api/addons/users/%d/net37.mine/disable", user.userID), "")
	r := <-done
	ref := addonRef{Owner: user.userID, ID: "net37.mine"}
	rec, _ := addonGetRef(ref)
	if d.Code != 200 || r.Code != 200 || rec.Version != "1.0.1" || rec.Enabled || !rec.Blocked {
		t.Errorf("disable: %d %s; update: %d %s; enabled=%v blocked=%v version=%s", d.Code, d.Raw, r.Code, r.Raw, rec.Enabled, rec.Blocked, rec.Version)
	}
	if a := addonReq(user, "GET", "/api/addons/~net37.mine/asset/f1.txt", ""); a.Code == 200 {
		t.Error("the blocked addon is served")
	}
	// A row that an earlier version left enabled does not count against the block.
	db.Exec(`UPDATE addons_personal SET enabled=1 WHERE owner_id=? AND id=?`, ref.Owner, ref.ID)
	if rec, _ := addonGetRef(ref); rec.Enabled {
		t.Error("a blocked addon is loaded as enabled")
	}
	// Once it is allowed and enabled again, an update keeps it enabled.
	if r := addonReq(admin, "POST", fmt.Sprintf("/api/addons/users/%d/net37.mine/allow", user.userID), ""); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	if r := addonReq(user, "POST", "/api/addons/~net37.mine/enable", ""); r.Code != 200 {
		t.Fatal(r.Raw)
	}
	if r := addonPost(user, "/api/addons/install", pack("1.0.2")); r.Code != 200 || r.Body["enabled"] != true {
		t.Errorf("an ordinary update: %d %s", r.Code, r.Raw)
	}
}

// An addon's request enters the tunnel of the user who makes it, also when an administrator approved
// the address, and no other one.
func TestV14637NetAddonRequestKeepsOutOfForeignTunnels(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "net37-ah-admin", true)
	alice := newTestUser(t, srv, "net37-ah-alice", false)
	setSetting("addon_personal", "all")
	setSetting("addon_http", "all")
	up := addonUpstream(t, false, nil)
	if r := addonPost(alice, "/api/addons/install", addonHTTPZip(t, "demo.tunnel", "1.0.0", fmt.Sprintf("%q", up.URL))); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	t.Cleanup(func() { addonReq(admin, "DELETE", fmt.Sprintf("/api/addons/users/%d/demo.tunnel", alice.userID), "") })
	addonReq(alice, "POST", "/api/addons/~demo.tunnel/enable", `{"private":[]}`)
	iid := int(addonReq(alice, "POST", "/api/addons/~demo.tunnel/instances", `{"name":"mine"}`).Body["id"].(float64))
	if r := addonReq(admin, "POST", fmt.Sprintf("/api/addons/users/%d/demo.tunnel/http", alice.userID), fmt.Sprintf(`{"private":[%q]}`, up.URL)); r.Code != 200 {
		t.Fatalf("approval: %d %s", r.Code, r.Raw)
	}
	ask := func(path string) addonResp {
		return addonProxy(alice, "~demo.tunnel", iid, map[string]interface{}{"method": "GET", "url": up.URL + path})
	}
	addonEcho(t, ask("/api/echo?local=1")) // a local service that is no tunnel
	addr := strings.TrimPrefix(up.URL, "http://")
	registerTestTunnelOwner(t, addr, admin.userID)
	if r := ask("/api/echo?foreign=1"); r.Body["ok"] == true || !strings.Contains(r.Raw, "another user's tunnel") {
		t.Errorf("the tunnel of another user: %d %s", r.Code, r.Raw)
	}
	registerTestTunnelOwner(t, addr, alice.userID) // the same key: now it is their own
	addonEcho(t, ask("/api/echo?own=1"))
	d := &addonHTTPDialer{allowPrivate: map[string]bool{addr: true}}
	if c, err := d.DialContext(context.Background(), "tcp", addr); err == nil {
		c.Close()
		t.Error("a request without a user entered a tunnel")
	}
}
