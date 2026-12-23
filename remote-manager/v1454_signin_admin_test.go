package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// With step-up on, a stolen administrator session cannot do these. The bodies are such that
// nothing happens even when the confirmation is given.
func TestV1454AdminActionsNeedStepUp(t *testing.T) {
	keepRoleSettings(t)
	v1454Setting(t, "require_step_up", "1")
	v1454Setting(t, "self_update", "admins")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1454-su-admin", true)
	other := newTestUser(t, srv, "v1454-su-user", false)
	team := newTeam(t, admin, "v1454 approvers")
	stale := func(at string) {
		db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, at, admin.userID)
	}
	type call struct {
		method, path string
		body         map[string]interface{}
	}
	guarded := []call{
		{"POST", "/api/update/apply", map[string]interface{}{"version": "0.0.1"}},
		{"POST", "/api/update/rollback", map[string]interface{}{}},
		{"POST", "/api/update/restart", map[string]interface{}{"local": true}},
		{"POST", "/api/admin/teams", map[string]interface{}{"name": ""}},
		{"PUT", fmt.Sprintf("/api/admin/teams/%d", team), map[string]interface{}{"members": []map[string]interface{}{{"user_id": other.userID, "lead": true}}}},
		{"DELETE", fmt.Sprintf("/api/admin/teams/%d", team), nil},
		{"PUT", fmt.Sprintf("/api/admin/ai/users/%d", other.userID), map[string]interface{}{"profile": "v1454-unknown"}},
		{"PUT", fmt.Sprintf("/api/admin/ai/users/%d", other.userID), map[string]interface{}{"blocked": false}},
		{"POST", "/api/admin/opencode/install", map[string]interface{}{"confirm": false}},
	}
	stale("2000-01-01T00:00:00Z")
	for _, c := range guarded {
		var out map[string]interface{}
		if code := admin.jsonDo(c.method, c.path, c.body, &out); code != 403 || out["step_up"] != true {
			t.Errorf("%s %s without a confirmation: %d %v", c.method, c.path, code, out)
		}
	}
	if ids := teamMembers(team); len(ids) != 0 {
		t.Errorf("a refused change added members: %v", ids)
	}
	// Turning the AI off for somebody is an emergency brake and works at once.
	if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/ai/users/%d", other.userID), map[string]interface{}{"blocked": true}, nil); code != 200 {
		t.Errorf("block the AI of a user: %d", code)
	}
	stale(nowRFC())
	for _, c := range guarded {
		var out map[string]interface{}
		if admin.jsonDo(c.method, c.path, c.body, &out); out["step_up"] == true {
			t.Errorf("%s %s after a confirmation: %v", c.method, c.path, out)
		}
	}
}

