package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The first-run screen stores the administrator and its choices together. Whatever the database
// refuses, either nothing is stored and the form can be sent again, or everything is.
func TestV14635FirstAdminAllOrNothing(t *testing.T) {
	keepSecuritySettings(t)
	d := newV1454DB(t)
	keys := []string{"install_profile", "access_mode", "access_allow_cidrs", "security_level", "require_https", "require_2fa", "password_min_length"}
	fresh := func() string {
		d.failOn(func(string) bool { return false })
		for _, q := range []string{`DELETE FROM users`, `DELETE FROM security_deviations`} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		settingsStore.Lock()
		for _, k := range keys {
			db.Exec(`DELETE FROM app_settings WHERE key=?`, k)
			delete(settingsStore.values, k)
		}
		settingsStore.Unlock()
		initSetupCode(os.Getenv("DB_PATH"))
		code, err := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("DB_PATH")), setupCodeFile))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(code))
	}
	post := func(path, code string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"username": "demo-boss", "password": "First-Admin-Passw0rd-14635", "setup_code": code,
			"install_profile": "server", "access_mode": "allowlist", "access_allow_cidrs": "192.0.2.0/24", "security_level": "business"})
		r := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
		r.RemoteAddr = "192.0.2.20:5000"
		w := httptest.NewRecorder()
		if strings.HasSuffix(path, "login") {
			apiAuthLoginHandler(w, r)
		} else {
			apiAuthRegisterHandler(w, r)
		}
		return w
	}
	complete := func(name string) {
		t.Helper()
		if securityLevel() != "business" || accessMode() != accessModeAllowlist || getSetting("access_allow_cidrs") != "192.0.2.0/24" {
			t.Errorf("%s: level %s, access %s from %q", name, securityLevel(), accessMode(), getSetting("access_allow_cidrs"))
		}
		if settingBool("require_https") || !strings.Contains(deviationNote("require_https"), "plain HTTP") {
			t.Errorf("%s: the administrator is locked out over HTTP", name)
		}
	}

	for name, part := range map[string]string{
		"account":          "INSERT INTO users",
		"settings":         "INSERT INTO app_settings",
		"deviation":        "INSERT INTO security_deviations",
		"one of the later": "INSERT INTO app_settings #3",
	} {
		code := fresh()
		part, third := strings.CutSuffix(part, " #3")
		n := 0
		d.failOn(func(q string) bool {
			if !strings.Contains(q, part) {
				return false
			}
			n++
			return !third || n == 3
		})
		w := post("/api/auth/register", code)
		d.failOn(func(string) bool { return false })
		if users, err := accountCount(); w.Code != 503 || users != 0 || err != nil || w.Header().Get("X-WRM-Account-Created") != "" {
			t.Errorf("%s fails: %d %s, %d accounts (%v)", name, w.Code, w.Body, users, err)
		}
		if levelChosen() || getSetting("access_allow_cidrs") != "" {
			t.Errorf("%s fails: some of the choices count", name)
		}
		// The same form again, with the same setup code.
		if w := post("/api/auth/register", code); w.Code != 200 {
			t.Errorf("after %s: %d %s", name, w.Code, w.Body)
		}
		complete("after " + name)
	}

	// Only the sign-in fails: the page is told that the account is there, and it works.
	code := fresh()
	d.failOn(func(q string) bool { return strings.Contains(q, "INSERT INTO auth_sessions") })
	w := post("/api/auth/register", code)
	d.failOn(func(string) bool { return false })
	if w.Code != 503 || w.Header().Get("X-WRM-Account-Created") != "1" {
		t.Errorf("sign-in fails: %d %s %v", w.Code, w.Body, w.Header())
	}
	complete("sign-in fails")
	if w := post("/api/auth/login", ""); w.Code != 200 {
		t.Errorf("sign-in afterwards: %d %s", w.Code, w.Body)
	}
	if w := post("/api/auth/register", code); w.Code != 403 {
		t.Errorf("a second administrator: %d %s", w.Code, w.Body)
	}

	// The database stores everything, but its answer is lost: the choices count all the same.
	code = fresh()
	d.lost.Store(true)
	if w := post("/api/auth/register", code); w.Code != 200 {
		t.Errorf("lost COMMIT answer: %d %s", w.Code, w.Body)
	}
	complete("lost COMMIT answer")

	// Nor can it be asked whether the account is there: that is settled in the background.
	old := firstAdminRetry
	firstAdminRetry = 20 * time.Millisecond
	defer func() { firstAdminRetry = old }()
	code = fresh()
	d.failOn(func(q string) bool { return strings.Contains(q, "password_hash=?") })
	d.lost.Store(true)
	if w := post("/api/auth/register", code); w.Code != 503 {
		t.Errorf("unknown outcome: %d %s", w.Code, w.Body)
	}
	// Until it is settled, the administrator signs in and changes the password and the allowlist.
	for _, q := range []string{`UPDATE users SET password_hash='changed'`, `UPDATE app_settings SET value='198.51.100.0/24' WHERE key='access_allow_cidrs'`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	d.failOn(func(string) bool { return false })
	for range 250 {
		if settingBool("require_2fa") || getSetting("require_2fa") == "all" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if securityLevel() != "business" || accessMode() != accessModeAllowlist || getSetting("access_allow_cidrs") != "198.51.100.0/24" || getSetting("require_2fa") != "all" {
		t.Errorf("unknown outcome: level %s, access %s from %q, 2FA %q", securityLevel(), accessMode(), getSetting("access_allow_cidrs"), getSetting("require_2fa"))
	}

	// A level from the environment counts, not the one of the form.
	fresh()
	t.Setenv("WRM_SECURITY_LEVEL", "home")
	if settingLocked("security_level") {
		r := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"username":"demo-boss","password":"Ten-chars1","security_level":"business"}`))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Host = "localhost"
		w := httptest.NewRecorder()
		apiAuthRegisterHandler(w, r)
		if w.Code != 200 {
			t.Errorf("level from the environment: %d %s", w.Code, w.Body)
		}
	} else {
		t.Error("WRM_SECURITY_LEVEL does not lock the level")
	}
	os.Unsetenv("WRM_SECURITY_LEVEL")

	// The first password meets the chosen level, and an unknown level is not passed over.
	code = fresh()
	for level, want := range map[string]string{"business": "at least 12", "enterprise": "at least 14", "strict": "security level"} {
		r := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"username":"demo-boss","password":"Short-123","setup_code":"`+code+`","security_level":"`+level+`"}`))
		w := httptest.NewRecorder()
		apiAuthRegisterHandler(w, r)
		if n, _ := accountCount(); w.Code != 400 || !strings.Contains(w.Body.String(), want) || n != 0 {
			t.Errorf("short password with %s: %d %s, %d accounts", level, w.Code, w.Body, n)
		}
	}

	// A list the settings refuse is the form's fault, not the database's.
	fresh()
	_, err := createFirstAdmin(httptest.NewRequest("POST", "/", nil), "demo-boss", "x", "", firstRunChoices{mode: accessModeAllowlist, cidrs: strings.Repeat("192.0.2.0/24,", 400)})
	var choice firstRunChoiceError
	if n, _ := accountCount(); !errors.As(err, &choice) || n != 0 {
		t.Errorf("too long a list: %v, %d accounts", err, n)
	}
}
