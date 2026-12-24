package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// v1454LockOpen are the routes that answer a sign-in session with a locked screen, and why.
// A new route is not here and must be refused: add it only when it is safe at an unattended
// browser.
var v1454LockOpen = map[string]string{
	"/": "the page itself, it shows the lock screen", "/static/": "files of the page", "/favicon.ico": "file of the page",
	"/manifest.webmanifest": "file of the page", "/sw.js": "file of the page", "/share": "the page itself", "/share/": "the page itself",
	"/healthz": "health check", "/api/health": "health check", "/api/version": "version",
	"/api/auth/me": "the lock screen", "/api/auth/lock": "the lock screen", "/api/auth/lock/verify": "unlocking",
	"/api/auth/logout": "signing out", "/api/auth/keepalive": "says that the session is alive",
	"/api/auth/config": "signing in", "/api/auth/register": "signing in", "/api/auth/login": "signing in", "/api/auth/mfa": "signing in", "/api/auth/passkey/begin": "signing in", "/api/auth/passkey/finish": "signing in", "/api/auth/passkey/confirm": "unlocking",
	"/api/auth/oidc/start": "signing in", "/api/auth/oidc/callback": "signing in", "/api/auth/oidc/result": "signing in",
	"/api/auth/verify-email": "token from an e-mail", "/api/auth/forgot": "signing in", "/api/auth/reset": "token from an e-mail", "/api/auth/activate": "token from an e-mail",
	"/api/hooks/git/": "own secret", "backupReportPath": "own secret", "/gitlab-relay": "own key", "/scim/v2/": "own token", "/mcp": "own token",
	"/oauth/register": "no session", "/oauth/authorize": "the page itself", "/oauth/token": "no session", "/oauth/revoke": "no session",
	"/.well-known/oauth-protected-resource": "public document", "/.well-known/oauth-protected-resource/mcp": "public document",
	"/.well-known/oauth-authorization-server": "public document", "/.well-known/oauth-authorization-server/mcp": "public document",
}

func (c *testClient) lockScreen() {
	c.t.Helper()
	if code := c.jsonDo("POST", "/api/auth/lock", map[string]string{"reason": "idle"}, nil); code != 200 {
		c.t.Fatalf("lock: %d", code)
	}
}

