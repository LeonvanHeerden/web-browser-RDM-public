package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// app.proxy: an internal web app on 127.0.0.1 of a managed server, reached over SSH and
// shown on its own origin with WRM's identity.

// fakeInternalApp stands in for an internal web UI listening on 127.0.0.1 of the server.
func fakeInternalApp(t *testing.T) (port int, seen chan http.Header) {
	t.Helper()
	seen = make(chan http.Header, 64)
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":true}`)) })
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			mt, b, err := c.ReadMessage()
			if err != nil {
				return
			}
			c.WriteMessage(mt, append([]byte("echo:"), b...))
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- r.Header.Clone():
		default:
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s1", Path: "/", HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "wrm_session", Value: "evil", Path: "/"})
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Type", "text/html")
		io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "<p>internal app %s %s</p>", r.Method, r.URL.Path)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().(*net.TCPAddr).Port, seen
}

func addonAppZip(t *testing.T, id string, port int, extra string) []byte {
	return addonZip(t, map[string]string{"addon.json": fmt.Sprintf(`{"apiVersion":2,"id":%q,"name":"Demo app","version":"1.0.0",
		"capabilities":["app.proxy"],"distribution":"private",
		"app":{"port":%d,"path":"/","websocket":true,"streaming":true,"identity":true,"healthPath":"/api/v1/health"%s},
		"ui":{"title":"Demo app"}}`, id, port, extra)})
}

// appBrowser is a browser with a cookie jar, as the iframe would be.
func appBrowser(t *testing.T) *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 20 * time.Second}
}

func appGet(t *testing.T, c *http.Client, method, u string, hdr map[string]string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, u, strings.NewReader(""))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestAddonAppManifest(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "app-val-admin", true)
	for name, tc := range map[string]struct{ manifest, code string }{
		"no app block":    {`{"apiVersion":2,"id":"app.bad1","name":"x","version":"1","capabilities":["app.proxy"]}`, "E_APP_PORT"},
		"port zero":       {`{"apiVersion":2,"id":"app.bad2","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":0}}`, "E_APP_PORT"},
		"no capability":   {`{"apiVersion":2,"id":"app.bad3","name":"x","version":"1","capabilities":["ui.panel","notify"],"ui":{"panel":"p.html"},"app":{"port":8080}}`, "E_APP_PORT"},
		"v1":              {`{"id":"app.bad4","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":8080}}`, "E_APP_PORT"},
		"bad path":        {`{"apiVersion":2,"id":"app.bad5","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":8080,"healthPath":"http://x/"}}`, "E_APP_PORT"},
		"bad step-up":     {`{"apiVersion":2,"id":"app.bad6","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":8080,"stepUpPaths":["api"]}}`, "E_APP_IDENTITY"},
		"distribution":    {`{"apiVersion":2,"id":"app.bad7","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":8080},"distribution":"secret"}`, "E_MANIFEST"},
		"unknown app key": {`{"apiVersion":2,"id":"app.bad8","name":"x","version":"1","capabilities":["app.proxy"],"app":{"port":8080,"host":"10.0.0.1"}}`, "E_MANIFEST_FIELD"},
	} {
		files := map[string]string{"addon.json": tc.manifest, "p.html": "<p>x</p>"}
		if r := addonPost(admin, "/api/addons/install", addonZip(t, files)); r.Code != 400 || r.Body["code"] != tc.code || r.Body["hint"] == "" {
			t.Errorf("%s: want 400 %s with a hint, got %d %s", name, tc.code, r.Code, r.Raw)
		}
	}
	// A personal addon cannot run an app.
	if r := addonPost(admin, "/api/addons/install?scope=personal", addonAppZip(t, "app.mine", 8080, "")); r.Code == 200 {
		addonReq(admin, "POST", "/api/addons/~app.mine/enable", "")
		in := addonReq(admin, "POST", "/api/addons/~app.mine/instances", `{"name":"Mine"}`)
		if r := addonReq(admin, "GET", fmt.Sprintf("/api/addons/~app.mine/instances/%v/app", in.Body["id"]), ""); r.Code != 403 || r.Body["code"] != "E_APP_TUNNEL" {
			t.Errorf("personal app: want 403 E_APP_TUNNEL, got %d %s", r.Code, r.Raw)
		}
	}
	// Lint knows the app block and private distribution.
	rep := addonLintArchive(t.Context(), addonAppZip(t, "app.lint", 8080, ""))
	codes := map[string]bool{}
	for _, d := range rep.Diagnostics {
		codes[d.Code] = true
	}
	if !rep.OK || !codes["E_APP_TUNNEL"] || !codes["E_PRIVATE"] || len(rep.Permissions) == 0 || rep.Permissions[len(rep.Permissions)-1] != "app:8080:identity" {
		t.Errorf("lint report: %+v", rep)
	}
}

