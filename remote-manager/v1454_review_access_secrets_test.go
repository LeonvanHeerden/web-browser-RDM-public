package main

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Second round: where saved passwords may go, and confirmations nobody else can block.

// ra54Unconfirmed takes the fresh confirmation of the sign-in away: only the session is left.
func ra54Unconfirmed(u *testClient) {
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, u.userID)
}

// ra54Pending is the fingerprint of the key a login of the user was just refused for.
func ra54Pending(u *testClient, host string) string {
	pendingHostKeys.Lock()
	defer pendingHostKeys.Unlock()
	for k, p := range pendingHostKeys.m {
		if p.userID == u.userID && len(k) > len(host) && k[:len(host)+1] == host+"|" {
			return k[len(host)+1:]
		}
	}
	return ""
}

// A stolen session must not decide which host key proves that a saved password stays with its
// server: not by showing WRM a key on a route of its own first, and not by replacing the known one.
func TestV1454ReviewRerouteNeedsAProvenKey(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	for _, admin := range []bool{false, true} {
		t.Run(fmt.Sprintf("admin=%v", admin), func(t *testing.T) {
			u := newTestUser(t, srv, fmt.Sprintf("ra54-reroute-%v", admin), admin)
			target := startTestSSHServer(t)
			forget := func() { db.Exec(`DELETE FROM known_hosts WHERE host LIKE ?`, "%"+target) }
			forget()
			t.Cleanup(forget)
			victim := u.addConnection("ra54 victim", target)
			_, jp, _ := net.SplitHostPort(startTestSSHServer(t))
			jump := u.addConnection("ra54 jump", "localhost:"+jp)
			_, jp2, _ := net.SplitHostPort(startTestSSHServer(t))
			jump2 := u.addConnection("ra54 jump 2", "localhost:"+jp2)
			ra54Unconfirmed(u)
			reroute := func(conn, via int) int {
				var out map[string]interface{}
				code := u.jsonDo("PUT", j54Path(conn), map[string]interface{}{"name": "ra54 rerouted", "host": target, "protocol": "SSH", "username": testSSHUser, "auth_method": "PASSWORD", "jump_id": via}, &out)
				if code == 403 && out["action"] != "saved_secret_address" {
					t.Errorf("refused for another reason: %v", out)
				}
				return code
			}
			if code := reroute(victim, jump); code != 403 {
				t.Fatalf("unknown server: %d", code)
			}
			// the key is seen on the new route first
			decoy := u.addConnectionVia("ra54 decoy", target, jump)
			if ok, out := ra54Terminal(t, u, decoy, ""); !ok {
				t.Fatalf("decoy: %s", out)
			}
			if code := reroute(victim, jump); code != 403 {
				t.Errorf("after seeding the key through the new jump host: %d", code)
			}
			// the decoy itself proved the server on its route: another route is free for it
			if code := reroute(decoy, jump2); code != 200 {
				t.Errorf("another route to a server that is known on the old one: %d", code)
			}
			// opened directly, the server itself showed the key
			if ok, out := ra54Terminal(t, u, victim, ""); !ok {
				t.Fatalf("direct: %s", out)
			}
			if code := reroute(victim, jump); code != 200 {
				t.Errorf("after WRM saw the key at the server itself: %d", code)
			}
			if !admin {
				return
			}
			// replacing the known key is a decision about saved passwords
			direct := u.addConnection("ra54 direct", target)
			storeHostKey(target, "ssh-ed25519", "SHA256:ra54real", []byte("the real key"), "tofu", "")
			if ok, _ := ra54Terminal(t, u, decoy, ""); ok {
				t.Fatal("a changed key was accepted")
			}
			accept := map[string]string{"host": target, "fingerprint": ra54Pending(u, target)}
			var out map[string]interface{}
			if code := u.jsonDo("POST", "/api/hostkeys/accept", accept, &out); code != 403 || out["step_up"] != true {
				t.Errorf("replace a host key without a confirmation: %d %v", code, out)
			}
			if code := u.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": "pw-ra54-reroute-true-123456"}, nil); code != 200 {
				t.Fatal(code)
			}
			if code := u.jsonDo("POST", "/api/hostkeys/accept", accept, nil); code != 200 {
				t.Errorf("with a confirmation: %d", code)
			}
			ra54Unconfirmed(u)
			if code := reroute(direct, jump); code != 200 {
				t.Errorf("a key accepted with a confirmation counts: %d", code)
			}
		})
	}
	// accepting the first key of a new server needs no confirmation, and proves nothing about
	// another route
	u := newTestUser(t, srv, "ra54-strict", false)
	v1454Setting(t, "host_key_policy", "strict")
	c := Connection{UserID: u.userID, Host: "ra54-strict.example.com:22", Protocol: "SSH"}
	jump := 7
	c.JumpID = &jump
	u.addConnection("ra54 strict", c.Host)
	if err := checkHostKey(c, c.Host, "ssh-ed25519", "SHA256:ra54strict", []byte("k"), true, nil); asHostKeyError(err) == nil {
		t.Fatal(err)
	}
	ra54Unconfirmed(u)
	if code := u.jsonDo("POST", "/api/hostkeys/accept", map[string]string{"host": "RA54-strict.example.com:022", "fingerprint": "SHA256:ra54strict"}, nil); code != 200 {
		t.Errorf("accept the first key: %d", code)
	}
	if hostKeyKnown(Connection{UserID: u.userID, Host: c.Host}, c) || !hostKeyKnown(c, c) {
		t.Error("the accepted key counts for its own route only")
	}
}

