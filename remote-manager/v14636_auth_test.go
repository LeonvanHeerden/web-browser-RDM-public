package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// What was left after the sixth audit of accounts and sign-in: ways around the second factor and
// around the end of an access.

func v14636TOTP(t *testing.T, c *testClient) (raw []byte) {
	t.Helper()
	sec := newTOTPSecret()
	_, hashed := newRecoveryCodes()
	if _, err := db.Exec(`UPDATE users SET totp_enabled=1, totp_secret=?, totp_last_step=0, recovery_codes=? WHERE id=?`, encryptValue(sec), hashed, c.userID); err != nil {
		t.Fatal(err)
	}
	raw, _ = decodeTOTPSecret(sec)
	return raw
}

func v14636Code(raw []byte) string { return totpCodeAt(raw, time.Now().Unix()/totpPeriod) }

// New recovery codes are second factors: the password alone must not give any.
func TestV14636RecoveryCodesNeedSecondFactor(t *testing.T) {
	v1454FreshLimits(t)
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v14636-rec", false)
	raw := v14636TOTP(t, c)
	codes, hashed := newRecoveryCodes()
	db.Exec(`UPDATE users SET recovery_codes=? WHERE id=?`, hashed, c.userID)
	pw := "pw-v14636-rec-123456"
	regen := func(password, code string) (int, []string) {
		var out struct {
			Codes []string `json:"recovery_codes"`
		}
		return c.jsonDo("POST", "/api/auth/2fa/recovery", map[string]string{"password": password, "code": code}, &out), out.Codes
	}
	// The session is as fresh as after a sign-in; that does not replace the code.
	for _, code := range []string{"", "000000", "aaaaa-bbbbb"} {
		if st, got := regen(pw, code); st != 400 || len(got) != 0 {
			t.Errorf("code %q: %d %v", code, st, got)
		}
	}
	if st, _ := regen("wrong", v14636Code(raw)); st != 400 {
		t.Errorf("a wrong password with the code: %d", st)
	}
	if u, _ := loadUser("id=?", c.userID); u.Recovery != hashed {
		t.Fatal("a refused request changed the codes")
	}
	st, fresh := regen(pw, v14636Code(raw))
	if st != 200 || len(fresh) != len(codes) {
		t.Fatalf("with an authenticator code: %d %v", st, fresh)
	}
	if st, _ := regen(pw, v14636Code(raw)); st != 400 {
		t.Errorf("the same authenticator code again: %d", st)
	}
	if st, _ := regen(pw, codes[0]); st != 400 {
		t.Errorf("a code of the old set: %d", st)
	}
	if st, _ := regen(pw, fresh[0]); st != 200 {
		t.Errorf("with a recovery code: %d", st)
	}
}

// Who just turned 2FA on gets new codes with one of the codes shown then, without waiting for
// the next one of the app. A passkey confirms by itself.
func TestV14636RecoveryCodesAfterSetupAndWithPasskey(t *testing.T) {
	v1454FreshLimits(t)
	_, u, b, d := pkSetup(t, "v14636-pk", false)
	var setup struct{ Secret string }
	if code := b.call("POST", "/api/auth/2fa/setup", nil, &setup); code != 200 {
		t.Fatalf("setup: %d", code)
	}
	raw, _ := decodeTOTPSecret(setup.Secret)
	var got struct {
		Codes []string `json:"recovery_codes"`
	}
	if code := b.call("POST", "/api/auth/2fa/enable", map[string]string{"code": v14636Code(raw)}, &got); code != 200 || len(got.Codes) == 0 {
		t.Fatalf("enable: %d", code)
	}
	if code := b.call("POST", "/api/auth/2fa/recovery", map[string]string{"password": "pw-v14636-pk-123456", "code": got.Codes[0]}, &got); code != 200 {
		t.Fatalf("with a code of the setup: %d", code)
	}
	proof := func(d *pkDevice, purpose string) map[string]interface{} {
		t.Helper()
		var o pkOptions
		if code := b.call("POST", "/api/auth/passkey/confirm", map[string]string{"purpose": purpose}, &o); code != 200 {
			t.Fatalf("confirm: %d", code)
		}
		return map[string]interface{}{"passkey": map[string]interface{}{"ceremony": o.Ceremony, "credential": d.get(o)}}
	}
	before, _ := loadUser("id=?", u.userID)
	if code := b.call("POST", "/api/auth/2fa/recovery", proof(b.device(), "step_up"), nil); code != 403 {
		t.Errorf("an unknown passkey: %d", code)
	}
	if code := b.call("POST", "/api/auth/2fa/recovery", proof(d, "unlock"), nil); code != 403 {
		t.Errorf("a passkey answer for unlocking: %d", code)
	}
	if now, _ := loadUser("id=?", u.userID); now.Recovery != before.Recovery {
		t.Error("a refused passkey changed the codes")
	}
	yes := proof(d, "step_up")
	if code := b.call("POST", "/api/auth/2fa/recovery", yes, &got); code != 200 || len(got.Codes) == 0 {
		t.Errorf("with the passkey: %d", code)
	}
	if code := b.call("POST", "/api/auth/2fa/recovery", yes, nil); code != 403 {
		t.Errorf("the same passkey answer again: %d", code)
	}
}

