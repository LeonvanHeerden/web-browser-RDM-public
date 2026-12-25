package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
)

// f632Fail makes one kind of write fail until the returned function is called.
func f632Fail(t *testing.T, when string) func() {
	t.Helper()
	if _, err := db.Exec(`CREATE TRIGGER f632_unread ` + when + ` BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
		t.Skip("needs SQLite: ", err)
	}
	return func() { db.Exec(`DROP TRIGGER IF EXISTS f632_unread`) }
}

// A vault credential attached to a proxy by an import is as good as one attached in the dialog:
// whoever chooses the proxy's address reads it.
func TestV14632ImportProxyCredentialNeedsStepUp(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-u-step", false)
	var cr struct{ ID int }
	if code := u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "demo-login", "username": "demo", "password": "pw-123456"}, &cr); code != 200 {
		t.Fatalf("credential: %d", code)
	}
	old := getSetting("require_step_up")
	setSetting("require_step_up", "1")
	defer setSetting("require_step_up", old)
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, u.userID)
	proxy := map[string]interface{}{"name": "p1", "kind": "socks5", "host": "proxy.example.com", "port": 1080}
	var out map[string]interface{}
	saved := map[string]interface{}{"credential_id": cr.ID}
	for k, v := range proxy {
		saved[k] = v
	}
	if code := u.jsonDo("POST", "/api/proxies", saved, &out); code != 403 || out["step_up"] != true {
		t.Fatalf("the dialog: %d %v", code, out)
	}
	proxy["credential_ref"] = "demo-login"
	out = nil
	code := u.jsonDo("POST", "/api/config/import", map[string]interface{}{"proxies": []interface{}{proxy}}, &out)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM proxies WHERE owner_id=? AND credential_id IS NOT NULL`, u.userID).Scan(&n)
	if code != 403 || out["step_up"] != true || n != 0 {
		t.Errorf("the import: %d %v, %d proxies with the credential", code, out, n)
	}
}