// A vault password with a host list does not follow a connection to a jump host of the user
// because the same connection was opened there with another password before.
func TestV1454ReviewVaultLoginNeedsAProvenKey(t *testing.T) {
	u := newTestUser(t, newTestServer(t), "ra54-vault", false)
	host := "ra54-vault.example.com:22"
	res, err := db.Exec(`INSERT INTO credentials (owner_id, name, username, password, hosts) VALUES (?,'ra54 vault','x',?,'*.example.com')`, u.userID, encryptValue("secret"))
	if err != nil {
		t.Fatal(err)
	}
	id64, _ := res.LastInsertId()
	cred := int(id64)
	jump := u.addConnection("ra54 vault jump", "10.70.0.1:22")
	was := Connection{UserID: u.userID, Host: host, Protocol: "SSH", AuthMethod: "PASSWORD", Password: "typed", JumpID: &jump}
	storeHostKey(userHostKey(u.userID, host), "ssh-ed25519", "SHA256:x", []byte("x"), "tofu", keyRoute(was))
	is := was
	is.AuthMethod, is.Password, is.CredentialID = "CREDENTIAL", "", &cred
	if !looseVaultPassword(Connection{}, is) {
		t.Error("a login that starts to use the vault password relies on a key of its own jump host")
	}
	if looseVaultPassword(is, is) {
		t.Error("a login that already used it on this route")
	}
}

