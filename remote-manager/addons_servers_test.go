package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// servers.read, connection fields and secrets, and the server list pushed to an app.

func TestAddonServersAndConnectionFields(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "srv-admin", true)
	other := newTestUser(t, srv, "srv-other", false)
	sshAddr := startTestSSHServer(t)

	// The fake app records what WRM pushes.
	pushed := make(chan []byte, 8)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/api/v1/wrm/destinations" {
			b, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(401)
				return
			}
			pushed <- b
		}
		w.Write([]byte("{}"))
	})}
	go app.Serve(ln)
	t.Cleanup(func() { app.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	appConn := admin.addConnection("demo-api", sshAddr)
	dest := admin.addConnection("demo-web", "203.0.113.10:22")
	plain := admin.addConnection("demo-db", "203.0.113.11:22")
	db.Exec(`UPDATE connections SET tags='ingest,lab' WHERE id=?`, dest)
	db.Exec(`UPDATE connections SET tags='lab' WHERE id=?`, plain)
	otherConn := other.addConnection("demo-other", "203.0.113.12:22")
	db.Exec(`UPDATE connections SET tags='ingest' WHERE id=?`, otherConn)

	// Fields and secrets on a connection: owner only, secrets never returned.
	if r := addonReq(other, "PUT", fmt.Sprintf("/api/connections/%d/addon-fields", dest), `{"fields":{"demo.env":"x"}}`); r.Code != 404 {
		t.Fatalf("another user changed the fields: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", fmt.Sprintf("/api/connections/%d/addon-fields", dest), `{"fields":{"Bad Key":"x"}}`); r.Code != 400 {
		t.Fatalf("bad field name accepted: %d", r.Code)
	}
	body := `{"fields":{"demo.env":"test","demo.url":"rtmp://ingest.example.com/live","other.note":"n"},"secrets":{"demo_key":"s3cr3t-value"}}`
	if r := addonReq(admin, "PUT", fmt.Sprintf("/api/connections/%d/addon-fields", dest), body); r.Code != 200 {
		t.Fatalf("save fields: %d %s", r.Code, r.Raw)
	}
	g := addonReq(admin, "GET", fmt.Sprintf("/api/connections/%d/addon-fields", dest), "")
	if g.Code != 200 || strings.Contains(g.Raw, "s3cr3t") || !strings.Contains(g.Raw, `"demo_key"`) || !strings.Contains(g.Raw, "ingest.example.com") {
		t.Fatalf("fields view: %d %s", g.Code, g.Raw)
	}
	var stored string
	db.QueryRow(`SELECT value FROM connection_secrets WHERE conn_id=? AND name='demo_key'`, dest).Scan(&stored)
	if stored == "" || strings.Contains(stored, "s3cr3t") {
		t.Fatalf("secret not encrypted at rest: %q", stored)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='connection.addon_fields' AND details NOT LIKE '%s3cr3t%'`).Scan(&n)
	if n == 0 {
		t.Fatal("field change not audited (or audited with the secret)")
	}

	// Manifest rules.
	bad := `{"apiVersion":2,"id":"srv.bad","name":"x","version":"1","capabilities":["ui.panel","servers.read"],"ui":{"panel":"p.html"},"servers":{"tags":["ingest"],"secrets":["demo_key"]}}`
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": bad, "p.html": "<p>x</p>"})); r.Code != 400 {
		t.Fatalf("secrets for a panel accepted: %d %s", r.Code, r.Raw)
	}

	manifest := fmt.Sprintf(`{"apiVersion":2,"id":"demo.srv","name":"Demo","version":"1.0.0","capabilities":["ui.panel","app.proxy","servers.read"],
		"ui":{"panel":"p.html"},"app":{"port":%d,"identity":true},
		"servers":{"tags":["ingest"],"fields":["demo.*"],"secrets":["demo_key"],"push":"/api/v1/wrm/destinations"}}`, port)
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest, "p.html": "<p>x</p>"})); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.srv/enable", "")
	in := addonReq(admin, "POST", "/api/addons/demo.srv/instances", `{"name":"A","shared":true}`)
	iid := int(in.Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	base := fmt.Sprintf("/api/addons/demo.srv/instances/%d", iid)

	// Panel side: only the viewer's tagged connections, only declared fields, no secrets.
	r := addonReq(admin, "GET", base+"/servers", "")
	if r.Code != 200 || !strings.Contains(r.Raw, "demo-web") || strings.Contains(r.Raw, "demo-db") || strings.Contains(r.Raw, "other.note") ||
		strings.Contains(r.Raw, "s3cr3t") || strings.Contains(r.Raw, "203.0.113") || !strings.Contains(r.Raw, "demo.env") {
		t.Fatalf("server list: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(other, "GET", base+"/servers", ""); r.Code != 200 || !strings.Contains(r.Raw, "demo-other") || strings.Contains(r.Raw, "demo-web") {
		t.Fatalf("other user's list: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "GET", base+"/servers?tag=lab", ""); r.Code != 403 {
		t.Fatalf("undeclared tag allowed: %d", r.Code)
	}
	setSetting("addon_servers", "admins")
	if r := addonReq(other, "GET", base+"/servers", ""); r.Code != 403 || r.Body["code"] != "E_SERVERS_OFF" {
		t.Fatalf("policy not applied: %d %s", r.Code, r.Raw)
	}
	setSetting("addon_servers", "all")

	// App side: opening the window pushes the configuring admin's list with the secrets.
	if r := addonReq(admin, "PUT", base+"/app", fmt.Sprintf(`{"conn_id":%d}`, appConn)); r.Code != 200 {
		t.Fatalf("configure: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", base+"/app/open", "{}"); r.Code != 200 {
		t.Fatalf("open: %d %s", r.Code, r.Raw)
	}
	var got struct {
		Instance int               `json:"instance"`
		Servers  []addonServerItem `json:"servers"`
	}
	select {
	case b := <-pushed:
		json.Unmarshal(b, &got)
	case <-time.After(15 * time.Second):
		t.Fatal("nothing pushed to the app")
	}
	if got.Instance != iid || len(got.Servers) != 1 || got.Servers[0].Name != "demo-web" || got.Servers[0].Secrets["demo_key"] != "s3cr3t-value" ||
		got.Servers[0].Fields["demo.url"] != "rtmp://ingest.example.com/live" || got.Servers[0].Fields["other.note"] != "" {
		t.Fatalf("pushed list: %+v", got)
	}
	// A change pushes again.
	addonReq(admin, "PUT", fmt.Sprintf("/api/connections/%d/addon-fields", dest), `{"fields":{"demo.env":"prod"}}`)
	select {
	case b := <-pushed:
		if !strings.Contains(string(b), `"prod"`) {
			t.Fatalf("second push: %s", b)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("change not pushed")
	}
	if r := addonReq(admin, "GET", base+"/app", ""); !strings.Contains(r.Raw, `"status":"ok"`) {
		t.Fatalf("push state: %s", r.Raw)
	}
	// Deleting the connection removes its fields and secrets.
	admin.do("DELETE", fmt.Sprintf("/api/connections/%d", dest), nil, "").Body.Close()
	db.QueryRow(`SELECT COUNT(*) FROM connection_secrets WHERE conn_id=?`, dest).Scan(&n)
	if n != 0 {
		t.Fatal("secrets left after the connection was deleted")
	}
}
