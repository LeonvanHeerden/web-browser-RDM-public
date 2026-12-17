package main

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func diagStepByID(t *testing.T, steps interface{}, id string) map[string]interface{} {
	t.Helper()
	list, _ := steps.([]interface{})
	for _, it := range list {
		m, _ := it.(map[string]interface{})
		if m["id"] == id {
			return m
		}
	}
	t.Fatalf("diagnostic step %q not found in %v", id, steps)
	return nil
}

// v14.27.0: connection diagnostics explain each stage of a successful SSH test, show the
// route and the login source, and never return the password.
func TestV1427ConnectionDiagnosticsSuccess(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "diag-ok", false)
	sshAddr := startTestSSHServer(t)
	var res map[string]interface{}
	code := u.jsonDo("POST", "/api/connections/test", map[string]interface{}{
		"name": "diag-ok", "protocol": "SSH", "host": sshAddr, "username": testSSHUser, "auth_method": "PASSWORD", "password": testSSHPass,
	}, &res)
	if code != 200 || res["ok"] != true {
		t.Fatalf("test connection: %d %v", code, res)
	}
	for _, id := range []string{"route", "tcp", "ssh", "hostkey", "auth", "session"} {
		s := diagStepByID(t, res["steps"], id)
		if s["status"] != "ok" {
			t.Errorf("step %s status %v (%v)", id, s["status"], s["detail"])
		}
	}
	if s := diagStepByID(t, res["steps"], "dns"); s["status"] != "skip" {
		t.Errorf("IP target should skip DNS lookup: %v", s)
	}
	route, _ := res["route"].(map[string]interface{})
	if route["kind"] != "direct" || route["label"] != "direct" {
		t.Errorf("route: %v", route)
	}
	cred, _ := res["credential"].(map[string]interface{})
	if cred["source"] != "password" || cred["label"] != "Inline password" || cred["username"] != testSSHUser {
		t.Errorf("credential: %v", cred)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), testSSHPass) {
		t.Fatal("diagnostics response leaked the password")
	}
}

func TestV1427ConnectionDiagnosticsAuthAndTCPFailure(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "diag-fail", false)
	sshAddr := startTestSSHServer(t)

	var res map[string]interface{}
	badPass := "wrong-diag-pass"
	code := u.jsonDo("POST", "/api/connections/test", map[string]interface{}{
		"name": "diag-fail", "protocol": "SSH", "host": sshAddr, "username": testSSHUser, "auth_method": "PASSWORD", "password": badPass,
	}, &res)
	if code != 200 || res["ok"] != false {
		t.Fatalf("wrong password test: %d %v", code, res)
	}
	if s := diagStepByID(t, res["steps"], "auth"); s["status"] != "fail" || s["fix"] == nil || s["fix"] == "" {
		t.Errorf("auth failure step: %v", s)
	}
	for _, id := range []string{"ssh", "hostkey"} {
		if s := diagStepByID(t, res["steps"], id); s["status"] != "ok" {
			t.Errorf("step %s should pass before authentication: %v", id, s)
		}
	}
	if s := diagStepByID(t, res["steps"], "session"); s["status"] != "skip" {
		t.Errorf("session step after auth failure: %v", s)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), badPass) {
		t.Fatal("diagnostics response leaked the password")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	ln.Close()
	res = nil
	code = u.jsonDo("POST", "/api/connections/test", map[string]interface{}{
		"name": "diag-tcp", "protocol": "SSH", "host": closedAddr, "username": testSSHUser, "auth_method": "PASSWORD", "password": testSSHPass,
	}, &res)
	if code != 200 || res["ok"] != false {
		t.Fatalf("closed port test: %d %v", code, res)
	}
	if s := diagStepByID(t, res["steps"], "tcp"); s["status"] != "fail" || s["fix"] == nil || s["fix"] == "" {
		t.Errorf("tcp failure step: %v", s)
	}
	for _, id := range []string{"ssh", "hostkey", "auth", "session"} {
		if s := diagStepByID(t, res["steps"], id); s["status"] != "skip" {
			t.Errorf("step %s should be skipped after TCP failure: %v", id, s)
		}
	}
}

func TestV1427RouteAndCredentialView(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "diag-route", false)
	jumpID := u.addConnection("bastion", "10.0.0.1:22")
	res, err := db.Exec(`INSERT INTO proxies (owner_id, name, kind, host, port, username, password, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		u.userID, "corp-socks", "socks5", "10.0.0.9", 1080, "pu", encryptValue("proxy-secret"), nowRFC(), nowRFC())
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	proxyID := int(pid)

	c := Connection{ID: 9999, Name: "app", Host: "10.0.0.2:22", Username: "deploy", AuthMethod: "PASSWORD", Password: "inline-secret", UserID: u.userID}
	rv := connectionRouteView(c)
	if rv["kind"] != "direct" || rv["label"] != "direct" {
		t.Fatalf("direct route: %v", rv)
	}
	c.JumpID = &jumpID
	rv = connectionRouteView(c)
	if rv["kind"] != "jump" || !strings.Contains(rv["label"].(string), "jump:") || !strings.Contains(rv["label"].(string), "bastion") {
		t.Fatalf("jump route: %v", rv)
	}
	jumps, _ := rv["jumps"].([]map[string]string)
	if len(jumps) != 1 || jumps[0]["name"] != "bastion" {
		t.Fatalf("jump chain: %v", rv["jumps"])
	}
	c.JumpID = nil
	c.ProxyID = &proxyID
	rv = connectionRouteView(c)
	if rv["kind"] != "proxy" || !strings.Contains(rv["label"].(string), "corp-socks") {
		t.Fatalf("proxy route: %v", rv)
	}
	pm, _ := rv["proxy"].(map[string]interface{})
	if pm["kind"] != "socks5" || pm["host"] != "10.0.0.9" {
		t.Fatalf("proxy details: %v", pm)
	}
	c.JumpID = &jumpID
	rv = connectionRouteView(c)
	if rv["kind"] != "jump+proxy" {
		t.Fatalf("jump+proxy route: %v", rv)
	}

	cred := connectionCredentialView(Connection{Username: "deploy", AuthMethod: "PASSWORD", Password: "inline-secret"}, u.userID)
	if cred["source"] != "password" || cred["label"] != "Inline password" || cred["username"] != "deploy" {
		t.Fatalf("password credential view: %v", cred)
	}
	for _, p := range []Connection{
		{Username: "u", AuthMethod: "KEY_FILE", KeyPath: "/home/ops/.ssh/id_ed25519"},
		{Username: "u", AuthMethod: "KEY_AUTO"},
		{Username: "u", AuthMethod: "KEY_REF"},
		{Username: "u", AuthMethod: "CREDENTIAL"},
		{Username: "u", AuthMethod: "BITWARDEN"},
	} {
		cv := connectionCredentialView(p, u.userID)
		raw, _ := json.Marshal(cv)
		if strings.Contains(string(raw), "inline-secret") || strings.Contains(string(raw), "proxy-secret") {
			t.Fatalf("credential view leaked a secret: %s", raw)
		}
		if cv["source"] == "none" || cv["source"] == "" {
			t.Fatalf("credential source missing: %v", cv)
		}
	}
}