// Somebody who guesses at the sign-in page cannot keep an administrator from confirming, and
// guesses in a session end that session.
func TestV1454ReviewConfirmationsPerSession(t *testing.T) {
	keepJIT(t)
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "4")
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "ra54-confirm", true)
	const pw = "pw-ra54-confirm-123456"
	ra54Unconfirmed(admin)
	for i := range 6 {
		passwordLogin(t, srv, "ra54-confirm", fmt.Sprint("wrong-", i))
	}
	if _, locked := v1454Lock(t, admin.userID); !locked {
		t.Fatal("the sign-in page did not lock the account")
	}
	confirm := func(c *testClient, pw string) int {
		return c.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": pw}, nil)
	}
	if code := confirm(admin, pw); code != 200 {
		t.Errorf("confirm while a stranger locks the account: %d", code)
	}
	if _, locked := v1454Lock(t, admin.userID); !locked {
		t.Error("the confirmation lifted the lock of the sign-in page")
	}
	db.Exec(`UPDATE users SET failed_logins=0, locked_until='' WHERE id=?`, admin.userID)

	// guesses in a second session end it; a right one clears its count
	stolen := ltSignIn(t, admin)
	for i, want := range []int{403, 403, 200, 403, 403, 403, 401, 401} {
		p := "guess"
		if want == 200 {
			p = pw
		}
		if code := confirm(stolen, p); code != want {
			t.Fatalf("try %d: %d, want %d", i+1, code, want)
		}
	}
	// new sessions get no new tries, the one from before the guesses is not affected
	fresh := ltSignIn(t, admin)
	if code := confirm(fresh, pw); code != 429 {
		t.Errorf("a session made after the guesses: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET created_at=? WHERE id=?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), ltSessionID(t, admin))
	if code := confirm(admin, pw); code != 200 {
		t.Errorf("the session from before: %d", code)
	}
	if fails, locked := v1454Lock(t, admin.userID); fails != 0 || locked {
		t.Errorf("confirmations counted for the sign-in page: %d %v", fails, locked)
	}
}

// The status check does not send the shared vault password of a proxy through a jump host of
// the user: opening the connection is refused, so checking it is too.
func TestV1454ReviewStatusCheckKeepsHostList(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	boss := newTestUser(t, srv, "ra54-px-boss", false)
	mate := newTestUser(t, srv, "ra54-px-mate", false)
	rogue := startTestProxy(t, "socks5", "svc", "Vault-secret-9") // what the mate's jump host leads to
	host, portS, _ := net.SplitHostPort(rogue.addr)
	port, _ := strconv.Atoi(portS)
	var cr credential
	if code := boss.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "ra54 proxy login", "username": "svc", "password": "Vault-secret-9", "hosts": host}, &cr); code != 200 {
		t.Fatal(code)
	}
	db.Exec(`INSERT OR IGNORE INTO credential_grants (credential_id, user_id) VALUES (?,?)`, cr.ID, mate.userID)
	var p proxyDef
	if code := mate.jsonDo("POST", "/api/proxies", map[string]interface{}{"name": "ra54 p", "kind": "socks5", "host": host, "port": port, "credential_id": cr.ID, "remote_dns": true}, &p); code != 200 {
		t.Fatalf("proxy: %d", code)
	}
	_, jp, _ := net.SplitHostPort(startTestSSHServer(t))
	jump := mate.addConnection("ra54 own jump", "localhost:"+jp)
	conn := mate.addConnectionVia("ra54 via", "10.68.0.1:22", jump)
	setProxy(conn, p.ID)
	if _, err := openTargetRoute(ltConn(t, conn)); err == nil {
		t.Fatal("opening it was not refused")
	}
	target := statusTarget{addr: "10.68.0.1:22", proto: "SSH", jump: jump, proxy: p.ID, user: mate.userID}
	if got := probeViaJump(jump, []statusTarget{target})[target.key]; got.State != "unknown" {
		t.Errorf("status: %+v", got)
	}
	if len(rogue.seen()) > 0 {
		t.Error("the status check logged in behind the user's jump host with the vault password")
	}
	// a caller that does not say which jump hosts is refused
	if _, err := proxyOf(Connection{UserID: mate.userID, ProxyID: &p.ID, Name: "x"}, true); err == nil {
		t.Error("proxy behind an unknown jump host")
	}
}

// A provider that does not send auth_time: a new one is refused, one from before the update is
// accepted until the administrator turns the switch off. Test sign-in and the security check
// say which it is. A sign-in time that is there always counts.
func TestV1454ReviewDirectoryWithoutSignInTime(t *testing.T) {
	keepDeviceTrustState(t)
	d := newV1454Directory(t, "ra54-idp")
	admin := newTestUser(t, d.srv, "ra54-idp-boss", true)
	set := func(on bool) {
		t.Helper()
		if code := admin.jsonDo("PUT", "/api/admin/oidc/"+strconv.Itoa(d.pid), map[string]interface{}{"accept_no_auth_time": on}, nil); code != 200 {
			t.Fatalf("switch: %d", code)
		}
	}
	confirms := func(at interface{}) bool {
		t.Helper()
		db.Exec(`UPDATE auth_sessions SET step_up_at='2000-01-01T00:00:00Z' WHERE user_id=?`, d.user.userID)
		ok := d.confirm(at)["ok"] == true
		if fresh := v1454StepUpAge(t, d.user.userID) < time.Minute; fresh != ok {
			t.Fatalf("answer %v, session confirmed %v", ok, fresh)
		}
		return ok
	}
	posture := func() string {
		c, shown := signInTimeCheck(levelIndex("business"))
		if !shown {
			t.Fatal("the security check is not shown")
		}
		return c.Value + " " + c.Status
	}
	now := time.Now().Unix()

	if got := posture(); got != "unknown info" {
		t.Errorf("new provider: %s", got)
	}
	if confirms(nil) || posture() != "missing warn" {
		t.Errorf("a new provider without auth_time: %s", posture())
	}
	set(true)
	if !confirms(nil) || posture() != "accepted warn" {
		t.Errorf("switch on: %s", posture())
	}
	var detail string
	db.QueryRow(`SELECT details FROM audit_log WHERE user_id=? AND action='auth.step_up' ORDER BY id DESC LIMIT 1`, d.user.userID).Scan(&detail)
	if !strings.Contains(detail, "not sent by the provider") {
		t.Errorf("audit: %s", detail)
	}
	if confirms(time.Now().Add(-time.Hour).Unix()) || confirms("just now") || confirms(0) {
		t.Error("an old or unreadable sign-in time is accepted")
	}
	set(false)
	if !confirms(now) || posture() != "sent ok" {
		t.Errorf("a provider that sends auth_time: %s", posture())
	}
	if confirms(nil) {
		t.Error("switch off again: accepted")
	}

	// Another application at the provider: what was seen before says nothing about it.
	if code := admin.jsonDo("PUT", "/api/admin/oidc/"+strconv.Itoa(d.pid), map[string]interface{}{"client_id": "wrm-other"}, nil); code != 200 || posture() != "unknown info" {
		t.Errorf("after a change of the application: %s", posture())
	}
}

