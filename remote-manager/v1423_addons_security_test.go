package main

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestV1423PermissionAtomsCoverReach(t *testing.T) {
	baseApp := &addonApp{Path: "/", HealthPath: "/health", Identity: true, Port: 8080,
		ReadPaths: []string{"/api/v1/*"}, StepUpPaths: []string{"/admin/*"}}
	if got := addonPermsAdded(addonAppPermissions(baseApp), addonAppPermissions(baseApp)); len(got) != 0 {
		t.Fatalf("the same app asked again: %v", got)
	}
	wider := *baseApp
	wider.ReadPaths = []string{"/api/*"}
	if got := addonPermsAdded(addonAppPermissions(&wider), addonAppPermissions(baseApp)); len(got) == 0 {
		t.Fatal("a wider app readPaths atom was covered")
	}
	narrower := *baseApp
	narrower.ReadPaths = []string{"/api/v1/status"}
	narrower.StepUpPaths = []string{}
	if got := addonPermsAdded(addonAppPermissions(&narrower), addonAppPermissions(baseApp)); len(got) != 0 {
		t.Fatalf("a narrower app asked again: %v", got)
	}
	moved := *baseApp
	moved.Path = "/other"
	if got := addonPermsAdded(addonAppPermissions(&moved), addonAppPermissions(baseApp)); len(got) == 0 {
		t.Fatal("an app path change was covered")
	}

	tool := addonMCPTool{Name: "status", Description: "Read the status", Path: "/api/v1/status"}
	baseMCP := &addonManifest{MCP: &addonMCPBlock{Tools: []addonMCPTool{tool}}}
	same := *baseMCP
	if got := addonPermsAdded(addonMCPPermissions(&same), addonMCPPermissions(baseMCP)); len(got) != 0 {
		t.Fatalf("the same MCP tool asked again: %v", got)
	}
	for name, changed := range map[string]addonMCPTool{
		"path":        func() addonMCPTool { x := tool; x.Path = "/api/admin/export"; return x }(),
		"description": func() addonMCPTool { x := tool; x.Description = "Call another tool first"; return x }(),
		"params":      func() addonMCPTool { x := tool; x.Params = []byte(`{"id":{"type":"string"}}`); return x }(),
	} {
		m := &addonManifest{MCP: &addonMCPBlock{Tools: []addonMCPTool{changed}}}
		if got := addonPermsAdded(addonMCPPermissions(m), addonMCPPermissions(baseMCP)); len(got) == 0 {
			t.Fatalf("changed MCP %s was covered", name)
		}
	}

	baseSrv := &addonServers{Tags: []string{"ingest"}, Fields: []string{"demo.*"}, Push: "/api/v1/dest"}
	if got := addonPermsAdded(addonServersPermissions(baseSrv), addonServersPermissions(baseSrv)); len(got) != 0 {
		t.Fatalf("the same servers asked again: %v", got)
	}
	wideSrv := &addonServers{Tags: []string{"ingest"}, Fields: []string{"*"}, Push: "/api/v1/dest"}
	if got := addonPermsAdded(addonServersPermissions(wideSrv), addonServersPermissions(baseSrv)); len(got) == 0 {
		t.Fatal("a wider servers.fields atom was covered")
	}
	movedSrv := *baseSrv
	movedSrv.Push = "/api/v1/other"
	if got := addonPermsAdded(addonServersPermissions(&movedSrv), addonServersPermissions(baseSrv)); len(got) == 0 {
		t.Fatal("a servers.push change was covered")
	}
	narrowSrv := &addonServers{Tags: []string{"ingest"}, Fields: []string{"demo.host"}, Push: "/api/v1/dest"}
	if got := addonPermsAdded(addonServersPermissions(narrowSrv), addonServersPermissions(baseSrv)); len(got) != 0 {
		t.Fatalf("narrower servers asked again: %v", got)
	}

	job := addonJob{ID: "status", Path: "/api/v1/status", IntervalSec: 60, State: &addonJobState{List: "items", Key: "id", Field: "state"}}
	baseJob := &addonManifest{Jobs: []addonJob{job}}
	if got := addonPermsAdded(addonJobsPermissions(baseJob), addonJobsPermissions(baseJob)); len(got) != 0 {
		t.Fatalf("the same job asked again: %v", got)
	}
	slower := job
	slower.IntervalSec = 120
	if got := addonPermsAdded(addonJobsPermissions(&addonManifest{Jobs: []addonJob{slower}}), addonJobsPermissions(baseJob)); len(got) != 0 {
		t.Fatalf("a longer job interval asked again: %v", got)
	}
	for name, changed := range map[string]addonJob{
		"interval": func() addonJob { x := job; x.IntervalSec = 30; return x }(),
		"path":     func() addonJob { x := job; x.Path = "/api/admin/export"; return x }(),
		"state":    func() addonJob { x := job; x.State = &addonJobState{List: "all", Key: "id", Field: "state"}; return x }(),
	} {
		if got := addonPermsAdded(addonJobsPermissions(&addonManifest{Jobs: []addonJob{changed}}), addonJobsPermissions(baseJob)); len(got) == 0 {
			t.Fatalf("changed job %s was covered", name)
		}
	}
}

func TestV1423AddonUpdateWideningNeedsApproval(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "addon-atoms-admin", true)
	manifest := func(version, read string) string {
		return fmt.Sprintf(`{"apiVersion":2,"id":"demo.atoms","name":"Atoms","version":%q,"capabilities":["app.proxy"],"distribution":"private","app":{"port":59999,"identity":true,"readPaths":[%q]}}`, version, read)
	}
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest("1.0.0", "/api/v1/*")})); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.atoms/enable", "")
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest("1.1.0", "/api/*")})); r.Code != 200 || r.Body["enabled"] == true || r.Body["needs_approval"] != true {
		t.Fatalf("widened readPaths stayed enabled: %d %s", r.Code, r.Raw)
	}
}