// An administrator stops a self-registered account that waits for its mail link: the link must
// not enable it again.
func TestV14636StoppedPendingAccountStaysOff(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14636-stop-admin", true)
	for _, how := range []string{"stop", "disable", "nothing", "enable"} {
		name := "v14636-pend-" + how
		p := newTestUser(t, srv, name, false)
		db.Exec(`UPDATE users SET disabled=1, activation_pending=1, email_pending=? WHERE id=?`, name+"@example.com", p.userID) // as registerPending stores it
		tok := authLinkCreate(p.userID, authLinkRegister, name+"@example.com", authRegisterTTL, "192.0.2.1")
		path, code := fmt.Sprintf("/api/admin/users/%d", p.userID), 200
		switch how {
		case "stop":
			code = admin.jsonDo("POST", path+"/stop", map[string]string{"reason": "spam"}, nil)
		case "disable", "enable":
			code = admin.jsonDo("PUT", path, map[string]interface{}{"disabled": how == "disable"}, nil)
		}
		if code != 200 {
			t.Fatalf("%s: %d", how, code)
		}
		resp := p.do("GET", "/api/auth/activate?t="+tok, nil, "")
		resp.Body.Close()
		off := how == "stop" || how == "disable"
		if u, _ := loadUser("id=?", p.userID); u.Disabled != off {
			t.Errorf("%s, then the link: disabled=%v", how, u.Disabled)
		}
		var unused int
		db.QueryRow(`SELECT COUNT(*) FROM auth_links WHERE user_id=? AND used_at=''`, p.userID).Scan(&unused)
		if off && (userActivationPending(p.userID) || unused != 0) {
			t.Errorf("%s: pending=%v, unused links=%d", how, userActivationPending(p.userID), unused)
		}
	}
}

