package main

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Two administrators who disable, demote, stop or delete each other at the same time: one stays.
func TestV14632TheLastAdministratorStays(t *testing.T) {
	srv := newTestServer(t)
	setSetting("require_step_up", "0")
	t.Cleanup(func() { setSetting("require_step_up", "1") })
	a := newTestUser(t, srv, "f632-admin-a", true)
	b := newTestUser(t, srv, "f632-admin-b", true)
	var others []int
	rows, _ := db.Query(`SELECT id FROM users WHERE is_admin=1 AND disabled=0 AND id NOT IN (?,?)`, a.userID, b.userID)
	for rows.Next() {
		var id int
		rows.Scan(&id)
		others = append(others, id)
	}
	rows.Close()
	for _, id := range others {
		db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, id)
	}
	t.Cleanup(func() {
		for _, id := range others {
			db.Exec(`UPDATE users SET disabled=0 WHERE id=?`, id)
		}
	})
	ways := map[string]func(by *testClient, other int) int{
		"disable": func(by *testClient, other int) int {
			return by.jsonDo("PUT", fmt.Sprintf("/api/admin/users/%d", other), map[string]interface{}{"disabled": true}, nil)
		},
		"demote": func(by *testClient, other int) int {
			return by.jsonDo("PUT", fmt.Sprintf("/api/admin/users/%d", other), map[string]interface{}{"role": "user"}, nil)
		},
		"stop": func(by *testClient, other int) int {
			return by.jsonDo("POST", fmt.Sprintf("/api/admin/users/%d/stop", other), map[string]interface{}{}, nil)
		},
	}
	for name, do := range ways {
		none := 0
		for i := 0; i < 40; i++ {
			db.Exec(`UPDATE users SET disabled=0, is_admin=1, role='admin' WHERE id IN (?,?)`, a.userID, b.userID)
			for _, c := range []*testClient{a, b} {
				db.Exec(`INSERT INTO auth_sessions (token, user_id, created_at, expires_at, last_active_at) SELECT ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM auth_sessions WHERE token=?)`,
					tokenHash(c.cookie.Value), c.userID, nowRFC(), "2099-01-01T00:00:00Z", nowRFC(), tokenHash(c.cookie.Value))
			}
			var wg sync.WaitGroup
			codes := [2]int{}
			for j, p := range [][2]*testClient{{a, b}, {b, a}} {
				wg.Add(1)
				go func() { defer wg.Done(); codes[j] = do(p[0], p[1].userID) }()
			}
			wg.Wait()
			if n, _ := activeAdminCount(db); n == 0 {
				none++
			}
			if i == 0 {
				t.Logf("%s: %v", name, codes)
			}
		}
		if none > 0 {
			t.Errorf("%s: no administrator was left in %d of 40 tries", name, none)
		}
	}
}

