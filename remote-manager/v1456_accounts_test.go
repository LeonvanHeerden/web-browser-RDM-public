package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"
)

// Accounts, sign-in, revocations, host keys and settings while the database does not answer: an
// error is not an answer, and a revocation that was not stored is not reported as done.

// v1456Accounts is a fresh database whose statements can fail, with a server on it.
type v1456Accounts struct {
	*v1454DB
	t   *testing.T
	srv *httptest.Server
}

func newV1456Accounts(t *testing.T) *v1456Accounts {
	t.Helper()
	a := &v1456Accounts{v1454DB: newV1454DB(t), t: t}
	lockdownCache.RLock()
	st, loaded := lockdownCache.st, lockdownCache.loaded
	lockdownCache.RUnlock()
	t.Cleanup(func() { v1456Lockdown(st, loaded) })
	v1456Lockdown(lockdownState{}, false)
	v1456NoRateLimit()
	a.srv = newTestServer(t)
	return a
}

// v1456NoRateLimit forgets the sign-ins so far: these tests repeat them for every statement.
func v1456NoRateLimit() {
	loginAttemptsMu.Lock()
	clear(loginAttempts)
	loginAttemptsMu.Unlock()
	mcpRate.Lock()
	clear(mcpRate.m)
	mcpRate.Unlock()
}

func v1456Lockdown(st lockdownState, loaded bool) {
	lockdownCache.Lock()
	lockdownCache.st, lockdownCache.loaded = st, loaded
	lockdownCache.Unlock()
}

// failing: every statement with this text fails until heal.
func (a *v1456Accounts) failAt(text string) {
	a.failOn(func(q string) bool { return strings.Contains(strings.Join(strings.Fields(q), " "), text) })
}

func (a *v1456Accounts) down() { a.failOn(func(string) bool { return true }) }
func (a *v1456Accounts) heal() { a.failOn(func(string) bool { return false }) }

// failNth lets only the n-th statement fail; the result gives its text, "" when there was none.
// WRM also writes in the background (audit entries stored late), so the text has a lock.
func (a *v1456Accounts) failNth(n int) func() string {
	var mu sync.Mutex
	i, text := 0, ""
	a.failOn(func(q string) bool {
		mu.Lock()
		defer mu.Unlock()
		if i++; i == n {
			text = strings.Join(strings.Fields(q), " ")
		}
		return i == n
	})
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return text
	}
}

func (a *v1456Accounts) exec(q string, args ...interface{}) int {
	a.t.Helper()
	res, err := db.Exec(q, args...)
	if err != nil {
		a.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return int(id)
}

func (a *v1456Accounts) str(q string, args ...interface{}) (s string) {
	a.t.Helper()
	if err := db.QueryRow(q, args...).Scan(&s); err != nil {
		a.t.Fatalf("%s: %v", q, err)
	}
	return s
}

func (a *v1456Accounts) num(q string, args ...interface{}) int {
	a.t.Helper()
	n, err := strconv.Atoi(a.str(q, args...))
	if err != nil {
		a.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// user is a signed-in account; its password is bcrypt of password ("" = none that works).
func (a *v1456Accounts) user(name string, admin bool, password string) *testClient {
	a.t.Helper()
	hash := "x"
	if password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			a.t.Fatal(err)
		}
		hash = string(h)
	}
	id := a.exec(`INSERT INTO users (username, password_hash, is_admin, role, created_at) VALUES (?,?,?,?,?)`,
		name, hash, boolToInt(admin), map[bool]string{true: "admin", false: "user"}[admin], nowRFC())
	rec := httptest.NewRecorder()
	if err := createAuthSession(rec, httptest.NewRequest("GET", "/", nil), id, ""); err != nil {
		a.t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return &testClient{t: a.t, srv: a.srv, cookie: c, userID: id}
		}
	}
	a.t.Fatal("no session cookie")
	return nil
}

func (a *v1456Accounts) share(owner int, mode string) ShareLink {
	a.t.Helper()
	token := randomToken(24)
	a.exec(`INSERT INTO share_links (owner_id, token, name, public, active, created_at, access_mode, guest_role, expires_at) VALUES (?,?,'v1456',0,1,?,?,'operator','')`, owner, token, nowRFC(), mode)
	s, err := getShareByToken(token)
	if err != nil {
		a.t.Fatal(err)
	}
	return s
}