// Device trust is "ok" only when every way to sign in is covered.
func TestV1454DeviceTrustEveryWayIn(t *testing.T) {
	keepDeviceTrustState(t)
	v1454Setting(t, "local_login", "all")
	v1454Setting(t, "access_mode", "any")
	t.Cleanup(func() { db.Exec(`DELETE FROM ldap_directories`) })
	enterprise := levelIndex("enterprise")

	for _, c := range []struct {
		provider     string // "", "good" or "bad"
		ldap, local  bool
		proxy        bool
		value, state string
	}{
		{"", false, true, false, "none", "warn"},
		{"", true, false, false, "none", "warn"},
		{"good", false, false, false, "idp", "ok"},
		{"good", false, true, false, "bypass", "warn"},
		{"good", true, false, false, "bypass", "warn"},
		{"good", true, true, false, "bypass", "warn"},
		{"bad", false, false, false, "missing", "warn"},
		{"bad", true, true, false, "missing", "warn"},
		{"", false, true, true, "proxy", "ok"},
		{"good", true, true, true, "proxy", "ok"},
		{"bad", true, true, true, "proxy", "ok"},
	} {
		db.Exec(`DELETE FROM oidc_providers`)
		db.Exec(`DELETE FROM ldap_directories`)
		if c.provider != "" {
			id := deviceTrustProvider(t, "v1454-idp", true, "c1", true)
			db.Exec(`UPDATE oidc_providers SET require_context=? WHERE id=?`, boolInt(c.provider == "good"), id)
		}
		if c.ldap {
			if _, err := db.Exec(`INSERT INTO ldap_directories (name, enabled) VALUES ('v1454-ldap', 1)`); err != nil {
				t.Fatal(err)
			}
		}
		setSetting("local_login", map[bool]string{true: "all", false: "break_glass"}[c.local])
		withTrustedProxies(t, map[bool]string{true: "127.0.0.1", false: ""}[c.proxy], false)
		setSetting("access_mode", map[bool]string{true: accessModeProxy, false: accessModeAny}[c.proxy])

		got, ok := deviceTrustCheck(enterprise)
		if !ok || got.Value != c.value || got.Status != c.state {
			t.Errorf("%+v: got %q %q (shown %v)", c, got.Value, got.Status, ok)
		}
		if got, _ := deviceTrustCheck(levelIndex("business")); c.state == "warn" && got.Status != "info" {
			t.Errorf("%+v on Business: %q", c, got.Status)
		}
	}
	raw, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"idp", "proxy", "missing", "bypass", "none"} {
		if n := strings.Count(string(raw), "sp_device_trust_"+v+":"); n != 2 {
			t.Errorf("sp_device_trust_%s has %d texts, want English and Croatian", v, n)
		}
	}
}

// A deletion that fails is reported and leaves the account as it was.
func TestV1454DeleteUserReportsErrors(t *testing.T) {
	d := newV1454DB(t)
	add := func(name string, admin bool) int {
		res, err := db.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES (?,'x',?,?)`, name, boolInt(admin), nowRFC())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	admin, user := add("v1454-del-admin", true), add("v1454-del-user", false)
	if _, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, user_id) VALUES ('v1454-c','SSH','host.example.com','u','PASSWORD','',?)`, user); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), admin, ""); err != nil {
		t.Fatal(err)
	}
	remove := func() int {
		r := httptest.NewRequest("DELETE", fmt.Sprintf("/api/admin/users/%d", user), nil)
		r.AddCookie(rec.Result().Cookies()[0])
		w := httptest.NewRecorder()
		apiAdminUserByIDHandler(w, r)
		return w.Code
	}
	count := func(q string, args ...interface{}) (n int) {
		if err := db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	left := func() [3]int {
		return [3]int{count(`SELECT COUNT(*) FROM users WHERE id=?`, user), count(`SELECT COUNT(*) FROM connections WHERE user_id=?`, user),
			count(`SELECT COUNT(*) FROM audit_log WHERE action='admin.user_deleted'`)}
	}
	for _, table := range []string{"notify_prefs", "users"} {
		d.failOn(func(q string) bool { return strings.HasPrefix(q, "DELETE FROM "+table+" ") })
		if code := remove(); code != 500 || left() != [3]int{1, 1, 0} {
			t.Errorf("deleting from %s fails: status %d, account, connection and audit entries %v", table, code, left())
		}
	}
	d.failOn(func(string) bool { return false })
	if code := remove(); code != 200 || left() != [3]int{0, 0, 1} {
		t.Fatalf("healthy database: status %d, %v", code, left())
	}
}