// Test sign-in says whether the claim came and whether WRM accepts a confirmation without it.
func TestV1454ReviewTestSignInTellsSignInTime(t *testing.T) {
	d := newV1454Directory(t, "ra54-tst")
	admin := newTestUser(t, d.srv, "ra54-tst-boss", true)
	for _, on := range []bool{false, true} {
		db.Exec(`UPDATE oidc_providers SET accept_no_auth_time=? WHERE id=?`, boolToInt(on), d.pid)
		for _, at := range []interface{}{nil, time.Now().Unix()} {
			b := newBrowser(t, d.srv, d.f)
			b.setSession(admin)
			var st, res map[string]interface{}
			if code := b.jsonDo("POST", "/api/auth/oidc/start", map[string]interface{}{"provider": d.pid, "mode": "test"}, &st); code != 200 {
				t.Fatalf("start: %d %v", code, st)
			}
			d.f.next(d.claims(at))
			b.get(st["url"].(string))
			b.jsonDo("GET", "/api/auth/oidc/result?state="+url.QueryEscape(st["state"].(string)), nil, &res)
			if res["auth_time_sent"] != (at != nil) || res["accept_no_auth_time"] != on {
				t.Errorf("switch %v, claim %v: %v", on, at, res)
			}
		}
	}
}

// Providers that are there when the column is added keep working without auth_time.
func TestV1454ReviewSignInTimeMigration(t *testing.T) {
	newTestServer(t)
	keepDeviceTrustState(t)
	t.Cleanup(func() { // as in a new database
		db.Exec(`ALTER TABLE oidc_providers DROP COLUMN accept_no_auth_time`)
		db.Exec(`ALTER TABLE oidc_providers ADD COLUMN accept_no_auth_time INTEGER NOT NULL DEFAULT 0`)
	})
	for _, col := range []string{"accept_no_auth_time", "auth_time_seen"} {
		if _, err := db.Exec(`ALTER TABLE oidc_providers DROP COLUMN ` + col); err != nil {
			t.Fatal(err)
		}
	}
	id := deviceTrustProvider(t, "ra54-old", false, "", true)
	for i := 0; i < 2; i++ { // every start runs it
		initSignInTimeSchema()
		if p, err := loadOIDCProvider(id); err != nil || p.AcceptNoAuthTime != (i == 0) {
			t.Fatalf("start %d: %+v %v", i, p, err)
		}
		db.Exec(`UPDATE oidc_providers SET accept_no_auth_time=0`) // the administrator turned it off
	}
}