// The token of the second step ends with everything that ends the sign-ins of the account.
func TestV14636MFATokenEndsWithAccess(t *testing.T) {
	v1454FreshLimits(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14636-mfa-admin", true)
	for i, x := range []struct {
		how  string
		do   func(c *testClient) int
		want int
	}{
		{"nothing", func(*testClient) int { return 200 }, 200},
		{"password reset by an administrator", func(c *testClient) int {
			return admin.jsonDo("POST", fmt.Sprintf("/api/admin/users/%d/reset-password", c.userID), map[string]interface{}{"password": "another-Passw0rd-1", "must_change_password": false}, nil)
		}, 401},
		{"own password change", func(c *testClient) int {
			return c.jsonDo("POST", "/api/auth/password", map[string]string{"current_password": "pw-" + c.name() + "-123456", "new_password": "another-Passw0rd-1"}, nil)
		}, 401},
		{"signed out by an administrator", func(c *testClient) int {
			return admin.jsonDo("POST", fmt.Sprintf("/api/admin/users/%d/revoke-sessions", c.userID), nil, nil)
		}, 401},
		{"other sessions signed out", func(c *testClient) int { return c.jsonDo("DELETE", "/api/auth/sessions", nil, nil) }, 401},
		{"disabled and enabled again", func(c *testClient) int {
			path := fmt.Sprintf("/api/admin/users/%d", c.userID)
			return max(admin.jsonDo("PUT", path, map[string]bool{"disabled": true}, nil), admin.jsonDo("PUT", path, map[string]bool{"disabled": false}, nil))
		}, 401},
	} {
		c := newTestUser(t, srv, fmt.Sprintf("v14636-mfa-%d", i), false)
		raw := v14636TOTP(t, c)
		anon := v1462Anon(t, c)
		_, out := v1462Login(anon, c.name(), "pw-"+c.name()+"-123456")
		tok, _ := out["mfa_token"].(string)
		if tok == "" {
			t.Fatalf("%s: no token: %v", x.how, out)
		}
		if code := x.do(c); code != 200 {
			t.Fatalf("%s: %d", x.how, code)
		}
		if code := anon.jsonDo("POST", "/api/auth/mfa", map[string]string{"mfa_token": tok, "code": v14636Code(raw)}, nil); code != x.want {
			t.Errorf("%s, then the second step: %d, want %d", x.how, code, x.want)
		}
	}
}

func TestV14636MFATokenOfPasskeyEndsWithAccess(t *testing.T) {
	v1454FreshLimits(t)
	reportSetting(t, "passkey_login", "second_factor")
	srv, u, _, d := pkSetup(t, "v14636-pkmfa", false)
	b := newPKBrowser(t, srv)
	_, me := b.password("v14636-pkmfa")
	if !me.MFARequired {
		t.Fatalf("no second step: %+v", me)
	}
	if _, err := revokeUserSessions(u.userID, 0); err != nil {
		t.Fatal(err)
	}
	if code, _ := b.signIn(d, me.MFAToken); code != 401 || b.cookie != nil {
		t.Errorf("the token of before: %d", code)
	}
	_, me = b.password("v14636-pkmfa")
	if code, me := b.signIn(d, me.MFAToken); code != 200 {
		t.Errorf("a new sign-in: %d %+v", code, me)
	}
}

func TestV14636MFATokenOfDirectoryIdentity(t *testing.T) {
	v1454FreshLimits(t)
	d := newV1454Directory(t, "v14636-oidc")
	db.Exec(`UPDATE users SET sso_only=1 WHERE id=?`, d.user.userID)
	var iid int
	db.QueryRow(`SELECT id FROM user_identities WHERE user_id=?`, d.user.userID).Scan(&iid)
	second := func(change, back string) int {
		t.Helper()
		raw := v14636TOTP(t, d.user)
		u, err := loadUser("id=?", d.user.userID)
		if err != nil {
			t.Fatal(err)
		}
		tok := newMFAToken(u, iid) // what the callback gives after the directory sign-in
		if _, err := db.Exec(change); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(back)
		return v1462Anon(t, d.user).jsonDo("POST", "/api/auth/mfa", map[string]string{"mfa_token": tok, "code": v14636Code(raw)}, nil)
	}
	if code := second(`UPDATE users SET sso_only=1 WHERE id=-1`, `SELECT 1`); code != 200 {
		t.Fatalf("the directory still lets the person in: %d", code)
	}
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE identity_id=? AND user_id=?`, iid, d.user.userID).Scan(&n); n != 1 {
		t.Errorf("the session is not tied to the identity (%d)", n)
	}
	// Each of them by itself, without a new epoch.
	for change, back := range map[string]string{
		`UPDATE user_identities SET revoked=1`: `UPDATE user_identities SET revoked=0`,
		`UPDATE oidc_providers SET enabled=0`:  `UPDATE oidc_providers SET enabled=1`,
	} {
		if code := second(change, back); code != 401 {
			t.Errorf("%s: %d", change, code)
		}
	}
	db.Exec(`UPDATE users SET sso_only=0 WHERE id=?`, d.user.userID)
	if code := second(`UPDATE user_identities SET revoked=1`, `UPDATE user_identities SET revoked=0`); code != 401 {
		t.Errorf("identity revoked, account with a password: %d", code)
	}
	if code := second(`UPDATE users SET access_epoch=access_epoch+1`, `SELECT 1`); code != 401 {
		t.Errorf("a new epoch: %d", code)
	}
}

// A web page whose name was rebound to 127.0.0.1 must not claim a fresh local WRM.
func TestV14636FirstRunDNSRebinding(t *testing.T) {
	newV1454DB(t)
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("PORT", "")
	initSetupCode(os.Getenv("DB_PATH"))
	t.Cleanup(clearSetupCode)
	for host, want := range map[string]bool{"localhost": false, "LOCALHOST:8080": false, "127.0.0.1:8080": false, "127.0.0.1": false, "[::1]:8080": false, "[::1]": false,
		"evil.example:8080": true, "localhost.evil.example": true, "127.0.0.1.evil.example:8080": true, "192.0.2.1:8080": true, "": true, ":8080": true} {
		r := httptest.NewRequest("GET", "/api/auth/config", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:50000", host
		if got := setupCodeRequired(r); got != want {
			t.Errorf("Host %q: code required=%v, want %v", host, got, want)
		}
	}
	register := func(host string) (int, int) {
		body, _ := json.Marshal(map[string]string{"username": "boss", "password": "First-Admin-Passw0rd-1454"})
		r := httptest.NewRequest("POST", "http://"+host+"/api/auth/register", bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Origin", "http://"+host)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("X-WRM-Request", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		newRouter().ServeHTTP(w, r)
		var admins int
		db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin=1`).Scan(&admins)
		return w.Code, admins
	}
	if code, admins := register("evil.example:8080"); code != 403 || admins != 0 {
		t.Errorf("a foreign host name without the code: %d, administrators=%d", code, admins)
	}
	if code, admins := register("localhost:8080"); code != 200 || admins != 1 {
		t.Errorf("localhost: %d, administrators=%d", code, admins)
	}
}