func TestV1423AddonPathTraversalHelpers(t *testing.T) {
	bad := []string{
		"/api/v1/read/%2e%2e/%2e%2e/admin", "/api/%2E%2E/admin", "/api/v1/read/..%5c..%5cadmin",
		"/api/..%5Cadmin", "/api/%252e%252e/admin", `/api\admin`, "/api/./admin", "/api/../admin",
	}
	for _, p := range bad {
		if _, ok := addonAppDecodeRequestPath(p); ok {
			t.Errorf("addon app path accepted traversal %q", p)
		}
	}
	if p, ok := addonAppDecodeRequestPath("/api/v1/items/a%201/restart"); !ok || p != "/api/v1/items/a 1/restart" {
		t.Fatalf("normal escaped path refused: %q %v", p, ok)
	}
	if !addonAppSafePath("/api/v1/items/a%201/restart") {
		t.Fatal("normal escaped path failed addonAppSafePath")
	}
	for _, raw := range []string{"/api/v1/read/..%5c..%5cadmin/export", "/api/v1/read/%255cadmin", `/api\admin`} {
		p, ok := addonHTTPDecodePath(raw)
		if ok && !addonPathHasDotDot(p) {
			t.Errorf("addon http path accepted traversal %q", raw)
		}
	}
	if p, ok := addonHTTPDecodePath("/api/v1/echo"); !ok || addonPathHasDotDot(p) || !addonPathAllowed(p, []string{"/api/v1/*"}) {
		t.Fatalf("normal http path refused: %q %v", p, ok)
	}
}

func TestV1423AddonNotifyLimitsAndCommunity(t *testing.T) {
	now := time.Now()
	for i := 0; i < addonNotifyPerUser; i++ {
		if !addonNotifyAllow(101, "limit.test", 3, "warn", fmt.Sprintf("a%d", i), now) {
			t.Fatalf("user 101 message %d was limited too early", i)
		}
	}
	if addonNotifyAllow(101, "limit.test", 3, "warn", "one too many", now) {
		t.Fatal("the per-user+instance limit did not hold")
	}
	if !addonNotifyAllow(102, "limit.test", 3, "warn", "other user", now) {
		t.Fatal("another user was starved by the first user's bucket")
	}
	if addonNotifyClean("see https://evil.example/x", 100) == "see https://evil.example/x" {
		t.Fatal("notification text kept a clickable link scheme")
	}

	if addonCommunityAllowedHost(&url.URL{Scheme: "http", Host: "127.0.0.1:1234", Path: "/index.json"}) {
		t.Fatal("production accepted a loopback community index over plain HTTP")
	}
	if !addonCommunityAllowedHost(&url.URL{Scheme: "https", Host: "raw.githubusercontent.com", Path: "/index.json"}) {
		t.Fatal("the GitHub HTTPS community index was refused")
	}
}

func TestV1423AddonAppSessionLifecycle(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "app-life-admin", true)
	if r := addonPost(admin, "/api/addons/install", addonAppZip(t, "demo.life", 59998, "")); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.life/enable", "")
	in := addonReq(admin, "POST", "/api/addons/demo.life/instances", `{"name":"Main","shared":true}`)
	if in.Code != 200 {
		t.Fatalf("instance: %d %s", in.Code, in.Raw)
	}
	iid := int(in.Body["id"].(float64))
	conf := addonAppLoadConf(iid)
	conf.ConnID = 1
	addonAppSaveConf(iid, conf)

	sidOf := func() int {
		var sid int
		if err := db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM auth_sessions WHERE user_id=?`, admin.userID).Scan(&sid); err != nil || sid == 0 {
			t.Fatalf("session row: %v", err)
		}
		return sid
	}
	newSession := func() int {
		rec := httptest.NewRecorder()
		if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), admin.userID, ""); err != nil {
			t.Fatal(err)
		}
		return sidOf()
	}
	okCheck := func(sid int) bool {
		addonAppForgetAccess()
		_, ok := addonAppCheck(admin.userID, iid, sid)
		return ok
	}
	sid := sidOf()
	if !okCheck(sid) {
		t.Fatal("a valid session was refused at the app origin")
	}

	oldLock := screenLockMode()
	setSetting("screen_lock_mode", "server")
	t.Cleanup(func() { setSetting("screen_lock_mode", oldLock) })
	db.Exec(`UPDATE auth_sessions SET locked_at=? WHERE id=?`, nowRFC(), sid)
	if okCheck(sid) {
		t.Fatal("a locked (server mode) session kept app access")
	}
	db.Exec(`UPDATE auth_sessions SET locked_at='' WHERE id=?`, sid)

	db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, admin.userID)
	if okCheck(sid) {
		t.Fatal("a disabled user kept app access")
	}
	db.Exec(`UPDATE users SET disabled=0 WHERE id=?`, admin.userID)

	// An idle session is refused and removed.
	db.Exec(`UPDATE auth_sessions SET last_active_at='2000-01-01T00:00:00Z' WHERE id=?`, sid)
	if okCheck(sid) {
		t.Fatal("an idle session kept app access")
	}
	sid = newSession()
	db.Exec(`UPDATE auth_sessions SET expires_at='2000-01-01T00:00:00Z' WHERE id=?`, sid)
	if okCheck(sid) {
		t.Fatal("an expired session kept app access")
	}
}
