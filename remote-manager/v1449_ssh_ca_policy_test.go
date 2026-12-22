package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A certificate logs in with the user name of the connection on every server that trusts the
// CA. Whoever may create a connection must therefore not be able to choose any name.
func TestV1449SSHCAWhoMayLogInAsWhom(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	key, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := testCARowKey(t, key.ID)
	target := startCATestServer(t, pub)
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	admin := newTestUser(t, srv, "ca-who-admin", true)
	plain := newTestUser(t, srv, "ca-who-plain", false)

	login := func(owner int, user string) error {
		t.Helper()
		id := insertTestCAConnection(t, owner, "ca-who-"+user, target.addr, user, "WRM_CA")
		c, err := loadConnection(id)
		if err != nil {
			t.Fatal(err)
		}
		cl, err := dialSSH(c, nil)
		if err == nil {
			cl.Close()
		}
		return err
	}
	serial := func() (n int64) {
		db.QueryRow(`SELECT next_serial FROM ssh_ca_keys WHERE id=?`, key.ID).Scan(&n)
		return
	}

	cases := []struct {
		name, users, principals string
		owner                   int
		login                   string
		ok                      bool
	}{
		{"defaults: administrator as root", "admins", "", admin.userID, "root", true},
		{"defaults: ordinary user", "admins", "", plain.userID, "deploy", false},
		{"who-policy alone lists no name", "all", "", plain.userID, "deploy", false},
		{"listed name", "all", "deploy, app-*", plain.userID, "deploy", true},
		{"listed pattern", "all", "deploy, app-*", plain.userID, "app-web", true},
		{"unlisted name", "all", "deploy, app-*", plain.userID, "backup", false},
		{"a pattern never covers root", "all", "*", plain.userID, "root", false},
		{"root by name", "all", "root", plain.userID, "root", true},
		{"list without the policy", "admins", "deploy", plain.userID, "deploy", false},
	}
	for _, c := range cases {
		mustSetSetting(t, "ssh_ca_users", c.users)
		mustSetSetting(t, "ssh_ca_user_principals", c.principals)
		before := serial()
		if err := login(c.owner, c.login); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && serial() != before {
			t.Errorf("%s: a certificate was signed", c.name)
		}
	}
	if _, m := lastAuditDetails(t, "ssh_ca.refused"); m["owner_id"] == nil {
		t.Error("a refusal is not audited")
	}

	// A former administrator loses the right with the role.
	mustSetSetting(t, "ssh_ca_users", "admins")
	db.Exec(`UPDATE users SET is_admin=0 WHERE id=?`, admin.userID)
	if err := login(admin.userID, "deploy"); err == nil {
		t.Error("the connection of a former administrator still gets certificates")
	}

	// The API says so already when the connection is saved.
	body := map[string]interface{}{"name": "ca-who-api", "protocol": "SSH", "host": "demo-api.example.com", "username": "root", "auth_method": "WRM_CA"}
	if code := plain.jsonDo("POST", "/api/connections", body, nil); code != http.StatusForbidden {
		t.Errorf("create: %d", code)
	}
	body["auth_method"], body["password"] = "PASSWORD", "x"
	var conn map[string]interface{}
	if code := plain.jsonDo("POST", "/api/connections", body, &conn); code >= 300 {
		t.Fatalf("create with a password: %d %v", code, conn)
	}
	body["auth_method"], body["password"] = "WRM_CA", ""
	if code := plain.jsonDo("PUT", "/api/connections/"+itoa(int(conn["id"].(float64))), body, nil); code != http.StatusForbidden {
		t.Errorf("update: %d", code)
	}
}

func TestV1449SSHCAUserPrincipalsSetting(t *testing.T) {
	for in, want := range map[string]string{"": "", " deploy ,, app-*\n": "deploy,app-*", "root": "root"} {
		if got, err := validateSSHCAUserPrincipals(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"[", "two words", strings.Repeat("a", 300)} {
		if got, err := validateSSHCAUserPrincipals(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// Members of a share log in through the certificate of the owner's connection as it is. A
// member who may edit connections must not turn it into a login as somebody else.
func TestV1449SSHCASharedConnection(t *testing.T) {
	keepSSHCASettings(t)
	mustSetSetting(t, "ssh_ca_users", "admins")
	mustSetSetting(t, "ssh_ca_user_principals", "")
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "ca-share-owner", true)
	member := newTestUser(t, srv, "ca-share-member", false)
	res, err := db.Exec(`INSERT INTO folders (name, user_id) VALUES ('ca-share', ?)`, owner.userID)
	if err != nil {
		t.Fatal(err)
	}
	folder, _ := res.LastInsertId()
	conn := insertTestCAConnection(t, owner.userID, "ca-share", "demo-api.example.com", "deploy", "WRM_CA")
	db.Exec(`UPDATE connections SET folder_id=? WHERE id=?`, folder, conn)
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, folder)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, member.userID, RoleOperator)
	db.Exec(`UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)

	if err := sshCAMayIssue(owner.userID, []string{"deploy"}); err != nil {
		t.Fatalf("the owner's connection gets no certificate: %v", err)
	}
	url := "/api/share-team/" + share.Token + "/connections/" + itoa(conn)
	method := func() (m string) {
		db.QueryRow(`SELECT auth_method FROM connections WHERE id=?`, conn).Scan(&m)
		return
	}
	if code := member.jsonDo("PUT", url, map[string]interface{}{"name": "ca-share-2", "username": "deploy"}, nil); code != 200 || method() != "WRM_CA" {
		t.Fatalf("rename: %d, login %s", code, method())
	}
	if code := member.jsonDo("PUT", url, map[string]interface{}{"username": "root"}, nil); code != 200 || method() != "PASSWORD" {
		t.Fatalf("new user name: %d, login %s", code, method())
	}
}

// Another process (wrm -lockdown, wrm -reset-password) may add entries while WRM runs: the
// next entry must link to the real last one, not to the one this process remembers.
func TestV1449AuditChainSecondWriter(t *testing.T) {
	auditLog(nil, 0, "test.chain_first", "", nil)
	stale := auditChain.last
	auditLog(nil, 0, "test.chain_other_process", "", nil)
	auditChain.Lock()
	auditChain.last = stale
	auditChain.Unlock()
	auditLog(nil, 0, "test.chain_second", "", nil)

	var prev, hash string
	if err := db.QueryRow(`SELECT hash FROM audit_log WHERE action='test.chain_other_process' ORDER BY id DESC LIMIT 1`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT prev_hash FROM audit_log WHERE action='test.chain_second' ORDER BY id DESC LIMIT 1`).Scan(&prev); err != nil {
		t.Fatal(err)
	}
	if prev == "" || prev != hash {
		t.Fatalf("the entry links to %q, the last entry was %q", prev, hash)
	}
}