// An emergency reset does not undo "stop user", and still helps when nobody else can.
func TestV1454ResetKeepsDisabled(t *testing.T) {
	newV1454DB(t)
	v1454Setting(t, "cli_password_reset", "alert")
	for _, u := range []struct {
		name            string
		admin, disabled int
	}{{"v1454-boss", 1, 0}, {"v1454-stopped", 1, 1}, {"v1454-plain", 0, 1}} {
		if _, err := db.Exec(`INSERT INTO users (username, password_hash, is_admin, disabled, created_at) VALUES (?,'x',?,?,?)`, u.name, u.admin, u.disabled, nowRFC()); err != nil {
			t.Fatal(err)
		}
	}
	reset := func(name string) (string, bool) {
		t.Helper()
		out, err := quietCLI(t, func() error { return cliDoReset(v1454User(t, name), false) })
		if err != nil {
			t.Fatal(err)
		}
		u := v1454User(t, name)
		if !strings.Contains(out, "New temporary password") || cliHash(name) == "x" {
			t.Fatalf("%s was not reset: %s", name, out)
		}
		return out, u.Disabled
	}
	for _, name := range []string{"v1454-stopped", "v1454-plain"} {
		if out, disabled := reset(name); !disabled || !strings.Contains(out, "stays so") {
			t.Errorf("%s: disabled %v, output %q", name, disabled, out)
		}
	}
	db.Exec(`UPDATE users SET disabled=1 WHERE username='v1454-boss'`)
	if out, disabled := reset("v1454-plain"); !disabled || !strings.Contains(out, "stays so") {
		t.Errorf("plain user without an active administrator: disabled %v, %q", disabled, out)
	}
	if out, disabled := reset("v1454-stopped"); disabled || !strings.Contains(out, "enabled again") {
		t.Errorf("administrator when no other one is active: disabled %v, %q", disabled, out)
	}
}

func v1454User(t *testing.T, name string) *userRow {
	t.Helper()
	u, err := loadUser("username=?", name)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A new password or a removed second factor ends the old sign-in sessions, or it is not stored.
func TestV1454PasswordResetEndsSessionsOrFails(t *testing.T) {
	d := newV1454DB(t)
	add := func(name string, admin bool) (int, *http.Cookie) {
		res, err := db.Exec(`INSERT INTO users (username, password_hash, is_admin, totp_enabled, totp_secret, created_at) VALUES (?,'old',?,?,'s',?)`, name, boolInt(admin), boolInt(!admin), nowRFC())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		rec := httptest.NewRecorder()
		if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), int(id), ""); err != nil {
			t.Fatal(err)
		}
		return int(id), rec.Result().Cookies()[0]
	}
	_, cookie := add("v1454-pw-admin", true)
	user, _ := add("v1454-pw-user", false)
	post := func(action string) int {
		r := httptest.NewRequest("POST", fmt.Sprintf("/api/admin/users/%d/%s", user, action), strings.NewReader(`{}`))
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		apiAdminUserByIDHandler(w, r)
		return w.Code
	}
	state := func() (hash string, second, sessions int) {
		if err := db.QueryRow(`SELECT password_hash, totp_enabled, (SELECT COUNT(*) FROM auth_sessions WHERE user_id=users.id) FROM users WHERE id=?`, user).Scan(&hash, &second, &sessions); err != nil {
			t.Fatal(err)
		}
		return
	}
	d.failOn(func(q string) bool { return strings.HasPrefix(q, "DELETE FROM auth_sessions ") })
	for _, action := range []string{"reset-password", "reset-2fa", "revoke-sessions"} {
		if code := post(action); code != 503 {
			t.Errorf("%s when the sessions cannot be ended: %d", action, code)
		}
		if hash, second, sessions := state(); hash != "old" || second != 1 || sessions != 1 {
			t.Errorf("%s changed the account although it failed: %q, 2FA %d, %d sessions", action, hash, second, sessions)
		}
	}
	d.failOn(func(string) bool { return false })
	for _, action := range []string{"reset-password", "reset-2fa"} {
		if code := post(action); code != 200 {
			t.Errorf("%s: %d", action, code)
		}
	}
	if hash, second, sessions := state(); hash == "old" || second != 0 || sessions != 0 {
		t.Errorf("after both resets: hash %q, 2FA %d, %d sessions", hash, second, sessions)
	}
}
