package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func v1454Lock(t *testing.T, userID int) (fails int, locked bool) {
	t.Helper()
	var until string
	if err := db.QueryRow(`SELECT failed_logins, COALESCE(locked_until,'') FROM users WHERE id=?`, userID).Scan(&fails, &until); err != nil {
		t.Fatal(err)
	}
	return fails, until != ""
}

func v1454FreshLimits(t *testing.T) {
	resetLoginLimiter()
	t.Cleanup(resetLoginLimiter)
}

func v1454StepUpAge(t *testing.T, userID int) time.Duration {
	t.Helper()
	var at string
	if err := db.QueryRow(`SELECT step_up_at FROM auth_sessions WHERE user_id=? ORDER BY id DESC LIMIT 1`, userID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	ts, ok := parseTS(at)
	if !ok {
		return 1000 * time.Hour
	}
	return time.Since(ts)
}

// Guessing the password at a confirmation locks the account like guessing it at the sign-in,
// and a second account at the same address does not clear the count.
func TestV1454StepUpGuessesCount(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "5")
	srv := newTestServer(t)
	victim := newTestUser(t, srv, "v1454-victim", false)
	helper := newTestUser(t, srv, "v1454-helper", false)
	confirm := func(c *testClient, pw string) int {
		return c.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": pw}, nil)
	}
	for i := 1; i <= 5; i++ {
		if code := confirm(victim, fmt.Sprint("guess-", i)); code != 403 {
			t.Fatalf("guess %d: %d", i, code)
		}
		if code := confirm(helper, "pw-v1454-helper-123456"); code != 200 {
			t.Fatalf("the other account after guess %d: %d", i, code)
		}
	}
	if _, locked := v1454Lock(t, victim.userID); !locked {
		t.Fatal("five wrong passwords did not lock the account")
	}
	if code := confirm(victim, "pw-v1454-victim-123456"); code != 429 {
		t.Fatalf("right password on the locked account: %d", code)
	}

	// The same through the address limit: only the helper's own failures are cleared.
	setSetting("login_max_failures", "100")
	db.Exec(`UPDATE users SET locked_until='', failed_logins=0 WHERE id=?`, victim.userID)
	resetLoginLimiter()
	refused := 0
	for i := 0; i < 30; i++ {
		if confirm(victim, fmt.Sprint("more-", i)) == 429 {
			refused++
		}
		confirm(helper, "pw-v1454-helper-123456")
	}
	if refused != 30-loginMaxFails {
		t.Fatalf("%d of 30 guesses refused by the address limit, want %d", refused, 30-loginMaxFails)
	}
}

// Wrong codes at the confirmation count on the account as well.
func TestV1454StepUpCodeGuessesCount(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "3")
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v1454-codes", false)
	db.Exec(`UPDATE users SET totp_enabled=1, totp_secret=? WHERE id=?`, encryptValue("JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"), c.userID)
	for i := 0; i < 3; i++ {
		if code := c.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": "pw-v1454-codes-123456", "code": "nonsense"}, nil); code != 403 {
			t.Fatalf("code guess %d: %d", i+1, code)
		}
	}
	if _, locked := v1454Lock(t, c.userID); !locked {
		t.Fatal("three wrong codes did not lock the account")
	}
}

// Guesses sent at the same time do not overtake the counter.
func TestV1454ParallelGuesses(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "5")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v1454-parallel", false)
	try := func(name string) map[int]int {
		var mu sync.Mutex
		var wg sync.WaitGroup
		codes := map[int]int{}
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":"guess-%d"}`, name, i)))
				r.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", i+1) // the address limit is not what stops them
				apiAuthLoginHandler(w, r)
				mu.Lock()
				codes[w.Code]++
				mu.Unlock()
			}()
		}
		wg.Wait()
		return codes
	}
	if codes := try("v1454-parallel"); codes[401] != 5 || codes[429] != 35 {
		t.Errorf("parallel guesses: %v, want 5 checked and 35 refused", codes)
	}
	if _, locked := v1454Lock(t, u.userID); !locked {
		t.Error("the account is not locked")
	}
	// A name WRM does not know answers the same, so the lock does not tell which names exist.
	if codes := try("v1454-nobody"); codes[401] != 5 || codes[429] != 35 {
		t.Errorf("parallel guesses for an unknown name: %v", codes)
	}
}