func (a *v1456Accounts) grant(userID int, token string) int {
	return a.exec(`INSERT INTO mcp_tokens (user_id, name, token_hash, mode, created_at, expires_at) VALUES (?,'v1456',?,'ask',?,?)`,
		userID, sha256Hex(token), nowRFC(), time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
}

// live opens something with this access and says whether it was ended.
func (a *v1456Accounts) live(l liveAccess) func() bool {
	var mu sync.Mutex
	ended := false
	a.t.Cleanup(trackLive(liveTransfers, l, func(string) { mu.Lock(); ended = true; mu.Unlock() }))
	return func() bool { mu.Lock(); defer mu.Unlock(); return ended }
}

// H1: a revocation the database did not take is answered with 503 and leaves no audit entry that
// says it is done. What the person has open ends anyway. The next try does everything.
func TestV1456AccountsRevocationNotStored(t *testing.T) {
	a := newV1456Accounts(t)
	v1454Setting(t, "require_step_up", "0")
	v1454Setting(t, "allow_link_shares", "1")
	boss := a.user("v1456-boss", true, "")
	type step struct {
		by           *testClient
		method, path string
		body         interface{}
		done         string      // query for 1: it is stored
		open         *liveAccess // ends in any case
	}
	guest := "g:0123456789abcdef0123456789abcdef"
	member := func(u *testClient) ShareLink {
		s := a.share(boss.userID, "members")
		a.exec(`INSERT INTO share_members (share_id, user_id, role, added_at) VALUES (?,?,'operator',?)`, s.ID, u.userID, nowRFC())
		return s
	}
	for _, c := range []struct {
		name, fail string
		prepare    func(u *testClient) step
	}{
		{"disable an account", "UPDATE users SET disabled", func(u *testClient) step {
			return step{boss, "PUT", fmt.Sprintf("/api/admin/users/%d", u.userID), map[string]bool{"disabled": true},
				fmt.Sprintf(`SELECT disabled FROM users WHERE id=%d`, u.userID), &liveAccess{UserID: u.userID}}
		}},
		{"disable an account, sessions", "DELETE FROM auth_sessions", func(u *testClient) step {
			return step{boss, "PUT", fmt.Sprintf("/api/admin/users/%d", u.userID), map[string]bool{"disabled": true},
				fmt.Sprintf(`SELECT disabled FROM users WHERE id=%d`, u.userID), &liveAccess{UserID: u.userID}}
		}},
		{"stop an account", "UPDATE users SET disabled", func(u *testClient) step {
			return step{boss, "POST", fmt.Sprintf("/api/admin/users/%d/stop", u.userID), map[string]string{"reason": "test"},
				fmt.Sprintf(`SELECT disabled FROM users WHERE id=%d`, u.userID), &liveAccess{UserID: u.userID}}
		}},
		{"reset a password", "UPDATE mcp_tokens", func(u *testClient) step {
			a.grant(u.userID, "v1456-reset")
			return step{boss, "POST", fmt.Sprintf("/api/admin/users/%d/reset-password", u.userID), map[string]string{},
				fmt.Sprintf(`SELECT must_change_password FROM users WHERE id=%d`, u.userID), nil}
		}},
		{"turn 2FA on", "UPDATE users SET totp_secret", func(u *testClient) step {
			secret := newTOTPSecret()
			raw, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
			a.exec(`UPDATE users SET totp_pending=? WHERE id=?`, encryptValue(secret), u.userID)
			return step{u, "POST", "/api/auth/2fa/enable", map[string]string{"code": totpCodeAt(raw, time.Now().Unix()/totpPeriod)},
				fmt.Sprintf(`SELECT totp_enabled FROM users WHERE id=%d`, u.userID), nil}
		}},
		{"lock the screen", "UPDATE auth_sessions SET locked_at", func(u *testClient) step {
			return step{u, "POST", "/api/auth/lock", map[string]string{},
				fmt.Sprintf(`SELECT CASE WHEN COALESCE(locked_at,'')='' THEN 0 ELSE 1 END FROM auth_sessions WHERE user_id=%d`, u.userID), nil}
		}},
		{"sign out", "DELETE FROM auth_sessions", func(u *testClient) step {
			return step{u, "POST", "/api/auth/logout", nil, fmt.Sprintf(`SELECT 1-COUNT(*) FROM auth_sessions WHERE user_id=%d`, u.userID), nil}
		}},
		{"revoke an AI connection", "UPDATE mcp_tokens", func(u *testClient) step {
			id := a.grant(u.userID, "v1456-one")
			return step{u, "DELETE", fmt.Sprintf("/api/mcp/grants/%d", id), nil, fmt.Sprintf(`SELECT CASE revoked_at WHEN '' THEN 0 ELSE 1 END FROM mcp_tokens WHERE id=%d`, id), nil}
		}},
		{"revoke all AI connections", "UPDATE mcp_tokens", func(u *testClient) step {
			id := a.grant(u.userID, "v1456-all")
			return step{u, "POST", "/api/mcp/revoke-all", nil, fmt.Sprintf(`SELECT CASE revoked_at WHEN '' THEN 0 ELSE 1 END FROM mcp_tokens WHERE id=%d`, id), nil}
		}},
		{"remove a member from a share", "DELETE FROM share_members", func(u *testClient) step {
			s := member(u)
			return step{boss, "DELETE", fmt.Sprintf("/api/shares/%d/members/%d", s.ID, u.userID), nil,
				fmt.Sprintf(`SELECT 1-COUNT(*) FROM share_members WHERE share_id=%d`, s.ID), &liveAccess{UserID: u.userID, ShareID: s.ID, ShareOwner: boss.userID}}
		}},
		{"remove a member with the whole list", "DELETE FROM share_members", func(u *testClient) step {
			s := member(u)
			return step{boss, "PUT", fmt.Sprintf("/api/shares/%d", s.ID), map[string]interface{}{"members": []int{}},
				fmt.Sprintf(`SELECT 1-COUNT(*) FROM share_members WHERE share_id=%d`, s.ID), nil}
		}},
		{"ban a guest", "INSERT INTO share_participants", func(u *testClient) step {
			s := a.share(boss.userID, "link")
			pid := a.exec(`INSERT INTO share_participants (share_id, pkey, name, first_seen, last_seen) VALUES (?,?,'x','','')`, s.ID, guest)
			return step{boss, "PUT", fmt.Sprintf("/api/shares/%d/participants/%d", s.ID, pid), map[string]bool{"banned": true},
				fmt.Sprintf(`SELECT banned FROM share_participants WHERE id=%d`, pid), &liveAccess{ShareID: s.ID, ShareOwner: boss.userID, shareToken: s.Token, shareCtx: accessCtx{GuestPKey: guest}}}
		}},
		{"delete a share", "DELETE FROM share_links", func(u *testClient) step {
			s := member(u)
			return step{boss, "DELETE", fmt.Sprintf("/api/shares/%d", s.ID), nil,
				fmt.Sprintf(`SELECT 1-COUNT(*) FROM share_links WHERE id=%d`, s.ID), &liveAccess{UserID: u.userID, ShareID: s.ID, ShareOwner: boss.userID}}
		}},
		{"change the link of a share", "UPDATE share_links SET token", func(u *testClient) step {
			s := member(u)
			return step{boss, "POST", fmt.Sprintf("/api/shares/%d/rotate", s.ID), nil,
				fmt.Sprintf(`SELECT 1-COUNT(*) FROM share_links WHERE token='%s'`, s.Token), &liveAccess{UserID: u.userID, ShareID: s.ID, ShareOwner: boss.userID}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := c.prepare(a.user("v1456-"+strings.ReplaceAll(c.name, " ", "-"), false, ""))
			ended := func() bool { return true }
			if s.open != nil {
				ended = a.live(*s.open)
			}
			entries := func() int { return a.num(`SELECT COUNT(*) FROM audit_log WHERE action<>'security.alert'`) }
			before := entries()
			var out map[string]interface{}
			a.failAt(c.fail)
			code := s.by.jsonDo(s.method, s.path, s.body, &out)
			a.heal()
			if code != 503 {
				t.Errorf("not stored: %d %v, want 503", code, out)
			}
			if a.num(s.done) != 0 {
				t.Error("one part was stored although another one failed")
			}
			if n := entries() - before; n != 0 {
				t.Errorf("%d audit entries for something that was not done", n)
			}
			if !ended() {
				t.Error("what the person has open goes on")
			}
			if code := s.by.jsonDo(s.method, s.path, s.body, &out); code != 200 || a.num(s.done) != 1 || entries() == before {
				t.Errorf("second try: %d %v", code, out)
			}
		})
	}
}

// H1 for SCIM: the identity provider hears 500 and sends the change again, and that one counts.
func TestV1456AccountsSCIMNotStored(t *testing.T) {
	a := newV1456Accounts(t)
	a.user("v1456-boss", true, "")
	key := scimClientKeyPrefix + "v1456"
	a.exec(`INSERT INTO scim_clients (name, token_hash, rules, created_at, last_used_at) VALUES ('idp',?,'[{"claim":"group","value":"Ops","role":"operator"}]',?,?)`, sha256Hex(key), nowRFC(), nowRFC())
	idp := &scimTestClient{t: t, srv: a.srv, token: key}
	a.failAt("FROM scim_clients")
	code := idp.do("GET", "/Users", nil, nil)
	a.heal()
	if code != 500 {
		t.Errorf("the token cannot be checked: %d, want 500", code)
	}
	create := func(name string) (string, int) {
		var out struct {
			ID string `json:"id"`
		}
		if code := idp.do("POST", "/Users", map[string]interface{}{"userName": name, "active": true}, &out); code != 201 {
			t.Fatalf("create %s: %d", name, code)
		}
		return out.ID, a.num(`SELECT user_id FROM scim_users WHERE scim_id=?`, out.ID)
	}
	off := map[string]interface{}{"Operations": []map[string]interface{}{{"op": "replace", "path": "active", "value": false}}}
	for _, method := range []string{"PATCH", "DELETE"} {
		id, uid := create("v1456-" + strings.ToLower(method))
		for _, fail := range []string{"UPDATE users SET disabled=1", "UPDATE scim_users", "DELETE FROM auth_sessions", "SELECT is_admin"} {
			ended := a.live(liveAccess{UserID: uid})
			body := interface{}(off)
			if method == "DELETE" {
				body = nil
			}
			a.failAt(fail)
			code := idp.do(method, "/Users/"+id, body, nil)
			a.heal()
			if code != 500 || a.num(`SELECT disabled FROM users WHERE id=?`, uid) != 0 || a.num(`SELECT active FROM scim_users WHERE user_id=?`, uid) != 1 {
				t.Errorf("%s while %q fails: %d", method, fail, code)
			}
			if fail != "SELECT is_admin" && !ended() {
				t.Errorf("%s while %q fails: what the account has open goes on", method, fail)
			}
		}
		if n := a.num(`SELECT COUNT(*) FROM audit_log WHERE action IN ('scim.user_disabled','scim.user_deleted') AND target=?`, "v1456-"+strings.ToLower(method)); n != 0 {
			t.Errorf("%s: %d audit entries for something that was not done", method, n)
		}
		code := idp.do(method, "/Users/"+id, map[string]interface{}(off), nil)
		if code >= 300 || a.num(`SELECT disabled FROM users WHERE id=?`, uid) != 1 {
			t.Errorf("%s, second try: %d", method, code)
		}
	}

	// A group change is stored with the roles that follow from it, or not at all.
	id, uid := create("v1456-ops")
	var group struct {
		ID string `json:"id"`
	}
	if code := idp.do("POST", "/Groups", map[string]interface{}{"displayName": "Ops", "members": []map[string]string{{"value": id}}}, &group); code != 201 || a.str(`SELECT role FROM users WHERE id=?`, uid) != "operator" {
		t.Fatalf("create the group: %d, role %s", code, a.str(`SELECT role FROM users WHERE id=?`, uid))
	}
	empty := map[string]interface{}{"displayName": "Ops", "members": []string{}}
	a.failAt("UPDATE users SET")
	code = idp.do("PUT", "/Groups/"+group.ID, empty, nil)
	a.heal()
	if code != 500 || a.num(`SELECT COUNT(*) FROM scim_group_members WHERE user_id=?`, uid) != 1 {
		t.Errorf("the role could not be taken away: %d, member of %d groups", code, a.num(`SELECT COUNT(*) FROM scim_group_members WHERE user_id=?`, uid))
	}
	if code := idp.do("PUT", "/Groups/"+group.ID, empty, nil); code != 200 || a.str(`SELECT role FROM users WHERE id=?`, uid) == "operator" {
		t.Errorf("second try: %d, role %s", code, a.str(`SELECT role FROM users WHERE id=?`, uid))
	}

	// A large group is changed in batches. When one fails, the repeated request does the rest.
	const many = scimBatch + 5
	var members []map[string]string
	for i := range many {
		uid := a.exec(`INSERT INTO users (username, password_hash, created_at) VALUES (?,'x','')`, fmt.Sprintf("v1456-many-%d", i))
		a.exec(`INSERT INTO scim_users (user_id, client_id, scim_id, user_name, active) SELECT ?, id, ?, ?, 1 FROM scim_clients`, uid, fmt.Sprintf("many-%d", i), fmt.Sprintf("v1456-many-%d", i))
		members = append(members, map[string]string{"value": fmt.Sprintf("many-%d", i)})
	}
	if code := idp.do("DELETE", "/Groups/"+group.ID, nil, nil); code != 204 {
		t.Fatalf("delete the group: %d", code)
	}
	if code := idp.do("POST", "/Groups", map[string]interface{}{"displayName": "Old", "members": members}, &group); code != 201 {
		t.Fatalf("create the large group: %d", code)
	}
	operators := func() int { return a.num(`SELECT COUNT(*) FROM users WHERE role='operator'`) }
	rename := func(failing bool) int {
		n := 0
		a.failOn(func(q string) bool {
			if strings.HasPrefix(q, "UPDATE users SET is_admin") {
				n++
			}
			return failing && n > scimBatch
		})
		defer a.heal()
		return idp.do("PUT", "/Groups/"+group.ID, map[string]interface{}{"displayName": "Ops", "members": members}, nil)
	}
	if code := rename(true); code != 500 || operators() != scimBatch || a.num(`SELECT COUNT(*) FROM audit_log WHERE action='scim.group_renamed'`) != 0 {
		t.Errorf("the second batch fails: %d, %d operators", code, operators())
	}
	if code := rename(false); code != 200 || operators() != many || a.num(`SELECT COUNT(*) FROM team_members m JOIN teams t ON t.id=m.team_id WHERE t.name='Ops'`) != many {
		t.Errorf("second try: %d, %d operators, want %d", code, operators(), many)
	}
}

// H1: WRM turns AI off by itself after repeated blocked commands. When that is not stored, the
// AI sessions end, no entry says it is done, and the next blocked command tries again.
func TestV1456AccountsAIBlockNotStored(t *testing.T) {
	a := newV1456Accounts(t)
	ana := a.user("v1456-ana", false, "")
	aiBlast.Lock()
	hits, alerted := aiBlast.hits, aiBlast.alerted
	aiBlast.hits, aiBlast.alerted = map[int][]aiBlastHit{}, map[int]time.Time{}
	aiBlast.Unlock()
	t.Cleanup(func() { aiBlast.Lock(); aiBlast.hits, aiBlast.alerted = hits, alerted; aiBlast.Unlock() })
	blocked := func(n int) {
		for i := range n {
			aiBlastDestructiveBlock(ana.userID, "v1456-ana", 0, "wipe_disk", fmt.Sprintf("rm -rf /srv/%d", i))
		}
	}
	a.failAt("UPDATE users SET ai_blocked")
	blocked(aiBlastLimit)
	a.heal()
	if n := a.num(`SELECT COUNT(*) FROM audit_log WHERE action='ai.user_blocked'`); n != 0 {
		t.Errorf("%d entries that AI is off, but it is on", n)
	}
	blocked(1)
	if a.num(`SELECT ai_blocked FROM users WHERE id=?`, ana.userID) != 1 || a.num(`SELECT COUNT(*) FROM audit_log WHERE action='ai.user_blocked'`) != 1 {
		t.Error("the next blocked command does not turn AI off")
	}
}

// H2: only an answer that there is no administrator makes the first account one.
func TestV1456AccountsEnsureAdmin(t *testing.T) {
	a := newV1456Accounts(t)
	first := a.user("v1456-first", false, "")
	boss := a.user("v1456-boss", true, "")
	a.exec(`UPDATE users SET disabled=1 WHERE id=?`, first.userID)
	isAdmin := func() bool { return a.num(`SELECT is_admin FROM users WHERE id=?`, first.userID) == 1 }
	for n := 1; ; n++ {
		hit := a.failNth(n)
		ensureAdminExists()
		a.heal()
		if isAdmin() {
			t.Fatalf("the first account is an administrator because this failed: %s", hit())
		}
		if hit() == "" {
			break
		}
	}
	a.failAt("SELECT COUNT(*) FROM users")
	code := boss.jsonDo("PUT", fmt.Sprintf("/api/admin/users/%d", boss.userID), map[string]string{"display_name": "Boss"}, nil)
	a.heal()
	if code != 503 {
		t.Errorf("administrators could not be counted: %d, want 503", code)
	}
	a.exec(`UPDATE users SET disabled=1 WHERE id=?`, boss.userID)
	if ensureAdminExists(); !isAdmin() || a.num(`SELECT disabled FROM users WHERE id=?`, first.userID) != 0 {
		t.Error("without an active administrator the first account becomes one")
	}
}

// H3: an outage neither lifts a lockdown nor signs a break-glass administrator out.
func TestV1456AccountsLockdownOutage(t *testing.T) {
	a := newV1456Accounts(t)
	ana := a.user("v1456-ana", false, "")
	glass := a.user("v1456-glass", true, "")
	a.exec(`UPDATE users SET break_glass=1 WHERE id=?`, glass.userID)
	me := func(c *testClient) int { return c.jsonDo("GET", "/api/connections", nil, nil) }
	if me(ana) != 200 {
		t.Fatal("no lockdown yet")
	}
	if _, err := setLockdown(true, "test", "v1456-boss", "cli"); err != nil {
		t.Fatal(err)
	}

	// The first read after a start fails: nobody is let in, and nobody loses the sign-in session.
	const state = "FROM app_settings WHERE key"
	v1456Lockdown(lockdownState{}, false)
	var watch lockdownWatch
	a.failAt(state)
	watch.tick()
	if code := me(ana); code != 503 {
		t.Errorf("lockdown unknown: %d, want 503", code)
	}
	if !lockdownActive() {
		t.Error("a lockdown that cannot be read counts as none")
	}
	a.heal()
	if a.num(`SELECT COUNT(*) FROM auth_sessions`) != 2 {
		t.Error("a sign-in session was deleted although WRM did not know whether there is a lockdown")
	}

	// It is read: it takes effect, but not half.
	a.failAt("DELETE FROM auth_sessions")
	watch.tick()
	a.heal()
	if n := a.num(`SELECT COUNT(*) FROM audit_log WHERE action='security.lockdown_enforced'`); n != 0 || watch.applied {
		t.Error("applied, although the sign-in sessions could not be deleted")
	}
	watch.tick()
	if n := a.num(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=?`, ana.userID); n != 0 || !watch.applied {
		t.Errorf("the next round: %d sessions left, applied %v", n, watch.applied)
	}

	// Later the state cannot be read: it stays as it was.
	a.failAt(state)
	watch.tick()
	a.heal()
	if !lockdownActive() {
		t.Error("a failed read lifted the lockdown")
	}
	// The emergency account stays signed in, whatever fails.
	for n := 1; ; n++ {
		hit := a.failNth(n)
		code := me(glass)
		a.heal()
		if hit() == "" {
			if code != 200 {
				t.Errorf("break-glass administrator: %d", code)
			}
			break
		}
		if code == 401 || code == 403 {
			t.Errorf("break-glass administrator: %d when this fails: %s", code, hit())
		}
	}
	if a.num(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=?`, glass.userID) != 1 {
		t.Error("the break-glass administrator was signed out")
	}
	if _, err := setLockdown(false, "", "v1456-glass", "cli"); err != nil {
		t.Fatal(err)
	}
	if watch.tick(); lockdownActive() || watch.applied {
		t.Error("the end of the lockdown was not noticed")
	}
}

// H4: a trusted host key that cannot be read is not an unknown host.
func TestV1456AccountsHostKeyUnreadable(t *testing.T) {
	a := newV1456Accounts(t)
	v1454Setting(t, "host_key_policy", "tofu")
	ana := a.user("v1456-ana", false, "")
	via := a.exec(`INSERT INTO connections (name, protocol, host, user_id) VALUES ('hop','SSH','hop.example.com',?)`, ana.userID)
	host := "server.example.com:22"
	key := func() ssh.PublicKey {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	right, wrong := key(), key()
	check := func(c Connection, k ssh.PublicKey) error {
		return checkHostKey(c, host, k.Type(), ssh.FingerprintSHA256(k), k.Marshal(), true, nil)
	}
	direct := Connection{ID: 1, UserID: ana.userID, Host: "server.example.com"}
	hop := direct
	hop.JumpID = &via

	a.failAt("INSERT OR IGNORE INTO known_hosts")
	err := check(direct, right)
	a.heal()
	if err == nil {
		t.Error("connected although the key could not be remembered: the next one would be trusted as the first")
	}
	if err := check(direct, right); err != nil {
		t.Fatal(err)
	}
	if err := check(hop, right); err != nil {
		t.Fatal(err)
	}
	stored := func() string { return a.str(`SELECT fingerprint FROM known_hosts WHERE host=?`, host) }
	for _, c := range []Connection{direct, hop} {
		var bad *hostKeyError
		if err := check(c, wrong); !errors.As(err, &bad) || bad.Kind != "mismatch" {
			t.Fatalf("healthy: %v", err)
		}
		for n := 1; ; n++ {
			hit := a.failNth(n)
			err := check(c, wrong)
			a.heal()
			if err == nil || stored() != ssh.FingerprintSHA256(right) {
				t.Fatalf("a wrong key is accepted (%v) when this fails: %s", err, hit())
			}
			if hit() == "" {
				break
			}
		}
	}
	// Nor can its owner accept another key for it, as if it were the first one.
	a.exec(`INSERT INTO connections (name, protocol, host, user_id) VALUES ('server','SSH','server.example.com',?)`, ana.userID)
	for n := 0; ; n++ {
		hit := a.failNth(n)
		var out map[string]interface{}
		code := ana.jsonDo("POST", "/api/hostkeys/accept", map[string]string{"host": host, "fingerprint": ssh.FingerprintSHA256(wrong)}, &out)
		a.heal()
		if code == 200 || n == 0 && code != 403 || stored() != ssh.FingerprintSHA256(right) {
			t.Fatalf("accept another key: %d %v when this fails: %s", code, out, hit())
		}
		if n > 0 && hit() == "" {
			break
		}
	}
	// Without the stored key types the login does not start either.
	a.failAt("FROM known_hosts WHERE host")
	cfg := sshClientConfig(direct, nil, nil)
	a.heal()
	if err := cfg.HostKeyCallback(host, nil, right); err == nil {
		t.Error("the login goes on although the trusted key could not be read")
	}

	// Two connections see a new host at the same time: the first key stays.
	host = "new.example.com:22"
	keys := []ssh.PublicKey{right, wrong}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { errs[i] = check(direct, keys[i%2]) })
	}
	wg.Wait()
	for i, err := range errs {
		if same := stored() == ssh.FingerprintSHA256(keys[i%2]); same != (err == nil) {
			t.Errorf("connection %d: %v, but the trusted key is its own: %v", i, err, same)
		}
	}
}

// H5: nobody gets a second account because their identity could not be read, and no account is
// left behind without its identity.
func TestV1456AccountsOneAccountPerIdentity(t *testing.T) {
	a := newV1456Accounts(t)
	boss := a.user("v1456-boss", true, "")
	keepRoleSettings(t)
	v1454Setting(t, "require_step_up", "0")
	accounts := func() int { return a.num(`SELECT COUNT(*) FROM users`) }
	// enter signs the directory account in and gives the last status; 200 means a full session.
	each := func(t *testing.T, identities string, enter func() int) {
		a.exec(`DELETE FROM users WHERE id<>?`, boss.userID)
		start := accounts()
		signIn := func() int { v1456NoRateLimit(); return enter() }
		for n := 1; ; n++ {
			if n > 400 {
				t.Fatal("the sign-in never ends")
			}
			a.exec(`DELETE FROM users WHERE id<>?`, boss.userID)
			hit := a.failNth(n)
			signIn()
			a.heal()
			created := accounts() - start
			if orphans := a.num(`SELECT COUNT(*) FROM users u WHERE u.id<>? AND NOT EXISTS (SELECT 1 FROM user_identities WHERE user_id=u.id) AND NOT EXISTS (SELECT 1 FROM ldap_identities WHERE user_id=u.id)`, boss.userID); orphans != 0 {
				t.Fatalf("first sign-in: an account without its identity when this fails: %s", hit())
			}
			if signIn() != 200 || accounts() != start+1 {
				t.Fatalf("first sign-in: %d accounts, then %d, when this fails: %s", created, accounts()-start, hit())
			}
			// The same person again, with the same statement failing.
			hit = a.failNth(n)
			signIn()
			a.heal()
			if accounts() != start+1 {
				t.Fatalf("a second account when this fails: %s", hit())
			}
			if hit() == "" {
				break
			}
		}
		var once sync.Once
		a.failOn(func(q string) (fail bool) {
			if strings.Contains(q, identities) {
				once.Do(func() { fail = true })
			}
			return fail
		})
		code := signIn()
		a.heal()
		if code != 503 {
			t.Errorf("the identity cannot be read: %d, want 503", code)
		}
	}
	t.Run("OIDC", func(t *testing.T) {
		f := newFakeIdP(t)
		useFakeIdP(t, f)
		ssoTeam(t, boss)
		start := fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", a.srv.URL, newOIDCProvider(t, boss, f, nil))
		each(t, "FROM user_identities WHERE provider_id=? AND subject=?", func() int {
			f.next(map[string]interface{}{"sub": "v1456-sub", "preferred_username": "v1456-ana", "groups": []string{"g-ops"}})
			b := newBrowser(t, a.srv, f)
			if code, _, _ := b.get(start); code >= 400 {
				return code
			}
			return b.jsonDo("GET", "/api/auth/me", nil, nil)
		})
	})
	t.Run("LDAP", func(t *testing.T) {
		f := newFakeLDAP(t, true)
		ensureTeam(t, boss, "LDAP Ops")
		f.user("v1456-ldap", "Directory-Passw0rd", f.group("WRM Operators"))
		newLDAPDirectory(t, boss, f, nil)
		each(t, "FROM ldap_identities WHERE directory_id=? AND object_key=?", func() int {
			code, _, _ := passwordLogin(t, a.srv, "v1456-ldap", "Directory-Passw0rd")
			return code
		})
	})
}

// H6: WRM does not run with default policies because it could not read its own.
func TestV1456AccountsSettingsAtStart(t *testing.T) {
	a := newV1456Accounts(t)
	settingsStore.Lock()
	old := settingsStore.values
	settingsStore.values = map[string]string{}
	settingsStore.Unlock()
	wait, tries := settingsReadWait, settingsReadTries
	settingsReadWait, settingsReadTries = 0, 3
	t.Cleanup(func() {
		settingsReadWait, settingsReadTries = wait, tries
		settingsStore.Lock()
		settingsStore.values = old
		settingsStore.Unlock()
	})
	a.exec(`INSERT INTO app_settings (key, value) VALUES ('host_key_policy','strict')`)
	a.down()
	err := readAppSettings()
	if err == nil {
		t.Error("the settings could not be read, and WRM starts")
	}
	var n atomic.Int32
	a.failOn(func(string) bool { return n.Add(1) < 3 })
	err = readAppSettings()
	a.heal()
	if err != nil || getSetting("host_key_policy") != "strict" {
		t.Errorf("the database is back before the last try: %v, host_key_policy %q", err, getSetting("host_key_policy"))
	}
	// A change that was not stored does not count until the next start either.
	a.failAt("INSERT INTO app_settings")
	_, err = setSetting("host_key_policy", "off")
	a.heal()
	if err == nil || getSetting("host_key_policy") != "strict" {
		t.Errorf("not stored: %v, host_key_policy %q", err, getSetting("host_key_policy"))
	}
}

// M1: whatever cannot be read during a sign-in, nobody comes in who would not come in otherwise.
func TestV1456AccountsSignInRules(t *testing.T) {
	a := newV1456Accounts(t)
	const password = "Right-Passw0rd-1456"
	a.user("v1456-boss", true, "")
	ana := a.user("v1456-ana", false, password).userID
	for _, s := range []string{"local_login", "require_2fa"} {
		v1454Setting(t, s, map[string]string{"local_login": "all", "require_2fa": "off"}[s])
	}
	dir := a.exec(`INSERT INTO ldap_directories (name, enabled, created_at) VALUES ('v1456',0,?)`, nowRFC())
	in := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, c := range []struct {
		name, password string
		prepare        func()
		restricted     bool // signed in, but only to do what is missing
	}{
		{"wrong password", "Wrong-Passw0rd-1456", func() {}, false},
		{"disabled account", password, func() { a.exec(`UPDATE users SET disabled=1 WHERE id=?`, ana) }, false},
		{"locked account", password, func() { a.exec(`UPDATE users SET locked_until=? WHERE id=?`, in, ana) }, false},
		{"2FA", password, func() { a.exec(`UPDATE users SET totp_enabled=1, totp_secret='x' WHERE id=?`, ana) }, false},
		{"lockdown", password, func() { v1456Lockdown(lockdownState{On: true}, true) }, false},
		{"local sign-in only for break-glass", password, func() {
			mustSetSetting(t, "local_login", "break_glass")
			a.exec(`UPDATE ldap_directories SET enabled=1`)
		}, false},
		{"directory account with an old local password", password, func() {
			a.exec(`UPDATE ldap_directories SET enabled=1`)
			a.exec(`INSERT INTO ldap_identities (user_id, directory_id, object_key, dn, login, created_at) VALUES (?,?,'k','CN=ana','v1456-ana',?)`, ana, dir, nowRFC())
		}, false},
		{"2FA must be set up", password, func() { mustSetSetting(t, "require_2fa", "all") }, true},
		{"password must be changed", password, func() { a.exec(`UPDATE users SET must_change_password=1 WHERE id=?`, ana) }, true},
	} {
		for n := 0; ; n++ { // 0: nothing fails
			a.exec(`DELETE FROM auth_sessions`)
			a.exec(`DELETE FROM ldap_identities`)
			a.exec(`UPDATE ldap_directories SET enabled=0`)
			a.exec(`UPDATE users SET disabled=0, totp_enabled=0, totp_secret='', locked_until='', failed_logins=0, must_change_password=0 WHERE id=?`, ana)
			mustSetSetting(t, "local_login", "all")
			mustSetSetting(t, "require_2fa", "off")
			v1456Lockdown(lockdownState{}, true)
			c.prepare()
			hit := a.failNth(n)
			r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(fmt.Sprintf(`{"username":"v1456-ana","password":%q}`, c.password)))
			r.RemoteAddr = fmt.Sprintf("192.0.2.%d:4000", 1+n)
			w := httptest.NewRecorder()
			apiAuthLoginHandler(w, r)
			a.heal()
			full := a.num(`SELECT COUNT(*) FROM auth_sessions WHERE COALESCE(restricted,'')=''`)
			all := a.num(`SELECT COUNT(*) FROM auth_sessions`)
			if full != 0 || all != 0 && !c.restricted {
				t.Errorf("%s: signed in (%d) when this fails: %s", c.name, w.Code, hit())
			}
			if n > 0 && hit() == "" {
				break
			}
		}
	}
}

