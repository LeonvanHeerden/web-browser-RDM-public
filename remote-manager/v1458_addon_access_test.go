package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// a58Browser is the browser in the window of an app; every host is the WRM test server.
func a58Browser(t *testing.T, srvURL string) *http.Client {
	b := appBrowser(t)
	addr := strings.TrimPrefix(srvURL, "http://")
	b.Transport = &http.Transport{DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, addr)
	}}
	return b
}

// The app of a protected server: the window, the reads of panels and the tools of AI clients all
// need the just-in-time access.
func TestV1458AddonAppNeedsAccess(t *testing.T) {
	e := newMCPEnv(t)
	keepJIT(t)
	setSetting("require_step_up", "0")
	t.Setenv("WRM_AI_MCP_SCOPES", mcpDefaultScopes+",addon_tools")
	liveSet(t, "addon_app_domain", "a58-apps.example.com")
	connID := e.user.addConnection("a58-prod", startTestSSHServer(t))
	var mu sync.Mutex
	seen := map[string]int{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		seen[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		fmt.Fprint(w, `{"ok":true}`)
	})}
	go app.Serve(ln)
	t.Cleanup(func() { app.Close() })
	reached := func(what string) int {
		mu.Lock()
		defer mu.Unlock()
		return seen[what]
	}
	port := ln.Addr().(*net.TCPAddr).Port
	manifest := fmt.Sprintf(`{"apiVersion":2,"id":"a58.jit","name":"Demo","version":"1.0.0","capabilities":["app.proxy","mcp.tools"],
		"app":{"port":%d,"identity":true,"readPaths":["/api/v1/*"]},
		"mcp":{"tools":[{"name":"status","description":"Read","path":"/api/v1/status"}]}}`, port)
	if r := addonPost(e.admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest})); r.Code != 200 {
		t.Fatalf("install: %s", r.Raw)
	}
	addonReq(e.admin, "POST", "/api/addons/a58.jit/enable", "")
	in := addonReq(e.admin, "POST", "/api/addons/a58.jit/instances", `{"name":"Main","shared":true}`)
	iid := int(in.Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	base := fmt.Sprintf("/api/addons/a58.jit/instances/%d/app", iid)
	addonAppSaveConf(iid, addonAppConf{ConnID: connID, Operators: []string{"user:" + usernameOf(e.user.userID)}, RatePerMin: 1000, Concurrent: 10})

	tok, _ := e.pat("ask", []string{"read_logs", "addon_tools"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.open("demo-api")
	tool := func() (string, bool) {
		return c.call("addon_a58_jit_status", map[string]interface{}{"session_id": sid, "instance": "Main"})
	}

	setSetting("jit_enabled", "1")
	jitCreateRule(t, e.admin, map[string]interface{}{"scope_kind": "connection", "scope_value": itoa(connID), "approvers": "operators"})
	const needs = "Just-in-time access is required"
	if r := addonReq(e.user, "POST", base+"/open", "{}"); r.Code != 403 || !strings.Contains(r.Raw, needs) {
		t.Errorf("open without access: %d %s", r.Code, r.Raw)
	}
	if addonAppRT(iid).transportUp(addonAppLoadConf(iid)) {
		t.Error("a refused open logged in to the server")
	}
	if r := addonReq(e.user, "POST", base+"/http", `{"path":"/api/v1/status"}`); r.Code != 403 || !strings.Contains(r.Raw, needs) {
		t.Errorf("a read of a panel without access: %d %s", r.Code, r.Raw)
	}
	if text, isErr := tool(); !isErr || !strings.Contains(text, needs) {
		t.Errorf("an AI tool without access: error=%v %s", isErr, text)
	}
	if n := reached("GET /api/v1/status"); n != 0 {
		t.Fatalf("the app got %d requests without access", n)
	}

	req := jitRequestAccess(t, e.user, map[string]interface{}{"conn_id": connID, "reason": "maintenance"})
	if code := e.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	if r := addonReq(e.user, "POST", base+"/open", "{}"); r.Code != 200 {
		t.Errorf("open with access: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(e.user, "POST", base+"/http", `{"path":"/api/v1/status"}`); r.Code != 200 {
		t.Errorf("a read of a panel with access: %d %s", r.Code, r.Raw)
	}
	if text, isErr := tool(); isErr {
		t.Errorf("an AI tool with access: %s", text)
	}
	if n := reached("GET /api/v1/status"); n != 2 {
		t.Errorf("the app got %d requests with access, want 2", n)
	}
}

// Somebody who becomes an auditor loses the open window of an app, whose cookie is not the one of
// the sign-in.
func TestV1458AddonAppOfNewAuditor(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "a58-aud-admin", true)
	user := newTestUser(t, srv, "a58-aud-user", false)
	a := newLTApp(t, admin, "a58.aud", admin.addConnection("a58-aud", startTestSSHServer(t)), true, "role:operator")
	open := addonReq(user, "POST", a.base()+"/open", "{}")
	b := a58Browser(t, srv.URL)
	if code, body, _ := appGet(t, b, "GET", open.Body["url"].(string), nil); code != 200 {
		t.Fatalf("open: %d %s", code, body)
	}
	setRole(t, user.userID, userRoleAuditor)
	addonAppForgetAccess()
	if code, body, _ := appGet(t, b, "GET", open.Body["origin"].(string)+"/data", nil); code != 401 {
		t.Errorf("the app of a new auditor: %d %s", code, body)
	}
}

// Why an app cannot be reached names servers and addresses inside: only administrators and the
// owner of the connection read it.
func TestV1458AddonAppErrorText(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "a58-err-owner", false)
	admin := newTestUser(t, srv, "a58-err-admin", true)
	user := newTestUser(t, srv, "a58-err-user", false)
	connID := owner.addConnection("a58-payroll", "127.0.0.1:1")
	conf := addonAppConf{ConnID: connID}
	for _, tc := range []struct {
		who  *testClient
		full bool
	}{{user, false}, {owner, true}, {admin, true}} {
		rt := &addonAppRuntime{iid: 987001}
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://app.example.com/", nil)
		r = r.WithContext(contextWithAppReq(r, &addonAppReq{uid: tc.who.userID, iid: 987001}))
		addonAppProxy(rt, conf, 8080).ServeHTTP(rec, r)
		body := rec.Body.String()
		if rec.Code != 502 || !strings.Contains(body, "E_APP_TUNNEL") || !strings.Contains(body, "The app cannot be reached") {
			t.Fatalf("%d %s", rec.Code, body)
		}
		if got := strings.Contains(body, "a58-payroll") || strings.Contains(body, "127.0.0.1"); got != tc.full {
			t.Errorf("%s reads the cause: %v, want %v (%s)", usernameOf(tc.who.userID), got, tc.full, body)
		}
	}
	// The other ways to the app, through the API.
	a := newLTApp(t, admin, "a58.err", admin.addConnection("a58-err", "192.0.2.1:22"), true, "role:operator")
	addonAppSaveConf(a.iid, addonAppConf{ConnID: connID, Operators: []string{"role:operator"}, RatePerMin: 1000, Concurrent: 10})
	if r := addonReq(user, "POST", a.base()+"/open", "{}"); r.Code != 502 || strings.Contains(r.Raw, "a58-payroll") || strings.Contains(r.Raw, "127.0.0.1") {
		t.Errorf("open: %d %s", r.Code, r.Raw)
	}
	inst, w := addonInstance{ID: a.iid}, httptest.NewRecorder()
	addonAppHTTPHandler(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"path":"/x"}`)), user.userID, addonRecord{App: &addonApp{Port: 8080, ReadPaths: []string{"/x"}}}, inst)
	if w.Code != 502 || strings.Contains(w.Body.String(), "a58-payroll") || strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Errorf("a read of a panel: %d %s", w.Code, w.Body)
	}
}

// The origins of apps are behind the access mode, on their host name and on their port.
func TestV1458AddonAppAccessMode(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "a58-mode-admin", true)
	a := newLTApp(t, admin, "a58.mode", admin.addConnection("a58-mode", startTestSSHServer(t)), true)
	host := "app-" + strconv.Itoa(a.iid) + "." + getSetting("addon_app_domain")
	router := newRouter()
	port := addonAppPortHandler(a.iid)
	ask := func(h http.Handler, host, from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://"+host+"/x", nil)
		r.RemoteAddr = from
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const outside = "203.0.113.9:4000"
	check := func(mode string, refused bool) {
		t.Helper()
		for name, w := range map[string]*httptest.ResponseRecorder{
			"host name": ask(router, host, outside), "port": ask(port, "wrm.example.com:9001", outside)} {
			// 401 is the answer of the app proxy to a browser without its cookie
			if want := map[bool]int{true: 403, false: 401}[refused]; w.Code != want {
				t.Errorf("%s, %s: %d %s, want %d", mode, name, w.Code, w.Body, want)
			}
		}
	}
	liveSet(t, "access_mode", "any")
	check("any", false)
	liveSet(t, "access_allow_cidrs", "192.0.2.0/24")
	liveSet(t, "access_mode", "allowlist")
	check("allowlist", true)
	if w := ask(port, "wrm.example.com:9001", "192.0.2.7:4000"); w.Code != 401 {
		t.Errorf("an allowed address: %d %s", w.Code, w.Body)
	}
	liveSet(t, "access_mode", "proxy")
	check("proxy", true)
}

// The app reads its identity headers only from WRM, however a browser spells them.
func TestV1458AddonAppHeaderSpelling(t *testing.T) {
	h := http.Header{}
	for _, k := range []string{"X-WRM-Role", "X_WRM_Role", "x_wrm-user", "X.WRM.User", "X_Forwarded_For", "x-wrm_instance"} {
		h[k] = []string{"forged"}
	}
	own := "X-Demo_Header" // not canonical on purpose
	h[own] = []string{"kept"}
	h["X-Forwarded-For"] = []string{"set by WRM"}
	addonAppRewriteHeaders(h, &addonAppReq{uid: 7, iid: 3, acc: addonAppAccess{username: "demo", role: "viewer",
		rec: addonRecord{App: &addonApp{Identity: true}}}})
	for k, v := range h {
		if v[0] == "forged" {
			t.Errorf("the app got %s", k)
		}
	}
	if h[own] == nil || h["X-Forwarded-For"] == nil || h.Get("X-WRM-Role") != "viewer" {
		t.Errorf("headers of the app: %v", h)
	}
}

// A path the app may read as one of stepUpPaths needs the confirmation, whatever its spelling.
func TestV1458AddonAppStepUpPaths(t *testing.T) {
	app := &addonApp{StepUpPaths: []string{"/api/v1/admin", "/setup/*"}}
	for p, want := range map[string]bool{
		"/api/v1/admin": true, "/api/v1/admin/x": true, "/api/v1/admin/": true, "/setup/x": true, "/setup": true,
		"//api/v1/admin/x": true, "/api//v1/admin/x": true, "/api/v1/./admin/x": true, "/api/v1/x/../admin": true, "/api/v1/Admin/x": true,
		"/api/v1%2fadmin": true, "/api;a=1/v1/admin": true, `/api/v1\admin`: true,
		"/": false, "/api/v1/status": false, "/api/v1/administrators": false, "/static/": false, "/my file.txt": false,
	} {
		if got := addonAppNeedsStepUp(app, p, false); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
	// The proxy asks with the decoded path.
	u, _ := url.Parse("http://app.example.com/api/v1/%61dmin/x")
	if !addonAppNeedsStepUp(app, u.Path, false) {
		t.Error("an encoded letter")
	}
	if none := (&addonApp{}); addonAppNeedsStepUp(none, "//x", true) || !addonAppNeedsStepUp(none, "/x", false) {
		t.Error("without a list every change needs the confirmation, and no reading")
	}
}

func contextWithAppReq(r *http.Request, req *addonAppReq) context.Context {
	return context.WithValue(r.Context(), addonAppCtxKey{}, req)
}
