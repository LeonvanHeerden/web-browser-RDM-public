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

func v14637aTOTP(t *testing.T, c *testClient) (raw []byte) {
	t.Helper()
	sec := newTOTPSecret()
	_, hashed := newRecoveryCodes()
	if _, err := db.Exec(`UPDATE users SET totp_enabled=1, totp_secret=?, totp_last_step=0, recovery_codes=? WHERE id=?`, encryptValue(sec), hashed, c.userID); err != nil {
		t.Fatal(err)
	}
	raw, _ = decodeTOTPSecret(sec)
	return raw
}

func v14637aCode(raw []byte) string { return totpCodeAt(raw, time.Now().Unix()/totpPeriod) }

// New recovery codes are second factors: the password alone must not give any.
func TestV14637AuthRecoveryCodesNeedSecondFactor(t *testing.T) {
	v1454FreshLimits(t)
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v14637a-rec", false)
	raw := v14637aTOTP(t, c)
	codes, hashed := newRecoveryCodes()
	db.Exec(`UPDATE users SET recovery_codes=? WHERE id=?`, hashed, c.userID)
	pw := "pw-v14637a-rec-123456"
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
	if st, _ := regen("wrong", v14637aCode(raw)); st != 400 {
		t.Errorf("a wrong password with the code: %d", st)
	}
	if u, _ := loadUser("id=?", c.userID); u.Recovery != hashed {
		t.Fatal("a refused request changed the codes")
	}
	st, fresh := regen(pw, v14637aCode(raw))
	if st != 200 || len(fresh) != len(codes) {
		t.Fatalf("with an authenticator code: %d %v", st, fresh)
	}
	if st, _ := regen(pw, v14637aCode(raw)); st != 400 {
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
func TestV14637AuthRecoveryCodesAfterSetupAndWithPasskey(t *testing.T) {
	v1454FreshLimits(t)
	_, u, b, d := pkSetup(t, "v14637a-pk", false)
	var setup struct{ Secret string }
	if code := b.call("POST", "/api/auth/2fa/setup", nil, &setup); code != 200 {
		t.Fatalf("setup: %d", code)
	}
	raw, _ := decodeTOTPSecret(setup.Secret)
	var got struct {
		Codes []string `json:"recovery_codes"`
	}
	if code := b.call("POST", "/api/auth/2fa/enable", map[string]string{"code": v14637aCode(raw)}, &got); code != 200 || len(got.Codes) == 0 {
		t.Fatalf("enable: %d", code)
	}
	if code := b.call("POST", "/api/auth/2fa/recovery", map[string]string{"password": "pw-v14637a-pk-123456", "code": got.Codes[0]}, &got); code != 200 {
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
func TestV14637AuthStoppedPendingAccountStaysOff(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14637a-stop-admin", true)
	for _, how := range []string{"stop", "disable", "nothing", "enable"} {
		name := "v14637a-pend-" + how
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
func TestV14637AuthMFATokenEndsWithAccess(t *testing.T) {
	v1454FreshLimits(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14637a-mfa-admin", true)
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
		c := newTestUser(t, srv, fmt.Sprintf("v14637a-mfa-%d", i), false)
		raw := v14637aTOTP(t, c)
		anon := v1462Anon(t, c)
		_, out := v1462Login(anon, c.name(), "pw-"+c.name()+"-123456")
		tok, _ := out["mfa_token"].(string)
		if tok == "" {
			t.Fatalf("%s: no token: %v", x.how, out)
		}
		if code := x.do(c); code != 200 {
			t.Fatalf("%s: %d", x.how, code)
		}
		if code := anon.jsonDo("POST", "/api/auth/mfa", map[string]string{"mfa_token": tok, "code": v14637aCode(raw)}, nil); code != x.want {
			t.Errorf("%s, then the second step: %d, want %d", x.how, code, x.want)
		}
	}
}

func TestV14637AuthMFATokenOfPasskeyEndsWithAccess(t *testing.T) {
	v1454FreshLimits(t)
	reportSetting(t, "passkey_login", "second_factor")
	srv, u, _, d := pkSetup(t, "v14637a-pkmfa", false)
	b := newPKBrowser(t, srv)
	_, me := b.password("v14637a-pkmfa")
	if !me.MFARequired {
		t.Fatalf("no second step: %+v", me)
	}
	if _, err := revokeUserSessions(u.userID, 0); err != nil {
		t.Fatal(err)
	}
	if code, _ := b.signIn(d, me.MFAToken); code != 401 || b.cookie != nil {
		t.Errorf("the token of before: %d", code)
	}
	_, me = b.password("v14637a-pkmfa")
	if code, me := b.signIn(d, me.MFAToken); code != 200 {
		t.Errorf("a new sign-in: %d %+v", code, me)
	}
}

func TestV14637AuthMFATokenOfDirectoryIdentity(t *testing.T) {
	v1454FreshLimits(t)
	d := newV1454Directory(t, "v14637a-oidc")
	db.Exec(`UPDATE users SET sso_only=1 WHERE id=?`, d.user.userID)
	var iid int
	db.QueryRow(`SELECT id FROM user_identities WHERE user_id=?`, d.user.userID).Scan(&iid)
	second := func(change, back string) int {
		t.Helper()
		raw := v14637aTOTP(t, d.user)
		u, err := loadUser("id=?", d.user.userID)
		if err != nil {
			t.Fatal(err)
		}
		tok := newMFAToken(u, iid) // what the callback gives after the directory sign-in
		if _, err := db.Exec(change); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(back)
		return v1462Anon(t, d.user).jsonDo("POST", "/api/auth/mfa", map[string]string{"mfa_token": tok, "code": v14637aCode(raw)}, nil)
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
func TestV14637AuthFirstRunDNSRebinding(t *testing.T) {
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
func TestV14637AuthLDAPOffEndsAccess(t *testing.T) {
	v1454FreshLimits(t)
	keepRoleSettings(t)
	keepDirectorySettings(t)
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "v14637a-ld-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	ops := f.group("WRM Operators")
	f.user("v14637ald", "pw-v14637ald", ops)
	f.user("v14637aboth", "pw-v14637aboth", ops)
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
	only, both := signIn("v14637ald"), signIn("v14637aboth")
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
	if code, _, _ := passwordLogin(t, srv, "v14637aboth", "local-Passw0rd-1"); code != 200 {
		t.Errorf("its local password: %d", code)
	}

	// On again: the directory decides at the next sign-in.
	set(map[string]interface{}{"enabled": true})
	if works(only) {
		t.Error("the old session came back")
	}
	if only = signIn("v14637ald"); !works(only) || accountStopped(only.userID) {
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
	only = signIn("v14637ald")
	if code := admin.jsonDo("DELETE", path, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if works(only) || !accountStopped(only.userID) || !works(both) {
		t.Errorf("directory removed: session works=%v, with a local password=%v", works(only), works(both))
	}
}

// A break-glass administrator keeps the last second factor.
func TestV14637AuthBreakGlassKeepsSecondFactor(t *testing.T) {
	v1454FreshLimits(t)
	_, u, b, _ := pkSetup(t, "v14637a-bg", true)
	disable := func() (int, bool) {
		t.Helper()
		raw := v14637aTOTP(t, u)
		code := b.call("POST", "/api/auth/2fa/disable", map[string]string{"password": "pw-v14637a-bg-123456", "code": v14637aCode(raw)}, nil)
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
func TestV14637AuthSCIMActive(t *testing.T) {
	keepRoleSettings(t)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14637a-sc-admin", true)
	var out map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/scim", map[string]interface{}{"name": "v14637a scim"}, &out); code != 200 {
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
	if c := sc.do("POST", "/Users", body("v14637a-bad", "disabled"), nil); c != 400 {
		t.Errorf("create with an unreadable active: %d", c)
	}
	if _, err := loadUser("username=?", "v14637a-bad"); err == nil {
		t.Error("the refused account exists")
	}
	var u map[string]interface{}
	if c := sc.do("POST", "/Users", body("v14637a-sc"), &u); c != http.StatusCreated {
		t.Fatal(c)
	}
	path := "/Users/" + fmt.Sprint(u["id"])
	for _, x := range []struct {
		body     map[string]interface{}
		code     int
		disabled bool
	}{
		{body("v14637a-sc"), 200, false}, // created without active: on
		{body("v14637a-sc", false), 200, true},
		{body("v14637a-sc"), 200, true},
		{body("v14637a-sc", nil), 200, true},
		{body("v14637a-sc", "disabled"), 400, true},
		{body("v14637a-sc", 1), 400, true},
		{body("v14637a-sc", "True"), 200, false},
		{body("v14637a-sc", "no"), 400, false},
		{body("v14637a-sc"), 200, false},
	} {
		code := sc.do("PUT", path, x.body, nil)
		now, err := loadUser("username=?", "v14637a-sc")
		if err != nil {
			t.Fatal(err)
		}
		if code != x.code || now.Disabled != x.disabled {
			t.Errorf("PUT %v: %d, disabled=%v; want %d, %v", x.body, code, now.Disabled, x.code, x.disabled)
		}
	}
}

// v14637aWays is an installation with two identity providers and a directory.
type v14637aWays struct {
	*v1456Accounts
	f          *fakeIdP
	admin      *testClient
	a, b, ldap int
}

func newV14637aWays(t *testing.T) *v14637aWays {
	t.Helper()
	w := &v14637aWays{v1456Accounts: newV1456Accounts(t), f: newFakeIdP(t)}
	useFakeIdP(t, w.f)
	w.admin = w.user("v14637a-boss", true, "")
	w.a = newOIDCProvider(t, w.admin, w.f, map[string]interface{}{"name": "A", "rules": []map[string]interface{}{}})
	w.b = newOIDCProvider(t, w.admin, w.f, map[string]interface{}{"name": "B", "rules": []map[string]interface{}{}})
	w.ldap = w.exec(`INSERT INTO ldap_directories (name, kind, url, base_dn, enabled, created_at) VALUES ('L','ad','ldaps://ldap.example.com','dc=example',1,?)`, nowRFC())
	return w
}

// person has access only through the given directories ("a", "b", "l"), an AI connection and a
// share, but no sign-in session.
func (w *v14637aWays) person(name, ways string) int {
	w.t.Helper()
	id := w.exec(`INSERT INTO users (username, password_hash, sso_only, created_at) VALUES (?,'!sso',1,?)`, name, nowRFC())
	for _, way := range ways {
		w.identity(id, string(way))
	}
	w.grant(id, "v14637a-"+name)
	w.share(id, "link")
	return id
}

func (w *v14637aWays) identity(user int, way string) int {
	w.t.Helper()
	if way == "l" {
		return w.exec(`INSERT INTO ldap_identities (user_id, directory_id, object_key, created_at, last_ok_at) VALUES (?,?,?,?,?)`, user, w.ldap, "k"+itoa(user), nowRFC(), nowRFC())
	}
	refresh := "v14637a-" + way + itoa(user)
	w.f.mu.Lock()
	w.f.refresh[refresh] = map[string]interface{}{"sub": "s" + itoa(user)}
	w.f.mu.Unlock()
	return w.exec(`INSERT INTO user_identities (user_id, provider_id, subject, refresh_token, created_at, last_ok_at) VALUES (?,?,?,?,?,?)`,
		user, map[string]int{"a": w.a, "b": w.b}[way], "s"+itoa(user), encryptValue(refresh), nowRFC(), nowRFC())
}

// access says what is left of it: "all", "none" or what it is.
func (w *v14637aWays) access(user int) string {
	w.t.Helper()
	ai, stopped := w.num(`SELECT COUNT(*) FROM mcp_tokens WHERE user_id=? AND revoked_at=''`, user), accountStopped(user)
	switch {
	case ai == 1 && !stopped:
		return "all"
	case ai == 0 && stopped:
		return "none"
	}
	return fmt.Sprintf("%d AI connections, stopped=%v", ai, stopped)
}

func (w *v14637aWays) want(what string, users map[int]string) {
	w.t.Helper()
	for id, want := range users {
		if got := w.access(id); got != want {
			w.t.Errorf("%s: %s has %s, want %s", what, usernameOf(id), got, want)
		}
	}
}

func (w *v14637aWays) off(path string) {
	w.t.Helper()
	if code := w.admin.jsonDo("PUT", path, map[string]interface{}{"enabled": false}, nil); code != 200 {
		w.t.Fatalf("%s off: %d", path, code)
	}
}

// A provider or directory that is turned off ends the access of the people who sign in only
// through it, also without a session, and of nobody who has another way in.
func TestV14637AuthOffEndsOnlyTheLastWay(t *testing.T) {
	w := newV14637aWays(t)
	only, moved, ldapOnly, toOIDC := w.person("only", "a"), w.person("moved", "ab"), w.person("ldap-only", "l"), w.person("to-oidc", "lb")
	local := w.user("v14637a-local", false, "local-Passw0rd-1")
	iid := w.identity(local.userID, "a")
	w.exec(`UPDATE auth_sessions SET identity_id=? WHERE user_id=?`, iid, local.userID)
	w.grant(local.userID, "v14637a-local")

	w.off("/api/admin/oidc/" + itoa(w.a))
	w.want("provider off", map[int]string{only: "none", moved: "all", ldapOnly: "all", toOIDC: "all", local.userID: "all"})
	if local.jsonDo("GET", "/api/auth/me", nil, nil) != 401 {
		t.Error("the session through the provider goes on")
	}
	if w.num(`SELECT COUNT(*) FROM audit_log WHERE action='oidc.access_ended' AND target='only'`) == 0 {
		t.Error("no audit entry")
	}
	w.off("/api/admin/ldap/" + itoa(w.ldap))
	w.want("directory off", map[int]string{moved: "all", ldapOnly: "none", toOIDC: "all"})

	// The last way ends too, here without the handler (an older version), and although the
	// account was checked a moment ago.
	w.exec(`UPDATE user_identities SET last_check_at=?`, nowRFC())
	w.exec(`UPDATE oidc_providers SET enabled=0`)
	oidcRevalidateOnce()
	w.want("both off", map[int]string{moved: "none", toOIDC: "none"})
}

// Who left the identity provider is found without a sign-in session.
func TestV14637AuthRevalidatesWithoutSession(t *testing.T) {
	w := newV14637aWays(t)
	refuse := func(user int, way string) {
		token := decryptValue(w.str(`SELECT refresh_token FROM user_identities WHERE user_id=? AND provider_id=?`, user, map[string]int{"a": w.a, "b": w.b}[way]))
		w.f.mu.Lock()
		w.f.refused[token] = true
		w.f.mu.Unlock()
	}
	stays, left, moved := w.person("stays", "a"), w.person("left", "a"), w.person("moved", "ab")
	noToken, old, oldMoved := w.person("no-token", "a"), w.person("old", "a"), w.person("old-moved", "ab")
	sharing := w.person("sharing", "a")
	w.exec(`DELETE FROM mcp_tokens WHERE user_id=?`, sharing)
	refuse(left, "a")
	refuse(moved, "a")
	refuse(sharing, "a")
	w.exec(`UPDATE user_identities SET refresh_token='' WHERE user_id IN (?,?) OR user_id=? AND provider_id=?`, noToken, old, oldMoved, w.a)
	w.exec(`UPDATE user_identities SET last_ok_at='2000-01-01T00:00:00Z' WHERE user_id=? OR user_id=? AND provider_id=?`, old, oldMoved, w.a)
	local := w.user("v14637a-local", false, "local-Passw0rd-1") // signs in with the WRM password
	w.identity(local.userID, "a")
	w.grant(local.userID, "v14637a-local")
	refuse(local.userID, "a")

	oidcRevalidateOnce()
	w.want("revalidated", map[int]string{stays: "all", left: "none", moved: "all", noToken: "all", old: "none", oldMoved: "all", local.userID: "all"})
	if !accountStopped(sharing) {
		t.Error("somebody who only shares was not checked")
	}
	if local.jsonDo("GET", "/api/auth/me", nil, nil) != 200 {
		t.Error("the session with the WRM password ended")
	}
	if w.num(`SELECT revoked FROM user_identities WHERE user_id=? AND provider_id=?`, moved, w.a) != 1 || w.num(`SELECT revoked FROM user_identities WHERE user_id=? AND provider_id=?`, moved, w.b) != 0 {
		t.Error("the refused link stays, or the other one went")
	}
	// The other one is refused too: nothing is left.
	refuse(moved, "b")
	w.exec(`UPDATE user_identities SET last_check_at=''`)
	oidcRevalidateOnce()
	w.want("refused by both", map[int]string{stays: "all", moved: "none"})
}

// Removing the link of an account without a password ends everything, unless it has another one.
func TestV14637AuthUnlinkEndsAccess(t *testing.T) {
	w := newV14637aWays(t)
	only, moved, ldapMoved := w.person("only", "a"), w.person("moved", "ab"), w.person("ldap-moved", "lb")
	for _, path := range []string{
		"/api/admin/oidc/identities/" + w.str(`SELECT id FROM user_identities WHERE user_id=?`, only),
		"/api/admin/oidc/identities/" + w.str(`SELECT id FROM user_identities WHERE user_id=? AND provider_id=?`, moved, w.a),
		"/api/admin/ldap/" + itoa(w.ldap),
	} {
		if code := w.admin.jsonDo("DELETE", path, nil, nil); code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
	}
	w.want("unlinked", map[int]string{only: "none", moved: "all", ldapMoved: "all"})
	if code := w.admin.jsonDo("DELETE", "/api/admin/oidc/"+itoa(w.b), nil, nil); code != 200 {
		t.Fatal(code)
	}
	w.want("provider removed", map[int]string{moved: "none", ldapMoved: "none"})
}

// An administrator who can sign in is always left.
func TestV14637AuthAnAdministratorCanSignIn(t *testing.T) {
	w := newV14637aWays(t)
	w.exec(`UPDATE users SET sso_only=1 WHERE id=?`, w.admin.userID) // the only administrator signs in through A
	iid := w.identity(w.admin.userID, "a")
	call := func(method, path string, body interface{}) (int, string) {
		t.Helper()
		var out struct{ Code string }
		code := w.admin.jsonDo(method, path, body, &out)
		return code, out.Code
	}
	off := map[string]interface{}{"enabled": false}
	a, l := "/api/admin/oidc/"+itoa(w.a), "/api/admin/ldap/"+itoa(w.ldap)
	refused := func(when string) {
		t.Helper()
		for _, x := range []struct {
			method, path string
			body         interface{}
		}{{"PUT", a, off}, {"DELETE", a, nil}, {"DELETE", "/api/admin/oidc/identities/" + itoa(iid), nil}} {
			if code, why := call(x.method, x.path, x.body); code != 409 || why != "no_admin_left" {
				t.Errorf("%s: %s %s: %d %q", when, x.method, x.path, code, why)
			}
		}
		if w.num(`SELECT enabled FROM oidc_providers WHERE id=?`, w.a) != 1 || w.num(`SELECT COUNT(*) FROM user_identities WHERE id=? AND revoked=0`, iid) != 1 || w.admin.jsonDo("GET", "/api/auth/me", nil, nil) != 200 {
			t.Fatalf("%s: a refused change changed something", when)
		}
	}
	refused("nobody else")
	// Each of these cannot sign in either.
	w.exec(`INSERT INTO users (username, password_hash, is_admin, role, sso_only, created_at) VALUES ('no-way','!sso',1,'admin',1,?)`, nowRFC())
	w.user("disabled", true, "")
	w.exec(`UPDATE users SET disabled=1 WHERE username='disabled'`)
	refused("others who cannot sign in")
	w.user("local", true, "")
	local := w.num(`SELECT id FROM users WHERE username='local'`)
	v1454Setting(t, "local_login", "break_glass") // the directory and B are still on
	refused("a local one the policy does not let in")
	if code, _ := call("PUT", "/api/admin/users/"+itoa(w.admin.userID), map[string]interface{}{"display_name": "Boss"}); code != 200 {
		t.Errorf("another change of the account: %d", code)
	}

	w.exec(`UPDATE users SET break_glass=1, totp_enabled=1 WHERE id=?`, local)
	if code, _ := call("PUT", l, off); code != 200 {
		t.Errorf("the directory nobody needs: %d", code)
	}
	if n, err := activeAdminCount(db); n != 2 || err != nil {
		t.Errorf("%d administrators can sign in (%v), want 2", n, err)
	}
	// The one through A is stopped by the break-glass administrator, who must stay then.
	boss := &testClient{t: t, srv: w.srv, userID: local}
	rec := httptest.NewRecorder()
	if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), local, ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			boss.cookie = c
		}
	}
	if code := boss.jsonDo("PUT", a, off, nil); code != 200 {
		t.Errorf("with a break-glass administrator: %d", code)
	}
	other := w.user("another", true, "") // may not sign in: B is on and the policy is break_glass
	path := "/api/admin/users/" + itoa(local)
	for what, code := range map[string]int{
		"disable":    other.jsonDo("PUT", path, map[string]interface{}{"disabled": true}, nil),
		"demote":     other.jsonDo("PUT", path, map[string]interface{}{"role": "user"}, nil),
		"stop":       other.jsonDo("POST", path+"/stop", map[string]string{}, nil),
		"delete":     other.jsonDo("DELETE", path, nil, nil),
		"ordinarily": other.jsonDo("PUT", path, map[string]interface{}{"break_glass": false}, nil) - 9,
	} {
		if code != 400 {
			t.Errorf("%s the last one who can sign in: %d", what, code)
		}
	}
	if u, _ := loadUser("id=?", local); u.Disabled || !u.IsAdmin || !u.BreakGlass {
		t.Error("the last one who can sign in was changed")
	}
	if code := other.jsonDo("PUT", "/api/admin/users/"+itoa(w.admin.userID), map[string]interface{}{"disabled": true}, nil); code != 200 {
		t.Errorf("disable an administrator who cannot sign in: %d", code)
	}
	if code := other.jsonDo("DELETE", "/api/admin/oidc/"+itoa(w.b), nil, nil); code != 200 {
		t.Errorf("the last provider: %d", code)
	}
	if code := other.jsonDo("PUT", path, map[string]interface{}{"disabled": true}, nil); code != 200 {
		t.Errorf("without a provider a WRM password is enough: %d", code)
	}
}

// A change is refused only when it is the one that takes the last way in.
func TestV14637AuthLastAdministratorOtherWays(t *testing.T) {
	w := newV14637aWays(t)
	w.exec(`UPDATE users SET sso_only=1 WHERE id=?`, w.admin.userID) // the only administrator signs in through A
	w.identity(w.admin.userID, "a")
	self, a := "/api/admin/users/"+itoa(w.admin.userID), "/api/admin/oidc/"+itoa(w.a)
	code := func(c *testClient, method, path string, body interface{}) (int, string) {
		t.Helper()
		var out struct{ Code string }
		n := c.jsonDo(method, path, body, &out)
		return n, out.Code
	}
	// Directories do not let break-glass accounts in, and this one has no WRM password.
	if n, why := code(w.admin, "PUT", self, map[string]interface{}{"break_glass": true}); n != 409 || why != "break_glass_password" {
		t.Errorf("break-glass without a password: %d %q", n, why)
	}
	if w.num(`SELECT break_glass FROM users WHERE id=?`, w.admin.userID) != 0 || w.admin.jsonDo("GET", "/api/auth/me", nil, nil) != 200 {
		t.Fatal("the refused change was stored")
	}
	w.exec(`UPDATE users SET sso_only=0 WHERE id=?`, w.admin.userID)
	w.exec(`DELETE FROM user_identities WHERE user_id=?`, w.admin.userID)

	// The policy would leave nobody while a provider is on, and so would a provider under the policy.
	if n, why := code(w.admin, "PUT", "/api/admin/settings", map[string]interface{}{"local_login": "break_glass"}); n != 409 || why != "no_admin_left" {
		t.Errorf("the policy: %d %q", n, why)
	}
	w.exec(`UPDATE oidc_providers SET enabled=0`)
	w.exec(`UPDATE ldap_directories SET enabled=0`)
	if n, _ := code(w.admin, "PUT", "/api/admin/settings", map[string]interface{}{"local_login": "break_glass"}); n != 200 {
		t.Errorf("the policy without a provider: %d", n)
	}
	t.Cleanup(func() { setSetting("local_login", "all") })
	if n, why := code(w.admin, "PUT", a, map[string]interface{}{"enabled": true}); n != 409 || why != "no_admin_left" {
		t.Errorf("turn a provider on: %d %q", n, why)
	}

	// Nobody can sign in any more, but the sessions are open: a second administrator can be stopped.
	w.exec(`UPDATE oidc_providers SET enabled=1 WHERE id=?`, w.b)
	second, third := w.user("v14637a-second", true, ""), w.user("v14637a-third", true, "")
	if n, _ := code(w.admin, "POST", "/api/admin/users/"+itoa(second.userID)+"/stop", map[string]string{}); n != 200 {
		t.Errorf("stop another administrator: %d", n)
	}
	if n, _ := code(w.admin, "PUT", "/api/admin/users/"+itoa(third.userID), map[string]interface{}{"role": "user"}); n != 200 {
		t.Errorf("demote another administrator: %d", n)
	}
	if n, why := code(w.admin, "DELETE", a, nil); n != 200 {
		t.Errorf("delete a provider that was off: %d %q", n, why)
	}
	if n, _ := code(w.admin, "PUT", self, map[string]interface{}{"break_glass": true}); n != 200 {
		t.Errorf("break-glass with a WRM password: %d", n)
	}
	if n, err := activeAdminCount(db); n != 1 || err != nil {
		t.Errorf("%d administrators can sign in (%v), want 1", n, err)
	}
}

// A WRM password that the policy does not accept is no way in: the access ends with the provider.
func TestV14637AuthPasswordThePolicyRefuses(t *testing.T) {
	w := newV14637aWays(t)
	w.exec(`UPDATE users SET break_glass=1, totp_enabled=1 WHERE id=?`, w.admin.userID)
	v1454Setting(t, "local_login", "break_glass")
	people := map[string]int{}
	for name, way := range map[string]string{"off": "a", "unlinked": "b", "directory": "l", "both": "ab"} {
		id := w.person("policy-"+name, way)
		w.exec(`UPDATE users SET sso_only=0 WHERE id=?`, id)
		people[name] = id
	}
	for _, x := range []struct{ method, path string }{
		{"PUT", "/api/admin/oidc/" + itoa(w.a)},
		{"PUT", "/api/admin/ldap/" + itoa(w.ldap)},
		{"DELETE", "/api/admin/oidc/identities/" + w.str(`SELECT id FROM user_identities WHERE user_id=?`, people["unlinked"])},
	} {
		if code := w.admin.jsonDo(x.method, x.path, map[string]interface{}{"enabled": false}, nil); code != 200 {
			t.Fatalf("%s %s: %d", x.method, x.path, code)
		}
	}
	for name, id := range people {
		want := 0
		if name == "both" {
			want = 1
		}
		if n := w.num(`SELECT COUNT(*) FROM mcp_tokens WHERE user_id=? AND revoked_at=''`, id); n != want {
			t.Errorf("%s: %d AI connections, want %d", name, n, want)
		}
	}
}