// A directory that is turned off ends the access of the people who sign in only through it.
func TestV14636LDAPOffEndsAccess(t *testing.T) {
	v1454FreshLimits(t)
	keepRoleSettings(t)
	keepDirectorySettings(t)
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "v14636-ld-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	ops := f.group("WRM Operators")
	f.user("v14636ld", "pw-v14636ld", ops)
	f.user("v14636both", "pw-v14636both", ops)
	did := newLDAPDirectory(t, admin, f, nil)
	signIn := func(name string) *testClient {
		t.Helper()
		code, out, cl := passwordLogin(t, srv, name, "pw-"+name)
		if code != 200 || cl == nil {
			t.Fatalf("sign-in of %s: %d %v", name, code, out)
		}
		return cl
	}
	works := func(c *testClient) bool { return c.jsonDo("GET", "/api/connections", nil, nil) == 200 }
	path := fmt.Sprintf("/api/admin/ldap/%d", did)
	set := func(change map[string]interface{}) {
		t.Helper()
		if code := admin.jsonDo("PUT", path, change, nil); code != 200 {
			t.Fatalf("%v: %d", change, code)
		}
	}
	only, both := signIn("v14636ld"), signIn("v14636both")
	h, _ := hashPassword("local-Passw0rd-1")
	db.Exec(`UPDATE users SET sso_only=0, password_hash=? WHERE id=?`, h, both.userID)

	set(map[string]interface{}{"nested": false})
	if !works(only) {
		t.Fatal("another change of the directory ended the access")
	}
	set(map[string]interface{}{"enabled": false})
	if works(only) || !accountStopped(only.userID) {
		t.Errorf("directory off: session works=%v, accountStopped=%v", works(only), accountStopped(only.userID))
	}
	if !works(both) || accountStopped(both.userID) {
		t.Error("an account with a password of its own lost its access")
	}
	if code, _, _ := passwordLogin(t, srv, "v14636both", "local-Passw0rd-1"); code != 200 {
		t.Errorf("its local password: %d", code)
	}

	// On again: the directory decides at the next sign-in.
	set(map[string]interface{}{"enabled": true})
	if works(only) {
		t.Error("the old session came back")
	}
	if only = signIn("v14636ld"); !works(only) || accountStopped(only.userID) {
		t.Error("no access after a new sign-in")
	}
	// Turned off without the handler (an older version): the loop ends it.
	db.Exec(`UPDATE ldap_directories SET enabled=0 WHERE id=?`, did)
	d, err := loadLDAPDirectory(did)
	if err != nil {
		t.Fatal(err)
	}
	if err := ldapEndOff(nil, d); err != nil || works(only) {
		t.Errorf("ended later: %v, session works=%v", err, works(only))
	}

	// Removing the directory ends it too.
	set(map[string]interface{}{"enabled": true})
	only = signIn("v14636ld")
	if code := admin.jsonDo("DELETE", path, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if works(only) || !accountStopped(only.userID) || !works(both) {
		t.Errorf("directory removed: session works=%v, with a local password=%v", works(only), works(both))
	}
}

// A break-glass administrator keeps the last second factor.
func TestV14636BreakGlassKeepsSecondFactor(t *testing.T) {
	v1454FreshLimits(t)
	_, u, b, _ := pkSetup(t, "v14636-bg", true)
	disable := func() (int, bool) {
		t.Helper()
		raw := v14636TOTP(t, u)
		code := b.call("POST", "/api/auth/2fa/disable", map[string]string{"password": "pw-v14636-bg-123456", "code": v14636Code(raw)}, nil)
		now, _ := loadUser("id=?", u.userID)
		return code, now.TOTPEnabled
	}
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, u.userID)
	if code, on := disable(); code != 200 || on {
		t.Errorf("with a passkey left: %d, 2FA on=%v", code, on)
	}
	reportSetting(t, "passkey_login", "off") // the passkey is no second factor now
	if code, on := disable(); code != 403 || !on {
		t.Errorf("passkeys not for sign-in: %d, 2FA on=%v", code, on)
	}
	reportSetting(t, "passkey_login", "passwordless")
	db.Exec(`DELETE FROM passkeys WHERE user_id=?`, u.userID)
	if code, on := disable(); code != 403 || !on {
		t.Errorf("the only second factor: %d, 2FA on=%v", code, on)
	}
	db.Exec(`UPDATE users SET break_glass=0 WHERE id=?`, u.userID)
	if code, on := disable(); code != 200 || on {
		t.Errorf("an ordinary administrator: %d, 2FA on=%v", code, on)
	}
}