// What the import of WRM's own export cannot store is said: all of it, or nothing.
func TestV14632ConfigImportSaysWhatIsMissing(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-u-imp", false)
	off := false
	notes, jump := "runbook", 7
	data := map[string]interface{}{
		"folders":     []Folder{{ID: 1, Name: "F"}},
		"proxies":     []proxyExport{{Name: "p1", Kind: "socks5", Host: "proxy.example.com", Port: 1080}},
		"tunnels":     []tunnelDef{{ID: 1, ConnID: 7, Name: "db", Kind: "local", BindHost: "127.0.0.1", TargetHost: "db", TargetPort: 80, StartMode: "manual"}},
		"snippets":    []Snippet{{Name: "s1", Command: "uptime", Scope: "all"}},
		"connections": []Connection{{ID: 7, Name: "demo-api", Protocol: "SSH", Host: "api.example.com", Username: "u", AuthMethod: "PASSWORD", Notes: &notes, ProxyRef: "p1", Monitor: &off}, {ID: 8, Name: "demo-web", Protocol: "SSH", Host: "web.example.com", Username: "u", AuthMethod: "PASSWORD", JumpID: &jump, ProxyRef: "gone"}},
	}
	count := func(table string) (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE user_id=?`, u.userID).Scan(&n)
		return n
	}
	for what, trigger := range map[string]string{
		"a connection": `BEFORE INSERT ON connections WHEN NEW.name='demo-web'`,
		"a jump host":  `BEFORE UPDATE OF jump_conn_id ON connections`,
		"notes":        `BEFORE UPDATE OF notes ON connections`,
		"a tunnel":     `BEFORE INSERT ON connection_tunnels`,
	} {
		drop := f632Fail(t, trigger)
		var out map[string]interface{}
		code := u.jsonDo("POST", "/api/config/import", data, &out)
		drop()
		if code != 503 || count("connections")+count("folders")+count("connection_tunnels") != 0 {
			t.Errorf("%s not stored: %d %v; %d connections, %d folders are there", what, code, out, count("connections"), count("folders"))
		}
		db.Exec(`DELETE FROM connection_tunnels WHERE user_id=?`, u.userID)
		db.Exec(`DELETE FROM connections WHERE user_id=?`, u.userID)
		db.Exec(`DELETE FROM folders WHERE user_id=?`, u.userID)
	}
	db.Exec(`DELETE FROM proxies WHERE owner_id=?`, u.userID)
	db.Exec(`DELETE FROM snippets WHERE user_id=?`, u.userID)
	// After the connections are in, what is left out is counted.
	for what, x := range map[string]struct {
		trigger           string
		noProxy, noStored int
	}{
		"nothing fails":   {`BEFORE DELETE ON proxies`, 1, 0},
		"a proxy":         {`BEFORE INSERT ON proxies`, 2, 1},
		"the proxy's use": {`BEFORE UPDATE OF proxy_id ON connections`, 2, 0},
		"a snippet":       {`BEFORE INSERT ON snippets`, 1, 1},
	} {
		drop := f632Fail(t, x.trigger)
		var out map[string]int
		code := u.jsonDo("POST", "/api/config/import", data, &out)
		drop()
		if code != 200 || out["imported"] != 2 || out["no_proxy"] != x.noProxy || out["not_stored"] != x.noStored {
			t.Errorf("%s: %d %v", what, code, out)
		}
		if what == "nothing fails" {
			c := connByName(t, u.userID, "demo-api")
			if c.ProxyID == nil || derefInt(connByName(t, u.userID, "demo-web").JumpID) != c.ID {
				t.Errorf("imported: %+v", c)
			}
			var back struct{ Connections []Connection }
			u.jsonDo("GET", "/api/config/export", nil, &back)
			if len(back.Connections) != 2 || back.Connections[0].Monitor == nil || *back.Connections[0].Monitor || back.Connections[1].Monitor != nil {
				t.Errorf("monitoring that is off does not survive an export and import: %+v", back.Connections)
			}
		}
		for _, q := range []string{`DELETE FROM connection_tunnels WHERE user_id=?`, `DELETE FROM connections WHERE user_id=?`, `DELETE FROM folders WHERE user_id=?`, `DELETE FROM snippets WHERE user_id=?`, `DELETE FROM proxies WHERE owner_id=?`} {
			db.Exec(q, u.userID)
		}
	}
}

// f632App is an addon with an app behind a test SSH server, its shared instance configured and its
// window open in a browser of its own.
func f632App(t *testing.T, admin *testClient, id string, port int, manifest string) (base string, iid int, browser *http.Client, origin string) {
	t.Helper()
	conn := admin.addConnection(id, startTestSSHServer(t))
	lo := 42000 + int(time.Now().UnixNano()%500)
	if _, err := setSetting("addon_app_ports", fmt.Sprintf("%d-%d", lo, lo+50)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("addon_app_ports", "18780-18879") })
	manifest = strings.NewReplacer("$ID", id, "$PORT", strconv.Itoa(port)).Replace(manifest)
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest, "p.html": "<p>x</p>"})); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/"+id+"/enable", "")
	iid = int(addonReq(admin, "POST", "/api/addons/"+id+"/instances", `{"name":"A","shared":true}`).Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	base = fmt.Sprintf("/api/addons/%s/instances/%d", id, iid)
	if r := addonReq(admin, "PUT", base+"/app", fmt.Sprintf(`{"conn_id":%d,"admins":["role:admin"],"step_up_hours":2}`, conn)); r.Code != 200 {
		t.Fatalf("configure: %d %s", r.Code, r.Raw)
	}
	open := addonReq(admin, "POST", base+"/app/open", "{}")
	if open.Code != 200 {
		t.Fatalf("open: %d %s", open.Code, open.Raw)
	}
	browser, origin = appBrowser(t), open.Body["origin"].(string)
	if code, body, _ := appGet(t, browser, "GET", open.Body["url"].(string), nil); code != 200 {
		t.Fatalf("enter: %d %s", code, body)
	}
	return base, iid, browser, origin
}

const f632AppManifest = `{"apiVersion":2,"id":"$ID","name":"Demo","version":"1.0.0","capabilities":["ui.panel","app.proxy","servers.read","jobs"],
	"ui":{"panel":"p.html"},"app":{"port":$PORT,"identity":true,"healthPath":"/api/v1/health","readPaths":["/api/v1/*"],"stepUpPaths":["/api/v1/admin"]},
	"servers":{"tags":["ingest"],"fields":["demo.*"],"secrets":["demo_key"],"push":"/api/v1/push"},
	"jobs":[{"id":"status","path":"/api/v1/status","intervalSec":3600}]}`

// A path that no request can be made of ended all of WRM: the list of servers is sent in the background.
func TestV14632AddonPathThatIsNoURL(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-path", true)
	bad := strings.NewReplacer("$ID", "demo.badpath", "$PORT", "8080", "/api/v1/push", "/api/%zz").Replace(f632AppManifest)
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": bad, "p.html": "<p>x</p>"})); r.Code != 400 {
		t.Errorf("installed with push /api/%%zz: %d %s", r.Code, r.Raw)
		addonRemoveCore(admin.userID, "demo.badpath")
	}
	port, _ := fakeInternalApp(t)
	_, iid, _, _ := f632App(t, admin, "demo.oldpath", port, f632AppManifest)
	// One that is installed already.
	if _, err := db.Exec(`UPDATE addons SET manifest=REPLACE(REPLACE(manifest,'/api/v1/push','/api/%zz'),'/api/v1/health','/a%') WHERE id='demo.oldpath'`); err != nil {
		t.Fatal(err)
	}
	acc, _ := addonAppInstanceRecord(iid)
	if acc.rec.Servers == nil || acc.rec.Servers.Push != "/api/%zz" || acc.rec.App.HealthPath != "/a%" {
		t.Fatalf("the manifest is not changed: %+v", acc.rec)
	}
	for what, f := range map[string]func() bool{
		"servers.push": func() bool { return addonServersPush(iid, true) != nil },
		"healthPath": func() bool {
			return !addonAppHealth(addonAppRT(iid), acc.conf, &addonApp{Port: port, HealthPath: "/a%"}, iid)
		},
	} {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s: panic: %v", what, p)
				}
			}()
			if !f() {
				t.Errorf("%s: no error", what)
			}
		}()
	}
}

// What the proxy of an app checks holds for everything that goes through it.
func TestV14632AddonAppProxyUpgradeAndStepUp(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-up", true)
	var tunnels atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			w.Write([]byte("{}"))
			return
		}
		tunnels.Add(1)
		c, _, _ := w.(http.Hijacker).Hijack()
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+r.Header.Get("Upgrade")+"\r\n\r\nraw")
	}))
	defer app.Close()
	base, iid, b, origin := f632App(t, admin, "demo.upgrade", app.Listener.Addr().(*net.TCPAddr).Port, f632AppManifest)
	u, _ := url.Parse(origin)
	cookies := ""
	for _, c := range b.Jar.Cookies(u) {
		cookies += c.Name + "=" + c.Value + "; "
	}
	for _, proto := range []string{"demo", "h2c", "websocket, demo", "websocket"} {
		c, err := net.Dial("tcp", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(c, "GET /x HTTP/1.1\r\nHost: %s\r\nCookie: %s\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", u.Host, cookies, proto)
		line, _ := bufio.NewReader(c).ReadString('\n')
		c.Close()
		if strings.Contains(line, " 101 ") || line == "" {
			t.Errorf("Upgrade: %s: %q", proto, line)
		}
	}
	if n := tunnels.Load(); n != 0 {
		t.Errorf("%d raw connections to an app without WebSocket", n)
	}

	// A panel reads a path that asks for a confirmation in the window of the app.
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	if r := addonReq(admin, "POST", base+"/app/http", `{"path":"/api/v1/status"}`); r.Code != 200 {
		t.Errorf("a path without it: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", base+"/app/http", `{"path":"/api/v1/admin/keys"}`); r.Code != 403 {
		t.Errorf("read without the confirmation: %d %s", r.Code, r.Raw)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	if r := addonReq(admin, "POST", base+"/app/http", `{"path":"/api/v1/admin/keys"}`); r.Code != 200 {
		t.Errorf("read with it: %d %s", r.Code, r.Raw)
	}

	// Who still holds a runtime that was stopped opens nothing with it: nobody would close it.
	rt := addonAppRT(iid)
	addonAppStop(iid, "")
	if cl, err := rt.sshClient(addonAppLoadConf(iid).ConnID, true); err == nil {
		cl.Close()
		t.Error("a stopped app logged in to its server again")
	}
}

// Several writers change parts of the configuration of an app; none puts back what another changed.
func TestV14632AddonAppConfKeepsOtherChanges(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-conf", true)
	port, _ := fakeInternalApp(t)
	base, iid, _, _ := f632App(t, admin, "demo.conf", port, f632AppManifest)
	addonAppStop(iid, "")
	was := addonAppLoadConf(iid)
	was.Port, was.Operators = 0, []string{"role:operator"}
	addonAppSaveConf(iid, was)
	stale := addonAppLoadConf(iid) // the window opens (a slow login follows) …
	now := stale
	now.Operators = []string{} // … and an administrator takes a role away
	addonAppSaveConf(iid, now)
	if _, err := addonAppListen(iid, &stale, false); err != nil {
		t.Fatal(err)
	}
	if c := addonAppLoadConf(iid); len(c.Operators) != 0 || c.Port == 0 {
		t.Errorf("after the port was stored: operators %v, port %d", c.Operators, c.Port)
	}
	key := addonAppKey(iid)
	if addonAppEnsureKey(iid, "x") != nil || addonAppKey(iid) != key || key == "" {
		t.Error("the key of the app changed")
	}

	addonAppChangeConf(iid, func(c *addonAppConf) { c.PausedJobs = []string{"status"} })
	drop := f632Fail(t, `BEFORE UPDATE OF app_conf ON addon_instances`)
	defer drop()
	if r := addonReq(admin, "POST", base+"/jobs/status/resume", ""); r.Code != 503 {
		t.Errorf("resumed although it was not stored: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "PUT", base+"/notify/routes", `{"min_level":"warn","routes":[]}`); r.Code != 503 {
		t.Errorf("routes changed although it was not stored: %d %s", r.Code, r.Raw)
	}
}

// An unreadable list is not an empty one: the app would drop its servers.
func TestV14632AddonServerListUnreadable(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-srv", true)
	var pushed atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			pushed.Add(1)
		}
		w.Write([]byte("{}"))
	}))
	defer app.Close()
	conn := admin.addConnection("demo-web", "203.0.113.10:22")
	db.Exec(`UPDATE connections SET tags='ingest' WHERE id=?`, conn)
	fields := fmt.Sprintf("/api/connections/%d/addon-fields", conn)
	if r := addonReq(admin, "PUT", fields, `{"fields":{"demo.env":"test"},"secrets":{"demo_key":"s3cr3t"}}`); r.Code != 200 {
		t.Fatalf("fields: %d %s", r.Code, r.Raw)
	}
	base, iid, _, _ := f632App(t, admin, "demo.list", app.Listener.Addr().(*net.TCPAddr).Port, f632AppManifest)
	for i := 0; i < 100 && pushed.Load() == 0; i++ { // the opening sends it
		time.Sleep(50 * time.Millisecond)
	}
	before := pushed.Load()
	for _, table := range []string{"connection_fields", "connection_secrets"} {
		if _, err := db.Exec(`ALTER TABLE ` + table + ` RENAME TO f632_away`); err != nil {
			t.Fatal(err)
		}
		err := addonServersPush(iid, true)
		view := addonReq(admin, "GET", fields, "")
		list := addonReq(admin, "GET", base+"/servers", "")
		db.Exec(`ALTER TABLE f632_away RENAME TO ` + table)
		if err == nil || pushed.Load() != before {
			t.Errorf("%s unreadable: pushed anyway (%v)", table, err)
		}
		if view.Code != 503 || table == "connection_fields" && list.Code != 503 {
			t.Errorf("%s unreadable: the form %d %s, the panel %d %s", table, view.Code, view.Raw, list.Code, list.Raw)
		}
	}
	drop := f632Fail(t, `BEFORE INSERT ON connection_fields`)
	r := addonReq(admin, "PUT", fields, `{"fields":{"demo.env":"prod"},"secrets":{"demo_key":""}}`)
	drop()
	if g := addonReq(admin, "GET", fields, ""); r.Code != 503 || !strings.Contains(g.Raw, `"test"`) || !strings.Contains(g.Raw, "demo_key\",\"updated_at") && !strings.Contains(g.Raw, `"name":"demo_key"`) {
		t.Errorf("not stored: %d %s; now %s", r.Code, r.Raw, g.Raw)
	}
}

// The history of an instance ends with the newest runs, also when it holds more than one answer.
func TestV14632AddonHistoryNewest(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-hist", true)
	port, _ := fakeInternalApp(t)
	base, iid, _, _ := f632App(t, admin, "demo.hist", port, f632AppManifest)
	start := time.Now().UTC().Add(-20 * time.Hour)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20100 {
		if _, err := tx.Exec(`INSERT INTO addon_job_history (instance_id, job_id, at, ok, status, ms, summary) VALUES (?,?,?,1,200,1,'')`, iid, "status", start.Add(time.Duration(i)*time.Second).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Points []struct{ At string }
	}
	json.Unmarshal([]byte(addonReq(admin, "GET", base+"/history", "").Raw), &out)
	if len(out.Points) != 20000 || out.Points[19999].At != start.Add(20099*time.Second).Format(time.RFC3339) || out.Points[0].At > out.Points[1].At {
		t.Errorf("%d points, the last one %+v", len(out.Points), out.Points[len(out.Points)-1:])
	}
	items, _, err := addonJobItems([]byte(`{"list":[{"id":1234567,"state":"down"}]}`), &addonJobState{List: "list", Key: "id", Field: "state"})
	if err != nil || items["1234567"] != "down" {
		t.Errorf("items: %v %v", items, err)
	}
}

// The index says which addon the archive is. Another one would replace an addon that is enabled.
func TestV14632CommunityArchiveIsTheListedAddon(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-comm", true)
	addonPost(admin, "/api/addons/install", addonV2Zip(t, "demo.mine", "1.0.0", ""))
	defer addonRemoveCore(admin.userID, "demo.mine")
	addonReq(admin, "POST", "/api/addons/demo.mine/enable", "")
	other := addonV2Zip(t, "demo.mine", "9.0.0", "")
	sum := sha256.Sum256(other)
	mux := http.NewServeMux()
	site := httptest.NewServer(mux)
	defer site.Close()
	mux.HandleFunc("/a.zip", func(w http.ResponseWriter, r *http.Request) { w.Write(other) })
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"addons": []interface{}{map[string]interface{}{"id": "demo.clock", "name": "Clock", "version": "9.0.0", "license": "MIT",
			"capabilities": []string{"ui.panel"}, "trust": "reviewed", "url": site.URL + "/a.zip", "sha256": hex.EncodeToString(sum[:])}}})
	})
	index, loop := addonCommunityIndex, addonCommunityAllowLoopback
	forget := func() { addonCommunityCache.at, addonCommunityCache.list = time.Time{}, nil }
	addonCommunityIndex, addonCommunityAllowLoopback = site.URL+"/index.json", true
	forget()
	defer func() { addonCommunityIndex, addonCommunityAllowLoopback = index, loop; forget() }()
	r := addonReq(admin, "POST", "/api/addons/community/install", `{"id":"demo.clock"}`)
	if rec, _ := addonGet("demo.mine"); r.Code != 409 || rec.Version != "1.0.0" {
		t.Errorf("the entry demo.clock installed demo.mine: %d %s, now %s", r.Code, r.Raw, rec.Version)
	}
}

// An assistant can change a draft while a person reads it.
func TestV14632DraftInstalledIsTheOneShown(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-draft", true)
	const id = "demo.draft"
	files := map[string]string{"addon.json": addonV2Manifest(id, "1.0.0", ""), "panel.html": addonV2Panel, "ocean.css": ":root{}", "a.png": "\x89PNG\x00\x01", "b.png": "\x89PNG\x00\x02", "c.png": "\x89PNG\x00\x03"}
	save := func() {
		t.Helper()
		if _, err := addonDraftSave(context.Background(), id, files, false); err != nil {
			t.Fatal(err)
		}
	}
	save()
	defer addonDraftRemove(id)
	base := "/api/addons/drafts/" + id
	if r := addonReq(admin, "POST", base+"/install", ""); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	defer addonRemoveCore(admin.userID, id)
	if d := addonReq(admin, "GET", base+"/diff", ""); strings.Contains(d.Raw, "Binary") || !strings.Contains(d.Raw, "(no changes)") {
		t.Errorf("the same files: %s", d.Raw)
	}
	files["b.png"] += "x"
	files["d.png"] = "\x89PNG\x00\x04"
	delete(files, "c.png")
	save()
	shown := addonReq(admin, "GET", base+"/diff", "")
	if !strings.Contains(shown.Raw, "Binary file b.png changed") || !strings.Contains(shown.Raw, "Binary file c.png removed") || !strings.Contains(shown.Raw, "Binary file d.png added") ||
		strings.Contains(shown.Raw, "a.png") || strings.Contains(shown.Raw, "(no changes)") {
		t.Errorf("changed binary files: %s", shown.Raw)
	}
	hash, _ := shown.Body["hash"].(string)
	files["panel.html"] = strings.Replace(addonV2Panel, "v2 panel", "something else", 1)
	save()
	if r := addonReq(admin, "POST", base+"/install", fmt.Sprintf(`{"hash":%q}`, hash)); r.Code != 409 || r.Body["code"] != "E_CHANGED" {
		t.Errorf("installed another draft than the one shown: %d %s", r.Code, r.Raw)
	}
	hash, _ = addonReq(admin, "GET", base+"/diff", "").Body["hash"].(string)
	if r := addonReq(admin, "POST", base+"/install", fmt.Sprintf(`{"hash":%q}`, hash)); r.Code != 200 || hash == "" {
		t.Errorf("the one shown: %d %s", r.Code, r.Raw)
	}
}

// The web access of an addon: an answer that breaks off is no answer, and a changed value ends the
// calls that are kept.
func TestV14632AddonHTTPBrokenAnswer(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-http", true)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\nonly a part")
		c.Close()
	}))
	defer site.Close()
	addonPost(admin, "/api/addons/install", addonHTTPZip(t, "demo.broken", "1.0.0", strconv.Quote(site.URL)))
	defer addonRemoveCore(admin.userID, "demo.broken")
	addonReq(admin, "POST", "/api/addons/demo.broken/enable", fmt.Sprintf(`{"private":[%q]}`, site.URL))
	addonReq(admin, "POST", "/api/addons/demo.broken/http", fmt.Sprintf(`{"private":[%q]}`, site.URL))
	iid := int(addonReq(admin, "POST", "/api/addons/demo.broken/instances", `{"name":"m"}`).Body["id"].(float64))
	if r := addonProxy(admin, "demo.broken", iid, map[string]interface{}{"method": "GET", "url": site.URL + "/api/echo"}); r.Code != 502 || r.Body["code"] != "E_HTTP_UPSTREAM" {
		t.Errorf("half an answer: %d %s", r.Code, r.Raw)
	}

	var wg sync.WaitGroup
	started, end := make(chan bool), make(chan bool)
	wg.Go(func() {
		addonHTTPCoalesced("777|a", func() (addonHTTPResult, error) {
			started <- true
			<-end
			return addonHTTPResult{Status: 200, Body: "old"}, nil
		})
	})
	<-started
	wg.Go(func() { addonHTTPForgetCache(777) }) // the race detector watches
	close(end)
	wg.Wait()
	addonHTTPForgetCache(777)
	started, end = make(chan bool), make(chan bool)
	wg.Go(func() {
		addonHTTPCoalesced("777|a", func() (addonHTTPResult, error) {
			started <- true
			<-end
			return addonHTTPResult{Status: 200, Body: "old"}, nil
		})
	})
	<-started
	addonHTTPForgetCache(777) // a new value is stored
	time.AfterFunc(200*time.Millisecond, func() { close(end) })
	if res, _ := addonHTTPCoalesced("777|a", func() (addonHTTPResult, error) { return addonHTTPResult{Status: 200, Body: "new"}, nil }); res.Body != "new" {
		t.Errorf("a request after the change got the answer to the old value")
	}
	wg.Wait()
	addonHTTPForgetCache(777)
}

// What the database does not do is not reported as done.
func TestV14632AddonInstanceWritesThatFail(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-write", true)
	addonPost(admin, "/api/addons/install", addonV2Zip(t, "demo.store", "1.0.0", ""))
	defer addonRemoveCore(admin.userID, "demo.store")
	addonReq(admin, "POST", "/api/addons/demo.store/enable", "")
	iid := int(addonReq(admin, "POST", "/api/addons/demo.store/instances", `{"name":"m"}`).Body["id"].(float64))
	base := fmt.Sprintf("/api/addons/demo.store/instances/%d", iid)
	addonReq(admin, "PUT", base+"/store/a", `"kept"`)
	for _, x := range []struct{ trigger, method, path, body string }{
		{`BEFORE UPDATE OF name ON addon_instances`, "PATCH", base, `{"name":"n"}`},
		{`BEFORE DELETE ON addon_store`, "DELETE", base + "/store/a", ""},
		{`BEFORE DELETE ON addon_instances`, "DELETE", base, ""},
	} {
		drop := f632Fail(t, x.trigger)
		r := addonReq(admin, x.method, x.path, x.body)
		drop()
		if r.Code != 503 {
			t.Errorf("%s %s although it was not stored: %d %s", x.method, x.path, r.Code, r.Raw)
		}
	}
	if g := addonReq(admin, "GET", base+"/store/a", ""); g.Body["value"] != "kept" {
		t.Errorf("an instance that is not removed lost its values: %d %s", g.Code, g.Raw)
	}
	db.Exec(`ALTER TABLE addon_store RENAME TO f632_away`)
	for _, p := range []string{"/store", "/store/a", "/export"} {
		if r := addonReq(admin, "GET", base+p, ""); r.Code != 503 {
			t.Errorf("GET %s from an unreadable store: %d %q", p, r.Code, r.Raw)
		}
	}
	db.Exec(`ALTER TABLE f632_away RENAME TO addon_store`)

	// The store is full at the same number of bytes, however it is filled.
	value := `"` + strings.Repeat("š", 15000) + `"` // 30002 bytes, 15002 characters
	stored := 0
	for i := range 20 {
		if r := addonReq(admin, "PUT", fmt.Sprintf("%s/store/k%02d", base, i), value); r.Code == 200 {
			stored++
		}
	}
	all := addonReq(admin, "GET", base+"/store", "")
	if used, quota := all.Body["used"].(float64), all.Body["quota"].(float64); used > quota || stored == 0 {
		t.Errorf("%d values stored: %v of %v bytes", stored, used, quota)
	}
	if r := addonReq(admin, "POST", base+"/import", addonReq(admin, "GET", base+"/export", "").Raw); r.Code != 200 {
		t.Errorf("the export of the store does not go back in: %d %s", r.Code, r.Raw)
	}
}

// The cancelled value of a secret is gone, or the answer says that it is not.
func TestV14632AddonSecretNotCleared(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-u-sec", true)
	manifest := addonHTTPManifest("demo.secret", "1.0.0", `"https://example.com"`, "")
	addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest, "panel.html": addonV2Panel}))
	defer addonRemoveCore(admin.userID, "demo.secret")
	addonReq(admin, "POST", "/api/addons/demo.secret/enable", `{}`)
	iid := int(addonReq(admin, "POST", "/api/addons/demo.secret/instances", `{"name":"m"}`).Body["id"].(float64))
	rec, _ := addonGet("demo.secret")
	if len(rec.HTTP.secretSpecs()) == 0 {
		t.Skip("the test manifest has no secrets")
	}
	path := fmt.Sprintf("/api/addons/demo.secret/instances/%d/secrets/%s", iid, rec.HTTP.secretSpecs()[0].Name)
	if r := addonReq(admin, "PUT", path, `{"value":"demo:value"}`); r.Code != 200 {
		t.Fatalf("set: %d %s", r.Code, r.Raw)
	}
	drop := f632Fail(t, `BEFORE DELETE ON addon_secrets`)
	r := addonReq(admin, "DELETE", path, "")
	drop()
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='addon.http_auth_cleared' AND user_id=?`, admin.userID).Scan(&n)
	if r.Code != 503 || n != 0 {
		t.Errorf("cleared although it is still there: %d %s, %d audit entries", r.Code, r.Raw, n)
	}
}

