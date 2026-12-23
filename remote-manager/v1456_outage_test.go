package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestV1456DatabaseOutage: while the database cannot be read nobody is signed out, and a right
// password is not called wrong.
func TestV1456DatabaseOutage(t *testing.T) {
	d := newV1454DB(t)
	srv := newTestServer(t)
	token := "v1456-outage-token"
	if _, err := db.Exec(`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (71,'v1456-ana','x',0,?)`, nowRFC()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO auth_sessions (user_id, token, expires_at) VALUES (71, ?, ?)`, tokenHash(token), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("X-WRM-Request", "1")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	down := func(on bool) {
		d.failOn(func(q string) bool { return on && !strings.Contains(q, "app_settings") })
	}
	if c := do("GET", "/api/connections", ""); c != 200 {
		t.Fatalf("before: %d", c)
	}
	down(true)
	for _, path := range []string{"/api/connections", "/api/auth/me", "/ws/events"} {
		if c := do("GET", path, ""); c != 503 {
			t.Errorf("%s: %d, want 503", path, c)
		}
	}
	if c := do("GET", "/api/health", ""); c == 401 {
		t.Errorf("health: %d", c)
	}
	token = "" // somebody signs in
	if c := do("POST", "/api/auth/login", `{"username":"v1456-ana","password":"x"}`); c != 503 {
		t.Errorf("sign-in: %d, want 503", c)
	}
	down(false)
	token = "v1456-outage-token"
	if c := do("GET", "/api/connections", ""); c != 200 {
		t.Errorf("after: %d", c)
	}
	token = "wrong"
	if c := do("GET", "/api/connections", ""); c != 401 {
		t.Errorf("a wrong cookie: %d", c)
	}
}