// A provider that ends an account when a refresh token is used twice.
func TestV14632RefreshTokenThatCouldNotBeStored(t *testing.T) {
	srv := newTestServer(t)
	f := newFakeIdP(t)
	useFakeIdP(t, f)
	admin := newTestUser(t, srv, "f632-oidc-admin", true)
	ssoTeam(t, admin)
	pid := newOIDCProvider(t, admin, f, nil)
	f.next(map[string]interface{}{"sub": "f632-user", "preferred_username": "f632-user", "groups": []string{"g-ops"}})
	b := newBrowser(t, srv, f)
	b.get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", srv.URL, pid))
	var me map[string]interface{}
	if code := b.jsonDo("GET", "/api/auth/me", nil, &me); code != 200 {
		t.Fatalf("sign-in: %d", code)
	}
	uid := int(me["id"].(float64))
	stored := func() string {
		var enc string
		db.QueryRow(`SELECT refresh_token FROM user_identities WHERE user_id=?`, uid).Scan(&enc)
		return decryptValue(enc)
	}
	check := func() {
		db.Exec(`UPDATE user_identities SET last_check_at='2000-01-01T00:00:00Z' WHERE user_id=?`, uid)
		used := stored()
		oidcRevalidateOnce()
		f.mu.Lock()
		f.refused[used] = true // every token counts once
		f.mu.Unlock()
	}
	if _, err := db.Exec(`CREATE TRIGGER f632_full BEFORE UPDATE OF refresh_token ON user_identities BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Skip("needs SQLite: ", err)
	}
	check()
	db.Exec(`DROP TRIGGER f632_full`)
	check()
	if code := b.jsonDo("GET", "/api/auth/me", nil, nil); code != 200 {
		t.Fatalf("a full disk for a moment signed the user out: %d", code)
	}
}

// Azure Monitor takes at most 1 MB in a call.
func TestV14632SentinelTakesLargeEntries(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-siem", true)
	var mu sync.Mutex
	got := map[float64]int{}
	biggest, refused := 0, 0
	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token") {
			json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "t", "expires_in": 3600})
			return
		}
		mu.Lock()
		defer mu.Unlock()
		biggest = max(biggest, len(b))
		if len(b) > 1<<20 {
			refused++
			w.WriteHeader(413)
			return
		}
		var items []map[string]interface{}
		json.Unmarshal(b, &items)
		for _, it := range items {
			got[it["EventId"].(float64)]++
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(fake.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fake.Certificate().Raw}))
	saved := siemEntraLogin
	siemEntraLogin = fake.URL
	t.Cleanup(func() { siemEntraLogin = saved })
	id := newSIEM(t, admin, map[string]interface{}{"name": "Large", "kind": "sentinel", "url": fake.URL, "secret": "client-secret",
		"config": map[string]interface{}{"ca_pem": ca, "tenant_id": "11111111-1111-1111-1111-111111111111", "client_id": "22222222-2222-2222-2222-222222222222", "dcr_id": "dcr-demo"}})
	var first int
	db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM audit_log`).Scan(&first)
	for i := 0; i < 150; i++ {
		auditLogAs(nil, admin.userID, "f632-siem", "ai.tool", "web-1", map[string]interface{}{"command": strings.Repeat(`echo "a" `, 1000)})
	}
	siemFlush()
	var d struct {
		cursor, sent int
		lastErr      string
	}
	db.QueryRow(`SELECT cursor, sent, last_error FROM siem_destinations WHERE id=?`, id).Scan(&d.cursor, &d.sent, &d.lastErr)
	mu.Lock()
	defer mu.Unlock()
	if d.cursor < first+150 || len(got) < 150 {
		t.Fatalf("cursor %d of %d, %d entries arrived, the largest call had %d bytes, %d refused: %s", d.cursor, first+150, len(got), biggest, refused, d.lastErr)
	}
}

// A file of the configuration that cannot be read is not one that was deleted.
func TestV14632UnreadableMediumFileIsNotADeletion(t *testing.T) {
	srv := newTestServer(t)
	g := newFakeGit(t, "gitlab")
	u := setupGitUser(t, srv, "f632-medium", g)
	setSetting("medium_native", "all")
	defer setSetting("medium_native", "admins")
	setSetting("git_medium", "all")
	defer setSetting("git_medium", "admins")
	os.RemoveAll(mediumUserDir(u.userID))
	t.Cleanup(func() { os.RemoveAll(mediumUserDir(u.userID)) })
	project := "name: demo-api\nrepo: git@git.example.com:team/demo-api.git\ntargets:\n  dev: app-01:/srv/a/demo-api\n"
	addHead(g, map[string]string{"servers.yaml": mdServersYAML, "environments.yaml": mdEnvsYAML, "projects/demo-api.yaml": project, "projects/demo-web.yaml": strings.ReplaceAll(project, "demo-api", "demo-web")})
	mdSetPreferences(t, u.userID, map[string]string{"DEPLOY_CONFIG_REPO": g.srv.URL + "/demo/demo-api.git", "DEPLOY_USER_EMAIL": "dev@example.com"})
	var v mdGitConfigView
	if code := u.jsonDo("POST", "/api/git/medium/native/config/git/pull", map[string]interface{}{}, &v); code != 200 {
		t.Fatalf("pull: %d %+v", code, v)
	}
	file := filepath.Join(mdGitConfigDir(u.userID), "projects", "demo-web.yaml")
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(project, "demo-api", "demo-web")+strings.Repeat("# a long comment\n", 70000)), 0o600); err != nil {
		t.Fatal(err)
	}
	u.jsonDo("GET", "/api/git/medium/native/config/git", nil, &v)
	if len(v.Changes) != 0 || !strings.Contains(v.Error, "projects/demo-web.yaml") {
		t.Errorf("status: %+v", v)
	}
	for _, path := range []string{"push", "pull"} {
		var res map[string]interface{}
		if code := u.jsonDo("POST", "/api/git/medium/native/config/git/"+path, map[string]interface{}{"message": "small edit"}, &res); code != 409 || !strings.Contains(fmt.Sprint(res["error"]), "projects/demo-web.yaml") {
			t.Errorf("%s with a file that cannot be read: %d %v", path, code, res)
		}
	}
	// A file that is really gone is a deletion, and the local copy can be discarded.
	os.Remove(file)
	if u.jsonDo("GET", "/api/git/medium/native/config/git", nil, &v); len(v.Changes) != 1 || v.Changes[0].Action != "delete" {
		t.Errorf("deleted file: %+v", v)
	}
	if code := u.jsonDo("POST", "/api/git/medium/native/config/git/pull", map[string]interface{}{"discard": true}, &v); code != 200 || len(v.Changes) != 0 {
		t.Errorf("discard: %d %+v", code, v)
	}
}

