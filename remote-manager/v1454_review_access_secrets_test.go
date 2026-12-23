package main

import (
	"fmt"
	"net"
	"strconv"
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