// A link from a mail is not "expired" because the database did not answer, and it is only used up
// together with the new password.
func TestV1456AccountsMailLink(t *testing.T) {
	a := newV1456Accounts(t)
	a.user("v1456-boss", true, "")
	ana := a.user("v1456-ana", false, "")
	a.exec(`UPDATE users SET email='ana@example.com', email_verified=1 WHERE id=?`, ana.userID)
	token := authLinkCreate(ana.userID, authLinkActivate, "ana@example.com", time.Hour, "192.0.2.1")
	reset := func() int {
		v1456NoRateLimit()
		return ana.jsonDo("POST", "/api/auth/reset", map[string]string{"token": token, "password": "Another-Passw0rd-1456"}, nil)
	}
	for _, text := range []string{"FROM auth_links", "UPDATE mcp_tokens"} {
		a.failAt(text)
		code := reset()
		a.heal()
		if code != 503 || a.str(`SELECT password_hash FROM users WHERE id=?`, ana.userID) != "x" || a.num(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=?`, ana.userID) != 1 {
			t.Errorf("%s fails: %d", text, code)
		}
	}
	if code := reset(); code != 200 || a.num(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=?`, ana.userID) != 0 {
		t.Errorf("then: %d", code)
	}
	if code := reset(); code != 400 {
		t.Errorf("used twice: %d", code)
	}
}

// M2: who may enter a share is not decided without the database, and a room does not lose the
// people in it for that.
func TestV1456AccountsShareAccess(t *testing.T) {
	a := newV1456Accounts(t)
	v1454Setting(t, "allow_link_shares", "1")
	boss, ana := a.user("v1456-boss", true, "").userID, a.user("v1456-ana", false, "").userID
	guest := accessCtx{GuestPKey: "g:0123456789abcdef0123456789abcdef"}
	mate := a.user("v1456-mate", false, "").userID
	banned, viewer, open, team := a.share(boss, "link"), a.share(boss, "users"), a.share(boss, "link"), a.share(boss, "members")
	tid := a.exec(`INSERT INTO teams (name, created_at) VALUES ('v1456-team',?)`, nowRFC())
	a.exec(`INSERT INTO team_members (team_id, user_id) VALUES (?,?)`, tid, mate)
	a.exec(`INSERT INTO share_teams (share_id, team_id, role, added_at) VALUES (?,?,'operator','')`, team.ID, tid)
	a.exec(`INSERT INTO share_participants (share_id, pkey, name, banned, first_seen, last_seen) VALUES (?,?,'x',1,'','')`, banned.ID, guest.GuestPKey)
	a.exec(`INSERT INTO share_members (share_id, user_id, role, added_at) VALUES (?,?,'viewer','')`, viewer.ID, ana)
	paused := a.share(ana, "link")
	a.exec(`UPDATE users SET disabled=1 WHERE id=?`, ana)
	enters := func(s ShareLink, c accessCtx) (string, *shareDenied) {
		sa, d := resolveShareAccessCtx(s, c)
		if d != nil {
			return "", d
		}
		return sa.Role, nil
	}
	for _, c := range []struct {
		name  string
		share ShareLink
		ctx   accessCtx
		best  string // the most that a failing statement may give
		stays bool   // allowed: a failing statement must say "unknown", not "removed"
	}{
		{"removed guest", banned, guest, "", false},
		{"owner disabled", paused, guest, "", false},
		{"stranger", a.share(boss, "members"), accessCtx{UserID: ana}, "", false},
		{"guest", open, guest, RoleOperator, true},
		{"team member", team, accessCtx{UserID: mate}, RoleOperator, true},
	} {
		for n := 0; ; n++ {
			hit := a.failNth(n)
			role, d := enters(c.share, c.ctx)
			a.heal()
			if roleRank[role] > roleRank[c.best] {
				t.Errorf("%s: enters as %s when this fails: %s", c.name, role, hit())
			}
			if c.stays && (d == nil && role != c.best || d != nil && (hit() == "" || d.Reason != shareUnknownReason)) {
				t.Errorf("%s: %q, %+v when this fails: %s", c.name, role, d, hit())
			}
			if n > 0 && hit() == "" {
				break
			}
		}
	}
	a.exec(`UPDATE users SET disabled=0 WHERE id=?`, ana)
	for n := 1; ; n++ {
		hit := a.failNth(n)
		role, _ := enters(viewer, accessCtx{UserID: ana})
		a.heal()
		if roleRank[role] > roleRank[RoleViewer] {
			t.Errorf("a viewer enters as %s when this fails: %s", role, hit())
		}
		if hit() == "" {
			break
		}
	}
	// Somebody whose sign-in session cannot be read is not a guest.
	a.exec(`INSERT INTO auth_sessions (user_id, token, expires_at) VALUES (?,?,?)`, ana, tokenHash("v1456"), time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "v1456"})
	r.AddCookie(&http.Cookie{Name: guestCookieName, Value: strings.Repeat("a", 32)})
	a.failAt("FROM auth_sessions")
	_, d := resolveShareAccess(r, open)
	a.heal()
	if d == nil || d.Code != 503 {
		t.Errorf("signed in, but not readable: %+v, want 503", d)
	}

	// revalidateRoom checks everybody in the room.
	rm := getRoom(open.ID)
	sa, d := resolveShareAccessCtx(open, guest)
	if d != nil {
		t.Fatal(d.Message)
	}
	p := &participant{pid: "v1456", name: "guest", sa: sa, send: make(chan outMsg, 64), done: make(chan struct{})}
	rm.mu.Lock()
	rm.parts[p.pid] = p
	rm.mu.Unlock()
	t.Cleanup(func() { rm.mu.Lock(); delete(rm.parts, p.pid); rm.mu.Unlock() })
	in := func() bool { rm.mu.Lock(); defer rm.mu.Unlock(); return rm.parts[p.pid] != nil }
	a.failAt("FROM share_participants")
	revalidateRoom(open.ID)
	a.heal()
	if !in() {
		t.Error("removed from the room because the database did not answer")
	}
	if err := setParticipantBanned(open.ID, guest.GuestPKey, true); err != nil {
		t.Fatal(err)
	}
	if revalidateRoom(open.ID); in() {
		t.Error("a banned guest stays in the room")
	}
}