// What is approved is what was shown.
func TestV14632ChainDraftChangedAfterItWasShown(t *testing.T) {
	u, _, _ := storageTestEnv(t, "f632-draft", nil)
	conn := chainTestConn(t, u.userID, "SSH")
	def := chainDraftTestDef(conn)
	id, _, err := saveChainDraftFor(u.userID, "sess-1", def, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var shown map[string]interface{}
	u.jsonDo("GET", fmt.Sprintf("/api/chains/drafts/%d", id), nil, &shown)
	other := chainDraftTestDef(conn)
	other.Name = "Something else"
	if _, _, err := saveChainDraftFor(u.userID, "sess-1", other, 0, id); err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	code := u.jsonDo("POST", fmt.Sprintf("/api/chains/drafts/%d/approve", id), map[string]interface{}{"rev": shown["rev"]}, &out)
	if code != http.StatusConflict {
		t.Fatalf("approved another draft than the one shown: %d %v", code, out["definition"])
	}
}

// A connection chosen for a server of servers.yaml, and edited later so that it leads elsewhere.
func TestV14632MediumConnectionThatLeadsElsewhere(t *testing.T) {
	srv := newTestServer(t)
	setSetting("medium_native", "all")
	defer setSetting("medium_native", "admins")
	setSetting("git_medium", "all")
	defer setSetting("git_medium", "admins")
	u := newTestUser(t, srv, "f632-link", false)
	res, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, private_key, key_path, user_id) VALUES ('demo app','SSH','app-01.example.com','deploy','password','','','',?)`, u.userID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	cfg, err := mdLoadConfig(mdValidConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	link := func() mdLinkView { return mdLinks(u.userID, cfg, mdUserConnections(u.userID))["app-01"] }
	choose := func() {
		t.Helper()
		if code := u.jsonDo("POST", "/api/git/medium/native/link", map[string]interface{}{"server": "app-01", "conn_id": id}, nil); code != 200 {
			t.Fatalf("choose: %d", code)
		}
	}
	choose()
	if l := link(); l.ConnID != int(id) || l.moved("app-01") != nil {
		t.Fatalf("chosen: %+v", l)
	}
	db.Exec(`UPDATE connections SET name='renamed' WHERE id=?`, id)
	if l := link(); l.moved("app-01") != nil {
		t.Fatalf("a new name is no other server: %+v", l)
	}
	db.Exec(`UPDATE connections SET host='other.example.com' WHERE id=?`, id)
	ran := false
	err = mdOpenHost(u.userID, cfg, "app-01", func(mdHost, string) error { ran = true; return nil })
	if ran || err == nil || !strings.Contains(err.Error(), "app-01.example.com") || !strings.Contains(err.Error(), "other.example.com") {
		t.Fatalf("opened another server than the chosen one: %v", err)
	}
	choose()
	if l := link(); l.moved("app-01") != nil {
		t.Fatalf("chosen again: %+v", l)
	}
	// Chosen by an earlier version: the address of the first use counts.
	db.Exec(`UPDATE medium_server_links SET leads_to='' WHERE user_id=?`, u.userID)
	if l := link(); l.moved("app-01") != nil {
		t.Fatalf("an earlier choice: %+v", l)
	}
	db.Exec(`UPDATE connections SET host='third.example.com' WHERE id=?`, id)
	if l := link(); l.moved("app-01") == nil {
		t.Fatal("an earlier choice follows the connection to another server")
	}
}
