package main

import (
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

// These tests cover the just-in-time access gate: a rule protects a server for everybody it
// covers, whatever connection, route, edit, export or stored secret leads to it.

// j54 is a server with an administrator who approves and a person whose access is gated.
type j54 struct {
	t           *testing.T
	admin, user *testClient
}

func newJ54(t *testing.T, name string) *j54 {
	t.Helper()
	keepJIT(t)
	setSetting("require_step_up", "0")
	setSetting("jit_enabled", "1")
	srv := newTestServer(t)
	return &j54{t: t, admin: newTestUser(t, srv, "jit54-"+name+"-admin", true), user: newTestUser(t, srv, "jit54-"+name+"-user", false)}
}

func (j *j54) rule(kind, value string, more map[string]interface{}) accessRule {
	j.t.Helper()
	body := map[string]interface{}{"scope_kind": kind, "scope_value": value, "approvers": "operators"}
	for k, v := range more {
		body[k] = v
	}
	return jitCreateRule(j.t, j.admin, body)
}

// grant asks for access to a connection and approves it.
func (j *j54) grant(connID int) accessRequest {
	j.t.Helper()
	req := jitRequestAccess(j.t, j.user, map[string]interface{}{"conn_id": connID, "reason": "maintenance"})
	if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != 200 {
		j.t.Fatalf("approve: %d", code)
	}
	return req
}

func (j *j54) mustRefuse(what string, connID int) {
	j.t.Helper()
	if _, code, msg := authorizeConnection(jitCookieReq(j.user, "/ws/ssh"), connID, PermTerminal); code != http.StatusForbidden || !strings.Contains(msg, "Just-in-time access is required") {
		j.t.Errorf("%s: opened without a grant (%d %q)", what, code, msg)
	}
}

func (j *j54) mustAllow(what string, connID int) {
	j.t.Helper()
	if a, code, msg := authorizeConnection(jitCookieReq(j.user, "/ws/ssh"), connID, PermTerminal); a == nil {
		j.t.Errorf("%s: refused (%d %q)", what, code, msg)
	}
}

func j54Path(connID int) string { return fmt.Sprintf("/api/connections/%d", connID) }

// j54Host returns an address no other test uses.
func j54Host(n int) string { return fmt.Sprintf("j54-%d.example.com:22", n) }

func TestV1454JitRuleProtectsTheServer(t *testing.T) {
	j := newJ54(t, "server")
	prod := jitTestConn(t, j.user, "j54 prod", j54Host(1), "", nil)
	other := jitTestConn(t, j.user, "j54 other", j54Host(2), "", nil)
	j.rule("connection", itoa(prod), nil)

	// a copy gets the saved login, so making one needs access; another connection and a quick
	// connection to the same server
	var dup, quick connView
	if code := j.user.jsonDo("POST", j54Path(prod)+"/duplicate", nil, nil); code != http.StatusForbidden {
		t.Errorf("duplicate without access: %d", code)
	}
	dup.ID = jitTestConn(t, j.user, "j54 prod again", j54Host(1), "", nil)
	if code := j.user.jsonDo("POST", "/api/connections/quick", map[string]interface{}{"target": "root@J54-1.example.com", "password": "x"}, &quick); code != 200 || quick.ID == 0 {
		t.Fatalf("quick connection: %d", code)
	}
	j.mustRefuse("the connection", prod)
	j.mustRefuse("another connection to it", dup.ID)
	j.mustRefuse("a quick connection", quick.ID)
	j.mustAllow("another server", other)

	// through it: jump host, folder default, WRM tunnel proxy
	j.mustRefuse("behind the jump host", j.user.addConnectionVia("j54 behind", j54Host(3), prod))
	folder := jitTestFolder(t, j.user.userID, "j54 defaults", nil)
	db.Exec(`UPDATE folders SET jump_conn_id=? WHERE id=?`, prod, folder)
	j.mustRefuse("behind the folder's jump host", jitTestConn(t, j.user, "j54 inherits", j54Host(4), "", &folder))
	res, _ := db.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port) VALUES (?,?,'j54','dynamic','127.0.0.1',1)`, prod, j.user.userID)
	tun, _ := res.LastInsertId()
	res, _ = db.Exec(`INSERT INTO proxies (owner_id, name, kind, host, port, tunnel_id) VALUES (?,'j54 tunnel','wrm_tunnel','127.0.0.1',1,?)`, j.user.userID, tun)
	px, _ := res.LastInsertId()
	viaTunnel := jitTestConn(t, j.user, "j54 tunnelled", j54Host(5), "", nil)
	setProxy(viaTunnel, int(px))
	j.mustRefuse("behind its SOCKS tunnel", viaTunnel)

	// the same machine under another name: the trusted host key tells
	alias := jitTestConn(t, j.user, "j54 alias", j54Host(6), "", nil)
	j.mustAllow("another name with an unknown key", alias)
	storeHostKey("j54-1.example.com:22", "ssh-ed25519", "SHA256:j54", []byte("j54-key"), "test")
	storeHostKey("j54-6.example.com:22", "ssh-ed25519", "SHA256:j54", []byte("j54-key"), "test")
	t.Cleanup(func() { db.Exec(`DELETE FROM known_hosts WHERE host LIKE 'j54-%'`) })
	j.mustRefuse("another name with the same host key", alias)

	// the list shows it, and one request answers all of it
	var views []connView
	j.user.jsonDo("GET", "/api/connections", nil, &views)
	for _, v := range views {
		if want := v.ID != other; v.JITProtected != want {
			t.Errorf("%s: jit_protected=%v", v.Name, v.JITProtected)
		}
	}
	j.grant(quick.ID)
	j.mustAllow("the quick connection with a grant", quick.ID)
	j.grant(prod)
	var copied connView
	if code := j.user.jsonDo("POST", j54Path(prod)+"/duplicate", nil, &copied); code != 200 {
		t.Errorf("duplicate with access: %d", code)
	}
	j.mustAllow("the copy, which reaches the same server", copied.ID)

	setSetting("jit_enabled", "0")
	for _, id := range []int{prod, dup.ID, copied.ID, viaTunnel, alias} {
		j.mustAllow("JIT off", id)
	}
}

// What an ordinary user protects with a tag must not lock other people out of a server; what
// an administrator protects holds for everybody.
func TestV1454JitRuleOfAnotherOwner(t *testing.T) {
	j := newJ54(t, "owner")
	stranger := newTestUser(t, j.user.srv, "jit54-owner-stranger", false)
	mine := jitTestConn(t, j.user, "j54 mine", j54Host(11), "", nil)
	jitTestConn(t, stranger, "j54 theirs", j54Host(11), "zone:j54", nil)
	j.rule("tag", "zone:j54", nil)
	j.mustAllow("a stranger tagged the same server", mine)
	jitTestConn(t, j.admin, "j54 official", j54Host(11), "zone:j54", nil)
	j.mustRefuse("an administrator tagged the server", mine)
}

func TestV1454JitEditsNeedAccess(t *testing.T) {
	j := newJ54(t, "edit")
	top := jitTestFolder(t, j.user.userID, "j54 prod", nil)
	sub := jitTestFolder(t, j.user.userID, "j54 sub", &top)
	byTag := jitTestConn(t, j.user, "j54 tagged", j54Host(21), "zone:j54edit", nil)
	byFolder := jitTestConn(t, j.user, "j54 foldered", j54Host(22), "", &sub)
	free := jitTestConn(t, j.user, "j54 free", j54Host(23), "", nil)
	j.rule("tag", "zone:j54edit", nil)
	j.rule("folder", itoa(top), nil)
	put := func(host string, more map[string]interface{}) map[string]interface{} {
		b := map[string]interface{}{"name": "j54 renamed", "host": host, "protocol": "SSH", "username": testSSHUser, "auth_method": "PASSWORD"}
		for k, v := range more {
			b[k] = v
		}
		return b
	}
	bulk := "/api/connections/bulk"
	steps := []struct {
		what, method, path string
		body               interface{}
	}{
		{"remove the tag", "PUT", j54Path(byTag), put(j54Host(21), map[string]interface{}{"tags": []string{}})},
		{"another address", "PUT", j54Path(byTag), put(j54Host(24), nil)},
		{"bulk untag", "POST", bulk, map[string]interface{}{"action": "tag", "ids": []int{free, byTag}, "remove": []string{"zone:j54edit"}}},
		{"move out", "PUT", j54Path(byFolder), put(j54Host(22), map[string]interface{}{"folder_id": nil})},
		{"bulk move", "POST", bulk, map[string]interface{}{"action": "move", "ids": []int{byFolder}, "folder_id": nil}},
		{"move the folder", "PUT", fmt.Sprintf("/api/folders/%d", sub), map[string]interface{}{"name": "j54 sub", "parent_id": nil}},
		{"drag the folder", "POST", "/api/folders/reorder", map[string]interface{}{"id": sub, "parent_id": nil}},
		{"delete", "DELETE", j54Path(byTag), nil},
		{"bulk delete", "POST", bulk, map[string]interface{}{"action": "delete", "ids": []int{byFolder}}},
		{"delete the folder", "DELETE", fmt.Sprintf("/api/folders/%d", top), nil},
	}
	for _, s := range steps {
		var e struct {
			Error string `json:"error"`
		}
		if code := j.user.jsonDo(s.method, s.path, s.body, &e); code != http.StatusForbidden || !strings.Contains(e.Error, "Just-in-time access is required") {
			t.Errorf("%s without access: %d %q", s.what, code, e.Error)
		}
	}
	// what keeps the protection stays free
	for what, body := range map[string]map[string]interface{}{"rename": put(j54Host(21), nil), "another tag": put(j54Host(21), map[string]interface{}{"tags": []string{"zone:j54edit", "team:j54"}})} {
		if code := j.user.jsonDo("PUT", j54Path(byTag), body, nil); code != 200 {
			t.Errorf("%s: %d", what, code)
		}
	}
	for _, host := range []string{j54Host(25), j54Host(21), j54Host(25)} { // also away from a protected server it only points to
		if code := j.user.jsonDo("PUT", j54Path(free), put(host, nil), nil); code != 200 {
			t.Errorf("free connection to %s: %d", host, code)
		}
	}
	// with access it is possible, and the audit log keeps what it was
	j.grant(byTag)
	if code := j.user.jsonDo("PUT", j54Path(byTag), put(j54Host(21), map[string]interface{}{"tags": []string{"team:j54"}}), nil); code != 200 {
		t.Errorf("untag with a grant: %d", code)
	}
	var details string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='connection.updated' AND conn_id=? ORDER BY id DESC LIMIT 1`, byTag).Scan(&details)
	if !strings.Contains(details, "zone:j54edit") {
		t.Errorf("audit of the tag change: %s", details)
	}
	// an administrator sets the rules and is not stopped; with JIT off nobody is
	db.Exec(`UPDATE connections SET tags='zone:j54edit' WHERE id=?`, free)
	db.Exec(`UPDATE users SET is_admin=1 WHERE id=?`, j.user.userID)
	if code := j.user.jsonDo("POST", bulk, steps[2].body, nil); code != 200 {
		t.Errorf("administrator: %d", code)
	}
	db.Exec(`UPDATE users SET is_admin=0 WHERE id=?`, j.user.userID)
	setSetting("jit_enabled", "0")
	if code := j.user.jsonDo("DELETE", fmt.Sprintf("/api/folders/%d", top), nil, nil); code != 200 {
		t.Errorf("JIT off: %d", code)
	}
}