// M9: an outage ends neither the sessions of directory accounts nor AI connections.
func TestV1456AccountsDirectoryOutage(t *testing.T) {
	a := newV1456Accounts(t)
	ana := a.user("v1456-ana", false, "")
	pid := a.exec(`INSERT INTO oidc_providers (name, issuer, client_id, enabled, created_at) VALUES ('v1456','https://idp.example.com','wrm',1,?)`, nowRFC())
	iid := a.exec(`INSERT INTO user_identities (user_id, provider_id, subject, created_at, last_ok_at) VALUES (?,?,'s',?,?)`, ana.userID, pid, nowRFC(), nowRFC())
	a.exec(`UPDATE auth_sessions SET identity_id=? WHERE user_id=?`, iid, ana.userID)
	a.failAt("FROM oidc_providers WHERE id")
	oidcRevalidateOnce()
	a.heal()
	if a.num(`SELECT COUNT(*) FROM auth_sessions`) != 1 || a.num(`SELECT revoked FROM user_identities WHERE id=?`, iid) != 0 {
		t.Error("the provider could not be read: signed out")
	}
	a.exec(`UPDATE oidc_providers SET enabled=0`)
	oidcRevalidateOnce()
	if a.num(`SELECT COUNT(*) FROM auth_sessions`) != 0 || a.num(`SELECT revoked FROM user_identities WHERE id=?`, iid) != 1 {
		t.Error("the provider was turned off: still signed in")
	}

	v1454Setting(t, "ai_assistant", "all")
	v1454Setting(t, "ai_mcp", "all")
	v1454Setting(t, "ai_mcp_enabled", "1")
	token := mcpPATPrefix + "v1456"
	a.grant(ana.userID, token)
	ask := func() (int, string) {
		req, _ := http.NewRequest("POST", a.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"v1456","version":"1"}}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	for n := 0; ; n++ {
		hit := a.failNth(n)
		code, body := ask()
		a.heal()
		if code == 401 || n == 0 && code != 200 {
			t.Errorf("AI connection: %d %s when this fails: %s", code, body, hit())
		}
		if n > 0 && hit() == "" {
			break
		}
	}
	if a.str(`SELECT revoked_at FROM mcp_tokens WHERE user_id=?`, ana.userID) != "" {
		t.Error("the AI connection was revoked")
	}
}