// A right password is taken off the count again, also when it was the last allowed attempt,
// and an attempt that was no guess leaves nothing behind.
func TestV1454RightPasswordNotCounted(t *testing.T) {
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "3")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v1454-right", false)
	for round := 0; round < 3; round++ {
		for i := 0; i < 2; i++ {
			if code, _, _ := passwordLogin(t, srv, "v1454-right", "wrong"); code != 401 {
				t.Fatalf("round %d, wrong password %d: %d", round, i+1, code)
			}
		}
		if code, out, _ := passwordLogin(t, srv, "v1454-right", "pw-v1454-right-123456"); code != 200 {
			t.Fatalf("round %d, right password: %d %v", round, code, out)
		}
		if fails, locked := v1454Lock(t, u.userID); fails != 0 || locked {
			t.Fatalf("round %d: %d failures, locked %v after the right password", round, fails, locked)
		}
	}
	row, err := loadUser("id=?", u.userID)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	for before := 0; before < 3; before++ {
		db.Exec(`UPDATE users SET failed_logins=?, locked_until='' WHERE id=?`, before, u.userID)
		g, refused := startGuess(r, row.Username, row)
		if refused != "" {
			t.Fatal(refused)
		}
		g.end()
		if fails, locked := v1454Lock(t, u.userID); fails != before || locked {
			t.Errorf("an attempt taken back with %d failures before: %d, locked %v", before, fails, locked)
		}
	}
}

// Many typed forms of one directory name are one name, and guesses for it end in a lock although
// WRM has no account of that name.
func TestV1454DirectoryNameGuesses(t *testing.T) {
	keepRoleSettings(t)
	keepDirectorySettings(t)
	v1454FreshLimits(t)
	v1454Setting(t, "login_max_failures", "4")
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "v1454-ld-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	ops := f.group("WRM Operators")
	f.user("v1454dora", "pw-dora", ops)
	newLDAPDirectory(t, admin, f, nil)

	names := []string{"v1454dora", `EXAMPLE\v1454dora`, `other\V1454Dora`, "V1454DORA"}
	for i, name := range names {
		if code, out, _ := passwordLogin(t, srv, name, "wrong"); code != 401 {
			t.Fatalf("guess %d: %d %v", i+1, code, out)
		}
	}
	if code, _, _ := passwordLogin(t, srv, `third\v1454dora`, "pw-dora"); code != 429 {
		t.Fatalf("after %d guesses: %d, want the lock", len(names), code)
	}
	resetLoginLimiter()
	if code, out, _ := passwordLogin(t, srv, "v1454dora", "pw-dora"); code != 200 {
		t.Fatalf("right password without the lock: %d %v", code, out)
	}
}

// v1454Directory is a WRM with one directory and an account linked to it.
type v1454Directory struct {
	t    *testing.T
	srv  *httptest.Server
	f    *fakeIdP
	pid  int
	user *testClient
}

func newV1454Directory(t *testing.T, name string) *v1454Directory {
	t.Helper()
	keepRoleSettings(t)
	d := &v1454Directory{t: t, srv: newTestServer(t), f: newFakeIdP(t)}
	useFakeIdP(t, d.f)
	admin := newTestUser(t, d.srv, name+"-admin", true)
	d.user = newTestUser(t, d.srv, name, false)
	d.pid = newOIDCProvider(t, admin, d.f, map[string]interface{}{"rules": []map[string]interface{}{}})
	if _, err := db.Exec(`INSERT INTO user_identities (user_id, provider_id, subject, email, email_verified, created_at) VALUES (?,?,?,'',0,?)`, d.user.userID, d.pid, d.f.srv.URL+"|"+name+"-sub", nowRFC()); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *v1454Directory) claims(authTime interface{}) map[string]interface{} {
	return map[string]interface{}{"sub": d.user.name() + "-sub", "auth_time": authTime}
}

func (c *testClient) name() string {
	var n string
	db.QueryRow(`SELECT username FROM users WHERE id=?`, c.userID).Scan(&n)
	return n
}

// confirm runs the confirmation through the directory and returns its result.
func (d *v1454Directory) confirm(authTime interface{}) map[string]interface{} {
	d.t.Helper()
	b := newBrowser(d.t, d.srv, d.f)
	b.setSession(d.user)
	var st, res map[string]interface{}
	if code := b.jsonDo("POST", "/api/auth/oidc/start", map[string]interface{}{"provider": d.pid, "mode": "stepup"}, &st); code != 200 {
		d.t.Fatalf("start: %d %v", code, st)
	}
	// The address asks for a new sign-in, but it passes the browser, where it can be changed.
	u, _ := url.Parse(st["url"].(string))
	q := u.Query()
	if q.Get("prompt") != "login" || q.Get("max_age") != "0" || !strings.Contains(q.Get("claims"), `"auth_time"`) {
		d.t.Fatalf("confirmation address: %v", q)
	}
	q.Del("prompt")
	q.Del("max_age")
	u.RawQuery = q.Encode()
	d.f.next(d.claims(authTime))
	b.get(u.String())
	b.jsonDo("GET", "/api/auth/oidc/result?state="+url.QueryEscape(st["state"].(string)), nil, &res)
	return res
}