func TestAddonAppProxy(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "app-admin", true)
	viewer := newTestUser(t, srv, "app-viewer", false)
	sshAddr := startTestSSHServer(t)
	connID := admin.addConnection("demo-api", sshAddr)
	port, seen := fakeInternalApp(t)

	lo := 41000 + int(time.Now().UnixNano()%500)
	if _, err := setSetting("addon_app_ports", fmt.Sprintf("%d-%d", lo, lo+50)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("addon_app_ports", "18780-18879"); setSetting("addon_app_domain", "") })

	if r := addonPost(admin, "/api/addons/install", addonAppZip(t, "demo.app", port, "")); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", "/api/addons/demo.app/enable", ""); r.Code != 200 {
		t.Fatalf("enable: %d %s", r.Code, r.Raw)
	}
	in := addonReq(admin, "POST", "/api/addons/demo.app/instances", `{"name":"Server A","shared":true}`)
	if in.Code != 200 {
		t.Fatalf("instance: %d %s", in.Code, in.Raw)
	}
	iid := int(in.Body["id"].(float64))
	base := fmt.Sprintf("/api/addons/demo.app/instances/%d/app", iid)
	t.Cleanup(func() { addonAppStop(iid, "") })

	if r := addonReq(admin, "POST", base+"/open", "{}"); r.Code != 409 || r.Body["code"] != "E_APP_TUNNEL" {
		t.Fatalf("open before configuration: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(viewer, "PUT", base, fmt.Sprintf(`{"conn_id":%d}`, connID)); r.Code != 403 {
		t.Fatalf("a non-admin configured a shared instance: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base, `{"conn_id":999999}`); r.Code != 400 {
		t.Fatalf("unknown connection accepted: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base, fmt.Sprintf(`{"conn_id":%d,"admins":["role:admin"],"operators":["bad entry"]}`, connID)); r.Code != 400 {
		t.Fatalf("bad role entry accepted: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base, fmt.Sprintf(`{"conn_id":%d,"admins":["role:admin"],"operators":["role:operator"]}`, connID)); r.Code != 200 {
		t.Fatalf("configure: %d %s", r.Code, r.Raw)
	}
	key := addonAppKey(iid)
	if len(key) != 64 {
		t.Fatalf("instance key not created: %q", key)
	}

	open := addonReq(admin, "POST", base+"/open", "{}")
	if open.Code != 200 || open.Body["role"] != "admin" {
		t.Fatalf("open: %d %s", open.Code, open.Raw)
	}
	enter := open.Body["url"].(string)
	origin := open.Body["origin"].(string)
	u, _ := url.Parse(origin)
	if p, _ := strconv.Atoi(u.Port()); p < lo || p > lo+50 {
		t.Fatalf("origin %s is not on a port from App ports", origin)
	}

	anon := appBrowser(t)
	if code, _, _ := appGet(t, anon, "GET", origin+"/", nil); code != 401 {
		t.Fatalf("the app origin answered without a WRM session: %d", code)
	}
	b := appBrowser(t)
	// The WRM session cookie of the host reaches the app port too (cookies ignore ports):
	// the proxy must not pass it on.
	b.Jar.SetCookies(u, []*http.Cookie{{Name: sessionCookieName, Value: admin.cookie.Value, Path: "/"}})
	code, body, h := appGet(t, b, "GET", enter, map[string]string{"X-WRM-User": "mallory", "Authorization": "Bearer forged"})
	if code != 200 || !strings.Contains(body, "internal app GET /") {
		t.Fatalf("enter: %d %s", code, body)
	}
	if h.Get("X-Frame-Options") != "" || !strings.Contains(strings.Join(h.Values("Content-Security-Policy"), " "), "frame-ancestors "+strings.TrimRight(srv.URL, "/")) {
		t.Fatalf("frame headers: %v", h)
	}
	if code, _, _ := appGet(t, appBrowser(t), "GET", enter, nil); code != 401 {
		t.Fatalf("a ticket worked twice: %d", code)
	}
	got := <-seen
	if got.Get("X-WRM-User") != "app-admin" || got.Get("X-WRM-Role") != "admin" || got.Get("X-WRM-Instance") != strconv.Itoa(iid) ||
		got.Get("Authorization") != "Bearer "+key || strings.Contains(got.Get("Cookie"), "wrm") {
		t.Fatalf("identity headers: %v", got)
	}
	// The app's HttpOnly cookie is kept under the instance prefix and comes back unprefixed;
	// its attempt to set WRM's cookie is dropped.
	names := map[string]bool{}
	for _, c := range b.Jar.Cookies(u) {
		names[c.Name] = true
	}
	if !names[fmt.Sprintf("a%d_sid", iid)] || names["sid"] {
		t.Fatalf("cookies in the browser: %v", names)
	}
	for _, c := range b.Jar.Cookies(u) {
		if c.Name == sessionCookieName && c.Value == "evil" {
			t.Fatal("the app replaced WRM's session cookie")
		}
	}
	appGet(t, b, "GET", origin+"/page", nil)
	if got := <-seen; !strings.Contains(got.Get("Cookie"), "sid=s1") {
		t.Fatalf("app cookie not returned: %v", got.Get("Cookie"))
	}

	// WebSocket through the proxy.
	d := websocket.Dialer{Jar: b.Jar, HandshakeTimeout: 10 * time.Second}
	ws, _, err := d.Dial(strings.Replace(origin, "http", "ws", 1)+"/ws", nil)
	if err != nil {
		t.Fatalf("websocket: %v", err)
	}
	ws.WriteMessage(websocket.TextMessage, []byte("ping"))
	if _, msg, err := ws.ReadMessage(); err != nil || string(msg) != "echo:ping" {
		t.Fatalf("websocket echo: %q %v", msg, err)
	}
	ws.Close()

	// A change is audited.
	if code, _, _ := appGet(t, b, "POST", origin+"/api/v1/outputs/1/restart", nil); code != 200 {
		t.Fatalf("operator POST: %d", code)
	}
	<-seen
	var n int
	for i := 0; i < 40 && n == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='addon.app_request' AND details LIKE '%restart%'`).Scan(&n)
	}
	if n == 0 {
		t.Fatal("POST through the app was not audited")
	}

	// Step-up: changes need a fresh confirmation within the configured hours.
	addonReq(admin, "PUT", base, fmt.Sprintf(`{"conn_id":%d,"admins":["role:admin"],"operators":[],"step_up_hours":2}`, connID))
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	addonAppForgetAccess()
	if code, body, _ := appGet(t, b, "POST", origin+"/api/v1/outputs/1/restart", nil); code != 403 || !strings.Contains(body, "step_up") {
		t.Fatalf("step-up not asked: %d %s", code, body)
	}
	if st := addonReq(admin, "GET", base+"/status", ""); st.Body["step_up_wanted"] != true || st.Body["online"] != true {
		t.Fatalf("status: %s", st.Raw)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	if code, _, _ := appGet(t, b, "POST", origin+"/api/v1/outputs/1/restart", nil); code != 200 {
		t.Fatalf("after step-up: %d", code)
	}
	<-seen

	// A viewer reads but cannot change.
	vo := addonReq(viewer, "POST", base+"/open", "{}")
	if vo.Code != 200 || vo.Body["role"] != "viewer" {
		t.Fatalf("viewer open: %d %s", vo.Code, vo.Raw)
	}
	vb := appBrowser(t)
	if code, _, _ := appGet(t, vb, "GET", vo.Body["url"].(string), nil); code != 200 {
		t.Fatalf("viewer enter: %d", code)
	}
	if got := <-seen; got.Get("X-WRM-Role") != "viewer" {
		t.Fatalf("viewer role header: %v", got)
	}
	if code, _, _ := appGet(t, vb, "DELETE", origin+"/api/v1/x", nil); code != 403 {
		t.Fatalf("viewer changed something: %d", code)
	}

	// Signing out of WRM ends access to the app.
	db.Exec(`DELETE FROM auth_sessions WHERE user_id=?`, viewer.userID)
	addonAppForgetAccess()
	if code, _, _ := appGet(t, vb, "GET", origin+"/", nil); code != 401 {
		t.Fatalf("app still open after sign-out: %d", code)
	}

	// The page of WRM may frame app origins.
	resp := admin.do("GET", "/", nil, "")
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-src 'self' https://127.0.0.1:*") {
		t.Fatalf("WRM CSP: %s", resp.Header.Get("Content-Security-Policy"))
	}

	// Host mode: app-<instance>.<domain> on WRM's own listener.
	if _, err := setSetting("addon_app_domain", "apps.example.com"); err != nil {
		t.Fatal(err)
	}
	ho := addonReq(admin, "POST", base+"/open", "{}")
	hu, _ := url.Parse(ho.Body["url"].(string))
	if !strings.HasPrefix(hu.Host, fmt.Sprintf("app-%d.apps.example.com", iid)) {
		t.Fatalf("host mode url: %s", hu)
	}
	hb := appBrowser(t)
	hb.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, _ := http.NewRequest("GET", srv.URL+hu.RequestURI(), nil)
	req.Host = hu.Host
	res, err := hb.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	var ck *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == addonAppCookieName+strconv.Itoa(iid) {
			ck = c
		}
	}
	if res.StatusCode != http.StatusSeeOther || ck == nil || !ck.HttpOnly {
		t.Fatalf("host mode enter: %d %v", res.StatusCode, res.Cookies())
	}
	req, _ = http.NewRequest("GET", srv.URL+"/", nil)
	req.Host = hu.Host
	req.AddCookie(ck)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	hb2, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(hb2), "internal app") {
		t.Fatalf("host mode request: %d %s", res.StatusCode, hb2)
	}
	<-seen
	req, _ = http.NewRequest("GET", srv.URL+"/", nil)
	req.Host = "app-999999.apps.example.com"
	req.AddCookie(ck)
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("another instance's host accepted the cookie: %d", res.StatusCode)
	}

	// Rotating the key changes what the app receives, and is audited.
	if r := addonReq(admin, "POST", base+"/rotate", "{}"); r.Code != 200 || addonAppKey(iid) == key {
		t.Fatalf("rotate: %d %s", r.Code, r.Raw)
	}
	var out map[string]interface{}
	json.Unmarshal([]byte(addonReq(admin, "GET", base, "").Raw), &out)
	if out["configured"] != true || out["conn_name"] != "demo-api" {
		t.Fatalf("config view: %v", out)
	}
}

// addonsJSPanelSandboxOK: panels never get allow-same-origin. Only the app.proxy frame does
// (loadApp), because its origin is a separate port or host name, never WRM's.
func addonsJSPanelSandboxOK(js string) bool {
	switch strings.Count(js, "allow-same-origin") {
	case 0:
		return true
	case 1:
		i, a, b := strings.Index(js, "allow-same-origin"), strings.Index(js, "async function loadApp("), strings.Index(js, "async function appStatus(")
		return a > 0 && a < i && i < b
	}
	return false
}
