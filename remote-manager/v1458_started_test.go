package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// a58Consent is an AI app that asks for a connection and a user who answers in the browser.
type a58Consent struct {
	t             *testing.T
	e             *mcpEnv
	id, client    string
	verifier      string
	redirect      string
	browserCookie []*http.Cookie
}

func newA58Consent(t *testing.T, e *mcpEnv) *a58Consent {
	t.Helper()
	c := &a58Consent{t: t, e: e, verifier: strings.Repeat("v", 50), redirect: "https://claude.ai/api/mcp/auth_callback"}
	r, err := http.Post(e.srv+"/oauth/register", "application/json", strings.NewReader(`{"client_name":"Demo app","redirect_uris":["`+c.redirect+`"],"grant_types":["authorization_code"],"token_endpoint_auth_method":"none"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var cl map[string]interface{}
	json.NewDecoder(r.Body).Decode(&cl)
	c.client = fmt.Sprint(cl["client_id"])
	q := url.Values{"response_type": {"code"}, "client_id": {c.client}, "redirect_uri": {c.redirect}, "state": {"s"}, "code_challenge": {pkceS256(c.verifier)},
		"code_challenge_method": {"S256"}, "scope": {"read_logs run_readonly"}, "resource": {e.srv + "/mcp"}}
	r, err = (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(e.srv + "/oauth/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	c.id, c.browserCookie = strings.TrimPrefix(r.Header.Get("Location"), "/?mcp_authorize="), r.Cookies()
	if c.id == "" {
		t.Fatalf("authorize: %d", r.StatusCode)
	}
	return c
}

func (c *a58Consent) approve(u *testClient) (int, string) {
	code, v := u.aiDo("POST", "/api/mcp/authorize/"+c.id, map[string]interface{}{"decision": "approve", "conn_ids": []int{c.e.connID},
		"mode": "read_only", "scopes": []string{"read_logs", "run_readonly"}, "hours": 24, "confirm_initiated": true})
	to, _ := url.Parse(fmt.Sprint(asMap(v)["redirect"]))
	return code, to.Query().Get("code")
}

func (c *a58Consent) collect(code string) (int, string) {
	c.t.Helper()
	r, err := http.PostForm(c.e.srv+"/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.redirect},
		"client_id": {c.client}, "code_verifier": {c.verifier}, "resource": {c.e.srv + "/mcp"}})
	if err != nil {
		c.t.Fatal(err)
	}
	defer r.Body.Close()
	var m map[string]interface{}
	json.NewDecoder(r.Body).Decode(&m)
	tok, _ := m["access_token"].(string)
	return r.StatusCode, tok
}

// An approval of an AI connection that the app has not collected yet ends with the connections.
func TestV1458ApprovalEndsWithTheConnections(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	for name, end := range map[string]func(e *mcpEnv) int{
		"nothing happened": func(e *mcpEnv) int { return 200 },
		"revoke all": func(e *mcpEnv) int {
			code, _ := e.user.aiDo("POST", "/api/mcp/revoke-all", map[string]interface{}{})
			return code
		},
		"revoke all of everybody": func(e *mcpEnv) int {
			code, _ := e.admin.aiDo("POST", "/api/admin/mcp/revoke-all", map[string]interface{}{})
			return code
		},
		"own new password": func(e *mcpEnv) int { // this sign-in session stays
			old := "pw-" + usernameOf(e.user.userID) + "-123456"
			code, _ := e.user.aiDo("POST", "/api/auth/password", map[string]interface{}{"current_password": old, "new_password": "Another-Pass-778899"})
			return code
		},
		"password reset": func(e *mcpEnv) int {
			code, _ := e.admin.aiDo("POST", fmt.Sprintf("/api/admin/users/%d/reset-password", e.user.userID), map[string]interface{}{"password": "Another-Pass-778899"})
			return code
		},
		"reset in the database": func(e *mcpEnv) int { // wrm -reset-password is another process
			db.Exec(`DELETE FROM auth_sessions WHERE user_id=?`, e.user.userID)
			return 200
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMCPEnv(t)
			c := newA58Consent(t, e)
			e.user.more = c.browserCookie
			code, ac := c.approve(e.user)
			if code != 200 || ac == "" {
				t.Fatalf("approve: %d", code)
			}
			if code := end(e); code != 200 {
				t.Fatalf("%s: %d", name, code)
			}
			code, tok := c.collect(ac)
			if want := name == "nothing happened"; (tok != "") != want {
				t.Errorf("the app got a token: %v (%d), want %v", tok != "", code, want)
			}
		})
	}
}

// An app that collects its token while the connections are revoked does not keep it.
func TestV1458ApprovalCollectedWhileRevoked(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	e := newMCPEnv(t)
	c := newA58Consent(t, e)
	e.user.more = c.browserCookie
	_, ac := c.approve(e.user)
	if code, tok := c.collect(ac); code != 200 || tok == "" {
		t.Fatalf("collect: %d", code)
	}
	var id int64
	db.QueryRow(`SELECT id FROM mcp_tokens WHERE user_id=? AND revoked_at=''`, e.user.userID).Scan(&id)
	if id == 0 {
		t.Fatal("no AI connection")
	}
	mcpDropCodes(e.user.userID) // the revocation of the others came just before this one was stored
	if !mcpGrantOver(id) {
		t.Error("the connection lives on")
	}
}

// The consent page can only be answered in the browser where the app started the connection.
func TestV1458ConsentBelongsToTheBrowser(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	e := newMCPEnv(t)
	c := newA58Consent(t, e)
	for _, method := range []string{"GET", "POST"} {
		if code, v := e.user.aiDo(method, "/api/mcp/authorize/"+c.id, map[string]interface{}{"decision": "deny"}); code != 403 || !strings.Contains(fmt.Sprint(asMap(v)["error"]), "not started in this browser") {
			t.Errorf("%s in another browser: %d %v", method, code, v)
		}
	}
	e.user.more = c.browserCookie
	if code, _ := e.user.aiDo("GET", "/api/mcp/authorize/"+c.id, nil); code != 200 {
		t.Errorf("in the same browser: %d", code)
	}
	if ck := c.browserCookie; len(ck) != 1 || !ck[0].HttpOnly || ck[0].SameSite != http.SameSiteLaxMode || ck[0].MaxAge <= 0 || ck[0].MaxAge > int(mcpPendingTTL.Seconds()) {
		t.Errorf("the cookie: %+v", ck)
	}
	if code, _ := c.approve(e.user); code != 200 {
		t.Errorf("approve: %d", code)
	}
}

// A link of a directory account that was started before the sign-in changed is not finished.
func TestV1458LinkEndsWithTheSignIn(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "a58-link-admin", true)
	f := newFakeIdP(t)
	useFakeIdP(t, f)
	ssoTeam(t, admin)
	pid := newOIDCProvider(t, admin, f, nil)
	for i, tc := range []struct {
		name string
		end  func(u, br *testClient) int
		want bool
	}{
		{"nothing happened", func(u, br *testClient) int { return 200 }, true},
		{"password reset", func(u, br *testClient) int {
			return admin.jsonDo("POST", "/api/admin/users/"+strconv.Itoa(u.userID)+"/reset-password", map[string]interface{}{}, nil)
		}, false},
		{"own new password", func(u, br *testClient) int {
			return br.jsonDo("POST", "/api/auth/password", map[string]interface{}{"current_password": "pw-" + usernameOf(u.userID) + "-123456", "new_password": "Another-Pass-778899"}, nil)
		}, false},
		{"signed out", func(u, br *testClient) int { return br.jsonDo("POST", "/api/auth/logout", nil, nil) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := fmt.Sprintf("a58-link-%d", i)
			user := newTestUser(t, srv, name, false)
			br := newBrowser(t, srv, f)
			br.setSession(user)
			if code := br.jsonDo("POST", "/api/auth/step-up", map[string]interface{}{"password": "pw-" + name + "-123456"}, nil); code != 200 {
				t.Fatalf("step-up: %d", code)
			}
			var out map[string]interface{}
			if code := br.jsonDo("POST", "/api/auth/oidc/start", map[string]interface{}{"provider": pid, "mode": "link"}, &out); code != 200 {
				t.Fatalf("start: %d %v", code, out)
			}
			if code := tc.end(user, user); code != 200 {
				t.Fatalf("%s: %d", tc.name, code)
			}
			f.next(map[string]interface{}{"sub": name + "-sub", "roles": []string{}, "groups": []string{"g-ops"}, "preferred_username": name})
			br.get(out["url"].(string))
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM user_identities WHERE user_id=?`, user.userID).Scan(&n)
			if (n > 0) != tc.want {
				t.Errorf("linked: %v, want %v", n > 0, tc.want)
			}
		})
	}
}