// An installation from Git may write a vault password into a file on the server, where it can
// be read: that needs the confirmation of showing it. A user name or a typed value does not.
func TestV1454ReviewProvisionPasswordFile(t *testing.T) {
	j := newJ54(t, "ra54-git")
	keepRoleSettings(t)
	setSetting("require_step_up", "1")
	was := getSetting("git_install")
	setSetting("git_install", "all")
	t.Cleanup(func() { setSetting("git_install", was) })
	u, other := j.user, j.admin
	var cr, foreign credential
	u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "ra54 db", "username": "demo", "password": "ra54-secret"}, &cr)
	other.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "ra54 db b", "username": "demo", "password": "ra54-other"}, &foreign)
	conn := u.addConnection("ra54 git target", "10.68.1.1:22")
	ask := func(value map[string]interface{}) (int, map[string]interface{}) {
		var out map[string]interface{}
		code := u.jsonDo("POST", "/api/git/runs", map[string]interface{}{"kind": "install", "provision": map[string]interface{}{"conn_id": conn, "services": []interface{}{
			map[string]interface{}{"app": "demo-api", "path": "/opt/demo-api", "files": []interface{}{
				map[string]interface{}{"path": ".env", "mode": "template", "template": ".env.example", "values": map[string]interface{}{"line:2": value}}}}}}}, &out)
		return code, out
	}
	ra54Unconfirmed(u)
	if code, out := ask(map[string]interface{}{"cred_id": cr.ID}); code != 403 || out["step_up"] != true || out["action"] != "saved_secret_file" {
		t.Errorf("vault password without a confirmation: %d %v", code, out)
	}
	for what, v := range map[string]map[string]interface{}{"user name": {"cred_id": cr.ID, "part": "username"}, "typed": {"value": "x"}} {
		if code, out := ask(v); code != 400 || out["step_up"] != nil { // past the question: there is no such service here
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	if code, out := ask(map[string]interface{}{"cred_id": foreign.ID}); code != 400 || out["step_up"] != nil {
		t.Errorf("somebody else's credential: %d %v", code, out)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), u.userID)
	if code, out := ask(map[string]interface{}{"cred_id": cr.ID}); code != 400 {
		t.Errorf("confirmed: %d %v", code, out)
	}

	// Whoever needs access to see the password needs it here too, before anything runs.
	bound := u.addConnection("ra54 git bound", "10.68.1.2:22")
	db.Exec(`UPDATE connections SET auth_method='CREDENTIAL', credential_id=? WHERE id=?`, cr.ID, bound)
	j.rule("connection", strconv.Itoa(bound), nil)
	if code, out := ask(map[string]interface{}{"cred_id": cr.ID}); code != 403 || !strings.Contains(fmt.Sprint(out["error"]), "Just-in-time access is required") {
		t.Errorf("password of a protected server: %d %v", code, out)
	}
}

// A failed deletion says what is left: an account that is disabled and signed out.
func TestV1454ReviewFailedDeletionSaysSo(t *testing.T) {
	sqliteOnly(t) // its trigger is SQLite's
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "ra54-del-boss", true)
	u := newTestUser(t, srv, "ra54-del", false)
	block := func(event string) func() {
		t.Helper()
		if _, err := db.Exec(`CREATE TRIGGER ra54_block BEFORE ` + event + ` ON users WHEN OLD.id=` + strconv.Itoa(u.userID) + ` BEGIN SELECT RAISE(ABORT, 'blocked by the test'); END`); err != nil {
			t.Fatal(err)
		}
		return func() { db.Exec(`DROP TRIGGER ra54_block`) }
	}
	remove := func() (int, string) {
		var out map[string]interface{}
		code := admin.jsonDo("DELETE", "/api/admin/users/"+strconv.Itoa(u.userID), nil, &out)
		return code, fmt.Sprint(out["error"])
	}
	free := block("UPDATE OF disabled")
	code, msg := remove()
	free()
	if row, _ := loadUser("id=?", u.userID); code != 500 || !strings.Contains(msg, "is unchanged") || row.Disabled {
		t.Errorf("nothing done: %d %q", code, msg)
	}
	free = block("DELETE")
	code, msg = remove()
	free()
	if row, _ := loadUser("id=?", u.userID); code != 500 || !row.Disabled || strings.Contains(msg, "unchanged") || !strings.Contains(msg, "is now disabled and signed out") {
		t.Errorf("disabled, not deleted: %d %q", code, msg)
	}
	if code, _ = remove(); code != 200 {
		t.Errorf("once more: %d", code)
	}
}

// When WRM cannot check the access of an AI session, the next tool call is refused. The session
// itself stays and is asked again.
func TestV1454ReviewAICallNeedsACheck(t *testing.T) {
	keepRoleSettings(t)
	setSetting("ai_assistant", "all")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "ra54-ai", false)
	s := &aiSession{UserID: u.userID, access: ownLive(u.userID, u.addConnection("ra54 ai", "10.68.2.1:22"))}
	if ok, why := s.userAllowed(); !ok {
		t.Fatalf("before: %s", why)
	}
	if _, err := db.Exec(`ALTER TABLE users RENAME TO ra54_hidden`); err != nil {
		t.Fatal(err)
	}
	ok, why := s.userAllowed()
	still, whyStill := s.stillAllowed()
	if _, err := db.Exec(`ALTER TABLE ra54_hidden RENAME TO users`); err != nil {
		t.Fatal(err)
	}
	if ok || !strings.Contains(why, "could not check") {
		t.Errorf("a call that cannot be checked: %v %q", ok, why)
	}
	if !still {
		t.Errorf("the open session: %q", whyStill)
	}
}