// A confirmation through the directory counts only when the token proves a sign-in just now.
func TestV1454DirectoryConfirmation(t *testing.T) {
	d := newV1454Directory(t, "v1454-dir")
	stale := func() {
		db.Exec(`UPDATE auth_sessions SET step_up_at='2000-01-01T00:00:00Z' WHERE user_id=?`, d.user.userID)
	}
	for name, at := range map[string]interface{}{
		"no auth_time":           nil,
		"auth_time 0":            0,
		"text":                   "just now",
		"signed in 9 minutes":    time.Now().Add(-9 * time.Minute).Unix(),
		"signed in 3 hours ago":  time.Now().Add(-3 * time.Hour).Unix(),
		"signed in 2 minutes on": time.Now().Add(-2 * time.Minute).Unix(),
	} {
		stale()
		if res := d.confirm(at); res["ok"] != false || !strings.Contains(fmt.Sprint(res["error"]), "identity provider") {
			t.Errorf("%s: %v", name, res)
		}
		if v1454StepUpAge(t, d.user.userID) < time.Hour {
			t.Errorf("%s: the session counts as confirmed", name)
		}
	}
	stale()
	if res := d.confirm(time.Now().Unix()); res["ok"] != true {
		t.Fatalf("a new sign-in: %v", res)
	}
	if age := v1454StepUpAge(t, d.user.userID); age > time.Minute {
		t.Fatalf("a new sign-in is %v old", age)
	}
}

// A directory may sign a browser in without asking for anything. Such a session is not a fresh
// confirmation, does not clear counted guesses, and carries its own identity.
func TestV1454SilentDirectorySignIn(t *testing.T) {
	v1454FreshLimits(t)
	d := newV1454Directory(t, "v1454-silent")
	signIn := func(at interface{}) *browser {
		t.Helper()
		b := newBrowser(t, d.srv, d.f)
		d.f.next(d.claims(at))
		b.get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", d.srv.URL, d.pid))
		if code := b.jsonDo("GET", "/api/auth/me", nil, nil); code != 200 {
			t.Fatalf("sign-in: %d", code)
		}
		return b
	}
	db.Exec(`UPDATE users SET failed_logins=4 WHERE id=?`, d.user.userID)
	signIn(nil)
	if v1454StepUpAge(t, d.user.userID) < time.Hour {
		t.Error("a sign-in without auth_time counts as a fresh confirmation")
	}
	signIn(time.Now().Add(-2 * time.Hour).Unix())
	if age := v1454StepUpAge(t, d.user.userID); age < 119*time.Minute {
		t.Errorf("a sign-in with a two hours old directory session counts as confirmed %v ago", age)
	}
	signIn(time.Now().Unix())
	if age := v1454StepUpAge(t, d.user.userID); age > time.Minute {
		t.Errorf("a sign-in with the password asked just now is %v old", age)
	}
	if fails, _ := v1454Lock(t, d.user.userID); fails != 4 {
		t.Errorf("signing in through the directory changed the counted guesses to %d", fails)
	}

	var identity, linked, others int
	db.QueryRow(`SELECT id FROM user_identities WHERE user_id=?`, d.user.userID).Scan(&identity)
	db.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=? AND identity_id=?`, d.user.userID, identity).Scan(&linked)
	db.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=? AND identity_id<>?`, d.user.userID, identity).Scan(&others)
	if linked != 3 || others != 1 {
		t.Errorf("%d sessions carry the directory identity and %d do not, want 3 and 1", linked, others)
	}
}

// The identity is written with the session: sign-ins at the same time cannot swap them.
func TestV1454SessionIdentityAtOnce(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v1454-ident", false)
	var wg sync.WaitGroup
	tokens := make([]string, 30)
	for i := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tokens[i], _ = createAuthSessionToken(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), u.userID, "", signInProof{Identity: i})
		}()
	}
	wg.Wait()
	for i, raw := range tokens {
		var got int
		if err := db.QueryRow(`SELECT identity_id FROM auth_sessions WHERE token=?`, tokenHash(raw)).Scan(&got); err != nil || got != i {
			t.Errorf("session %d carries identity %d (%v)", i, got, err)
		}
	}
}