// Only a readable active changes whether an account is on.
func TestV14636SCIMActive(t *testing.T) {
	keepRoleSettings(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14636-sc-admin", true)
	var out map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/scim", map[string]interface{}{"name": "v14636 scim"}, &out); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	sc := &scimTestClient{t: t, srv: srv, token: out["token"].(string)}
	body := func(name string, active ...interface{}) map[string]interface{} {
		b := map[string]interface{}{"userName": name, "externalId": name}
		if len(active) > 0 {
			b["active"] = active[0]
		}
		return b
	}
	if c := sc.do("POST", "/Users", body("v14636-bad", "disabled"), nil); c != 400 {
		t.Errorf("create with an unreadable active: %d", c)
	}
	if _, err := loadUser("username=?", "v14636-bad"); err == nil {
		t.Error("the refused account exists")
	}
	var u map[string]interface{}
	if c := sc.do("POST", "/Users", body("v14636-sc"), &u); c != http.StatusCreated {
		t.Fatal(c)
	}
	path := "/Users/" + fmt.Sprint(u["id"])
	for _, x := range []struct {
		body     map[string]interface{}
		code     int
		disabled bool
	}{
		{body("v14636-sc"), 200, false}, // created without active: on
		{body("v14636-sc", false), 200, true},
		{body("v14636-sc"), 200, true},
		{body("v14636-sc", nil), 200, true},
		{body("v14636-sc", "disabled"), 400, true},
		{body("v14636-sc", 1), 400, true},
		{body("v14636-sc", "True"), 200, false},
		{body("v14636-sc", "no"), 400, false},
		{body("v14636-sc"), 200, false},
	} {
		code := sc.do("PUT", path, x.body, nil)
		now, err := loadUser("username=?", "v14636-sc")
		if err != nil {
			t.Fatal(err)
		}
		if code != x.code || now.Disabled != x.disabled {
			t.Errorf("PUT %v: %d, disabled=%v; want %d, %v", x.body, code, now.Disabled, x.code, x.disabled)
		}
	}
}