// A directory that does not answer: the accounts stay, within oidc_unverified_hours. An end that
// was not stored is not reported, and the sync is due again.
func TestV1456AccountsDirectorySync(t *testing.T) {
	a := newV1456Accounts(t)
	ana := a.user("v1456-ana", false, "")
	dir := a.exec(`INSERT INTO ldap_directories (name, kind, url, base_dn, enabled, created_at) VALUES ('v1456','ldap','ldaps://127.0.0.1:1','dc=example,dc=com',1,?)`, nowRFC())
	a.exec(`INSERT INTO ldap_identities (user_id, directory_id, object_key, dn, login, created_at, last_ok_at) VALUES (?,?,'k','CN=ana','v1456-ana',?,?)`, ana.userID, dir, nowRFC(), nowRFC())
	sync := func() ldapSyncReport {
		d, err := loadLDAPDirectory(dir)
		if err != nil {
			t.Fatal(err)
		}
		return ldapSync(nil, d)
	}
	if rep := sync(); rep.Error == "" || len(rep.Ended) != 0 || a.num(`SELECT COUNT(*) FROM auth_sessions`) != 1 {
		t.Errorf("verified a moment ago: %+v", rep)
	}
	a.exec(`UPDATE ldap_identities SET last_ok_at='2000-01-01T00:00:00Z'`)
	a.exec(`UPDATE ldap_directories SET last_sync_at=''`)
	a.failAt("DELETE FROM auth_sessions")
	rep := sync()
	a.heal()
	if len(rep.Ended) != 0 || a.str(`SELECT last_sync_at FROM ldap_directories`) != "" || a.num(`SELECT COUNT(*) FROM audit_log WHERE action='ldap.access_ended'`) != 0 {
		t.Errorf("not stored: %+v", rep)
	}
	if rep := sync(); len(rep.Ended) != 1 || a.num(`SELECT COUNT(*) FROM auth_sessions`) != 0 {
		t.Errorf("second try: %+v", rep)
	}
}