func TestV1454JitShareMemberEdits(t *testing.T) {
	j := newJ54(t, "share")
	folder := jitTestFolder(t, j.admin.userID, "j54 team", nil)
	conn := jitTestConn(t, j.admin, "j54 shared", j54Host(31), "zone:j54share", &folder)
	j.rule("tag", "zone:j54share", nil)
	share := mustShare(t, j.admin.userID, "members", RoleViewer, "")
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, folder)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, j.user.userID, RoleOperator)
	db.Exec(`UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)
	url := "/api/share-team/" + share.Token + "/connections/" + itoa(conn)
	for what, body := range map[string]map[string]interface{}{"untag": {"tags": []string{}}, "address": {"host": j54Host(32)}} {
		if code := j.user.jsonDo("PUT", url, body, nil); code != http.StatusForbidden {
			t.Errorf("%s by a member without access: %d", what, code)
		}
	}
	if code := j.user.jsonDo("PUT", url, map[string]interface{}{"name": "j54 renamed"}, nil); code != 200 {
		t.Errorf("rename by a member: %d", code)
	}
	j.grant(conn)
	if code := j.user.jsonDo("PUT", url, map[string]interface{}{"tags": []string{}}, nil); code != 200 {
		t.Errorf("untag by a member with access: %d", code)
	}
}

// Several rules on one connection: the shortest time, a reason when any rule wants one, and
// an approver every rule accepts. A grant given under a weak rule does not answer a strict one.
func TestV1454JitStrictestRuleWins(t *testing.T) {
	j := newJ54(t, "strict")
	setSetting("jit_require_reason", "0")
	conn := jitTestConn(t, j.user, "j54 strict", j54Host(41), "zone:j54weak", nil)
	operator := newTestUser(t, j.user.srv, "jit54-strict-operator", false)
	db.Exec(`UPDATE users SET role='operator' WHERE id=?`, operator.userID)
	j.rule("tag", "zone:j54weak", map[string]interface{}{"max_minutes": 480, "default_minutes": 60, "require_reason": true})
	ask := func(body map[string]interface{}) (accessRequest, int) {
		var req accessRequest
		body["conn_id"] = conn
		return req, j.user.jsonDo("POST", "/api/access/requests", body, &req)
	}
	approve := func(c *testClient, id int) int {
		return c.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", id), map[string]interface{}{}, nil)
	}
	if _, code := ask(map[string]interface{}{"minutes": 60}); code != http.StatusBadRequest {
		t.Errorf("the only rule wants a reason, asked without one: %d", code)
	}
	// A pending request and a whole-tag grant, both from the time before the strict rule.
	var pending, weak accessRequest
	j.user.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": conn, "minutes": 480, "reason": "j54"}, &pending)
	j.user.jsonDo("POST", "/api/access/requests", map[string]interface{}{"scope_kind": "tag", "scope_value": "zone:j54weak", "minutes": 480, "reason": "j54"}, &weak)
	if code := approve(operator, weak.ID); code != 200 {
		t.Fatalf("operator approves the weak rule: %d", code)
	}
	j.mustAllow("the weak rule alone", conn)

	j.rule("connection", itoa(conn), map[string]interface{}{"approvers": "admins", "max_minutes": 30, "default_minutes": 15, "require_reason": false})
	j.mustRefuse("a grant of the weak rule", conn)
	if code := approve(operator, pending.ID); code != http.StatusForbidden {
		t.Errorf("an operator decided although the rule now wants an administrator: %d", code)
	}
	if code := approve(j.admin, pending.ID); code != http.StatusBadRequest {
		t.Errorf("480 minutes approved under a 30 minute rule: %d", code)
	}
	if _, code := ask(map[string]interface{}{"minutes": 20}); code != http.StatusBadRequest {
		t.Errorf("one rule wants a reason, asked without one: %d", code)
	}
	if _, code := ask(map[string]interface{}{"minutes": 60, "reason": "j54"}); code != http.StatusBadRequest {
		t.Errorf("60 minutes asked under a 30 minute rule: %d", code)
	}
	var req accessRequest
	if code := j.user.jsonDo("POST", "/api/access/requests", map[string]interface{}{"conn_id": conn, "minutes": 20, "reason": "j54"}, &req); code != 200 || req.Approvers != "operators + admins" {
		t.Fatalf("request under both rules: %d %+v", code, req)
	}
	if code := approve(operator, req.ID); code != http.StatusForbidden {
		t.Errorf("an operator approved for the administrators' rule: %d", code)
	}
	if code := approve(j.admin, req.ID); code != 200 {
		t.Fatalf("administrator approves: %d", code)
	}
	j.mustAllow("a grant for both rules", conn)
	if g := jitActiveGrantID(j.user.userID, conn); g != req.ID {
		t.Errorf("sessions are tagged with grant %d, want the one that ends first (%d)", g, req.ID)
	}
}

func TestV1454JitWhoParts(t *testing.T) {
	for who, want := range map[string]int{"operators": 1, "admins + operators": 2, "teams:a + b": 1, "teams:a + b + teams:c,d": 2, "": 1} {
		if got := jitWhoParts(who); len(got) != want || strings.Join(got, jitWhoAnd) != who {
			t.Errorf("%q → %q", who, got)
		}
	}
}

// A grant is for the address it was asked for.
func TestV1454JitGrantEndsWithTheAddress(t *testing.T) {
	j := newJ54(t, "target")
	setSetting("step_up_minutes", "10")
	one := jitTestConn(t, j.user, "j54 one", j54Host(51), "zone:j54target", nil)
	two := jitTestConn(t, j.user, "j54 two", j54Host(52), "zone:j54target", nil)
	j.rule("tag", "zone:j54target", nil)
	j.grant(one)
	j.mustAllow("the approved connection", one)
	j.mustRefuse("the other one", two)
	if code := j.user.jsonDo("PUT", j54Path(one), map[string]interface{}{"name": "j54 one", "host": j54Host(52), "protocol": "SSH", "auth_method": "PASSWORD", "username": "x"}, nil); code != 200 {
		t.Fatalf("address change with a grant: %d", code)
	}
	j.mustRefuse("the approved connection with the address of another server", one)
}

// The database cannot be read: protected connections stay closed.
func TestV1454JitFailsClosed(t *testing.T) {
	j := newJ54(t, "closed")
	conn := jitTestConn(t, j.user, "j54 closed", j54Host(61), "", nil)
	j.rule("connection", itoa(conn), nil)
	j.grant(conn)
	j.mustAllow("with a grant", conn)
	for _, table := range []string{"access_rules", "access_requests", "folders", "known_hosts"} {
		func() {
			if _, err := db.Exec(`ALTER TABLE ` + table + ` RENAME TO j54_hidden`); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := db.Exec(`ALTER TABLE j54_hidden RENAME TO ` + table); err != nil {
					t.Fatal(err)
				}
			}()
			if _, err := jitAllows(j.user.userID, conn, "terminal"); err == nil {
				t.Errorf("%s cannot be read: access was allowed", table)
			}
			if err := jitGuardChange(nil, j.user.userID, func(ix *jitIndex) { delete(ix.conns, conn) }); err == nil {
				t.Errorf("%s cannot be read: the edit was allowed", table)
			}
		}()
	}
	if _, err := jitAllows(j.user.userID, 1<<40, "terminal"); err == nil {
		t.Error("an unknown connection was allowed")
	}
}

// Stored secrets of protected connections: export, vault, key store and rotation.
func TestV1454JitStoredSecrets(t *testing.T) {
	j := newJ54(t, "secrets")
	old := getSetting("allow_secret_export")
	setSetting("allow_secret_export", "1")
	t.Cleanup(func() { setSetting("allow_secret_export", old) })
	pw := map[string]string{"password": "pw-jit54-secrets-user-123456"}
	locked := jitTestConn(t, j.user, "j54 locked", j54Host(71), "", nil)
	jitTestConn(t, j.user, "j54 open", j54Host(72), "", nil)
	byCred := jitTestConn(t, j.user, "j54 vault", j54Host(73), "", nil)
	byKey := jitTestConn(t, j.user, "j54 key", j54Host(74), "", nil)
	var cr credential
	var key sshKey
	if code := j.user.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "j54", "username": "root", "password": "J54-secret"}, &cr); code != 200 {
		t.Fatalf("credential: %d", code)
	}
	if code := j.user.jsonDo("POST", "/api/keys", map[string]interface{}{"name": "j54", "generate": map[string]interface{}{"type": "ed25519"}}, &key); code != 200 {
		t.Fatalf("key: %d", code)
	}
	db.Exec(`UPDATE connections SET auth_method='CREDENTIAL', credential_id=? WHERE id=?`, cr.ID, byCred)
	db.Exec(`UPDATE connections SET auth_method='KEY_REF', key_id=? WHERE id=?`, key.ID, byKey)
	for _, id := range []int{locked, byCred, byKey} {
		j.rule("connection", itoa(id), nil)
	}
	export := func() (map[string]string, []string) {
		var out struct {
			LeftOut     []string     `json:"secrets_left_out"`
			Connections []Connection `json:"connections"`
		}
		if code := j.user.jsonDo("POST", "/api/config/export", pw, &out); code != 200 {
			t.Fatalf("export: %d", code)
		}
		got := map[string]string{}
		for _, c := range out.Connections {
			got[c.Name] = c.Password
		}
		return got, out.LeftOut
	}
	got, left := export()
	if got["j54 locked"] != "" || got["j54 open"] != testSSHPass || len(left) != 3 {
		t.Errorf("export without access: %v, left out %v", got, left)
	}
	gated := []struct {
		what, path string
		body       interface{}
	}{
		{"reveal the vault password", fmt.Sprintf("/api/credentials/%d/reveal", cr.ID), pw},
		{"rotate the vault password", fmt.Sprintf("/api/credentials/%d/rotate", cr.ID), map[string]string{"new_password": "J54-chosen-password-1"}},
		{"export the key", fmt.Sprintf("/api/keys/%d/export", key.ID), pw},
	}
	for _, g := range gated {
		var e struct {
			Error string `json:"error"`
		}
		if code := j.user.jsonDo("POST", g.path, g.body, &e); code != http.StatusForbidden || !strings.Contains(e.Error, "Just-in-time access is required") {
			t.Errorf("%s without access: %d %q", g.what, code, e.Error)
		}
	}
	for _, id := range []int{locked, byCred, byKey} {
		j.grant(id)
	}
	if got, left = export(); got["j54 locked"] != testSSHPass || len(left) != 0 {
		t.Errorf("export with access: %v, left out %v", got, left)
	}
	for _, g := range []int{0, 2} {
		if code := j.user.jsonDo("POST", gated[g].path, gated[g].body, nil); code != 200 {
			t.Errorf("%s with access: %d", gated[g].what, code)
		}
	}
}

// The vault password of a protected connection does not go to a server of the user's own either:
// that shows it just like the vault does. A credential with a host list stays usable.
func TestV1454JitVaultPasswordElsewhere(t *testing.T) {
	j := newJ54(t, "vault")
	conn := jitTestConn(t, j.user, "j54 vault prod", j54Host(75), "", nil)
	byBMC := jitTestConn(t, j.user, "j54 vault bmc", j54Host(76), "", nil)
	vault := func(name, hosts string) int {
		var cr credential
		if code := j.user.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": name, "username": "root", "password": "J54-secret", "hosts": hosts}, &cr); code != 200 {
			t.Fatalf("credential: %d", code)
		}
		return cr.ID
	}
	open, bound, idrac := vault("j54 vault open", ""), vault("j54 vault bound", "*.example.com"), vault("j54 vault idrac", "")
	body := func(host string, cred int, more map[string]interface{}) map[string]interface{} {
		b := map[string]interface{}{"name": "j54 vault own", "host": host, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": cred}
		for k, v := range more {
			b[k] = v
		}
		return b
	}
	var own connView
	if code := j.user.jsonDo("POST", "/api/connections", body(j54Host(77), open, nil), &own); code != 201 {
		t.Fatalf("own connection: %d", code)
	}
	db.Exec(`UPDATE connections SET auth_method='CREDENTIAL', credential_id=? WHERE id=?`, open, conn)
	db.Exec(`UPDATE connections SET bmc=? WHERE id=?`, fmt.Sprintf(`{"type":"redfish","host":"bmc.example.com","credential_id":%d}`, idrac), byBMC)
	boundConn := jitTestConn(t, j.user, "j54 vault bound", j54Host(78), "", nil)
	db.Exec(`UPDATE connections SET auth_method='CREDENTIAL', credential_id=? WHERE id=?`, bound, boundConn)
	for _, id := range []int{conn, byBMC, boundConn} {
		j.rule("connection", itoa(id), nil)
	}
	myProxy := j.user.addProxy("j54 vault", "socks5", newJ54Rogue(t).proxy(t))
	const evil = "evil.example.net:22"
	bmc := map[string]interface{}{"auth_method": "PASSWORD", "credential_id": nil, "bmc": map[string]interface{}{"type": "redfish", "host": "evil.example.net", "credential_id": idrac}}
	pw := map[string]string{"password": "pw-jit54-vault-user-123456"}
	steps := []struct {
		what, method, path string
		body               interface{}
		ok                 int
	}{
		{"new connection", "POST", "/api/connections", body(evil, open, nil), 201},
		{"quick connection", "POST", "/api/connections/quick", map[string]interface{}{"target": evil, "credential_id": open}, 200},
		{"test before saving", "POST", "/api/connections/test", body("127.0.0.1:1", open, nil), 200},
		{"new address of a free connection", "PUT", j54Path(own.ID), body(evil, open, nil), 200},
		{"BMC", "POST", "/api/connections", body(evil, 0, bmc), 201},
		{"proxy", "POST", "/api/proxies", map[string]interface{}{"name": "j54 vault evil", "kind": "socks5", "host": "evil.example.net", "port": 1080, "credential_id": open}, 200},
		{"a listed host through the user's own proxy", "POST", "/api/connections", body(j54Host(79), bound, map[string]interface{}{"proxy_id": myProxy}), 201},
		{"another host list", "PUT", fmt.Sprintf("/api/credentials/%d", bound), map[string]interface{}{"name": "j54 vault bound", "username": "root", "hosts": "*.example.com, *.example.net"}, 200},
		{"import", "POST", "/api/config/import", map[string]interface{}{"connections": []map[string]interface{}{{"id": 1, "name": "j54 vault import", "host": evil, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_ref": "j54 vault open"}}}, 200},
		{"show the saved login of a free connection", "POST", j54Path(own.ID) + "/secret", pw, 200},
	}
	if code := j.user.jsonDo("POST", "/api/connections", body(j54Host(79), bound, nil), nil); code != 201 {
		t.Errorf("credential with a host list, listed host: %d", code)
	}
	old := getSetting("allow_secret_export")
	setSetting("allow_secret_export", "1")
	t.Cleanup(func() { setSetting("allow_secret_export", old) })
	fill := gitFieldValue{CredID: open, Part: "password"}
	target, _ := loadConnection(own.ID)
	for _, s := range steps {
		var e struct {
			Error string `json:"error"`
		}
		if code := j.user.jsonDo(s.method, s.path, s.body, &e); code != http.StatusForbidden || !strings.Contains(e.Error, "Just-in-time access is required") {
			t.Errorf("%s without access: %d %q", s.what, code, e.Error)
		}
	}
	if _, err := vaultValue(j.user.userID, fill, target); err == nil || !strings.Contains(err.Error(), "Just-in-time access is required") {
		t.Errorf("in a file on another server without access: %v", err)
	}
	for _, id := range []int{conn, byBMC, boundConn} {
		j.grant(id)
	}
	for _, s := range steps {
		if code := j.user.jsonDo(s.method, s.path, s.body, nil); code != s.ok {
			t.Errorf("%s with access: %d", s.what, code)
		}
	}
	if v, err := vaultValue(j.user.userID, fill, target); err != nil || v != "J54-secret" {
		t.Errorf("in a file on another server with access: %v", err)
	}
}

// A chain check of the type config shows a line of any file on the server.
func TestV1454JitChainReadsFiles(t *testing.T) {
	j := newJ54(t, "chain")
	conn := jitTestConn(t, j.user, "j54 chain", j54Host(85), "", nil)
	j.rule("connection", itoa(conn), nil)
	chain := func(kind string) map[string]interface{} {
		return map[string]interface{}{"definition": map[string]interface{}{"name": "j54 " + kind,
			"nodes":  []map[string]interface{}{{"id": "app", "label": "app", "kind": "server", "conn_id": conn}},
			"checks": []map[string]interface{}{{"id": "c", "node": "app", "type": kind, "target": "/etc/app.conf", "format": "regex", "key": "(.+)"}}}}
	}
	if code := j.user.jsonDo("POST", "/api/chains", chain("config"), nil); code != http.StatusBadRequest {
		t.Errorf("a chain that reads a file of a protected server: %d", code)
	}
	if code := j.user.jsonDo("POST", "/api/chains", chain("file"), nil); code != 200 {
		t.Errorf("a chain that looks whether a file exists: %d", code)
	}
	j.grant(conn)
	if code := j.user.jsonDo("POST", "/api/chains", chain("config"), nil); code != 200 {
		t.Errorf("with access: %d", code)
	}
}

// The connection test runs with whatever the form says, also before it is saved.
func TestV1454JitConnectionTest(t *testing.T) {
	j := newJ54(t, "test")
	addr := startTestSSHServer(t)
	conn := jitTestConn(t, j.user, "j54 tested", addr, "", nil)
	free := jitTestConn(t, j.user, "j54 free", j54Host(81), "", nil)
	j.rule("connection", itoa(conn), nil)
	form := map[string]interface{}{"host": addr, "protocol": "SSH", "auth_method": "PASSWORD", "username": testSSHUser, "password": testSSHPass}
	if code := j.user.jsonDo("POST", "/api/connections/test", form, nil); code != http.StatusForbidden {
		t.Errorf("unsaved connection to a protected server: %d", code)
	}
	form["id"] = free
	if code := j.user.jsonDo("POST", "/api/connections/test", form, nil); code != http.StatusForbidden {
		t.Errorf("free connection with the address of a protected server: %d", code)
	}
}

// A name WRM has never seen can lead to a protected server. The host key tells, before the
// login is sent.
func TestV1454JitNewNameOfAProtectedServer(t *testing.T) {
	j := newJ54(t, "alias")
	addr := startTestSSHServer(t)
	_, port, _ := net.SplitHostPort(addr)
	conn := jitTestConn(t, j.user, "j54 known", addr, "", nil)
	c, _ := loadConnection(conn)
	cl, err := dialSSH(c, nil) // the server is known
	if err != nil {
		t.Fatal(err)
	}
	cl.Close()
	j.rule("connection", itoa(conn), nil)
	alias := jitTestConn(t, j.user, "j54 new name", "localhost:"+port, "", nil)
	t.Cleanup(func() { db.Exec(`DELETE FROM known_hosts WHERE host=?`, "localhost:"+port) })
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, "localhost:"+port)
	c, _ = loadConnection(alias)
	c.caActor = sshCAActorForUser(j.user.userID, "s1")
	if cl, err = dialSSH(c, nil); err == nil {
		cl.Close()
		t.Fatal("logged in to a protected server under a new name")
	}
	if !strings.Contains(err.Error(), "Just-in-time access is required") {
		t.Fatalf("refused for another reason: %v", err)
	}
	j.mustRefuse("the new name, now that its key is known", alias)
	// background checks have no person behind them and stay ungated
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, "localhost:"+port)
	c.caActor = nil
	if cl, err = dialSSH(c, nil); err != nil {
		t.Fatalf("background check: %v", err)
	}
	cl.Close()
}

func TestV1454JitGitEnvironments(t *testing.T) {
	e := newEnvTest(t, "jit54-env", nil)
	j := newJ54(t, "env")
	j.user = e.u
	writeFile(t, e.dirs[0]+"/run.py", runV19)
	j.rule("connection", itoa(e.conn), nil)
	p := e.plan(t, "")
	if len(p.Dests) == 0 || len(p.Dests[0].Errors) == 0 || !strings.Contains(p.Dests[0].Errors[0], "Just-in-time access is required") {
		t.Fatalf("plan read a protected server: %+v", p.Dests)
	}
	unlock := map[string]interface{}{"app": "demo-api", "env": "test", "dest": 0, "lock_id": "j54"}
	if code := e.u.jsonDo("POST", "/api/git/env/unlock", unlock, nil); code != http.StatusForbidden {
		t.Errorf("unlock on a protected server: %d", code)
	}
	j.grant(e.conn)
	if p = e.plan(t, ""); len(p.Dests[0].Errors) != 0 {
		t.Errorf("plan with a grant: %v", p.Dests[0].Errors)
	}
}

// An installation that CI deploys changes the server too.
func TestV1454JitPipelineDeployment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("deployment fixture requires POSIX server roots and a POSIX fake SSH shell")
	}
	e := newDeployEnv(t, "jit54-ci")
	writeFile(t, e.dir+"/run.py", runV19)
	writeFile(t, e.dir+"/lib/util.py", utilV1)
	in := e.check(t)
	j := newJ54(t, "ci")
	j.user = e.u
	j.rule("connection", itoa(in.ConnID), nil)
	if code := e.u.jsonDo("PUT", "/api/git/pipelines/demo-api", map[string]interface{}{"kind": "jenkins", "url": "http://127.0.0.1:1/job/demo", "username": "ci", "token": "J54-pipeline"}, nil); code != 200 {
		t.Fatalf("pipeline: %d", code)
	}
	run := &gitRun{UserID: e.u.userID}
	run.P.Targets = map[string]gitTarget{in.App: {}}
	if err := run.pipelineItem(&gitRunItem{InstallID: in.ID, App: in.App}); err == nil || !strings.Contains(err.Error(), "Just-in-time access is required") {
		t.Errorf("CI deployment to a protected server: %v", err)
	}
}

// Inventory updates change address, tags and folder of connections imported before.
func TestV1454JitInventoryUpdate(t *testing.T) {
	j := newJ54(t, "inventory")
	conn := jitTestConn(t, j.user, "j54 netbox", j54Host(91), "zone:j54inv", nil)
	db.Exec(`UPDATE connections SET ext_id='j54:1' WHERE id=?`, conn)
	j.rule("tag", "zone:j54inv", nil)
	run := func() importResult {
		im := newImporter(j.user.userID)
		im.update = true
		im.items = []*importItem{{c: Connection{Name: "j54 netbox", Host: j54Host(92), Protocol: "SSH", AuthMethod: "PASSWORD"}, extID: "j54:1"}}
		if err := im.commit(); err != nil {
			t.Fatal(err)
		}
		return im.res
	}
	if res := run(); res.Updated != 0 || len(res.Skipped) != 1 {
		t.Errorf("update without access: %+v", res)
	}
	j.grant(conn)
	if res := run(); res.Updated != 1 {
		t.Errorf("update with access: %+v", res)
	}
}

// 2000 connections and a few rules: the list and the gate stay quick (one pass over the
// database, not one per connection).
func TestV1454JitLargeList(t *testing.T) {
	j := newJ54(t, "large")
	tx, _ := db.Begin()
	for i := 0; i < 2000; i++ {
		tx.Exec(`INSERT INTO connections (name, protocol, host, user_id, tags) VALUES (?,'SSH',?,?,?)`, fmt.Sprintf("j54 %d", i), fmt.Sprintf("j54-large-%d.example.com:22", i), j.user.userID, []string{"", "zone:j54large"}[i%2])
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM connections WHERE user_id=?`, j.user.userID) })
	j.rule("tag", "zone:j54large", nil)
	views := make([]connView, 0, 2000)
	for _, c := range loadUserConnections(j.user.userID) {
		views = append(views, connView{ID: c.ID})
	}
	start := time.Now()
	jitMarkViews(j.user.userID, views)
	took := time.Since(start)
	n := 0
	for _, v := range views {
		n += boolInt(v.JITProtected)
	}
	if n != 1000 || took > 5*time.Second {
		t.Errorf("%d protected connections in %s", n, took)
	}
	t.Logf("%d connections marked in %s", len(views), took)
}
