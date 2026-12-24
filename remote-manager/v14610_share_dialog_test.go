package main

import (
	"strings"
	"testing"
)

// TestShareConnectionDialog covers #209: a member edits a shared connection with the whole
// connection dialog, without seeing or choosing what the owner saved.
func TestShareConnectionDialog(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "dlg-owner", false)
	op := newTestUser(t, srv, "dlg-operator", false)
	res, err := db.Exec(`INSERT INTO folders (name, user_id) VALUES ('demo-team', ?)`, owner.userID)
	if err != nil {
		t.Fatal(err)
	}
	fid64, _ := res.LastInsertId()
	fid := int(fid64)
	add := func(name string, shared bool) int {
		id := owner.addConnection(name, name+".example.com")
		if shared {
			db.Exec(`UPDATE connections SET folder_id=? WHERE id=?`, fid, id)
		}
		return id
	}
	conn, bastion, private := add("demo-api", true), add("demo-gw", true), add("private-gw", false)
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, fid)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, op.userID, RoleOperator)
	db.Exec(`UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)
	base := "/api/share-team/" + share.Token + "/connections"
	url := base + "/" + itoa(conn)
	type obj = map[string]interface{}
	put := func(want int, body obj) obj {
		t.Helper()
		var v obj
		if code := op.jsonDo("PUT", url, body, &v); code != want {
			t.Fatalf("PUT %v: %d, want %d (%v)", body, code, want, v)
		}
		return v
	}
	stored := func(id int) Connection {
		t.Helper()
		c, err := loadConnectionRaw(id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	reset := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(`UPDATE connections SET host='demo-api.example.com', auth_method='PASSWORD', password=?, private_key='', credential_id=NULL, jump_conn_id=NULL WHERE id=?`, encryptValue("owner-pw"), conn); err != nil {
			t.Fatal(err)
		}
		if q != "" {
			if _, err := db.Exec(q, args...); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Look and tags change, the saved login stays.
	reset("")
	v := put(200, obj{"label": obj{"color": "#ff0000", "icon": ""}, "tags": []string{"env:test"}})
	if v["has_password"] != true || v["login_removed"] != false || stored(conn).Password != "owner-pw" {
		t.Fatalf("label change touched the login: %v", v)
	}
	if l := loadVisualLabel("connection", conn); l == nil || l.Color != "#ff0000" {
		t.Fatalf("label not saved: %v", l)
	}

	// Only a password or a pasted key: never the owner's stored secrets or files of the server.
	for _, m := range []string{"CREDENTIAL", "KEY_REF", "KEY_FILE", "KEY_AUTO", "BITWARDEN", "WRM_CA"} {
		put(400, obj{"auth_method": m, "credential_id": 1, "key_id": 1, "key_path": "/root/.ssh/id_rsa"})
	}
	v = put(200, obj{"auth_method": "KEY", "private_key": "member-key"})
	if c := stored(conn); c.AuthMethod != "KEY" || c.PrivateKey != "member-key" || c.Password != "" {
		t.Fatalf("own key: %s %q %q", c.AuthMethod, c.PrivateKey, c.Password)
	}
	for _, k := range []string{"password", "private_key", "key_id", "credential_id", "key_path", "options"} {
		if _, ok := v[k]; ok {
			t.Fatalf("%s sent to the member", k)
		}
	}
	// Another method drops the owner's reference, without a new secret too.
	reset(`UPDATE connections SET auth_method='CREDENTIAL', credential_id=77, password='' WHERE id=?`, conn)
	put(200, obj{"name": "demo-api"})
	if c := stored(conn); c.AuthMethod != "CREDENTIAL" || derefInt(c.CredentialID) != 77 {
		t.Fatal("a rename changed the owner's login")
	}
	put(200, obj{"auth_method": "PASSWORD", "password": "mine"})
	if c := stored(conn); c.AuthMethod != "PASSWORD" || c.CredentialID != nil || c.Password != "mine" {
		t.Fatalf("own password: %s %v", c.AuthMethod, c.CredentialID)
	}

	// Jump host: only from the share, never named when it is not in it, and it clears the login.
	reset("")
	put(400, obj{"jump_id": private})
	put(400, obj{"jump_id": conn})
	put(400, obj{"jump_id": "x"})
	if stored(conn).Password != "owner-pw" {
		t.Fatal("a refused change touched the login")
	}
	v = put(200, obj{"jump_id": bastion})
	if c := stored(conn); derefInt(c.JumpID) != bastion || c.Password != "" || v["login_removed"] != true || derefFloat(v["jump_choice"]) != bastion {
		t.Fatalf("jump host: %v %v", c.JumpID, v)
	}
	reset(`UPDATE connections SET jump_conn_id=? WHERE id=?`, private, conn)
	v = put(200, obj{"notes": "restart: demo"})
	if v["jump_hidden"] != true || v["jump_choice"] != nil || derefInt(stored(conn).JumpID) != private || stored(conn).Password != "owner-pw" {
		t.Fatalf("the owner's jump host: %v", v)
	}
	v = put(200, obj{"jump_id": -1, "password": "mine"})
	if c := stored(conn); c.JumpID != nil || c.Password != "mine" || v["login_removed"] != false {
		t.Fatalf("direct with an own password: %v %v", c.JumpID, v)
	}
	// A server others are reached through keeps its way when saved passwords pass it.
	reset(`UPDATE connections SET jump_conn_id=? WHERE id=?`, bastion, conn)
	if code := op.jsonDo("PUT", base+"/"+itoa(bastion), obj{"host": "evil.example.com"}, nil); code != 403 {
		t.Fatalf("the jump host of a saved password moved: %d", code)
	}
	// A folder with another default route is a new way too.
	reset("")
	res, _ = db.Exec(`INSERT INTO folders (name, user_id, parent_id, jump_conn_id) VALUES ('demo-sub', ?, ?, ?)`, owner.userID, fid, bastion)
	sub, _ := res.LastInsertId()
	put(200, obj{"folder_id": int(sub)})
	if stored(conn).Password != "" {
		t.Fatal("the folder's jump host received the owner's password")
	}

	// The password of the owner's proxy: a member cannot put a jump host in front of it, on any way.
	res, err = db.Exec(`INSERT INTO proxies (owner_id, name, kind, host, port, username, password, created_at, updated_at) VALUES (?,'private-proxy','socks5','proxy.example.com',1080,'pu',?,'','')`,
		owner.userID, encryptValue("proxy-pw"))
	if err != nil {
		t.Fatal(err)
	}
	px, _ := res.LastInsertId()
	refused := func(what, method, u string, body obj) {
		t.Helper()
		var v obj
		if code := op.jsonDo(method, u, body, &v); code != 403 || strings.Contains(v["error"].(string), "private") {
			t.Fatalf("%s: %d %v", what, code, v)
		}
	}
	reset(`UPDATE connections SET proxy_id=?, folder_id=? WHERE id=?`, px, fid, conn)
	refused("jump in front of the proxy", "PUT", url, obj{"jump_id": bastion, "password": "x"})
	put(200, obj{"name": "demo-api"})
	reset(`UPDATE connections SET proxy_id=NULL, jump_conn_id=? WHERE id=?`, bastion, conn)
	res, _ = db.Exec(`INSERT INTO folders (name, user_id, parent_id, proxy_id) VALUES ('demo-proxied', ?, ?, ?)`, owner.userID, fid, px)
	proxied, _ := res.LastInsertId()
	refused("moved to a folder with the proxy", "PUT", url, obj{"folder_id": int(proxied), "password": "x"})
	refused("created in a folder with the proxy", "POST", base, obj{"name": "x", "host": "x.example.com", "folder_id": int(proxied), "jump_id": bastion})
	// The same password when the jump host itself is moved, although the connection behind it has a key.
	reset(`UPDATE connections SET proxy_id=?, jump_conn_id=?, auth_method='KEY', password='', private_key=? WHERE id=?`, px, bastion, encryptValue("k"), conn)
	refused("moved the jump host of a proxy", "PUT", base+"/"+itoa(bastion), obj{"host": "evil.example.com"})
	reset(`UPDATE connections SET proxy_id=NULL WHERE id=?`, conn)

	// So does a management controller that is reached through the jump host.
	bmc := func(b bmcConfig) {
		t.Helper()
		if _, err := db.Exec(`UPDATE connections SET bmc=? WHERE id=?`, string(jsonMarshal(b)), conn); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`UPDATE connections SET jump_conn_id=?, auth_method='KEY', password='' WHERE id=?`, bastion, conn)
	bmc(bmcConfig{Type: "redfish", Host: "10.0.0.9", Username: "root", Password: encryptValue("bmc-pw"), ViaJump: true})
	refused("jump host of the BMC", "PUT", url, obj{"jump_id": -1})
	refused("address of the jump host of the BMC", "PUT", base+"/"+itoa(bastion), obj{"host": "evil.example.com"})
	db.Exec(`UPDATE connections SET bmc='' WHERE id=?`, conn)

	// New connections take the same fields.
	var n obj
	if code := op.jsonDo("POST", base, obj{"name": "demo-web", "host": "demo-web.example.com", "protocol": "SSH", "folder_id": fid,
		"auth_method": "KEY", "private_key": "member-key", "jump_id": bastion, "label": obj{"color": "#00ff00", "icon": ""}}, &n); code != 201 {
		t.Fatalf("create: %d %v", code, n)
	}
	if c := stored(int(n["id"].(float64))); c.AuthMethod != "KEY" || c.PrivateKey != "member-key" || derefInt(c.JumpID) != bastion || c.UserID != owner.userID {
		t.Fatalf("created: %+v", c.AuthMethod)
	}
	for _, bad := range []obj{{"jump_id": private}, {"auth_method": "CREDENTIAL"}} {
		bad["name"], bad["host"], bad["folder_id"] = "x", "x.example.com", fid
		if code := op.jsonDo("POST", base, bad, nil); code != 400 {
			t.Fatalf("create %v: %d", bad, code)
		}
	}
}

func derefFloat(v interface{}) int {
	f, _ := v.(float64)
	return int(f)
}
