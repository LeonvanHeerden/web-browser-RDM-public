package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// auditorAnswer sends a request of the client and says whether the read-only gate refused it.
func auditorAnswer(c *testClient, method, path, body string) (code int, refused bool, raw string) {
	c.t.Helper()
	res := c.do(method, path, strings.NewReader(body), "application/json")
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.StatusCode == 403 && strings.Contains(string(b), auditorMessage), string(b)
}

// A user who becomes an auditor keeps the saved connections, but may only read.
func TestV1458AuditorIsReadOnly(t *testing.T) {
	fr := &fakeRedfish{power: "On"}
	rs := httptest.NewTLSServer(fr.handler())
	defer rs.Close()
	liveSet(t, "git_enabled", "1")
	srv := newTestServer(t)
	aud := newTestUser(t, srv, "v1458-auditor", false)
	var v connView
	if code := aud.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "v1458 web", "protocol": "SSH", "auth_method": "PASSWORD",
		"username": testSSHUser, "password": testSSHPass, "host": startTestSSHServer(t),
		"bmc": map[string]interface{}{"type": "redfish", "host": rs.URL + "/", "username": "root", "password": "calvin"}}, &v); code != 201 {
		t.Fatalf("a user makes a connection: %d", code)
	}
	id := itoa(v.ID)
	bmc := "/api/connections/" + id + "/bmc"
	if code, refused, raw := auditorAnswer(aud, "GET", bmc, ""); code != 200 || refused {
		t.Fatalf("the owner reads the BMC: %d %s", code, raw)
	}
	setRole(t, aud.userID, userRoleAuditor)

	conn := "/api/connections/" + id
	for _, q := range [][3]string{
		{"POST", bmc, `{"action":"off"}`},
		{"POST", conn + "/name-from-hostname", "{}"},
		{"POST", conn + "/secret", `{"password":"pw-v1458-auditor-123456"}`},
		{"POST", conn + "/duplicate", "{}"},
		{"POST", conn + "/open-web", "{}"},
		{"PUT", conn + "/tunnels", "[]"},
		{"PUT", conn, "{}"},
		{"DELETE", conn, ""},
		{"POST", "/api/connections", `{"name":"x","protocol":"SSH","host":"192.0.2.1"}`},
		{"POST", "/api/connections/bulk", `{"action":"delete","ids":[` + id + `]}`},
		{"POST", "/api/connections/quick", `{"host":"192.0.2.1"}`},
		{"POST", "/api/connections/test", `{"id":` + id + `}`},
		{"POST", "/api/config/export", `{"password":"pw-v1458-auditor-123456"}`},
		{"POST", "/api/config/import", "{}"},
		{"POST", "/api/inventory/import", "{}"},
		{"POST", "/api/shares", `{"name":"x","connection_ids":[` + id + `]}`},
		{"POST", "/api/share/access", `{"token":"x"}`},
		{"POST", "/api/credentials", `{"name":"x"}`},
		{"POST", "/api/keys", `{"name":"x"}`},
		{"POST", "/api/proxies", "{}"},
		{"POST", "/api/folders", `{"name":"x"}`},
		{"POST", "/api/snippets", `{"name":"x","command":"id"}`},
		{"POST", "/api/bookmarks", "{}"},
		{"POST", "/api/storages", "{}"},
		{"POST", "/api/chains", "{}"},
		{"POST", "/api/chains/discover", `{"conn_ids":[` + id + `]}`},
		{"POST", "/api/status/check", `{"ids":[` + id + `]}`},
		{"POST", "/api/nettools", "{}"},
		{"PUT", "/api/monitoring/config?id=" + id, "{}"},
		{"PUT", "/api/notify", "{}"},
		{"POST", "/api/access/requests", "{}"},
		{"PUT", "/api/git/settings", "{}"},
		{"POST", "/api/addons/install", ""},
		{"POST", "/api/ai/sessions", "{}"},
		{"POST", "/api/help/ask", `{"question":"x"}`},
		{"POST", "/api/mcp/grants", "{}"},
		{"PUT", "/api/admin/settings", "{}"},
		{"POST", "/api/a-route-of-tomorrow", "{}"},
		// reading that opens something with a stored login
		{"GET", bmc, ""},
		{"HEAD", "/api/workboard/metrics?ids=" + id, ""},
		{"GET", "/api/workboard/metrics?ids=" + id, ""},
		{"GET", conn + "/authorized-keys", ""},
		{"GET", "/api/remote/list?id=" + id + "&path=/", ""},
		{"GET", "/api/storages/1/objects", ""},
		{"GET", "/api/storages/1/object?key=x", ""},
		{"GET", "/api/storages/1/text?key=x", ""},
		{"GET", "/api/git/refs?app=x", ""},
		{"GET", "/api/git/where/installs?app=x&refresh=1", ""},
		{"GET", "/api/git/gitignore/x", ""},
		{"GET", "/api/ai/providers/1/models", ""},
		{"GET", "/ws/ssh?id=" + id, ""},
		{"GET", "/ws/desktop?id=" + id, ""},
		{"GET", "/ws/share/1", ""},
	} {
		code, refused, raw := auditorAnswer(aud, q[0], q[1], q[2])
		if q[0] == "HEAD" {
			refused = code == 403
		}
		if !refused {
			t.Errorf("an auditor sends %s %s: %d %s", q[0], q[1], code, truncateStr(raw, 200))
		}
	}
	fr.mu.Lock()
	if len(fr.resets) > 0 {
		t.Errorf("the BMC got %v", fr.resets)
	}
	fr.mu.Unlock()

	// Reading and the own account go on.
	for _, q := range [][3]string{
		{"GET", "/api/connections", ""},
		{"GET", conn, ""},
		{"GET", "/api/storages", ""},
		{"GET", "/api/chains", ""},
		{"GET", "/api/git", ""},
		{"GET", "/api/admin/audit", ""},
		{"GET", "/api/admin/security", ""},
		{"GET", "/api/recordings", ""},
		{"GET", "/api/help", ""},
		{"PUT", "/api/me/ui/appearance", `{"value":{"theme":"dark"}}`},
		{"PUT", "/api/me/ui/layout", `{"value":{}}`},
		{"POST", "/api/me/events/read", `{"all":true}`},
		{"POST", "/api/auth/step-up", `{"password":"pw-v1458-auditor-123456"}`},
		{"POST", "/api/auth/lock", `{"reason":"manual"}`},
		{"POST", "/api/auth/lock/verify", `{"password":"pw-v1458-auditor-123456"}`},
		{"POST", "/api/auth/password", `{"current_password":"pw-v1458-auditor-123456","new_password":"Another-Pass-14580"}`},
		{"POST", "/api/auth/logout", ""},
	} {
		if code, refused, raw := auditorAnswer(aud, q[0], q[1], q[2]); refused || code >= 300 {
			t.Errorf("an auditor sends %s %s: %d %s", q[0], q[1], code, truncateStr(raw, 200))
		}
	}
	var left int
	db.QueryRow(`SELECT COUNT(*) FROM connections WHERE id=?`, v.ID).Scan(&left)
	if left != 1 {
		t.Error("the connection of the auditor was deleted")
	}
}