// The lists of a share are complete or refused: the page saves them as a whole.
func TestV1456AccountsShareLists(t *testing.T) {
	a := newV1456Accounts(t)
	v1454Setting(t, "require_step_up", "0")
	boss, ana := a.user("v1456-boss", true, ""), a.user("v1456-ana", false, "")
	conn := a.exec(`INSERT INTO connections (name, protocol, host, user_id) VALUES ('web','SSH','web.example.com',?)`, boss.userID)
	other := a.exec(`INSERT INTO connections (name, protocol, host, user_id) VALUES ('not mine','SSH','db.example.com',?)`, ana.userID)
	folder := a.exec(`INSERT INTO folders (name, user_id) VALUES ('f',?)`, boss.userID)
	team := a.exec(`INSERT INTO teams (name, created_at) VALUES ('v1456-team',?)`, nowRFC())
	var s map[string]interface{}
	create := map[string]interface{}{"name": "v1456", "access_mode": "members", "connection_ids": []int{conn, other}, "folder_ids": []int{folder},
		"members": []map[string]interface{}{{"username": "v1456-ana", "role": "viewer"}, {"username": "v1456-nobody"}, {"user_id": 987654}},
		"teams":   []map[string]interface{}{{"team_id": team, "role": "viewer"}, {"team_id": 987654}}}
	summary := func(s map[string]interface{}) string {
		b, _ := json.Marshal([]interface{}{s["connection_ids"], s["folder_ids"], len(s["members"].([]interface{})), len(s["teams"].([]interface{}))})
		return string(b)
	}
	for _, fail := range []string{"INSERT INTO share_items", "INSERT INTO share_members", "INSERT INTO share_teams"} {
		a.failAt(fail)
		code := boss.jsonDo("POST", "/api/shares", create, nil)
		a.heal()
		if code != 503 || a.num(`SELECT COUNT(*) FROM share_links`) != 0 {
			t.Errorf("%s fails: %d, %d shares", fail, code, a.num(`SELECT COUNT(*) FROM share_links`))
		}
	}
	if code := boss.jsonDo("POST", "/api/shares", create, &s); code != 200 {
		t.Fatalf("create: %d %v", code, s)
	}
	want := fmt.Sprintf("[[%d],[%d],1,1]", conn, folder)
	if got := summary(s); got != want || fmt.Sprint(s["unknown_users"]) != "[v1456-nobody]" {
		t.Errorf("created %s, want %s; unknown %v", got, want, s["unknown_users"])
	}
	path := fmt.Sprintf("/api/shares/%v", s["id"])
	// Only the folders are sent: the servers stay.
	if code := boss.jsonDo("PUT", path, map[string]interface{}{"folder_ids": []int{}}, &s); code != 200 || summary(s) != fmt.Sprintf("[[%d],[],1,1]", conn) {
		t.Errorf("folders removed: %d %s", code, summary(s))
	}
	for _, p := range []string{path, "/api/shares", "/api/admin/shares"} {
		for _, table := range []string{"FROM share_items", "FROM share_members", "FROM share_teams"} {
			a.failAt(table)
			code := boss.jsonDo("GET", p, nil, nil)
			a.heal()
			if code != 503 {
				t.Errorf("GET %s while %s fails: %d, want 503", p, table, code)
			}
		}
	}
	if code := boss.jsonDo("POST", path+"/members", map[string]interface{}{"user_id": 987654}, nil); code != 404 {
		t.Errorf("add an account that does not exist: %d", code)
	}
}