// Rows that do not fit are not left out in silence.
func TestV14632TableTooLong(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-u-csv", false)
	parse := func(text string) (int, map[string]interface{}) {
		var out map[string]interface{}
		code := u.jsonDo("POST", "/api/inventory/parse", map[string]interface{}{"file_name": "a.csv", "data": base64.StdEncoding.EncodeToString([]byte(text))}, &out)
		return code, out
	}
	if code, out := parse("name;host\n" + strings.Repeat("a;h\n", maxInventoryRows)); code != 200 || out["total"] != float64(maxInventoryRows) {
		t.Errorf("a table that fits: %d %v", code, out["total"])
	}
	if code, out := parse("name;host\n" + strings.Repeat("a;h\n", maxInventoryRows+1)); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "split") {
		t.Errorf("one row too many: %d, %v rows", code, out["total"])
	}
	if code, out := parse(strings.Repeat(",", xlsxMaxCells+1)); code != 400 {
		t.Errorf("%d columns: %d", xlsxMaxCells, code)
	} else if !strings.Contains(fmt.Sprint(out["error"]), "cells") {
		t.Errorf("columns: %v", out)
	}
	left := xlsxMaxBytes
	sheet := `<worksheet><sheetData>` + strings.Repeat(`<row><c><v>7</v></c></row>`, maxInventoryRows) + `<row><c s="4"/></row>%s</sheetData></worksheet>`
	for tail, want := range map[string]bool{"": false, `<row><c s="1"/><c><v>1</v></c></row>`: true} {
		if rows, more, err := xlsxSheet(strings.NewReader(fmt.Sprintf(sheet, tail)), &left, nil); err != nil || len(rows) != maxInventoryRows || more != want {
			t.Errorf("a sheet with %q after the last row: %d rows, more %v, %v", tail, len(rows), more, err)
		}
	}
}