// The gate for people who open a connection knows the role as well, for code that does not
// start with a request of the auditor.
func TestV1458AuditorMayNotOpen(t *testing.T) {
	srv := newTestServer(t)
	liveSet(t, "jit_enabled", "0")
	u := newTestUser(t, srv, "v1458-auditor-open", false)
	c := u.addConnection("v1458 auditor open", "192.0.2.40")
	full, err := loadConnection(c)
	if err != nil {
		t.Fatal(err)
	}
	ask := func() []error {
		_, a := jitAllows(u.userID, c, "test")
		_, b := jitAllowsConn(u.userID, full)
		return []error{a, b}
	}
	for _, err := range ask() {
		if err != nil {
			t.Errorf("a user: %v", err)
		}
	}
	setRole(t, u.userID, userRoleAuditor)
	for _, err := range ask() {
		if err == nil || err.Error() != auditorMessage {
			t.Errorf("an auditor: %v", err)
		}
	}
	liveSet(t, "ai_help", "all")
	if ok, _ := helpAIAllowed(u.userID); ok {
		t.Error("an auditor may ask the help AI")
	}
}

func TestV1458PathPatterns(t *testing.T) {
	for _, c := range []struct {
		path string
		want bool
	}{
		{"/api/x", true}, {"/api/x/", true}, {"/api/x/y", false}, {"/api/xy", false}, {"/api", false},
		{"/api/below", true}, {"/api/below/a/b", true}, {"/api/belows", false},
		{"/api/s/7/objects", true}, {"/api/s/7/objects/8", false}, {"/api/s/objects", false}, {"/api/s/7/other", false},
	} {
		if got := pathIsOneOf(c.path, []string{"/api/x", "/api/below/", "/api/s/*/objects"}); got != c.want {
			t.Errorf("%s: %v", c.path, got)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodConnect, "WRITE"} {
		if !auditorRefuses(&authSession{Role: userRoleAuditor}, httptest.NewRequest(m, "/api/connections", nil)) {
			t.Errorf("%s passes", m)
		}
		for _, role := range []string{userRoleUser, userRoleOperator, userRoleAdmin} {
			if auditorRefuses(&authSession{Role: role}, httptest.NewRequest(m, "/api/connections", nil)) {
				t.Errorf("%s of a %s is refused", m, role)
			}
		}
	}
	if auditorRefuses(nil, httptest.NewRequest("POST", "/api/share/access", nil)) {
		t.Error("a request without a session is refused as an auditor's")
	}
}
