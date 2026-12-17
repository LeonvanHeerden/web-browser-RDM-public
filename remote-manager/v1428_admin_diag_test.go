package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// v14.28.0: Admin panel Diagnostics returns the read-only wrm doctor checks plus runtime
// info, admin only, and never includes key material.
func TestV1428AdminDiagnostics(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "diag-adm-1428", true)
	user := newTestUser(t, srv, "diag-usr-1428", false)

	var res map[string]interface{}
	if code := admin.jsonDo("GET", "/api/admin/diagnostics", nil, &res); code != 200 || res["ok"] != true {
		t.Fatalf("diagnostics: %d %v", code, res)
	}
	if res["version"] != AppVersion || res["generated_at"] == nil || res["runtime"] == nil || res["uptime_s"] == nil {
		t.Fatalf("diagnostics metadata: %v", res)
	}
	rt, _ := res["runtime"].(map[string]interface{})
	if rt["os"] == "" || rt["arch"] == "" {
		t.Fatalf("runtime: %v", rt)
	}
	names := map[string]map[string]interface{}{}
	checks, _ := res["checks"].([]interface{})
	for _, c := range checks {
		m, _ := c.(map[string]interface{})
		names[m["name"].(string)] = m
	}
	for _, want := range []string{"database", "data directory", "encryption key", "web server", "HTTPS", "guacd"} {
		c, ok := names[want]
		if !ok {
			t.Fatalf("missing check %q in %v", want, names)
		}
		if c["status"] == "" || c["detail"] == "" {
			t.Errorf("check %q incomplete: %v", want, c)
		}
	}
	if ws := names["web server"]; ws["status"] != "ok" || ws["detail"] != "serving this page" {
		t.Errorf("web server check: %v", ws)
	}

	raw, _ := json.Marshal(res)
	if keyBytes, err := os.ReadFile(resolveDBPath() + ".key"); err == nil {
		if k := strings.TrimSpace(string(keyBytes)); k != "" && strings.Contains(string(raw), k) {
			t.Fatal("diagnostics response leaked the encryption key")
		}
	}

	if code := user.jsonDo("GET", "/api/admin/diagnostics", nil, nil); code != 403 {
		t.Fatalf("non-admin diagnostics: %d", code)
	}
	if code := admin.jsonDo("POST", "/api/admin/diagnostics", map[string]string{}, nil); code != 405 {
		t.Fatalf("POST diagnostics: %d", code)
	}
}

func TestV1428HealthzReadiness(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("healthz status %d", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	var out map[string]interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("healthz json: %v (%s)", err, b)
	}
	if out["status"] != "ok" || out["ready"] != true || out["version"] != AppVersion {
		t.Fatalf("healthz payload: %v", out)
	}
	checks, _ := out["checks"].(map[string]interface{})
	for _, k := range []string{"database", "encryption_key", "data_dir"} {
		if checks[k] != "ok" {
			t.Errorf("readiness check %q = %v", k, checks[k])
		}
	}
}