func TestV1454LockedScreenRefusesEveryRoute(t *testing.T) {
	v1454Setting(t, "screen_lock_mode", "server")
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v1454-locked", true)
	c.lockScreen()

	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`mux\.Handle(?:Func)?\("?([^",]+)"?,`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 150 {
		t.Fatalf("only %d routes found in main.go", len(routes))
	}
	call := func(h http.Handler, method, path string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-WRM-Request", "1")
		r.AddCookie(c.cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	router, seen := newRouter(), map[string]bool{}
	for _, m := range routes {
		pattern := m[1]
		seen[pattern] = true
		if v1454LockOpen[pattern] != "" {
			continue
		}
		path := pattern
		if pattern == "addonPanelPath" {
			path = addonPanelPath
		}
		if strings.HasSuffix(path, "/") {
			path += "x"
		}
		for _, method := range []string{"GET", "POST", "DELETE"} {
			if code := call(router, method, path); code != http.StatusLocked {
				t.Errorf("%s %s with a locked screen: %d, want 423", method, path, code)
			}
		}
	}
	for pattern := range v1454LockOpen {
		if !seen[pattern] {
			t.Errorf("%s is listed as open but is no route", pattern)
		}
	}
	// 2FA and shares are one route each: name what they do.
	for _, path := range []string{"/api/auth/2fa/setup", "/api/auth/2fa/enable", "/api/auth/2fa/disable", "/api/auth/2fa/recovery"} {
		if code := call(router, "POST", path); code != http.StatusLocked {
			t.Errorf("%s with a locked screen: %d", path, code)
		}
	}
	// The share listener serves the same session.
	for _, path := range []string{"/api/share/x", "/api/share/access", "/ws/share/x"} {
		if code := call(shareListenerRouter(), "GET", path); code != http.StatusLocked {
			t.Errorf("share listener %s with a locked screen: %d", path, code)
		}
	}
	// The open routes work, with the lock still on.
	for _, path := range []string{"/", "/api/auth/me", "/api/auth/config", "/api/auth/lock", "/api/me/ui/lock", "/api/me/ui/appearance", "/api/version"} {
		if code := call(router, "GET", path); code != 200 {
			t.Errorf("%s with a locked screen: %d", path, code)
		}
	}

	if code := c.jsonDo("POST", "/api/auth/lock/verify", map[string]string{"password": "pw-v1454-locked-123456"}, nil); code != 200 {
		t.Fatalf("unlock: %d", code)
	}
	if code := call(router, "GET", "/api/connections"); code != 200 {
		t.Fatalf("after the unlock: %d", code)
	}
}

// Guessing at the lock screen ends after login_max_failures attempts, a known PIN does not clear
// the count, and guesses made elsewhere do not keep the owner out.
func TestV1454UnlockGuesses(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "screen_lock_mode", "server")
	v1454Setting(t, "screen_lock_pin", "1")
	v1454Setting(t, "screen_lock_max_failures", "0")
	v1454Setting(t, "login_max_failures", "3")
	srv := newTestServer(t)
	unlock := func(c *testClient, field, value string) (int, map[string]interface{}) {
		var out map[string]interface{}
		return c.jsonDo("POST", "/api/auth/lock/verify", map[string]string{field: value}, &out), out
	}
	c := newTestUser(t, srv, "v1454-unlock", false)
	if code := c.jsonDo("PUT", "/api/auth/lock/pin", map[string]string{"pin": "4711", "password": "pw-v1454-unlock-123456"}, nil); code != 200 {
		t.Fatalf("set the PIN: %d", code)
	}
	c.lockScreen()
	for i := 0; i < 2; i++ {
		if code, _ := unlock(c, "password", fmt.Sprint("guess-", i)); code != 403 {
			t.Fatalf("guess %d: %d", i+1, code)
		}
	}
	if code, _ := unlock(c, "pin", "4711"); code != 200 {
		t.Fatalf("right PIN: %d", code)
	}
	c.lockScreen()
	if code, _ := unlock(c, "password", "guess-3"); code != 403 {
		t.Fatalf("third guess: %d", code)
	}
	code, out := unlock(c, "password", "pw-v1454-unlock-123456")
	if code != 429 || out["wait_minutes"] == nil {
		t.Fatalf("after three wrong passwords: %d %v", code, out)
	}

	other := newTestUser(t, srv, "v1454-unlock2", false)
	other.lockScreen()
	db.Exec(`UPDATE users SET locked_until=? WHERE id=?`, time.Now().Add(10*time.Minute).UTC().Format(time.RFC3339), other.userID)
	if code, out := unlock(other, "password", "pw-v1454-unlock2-123456"); code != 200 {
		t.Fatalf("unlock while somebody guesses at the sign-in page: %d %v", code, out)
	}
}

// Whoever sits at an unattended browser cannot bind an authenticator to the account.
func TestV1454TwoFactorSetupNeedsConfirmation(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "require_step_up", "0")
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v1454-2fa", false)
	setup := func() (int, map[string]interface{}) {
		var out map[string]interface{}
		return c.jsonDo("POST", "/api/auth/2fa/setup", nil, &out), out
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='2000-01-01T00:00:00Z' WHERE user_id=?`, c.userID)
	if code, out := setup(); code != 403 || out["step_up"] != true || out["secret"] != nil {
		t.Fatalf("setup without a confirmation: %d %v", code, out)
	}
	var pending string
	db.QueryRow(`SELECT COALESCE(totp_pending,'') FROM users WHERE id=?`, c.userID).Scan(&pending)
	if pending != "" {
		t.Fatal("a refused setup left a secret behind")
	}
	if code := c.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": "pw-v1454-2fa-123456"}, nil); code != 200 {
		t.Fatalf("confirm: %d", code)
	}
	if code, out := setup(); code != 200 || out["secret"] == nil {
		t.Fatalf("setup after the confirmation: %d %v", code, out)
	}
	// A session that has to set up 2FA first cannot confirm and comes straight from the sign-in.
	db.Exec(`UPDATE auth_sessions SET restricted='mfa', step_up_at='' WHERE user_id=?`, c.userID)
	if code, _ := setup(); code != 200 {
		t.Fatalf("setup that the policy asks for: %d", code)
	}
}
