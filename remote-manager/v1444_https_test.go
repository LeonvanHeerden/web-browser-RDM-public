package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequireHTTPSRefusesPlainNonLoopback(t *testing.T) {
	old := getSetting("require_https")
	if _, err := setSetting("require_https", "1"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("require_https", old) })
	h := newRouter()

	// A browser page over plain HTTP from another computer is redirected to HTTPS with
	// an explanation of the fix.
	req := httptest.NewRequest(http.MethodGet, "http://wrm.example.test/files?x=1", nil)
	req.RemoteAddr = "192.0.2.10:5555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "https://wrm.example.test/files?x=1" {
		t.Fatalf("browser redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(rec.Body.String(), "HTTPS is required") || !strings.Contains(rec.Body.String(), "https://wrm.example.test/files?x=1") {
		t.Fatalf("redirect page body: %s", rec.Body.String())
	}

	// API calls are refused over plain HTTP from a non-loopback address.
	req = httptest.NewRequest(http.MethodPost, "http://wrm.example.test/api/auth/login", strings.NewReader(`{"username":"x","password":"y"}`))
	req.RemoteAddr = "192.0.2.10:5555"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WRM-Request", "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "HTTPS is required") {
		t.Fatalf("API refusal: %d %s", rec.Code, rec.Body.String())
	}

	// Health checks stay reachable over plain HTTP for load balancers and monitoring.
	for _, p := range []string{"/api/health", "/healthz"} {
		req = httptest.NewRequest(http.MethodGet, "http://wrm.example.test"+p, nil)
		req.RemoteAddr = "192.0.2.10:5555"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusForbidden {
			t.Errorf("%s refused with 403: %s", p, rec.Body.String())
		}
	}

	// Loopback sign-in and HTTPS behind a trusted proxy are still allowed.
	req = httptest.NewRequest(http.MethodPost, "http://localhost/api/auth/login", strings.NewReader(`{"username":"nouser","password":"wrong-password"}`))
	req.RemoteAddr = "127.0.0.1:4567"
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "HTTPS is required") {
		t.Fatalf("loopback sign-in refused by HTTPS middleware: %s", rec.Body.String())
	}
}

func TestSecurityPostureHTTPSListenerAndSelfSignedFix(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "0.0.0.0:8080")
	t.Setenv("HTTPS_SELF_SIGNED", "")
	t.Setenv("HTTPS_CERT_FILE", "")
	t.Setenv("HTTPS_KEY_FILE", "")
	if listenerIsLoopback() {
		t.Fatal("0.0.0.0 treated as loopback")
	}
	if _, err := setSetting("require_https", "1"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("require_https", "0") })
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "https-admin", true)

	var post struct {
		Checks []postureCheck `json:"checks"`
	}
	if code := admin.jsonDo("GET", "/api/admin/security", nil, &post); code != 200 {
		t.Fatalf("posture: %d", code)
	}
	byID := map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if c := byID["https_listener"]; c.Status != "bad" || c.Value != "http" {
		t.Fatalf("https_listener without TLS: %+v", c)
	}

	oldRuntime, oldEnvPath := runtimeEnvFile, os.Getenv("WRM_SERVICE_ENV_FILE")
	runtimeEnvFile = filepath.Join(t.TempDir(), "wrm.env")
	os.Unsetenv("WRM_SERVICE_ENV_FILE")
	t.Cleanup(func() {
		runtimeEnvFile = oldRuntime
		if oldEnvPath == "" {
			os.Unsetenv("WRM_SERVICE_ENV_FILE")
		} else {
			os.Setenv("WRM_SERVICE_ENV_FILE", oldEnvPath)
		}
	})
	if err := os.WriteFile(runtimeEnvFile, []byte("PORT=8443\nDB_PATH=/tmp/wrm-test.db\nWRM_SECURITY_LEVEL=business\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out struct {
		OK              bool     `json:"ok"`
		RestartRequired bool     `json:"restart_required"`
		Hosts           []string `json:"hosts"`
	}
	if code := admin.jsonDo("POST", "/api/admin/security/https-self-signed", map[string]interface{}{}, &out); code != 200 || !out.OK || !out.RestartRequired {
		t.Fatalf("self-signed fix: %d %+v", code, out)
	}
	data, err := os.ReadFile(runtimeEnvFile)
	if err != nil {
		t.Fatal(err)
	}
	env := parseEnvFile(string(data))
	if env["HTTPS_SELF_SIGNED"] != "1" {
		t.Fatalf("HTTPS_SELF_SIGNED not written: %v", env)
	}
	if env["PORT"] != "8443" || env["WRM_SECURITY_LEVEL"] != "business" {
		t.Fatalf("existing service settings lost: %v", env)
	}
	if env["HTTPS_SELF_SIGNED_HOSTS"] == "" {
		t.Fatalf("HTTPS_SELF_SIGNED_HOSTS was not set: %v", env)
	}
	if _, ok := env["HTTPS_CERT_FILE"]; ok {
		t.Fatalf("HTTPS_CERT_FILE left in self-signed env: %v", env)
	}
}

func TestHTTPSOfferAndListenerDetection(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "0.0.0.0:8080")
	t.Setenv("HTTPS_SELF_SIGNED", "")
	t.Setenv("HTTPS_CERT_FILE", "")
	t.Setenv("HTTPS_KEY_FILE", "")
	req := httptest.NewRequest(http.MethodGet, "http://wrm.example.test/", nil)
	req.RemoteAddr = "192.0.2.10:5555"
	if !httpsSelfSignedOffer(req, true) || httpsSelfSignedOffer(req, false) {
		t.Fatalf("first-run HTTPS offer: first=%v later=%v", httpsSelfSignedOffer(req, true), httpsSelfSignedOffer(req, false))
	}
	t.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
	if httpsSelfSignedOffer(req, true) || !listenerIsLoopback() {
		t.Fatal("loopback listener must not offer a self-signed certificate")
	}
	t.Setenv("LISTEN_ADDR", "0.0.0.0:8080")
	t.Setenv("HTTPS_SELF_SIGNED", "1")
	if httpsSelfSignedOffer(req, true) {
		t.Fatal("HTTPS listener must not offer a certificate again")
	}
}