func TestV14632TagsNotStored(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-u-tag", false)
	a, b := u.addConnection("demo-api", "203.0.113.10:22"), u.addConnection("demo-web", "203.0.113.11:22")
	drop := f632Fail(t, fmt.Sprintf(`BEFORE UPDATE OF tags ON connections WHEN NEW.id=%d AND NEW.tags<>''`, b))
	defer drop()
	var out map[string]interface{}
	code := u.jsonDo("POST", "/api/connections/bulk", map[string]interface{}{"action": "tag", "ids": []int{a, b}, "add": []string{"lab"}}, &out)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM connections WHERE user_id=? AND tags<>''`, u.userID).Scan(&n)
	if code != 503 || n != 0 {
		t.Errorf("tags that are not stored: %d %v, %d connections have them", code, out, n)
	}
	drop()
	if code := u.jsonDo("POST", "/api/connections/bulk", map[string]interface{}{"action": "tag", "ids": []int{a, b}, "add": []string{"lab"}}, &out); code != 200 || out["changed"] != 2.0 {
		t.Errorf("tags: %d %v", code, out)
	}
}

// The name that a compiler writes into a module is not shared by the modules that run.
func TestV14632AddonModulesOfOneName(t *testing.T) {
	newTestServer(t)
	name := append(wasmLeb(3), "wrm"...)
	custom := append(append(wasmLeb(4), "name"...), append([]byte{0}, append(wasmLeb(uint32(len(name))), name...)...)...)
	bin := append(addonStarterWASM(`{"ok":true}`, []string{"status"}), wasmSection(0, custom)...)
	const id = "demo.named"
	manifest := `{"id":"demo.named","name":"Named","version":"1.0.0","capabilities":["ui.panel","server.wasm"],"ui":{"panel":"panel.html"},"server":{"module":"plugin.wasm","exports":["status"]}}`
	if _, _, err := addonInstallArchive(context.Background(), nil, 1, addonZip(t, map[string]string{"addon.json": manifest, "panel.html": "<p>x</p>", "plugin.wasm": string(bin)}), "test"); err != nil {
		t.Fatal(err)
	}
	defer addonRemoveCore(1, id)
	rec, _ := addonGet(id)
	if out, err := addonCallWASM(context.Background(), rec, "status", nil); err != nil || out != `{"ok":true}` {
		t.Errorf("a module that calls itself wrm: %q %v", out, err)
	}
}

// The saved access to a NetBox stays when the new one cannot be stored, and a field without a value
// makes no tag.
func TestV14632NetboxSourceAndEnvironment(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-u-nb", false)
	saveNetboxSource(u.userID, netboxQuery{URL: "https://netbox.example.com", Token: "t-old"})
	drop := f632Fail(t, `BEFORE INSERT ON inventory_sources`)
	saveNetboxSource(u.userID, netboxQuery{URL: "https://netbox.example.com", Token: "t-new"})
	drop()
	if q, ok := loadNetboxSource(u.userID); !ok || q.Token != "t-old" {
		t.Errorf("the saved NetBox is gone: %v %+v", ok, q)
	}
	base, _ := url.Parse("https://netbox.example.com")
	for in, want := range map[string]string{`{"value":null,"label":null}`: "", `{"value":"prod","label":"Production"}`: "prod", `{"value":"","label":"Test"}`: "Test", `null`: "", `"dev"`: "dev"} {
		var o nbObject
		if err := json.Unmarshal([]byte(`{"id":1,"name":"demo-web","custom_fields":{"env":`+in+`}}`), &o); err != nil {
			t.Fatal(err)
		}
		if r := netboxRowFrom(o, "device", base, netboxQuery{EnvField: "env"}); r.Env != want {
			t.Errorf("%s: %q", in, r.Env)
		}
	}
}

// An addon writes one line to the log of WRM, not lines that look like WRM's own.
func TestV14632AddonLogIsOneLine(t *testing.T) {
	newTestServer(t)
	ctx := context.Background()
	rt, err := addonWASMRuntime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := rt.CompileModule(ctx, wasmConstModule("a\n2026/01/01 00:00:00 AUDIT b"))
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close(ctx)
	mod, err := rt.InstantiateModule(ctx, code, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close(ctx)
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	addonWASMLog(ctx, mod, 8, 28)
	log.SetOutput(old)
	if n := strings.Count(buf.String(), "\n"); n != 1 || !strings.Contains(buf.String(), "AUDIT") {
		t.Errorf("%d lines: %q", n, buf.String())
	}
}

// A change that reads first waits for the others that write, instead of ending with "database is
// locked".
func TestV14632TransactionsWaitForEachOther(t *testing.T) {
	newTestServer(t)
	for _, key := range []string{"_f632_a", "_f632_b", "_f632_c", "_f632_d"} {
		if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES (?, '0')`, key); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DELETE FROM app_settings WHERE key=?`, key)
	}
	var wg sync.WaitGroup
	var failed atomic.Int64
	var last atomic.Value
	for _, key := range []string{"_f632_a", "_f632_b", "_f632_c", "_f632_d"} {
		wg.Go(func() {
			for range 50 {
				if err := inTx(func(tx *allOrNothing) {
					n := 0
					tx.scan(`SELECT CAST(value AS INTEGER) FROM app_settings WHERE key=?`, []interface{}{key}, &n)
					tx.Exec(`UPDATE app_settings SET value=? WHERE key=?`, strconv.Itoa(n+1), key)
				}); err != nil {
					failed.Add(1)
					last.Store(err.Error())
				}
			}
		})
	}
	wg.Wait()
	if failed.Load() > 0 {
		t.Errorf("%d of 200 changes failed, the last with: %v", failed.Load(), last.Load())
	}
}
