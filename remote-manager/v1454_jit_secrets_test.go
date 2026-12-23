package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// These tests cover where a stored or shared secret may go: a shared vault password stays
// inside its host list on the whole route, a saved password follows a changed address only
// after a confirmation, and a user's own route teaches WRM no host key for everybody.

// j54Rogue is a server of the attacker: it answers for every address and records logins.
type j54Rogue struct {
	addr string
	mu   sync.Mutex
	got  []string
}

func newJ54Rogue(t *testing.T) *j54Rogue {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	g := &j54Rogue{addr: ln.Addr().String()}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		g.mu.Lock()
		g.got = append(g.got, c.User()+":"+string(pw))
		g.mu.Unlock()
		return nil, fmt.Errorf("no")
	}}
	cfg.AddHostKey(signer)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go ssh.NewServerConn(c, cfg)
		}
	}()
	return g
}

func (g *j54Rogue) logins() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.got...)
}

// proxy is a SOCKS5 proxy that leads every target to the rogue server.
func (g *j54Rogue) proxy(t *testing.T) *testProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h := make([]byte, 2)
				io.ReadFull(c, h)
				io.ReadFull(c, make([]byte, h[1]))
				c.Write([]byte{5, 0})
				r := make([]byte, 5)
				io.ReadFull(c, r)
				io.ReadFull(c, make([]byte, map[byte]int{1: 5, 3: int(r[4]) + 2, 4: 17}[r[3]]))
				o, err := net.Dial("tcp", g.addr)
				if err != nil {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				testPipe(c, o)
			}()
		}
	}()
	return &testProxy{addr: ln.Addr().String()}
}

// j54Shared: owner shares a root password for hosts with mate.
func j54Shared(t *testing.T, owner, mate *testClient, name, hosts string) int {
	t.Helper()
	var cr credential
	if code := owner.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": name, "username": "root", "password": "J54-shared-secret", "hosts": hosts}, &cr); code != 200 {
		t.Fatalf("credential: %d", code)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO credential_grants (credential_id, user_id) VALUES (?,?)`, cr.ID, mate.userID); err != nil {
		t.Fatal(err)
	}
	return cr.ID
}

// stale ends the fresh confirmation of a person's session, as after ten minutes of work.
func j54Stale(c *testClient) {
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, c.userID)
}

func j54Fresh(t *testing.T, c *testClient, password string) {
	t.Helper()
	if code := c.jsonDo("POST", "/api/auth/step-up", map[string]string{"password": password}, nil); code != 200 {
		t.Fatalf("step-up: %d", code)
	}
}

func TestV1454SharedPasswordRoute(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit54s-route-admin", true)
	owner, mate := newTestUser(t, srv, "jit54s-route-owner", false), newTestUser(t, srv, "jit54s-route-mate", false)
	const target, bastion = "10.54.0.5:22", "10.54.0.9:22"
	cred := j54Shared(t, owner, mate, "j54 route", "10.54.0.5, 10.54.0.9:22")
	rogue := newJ54Rogue(t)
	own := mate.addProxy("j54 own", "socks5", rogue.proxy(t))
	t.Cleanup(func() { db.Exec(`DELETE FROM known_hosts WHERE host LIKE '%10.54.0.%'`) })

	add := func(more map[string]interface{}) (int, int, string) {
		body := map[string]interface{}{"name": "j54 target", "host": target, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": cred}
		for k, v := range more {
			body[k] = v
		}
		var v struct {
			ID    int    `json:"id"`
			Error string `json:"error"`
		}
		code := mate.jsonDo("POST", "/api/connections", body, &v)
		return v.ID, code, v.Error
	}
	refused := func(what string, more map[string]interface{}) {
		t.Helper()
		if _, code, msg := add(more); code != 400 || !strings.Contains(msg, "does not match") {
			t.Errorf("%s: %d %q", what, code, msg)
		}
	}
	direct, code, _ := add(nil)
	if code != 201 {
		t.Fatalf("direct connection: %d", code)
	}
	refused("own proxy", map[string]interface{}{"proxy_id": own})
	hop := mate.addConnection("j54 bastion", bastion)
	if _, code, msg := add(map[string]interface{}{"jump_id": hop}); code != 201 {
		t.Errorf("through an allowed jump host: %d %s", code, msg)
	}
	hopVia := mate.addConnection("j54 bastion by proxy", bastion)
	setProxy(hopVia, own)
	refused("own proxy of the jump host", map[string]interface{}{"jump_id": hopVia})
	other := mate.addConnection("j54 other port", "10.54.0.9:2222")
	refused("jump host on another port than the list names", map[string]interface{}{"jump_id": other})
	folder := jitTestFolder(t, mate.userID, "j54 defaults", nil)
	db.Exec(`UPDATE folders SET proxy_id=? WHERE id=?`, own, folder)
	refused("own proxy as the folder's default", map[string]interface{}{"folder_id": folder})
	// a WRM tunnel leaves through its SSH connection: that one is the hop
	tunnelProxy := func(conn int) int {
		res, _ := db.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port) VALUES (?,?,'j54','dynamic','127.0.0.1',1)`, conn, mate.userID)
		tid, _ := res.LastInsertId()
		res, _ = db.Exec(`INSERT INTO proxies (owner_id, name, kind, host, port, tunnel_id) VALUES (?,?,'wrm_tunnel','127.0.0.1',1,?)`, mate.userID, "j54 t"+itoa(conn), tid)
		pid, _ := res.LastInsertId()
		return int(pid)
	}
	refused("WRM tunnel through another server", map[string]interface{}{"proxy_id": tunnelProxy(mate.addConnection("j54 rogue", rogue.addr))})
	if _, code, msg := add(map[string]interface{}{"proxy_id": tunnelProxy(hop)}); code != 201 {
		t.Errorf("WRM tunnel through an allowed host: %d %s", code, msg)
	}
	// proxies the owner of the secret or an administrator set up are trusted, listed ones too
	for what, c := range map[string]*testClient{"administrator": admin, "owner": owner} {
		p := c.addProxy("j54 by "+what, "socks5", rogue.proxy(t))
		db.Exec(`UPDATE proxies SET shared_all=1 WHERE id=?`, p)
		db.Exec(`INSERT OR IGNORE INTO proxy_grants (proxy_id, user_id) VALUES (?,?)`, p, mate.userID)
		if _, code, msg := add(map[string]interface{}{"proxy_id": p}); code != 201 {
			t.Errorf("proxy of the %s: %d %s", what, code, msg)
		}
	}

	// Set behind the API's back, the login itself still refuses and nothing leaves WRM.
	setProxy(direct, own)
	c, _ := loadConnection(direct)
	if cl, err := dialSSH(c, nil); err == nil {
		cl.Close()
		t.Error("connected through the proxy of the attacker")
	}
	hop2 := mate.addConnection("j54 plain hop", bastion)
	setProxy(hop2, own)
	db.Exec(`UPDATE connections SET proxy_id=0, jump_conn_id=? WHERE id=?`, hop2, direct)
	c, _ = loadConnection(direct)
	if cl, err := dialSSH(c, nil); err == nil {
		cl.Close()
		t.Error("connected through a jump host behind the proxy of the attacker")
	}
	for _, l := range rogue.logins() {
		if strings.Contains(l, "J54-shared-secret") {
			t.Errorf("the attacker's server received the shared password")
		}
	}

	// BMC: the same list for the address of the BMC and the route to it
	b := bmcConfig{Type: "redfish", Host: "10.54.0.5", CredentialID: &cred, ViaJump: true}
	if _, _, err := bmcLogin(Connection{ID: direct, UserID: mate.userID, ProxyID: &own}, b); err == nil {
		t.Error("BMC login through the user's own proxy")
	}
	if err := saveBMC(Connection{ID: direct, UserID: mate.userID, Protocol: "SSH", Host: target, ProxyID: &own}, &b, mate.userID); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("saving a BMC behind the user's own proxy: %v", err)
	}
	b.ViaJump = false
	if _, pw, err := bmcLogin(Connection{ID: direct, UserID: mate.userID, ProxyID: &own}, b); err != nil || pw == "" {
		t.Errorf("BMC reached directly: %v", err)
	}
	// the owner may use any route with their own password
	if _, err := credentialFor(Connection{UserID: owner.userID, Host: target, Protocol: "SSH", CredentialID: &cred, ProxyID: &own}); err != nil {
		t.Errorf("owner: %v", err)
	}
}

func TestV1454SharedPasswordGateway(t *testing.T) {
	srv := newTestServer(t)
	owner, mate := newTestUser(t, srv, "jit54s-gw-owner", false), newTestUser(t, srv, "jit54s-gw-mate", false)
	cred := j54Shared(t, owner, mate, "j54 gateway", "10.54.1.5, rdgw.example.com:443")
	body := func(gateway string) map[string]interface{} {
		return map[string]interface{}{"name": "j54 rdp", "host": "10.54.1.5:3389", "protocol": "RDP", "auth_method": "CREDENTIAL", "credential_id": cred,
			"options": map[string]string{"gateway_host": gateway, "gateway_user": "root"}}
	}
	if code := mate.jsonDo("POST", "/api/connections", body("evil.example.com"), nil); code != 400 {
		t.Errorf("RD Gateway outside the host list: %d", code)
	}
	var v connView
	if code := mate.jsonDo("POST", "/api/connections", body("rdgw.example.com"), &v); code != 201 {
		t.Fatalf("RD Gateway of the host list: %d", code)
	}
	if c, _ := loadConnection(v.ID); c.authErr != "" || c.Password != "J54-shared-secret" {
		t.Errorf("RD Gateway of the host list: %q", c.authErr)
	}
	// changed later, and behind the API's back
	if code := mate.jsonDo("PUT", j54Path(v.ID), body("evil.example.com"), nil); code != 400 {
		t.Errorf("changed RD Gateway: %d", code)
	}
	db.Exec(`UPDATE connections SET options='{"gateway_host":"evil.example.com"}' WHERE id=?`, v.ID)
	if c, _ := loadConnection(v.ID); c.authErr == "" || c.Password != "" {
		t.Errorf("guacd would get the shared password for a foreign RD Gateway (%q)", c.authErr)
	}
}

func TestV1454HostPatternPorts(t *testing.T) {
	for _, c := range []struct {
		patterns, host string
		want           bool
	}{
		{"", "any:22", true}, {"a.example.com", "a.example.com:2222", true}, {"a.example.com:22", "a.example.com:22", true},
		{"a.example.com:22", "a.example.com:2222", false}, {"*.example.com:3128", "p.example.com:3128", true},
		{"10.0.0.0/24:22", "10.0.0.7:22", true}, {"10.0.0.0/24:22", "10.0.0.7:23", false}, {"2001:db8::5", "[2001:db8::5]:22", true},
		{"[2001:db8::5]:22", "[2001:db8::5]:22", true}, {"[2001:db8::5]:22", "[2001:db8::5]:23", false}, {"2001:db8::/32", "[2001:db8::5]:22", true},
	} {
		if err := validHostPatterns(c.patterns); err != nil {
			t.Errorf("%q: %v", c.patterns, err)
		}
		if got := hostAllowed(c.patterns, c.host); got != c.want {
			t.Errorf("hostAllowed(%q, %q) = %v", c.patterns, c.host, got)
		}
	}
	for _, bad := range []string{"a.example.com:0", "a.example.com:ssh", "10.0.0.0/99:22"} {
		if validHostPatterns(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A saved password goes to a changed address only with the password or a confirmation; the
// step-up policy may be off.
func TestV1454SavedPasswordAddress(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	const pw = "pw-jit54s-move-123456"
	u := newTestUser(t, srv, "jit54s-move", false)
	conn := u.addConnection("j54 saved", "j54m-1.example.com:22")
	hop, hop2 := u.addConnection("j54 hop", "j54m-2.example.com:22"), u.addConnection("j54 hop 2", "j54m-3.example.com:22")
	t.Cleanup(func() { db.Exec(`DELETE FROM known_hosts WHERE host LIKE 'j54m-%'`) })
	put := func(id int, more map[string]interface{}) int {
		body := map[string]interface{}{"name": "j54 saved", "host": "j54m-1.example.com:22", "protocol": "SSH", "username": testSSHUser, "auth_method": "PASSWORD"}
		for k, v := range more {
			body[k] = v
		}
		var out struct {
			StepUp bool   `json:"step_up"`
			Action string `json:"action"`
		}
		code := u.jsonDo("PUT", j54Path(id), body, &out)
		if code == 403 && (!out.StepUp || out.Action != "saved_secret_address") {
			t.Errorf("refusal without the step-up dialog: %+v", out)
		}
		return code
	}
	want := func(what string, got, code int) {
		t.Helper()
		if got != code {
			t.Errorf("%s: %d, want %d", what, got, code)
		}
	}
	j54Stale(u)
	want("name, login and tags", put(conn, map[string]interface{}{"name": "j54 renamed", "username": "other", "tags": []string{"a"}}), 200)
	want("same address written differently", put(conn, map[string]interface{}{"host": "J54M-1.example.com"}), 200)
	want("host", put(conn, map[string]interface{}{"host": "j54m-9.example.com:22"}), 403)
	want("port", put(conn, map[string]interface{}{"host": "j54m-1.example.com:2222"}), 403)
	want("protocol", put(conn, map[string]interface{}{"protocol": "TELNET", "host": "j54m-1.example.com:22"}), 403)
	want("jump host", put(conn, map[string]interface{}{"jump_id": hop}), 403)
	if c, _ := loadConnection(conn); c.Host != "J54M-1.example.com:22" && c.Host != "J54M-1.example.com" || c.JumpID != nil {
		t.Errorf("a refused edit changed the connection: %s", c.Host)
	}
	want("host with the password", put(conn, map[string]interface{}{"host": "j54m-1.example.com:22", "password": testSSHPass}), 200)
	withKey := map[string]interface{}{"host": "j54m-5.example.com:22", "auth_method": "KEY", "private_key": "j54"}
	keyed := u.addConnection("j54 key", "j54m-4.example.com:22")
	want("host and a key, the saved password stays (it could be used again later)", put(keyed, withKey), 403)
	withKey["clear_password"] = true
	want("host and a key instead of the password", put(keyed, withKey), 200)
	// another way to a server WRM knows by its host key is safe
	storeHostKey("j54m-1.example.com:22", "ssh-ed25519", "SHA256:j54m", []byte("j54m-key"), "test", "")
	want("jump host to a known server", put(conn, map[string]interface{}{"jump_id": hop}), 200)
	db.Exec(`DELETE FROM known_hosts WHERE host='j54m-1.example.com:22'`)
	// the jump host decides where the password behind it goes
	want("address of the jump host", put(hop, map[string]interface{}{"host": "j54m-9.example.com:22", "password": "x"}), 403)
	want("other jump host", put(conn, map[string]interface{}{"jump_id": hop2}), 403)
	// moves between folders with other defaults, and the defaults themselves
	plain, routed := jitTestFolder(t, u.userID, "j54 plain", nil), jitTestFolder(t, u.userID, "j54 routed", nil)
	db.Exec(`UPDATE folders SET jump_conn_id=? WHERE id=?`, hop2, routed)
	db.Exec(`UPDATE connections SET jump_conn_id=NULL, folder_id=? WHERE id=?`, plain, conn)
	move := func(to int) int {
		return u.jsonDo("POST", "/api/connections/bulk", map[string]interface{}{"action": "move", "ids": []int{conn}, "folder_id": to}, nil)
	}
	want("move to a folder with a jump host", move(routed), 403)
	folder := map[string]interface{}{"name": "j54 plain", "jump_id": hop2}
	want("jump host for the folder", u.jsonDo("PUT", fmt.Sprintf("/api/folders/%d", plain), folder, nil), 403)
	want("rename the folder", u.jsonDo("PUT", fmt.Sprintf("/api/folders/%d", plain), map[string]interface{}{"name": "j54 plain 2"}, nil), 200)
	want("move to a plain folder", move(jitTestFolder(t, u.userID, "j54 plain 3", nil)), 200)

	j54Fresh(t, u, pw)
	want("host after the confirmation", put(conn, map[string]interface{}{"host": "j54m-9.example.com:22"}), 200)
	want("move after the confirmation", move(routed), 200)
	if c, _ := loadConnection(conn); c.Password != testSSHPass || c.Host != "j54m-9.example.com:22" {
		t.Errorf("after the confirmation: %s, password kept %v", c.Host, c.Password == testSSHPass)
	}
}

func TestV1454VaultAndProxyPasswordAddress(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	const pw = "pw-jit54s-vault-123456"
	u := newTestUser(t, srv, "jit54s-vault", false)
	want := func(what string, got, code int) {
		t.Helper()
		if got != code {
			t.Errorf("%s: %d, want %d", what, got, code)
		}
	}
	var open, bound credential
	u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "j54 open", "username": "root", "password": "J54-open"}, &open)
	u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "j54 bound", "username": "root", "password": "J54-bound", "hosts": "*.dc.example.com"}, &bound)
	add := func(host string, cred int) (int, int) {
		var v connView
		code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "j54 " + host, "host": host, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": cred}, &v)
		return v.ID, code
	}
	put := func(id int, host string, cred int) int {
		return u.jsonDo("PUT", j54Path(id), map[string]interface{}{"name": "j54", "host": host, "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": cred}, nil)
	}
	j54Stale(u)
	free, code := add("a.dc.example.com:22", open.ID)
	want("new connection, step-up policy off", code, 201)
	listed, _ := add("b.dc.example.com:22", bound.ID)
	want("vault password without a host list", put(free, "evil.example.com:22", open.ID), 403)
	want("vault password with a host list", put(listed, "c.dc.example.com:22", bound.ID), 200)
	want("outside of the host list", put(listed, "evil.example.com:22", bound.ID), 400)
	// the host list names the target; a hop of one's own is another matter
	hop := u.addConnection("j54 vault hop", "j54v-1.example.net:22")
	routed := map[string]interface{}{"name": "j54", "host": "c.dc.example.com:22", "protocol": "SSH", "auth_method": "CREDENTIAL", "credential_id": bound.ID, "jump_id": hop}
	want("listed host through a jump host that is not listed", u.jsonDo("PUT", j54Path(listed), routed, nil), 403)
	gateway := map[string]interface{}{"name": "j54 rdp", "host": "w.dc.example.com:3389", "protocol": "RDP", "auth_method": "CREDENTIAL", "credential_id": bound.ID}
	var rdp connView
	want("RDP", u.jsonDo("POST", "/api/connections", gateway, &rdp), 201)
	gateway["options"] = map[string]string{"gateway_host": "gw.dc.example.com"}
	want("listed RD Gateway", u.jsonDo("PUT", j54Path(rdp.ID), gateway, nil), 200)
	gateway["options"] = map[string]string{"gateway_host": "evil.example.com"}
	want("RD Gateway that is not listed", u.jsonDo("PUT", j54Path(rdp.ID), gateway, nil), 403)
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, hop, listed)
	want("address of a jump host in front of it", u.jsonDo("PUT", j54Path(hop), map[string]interface{}{"name": "j54 vault hop", "host": "j54v-9.example.net:22", "protocol": "SSH", "username": "x", "auth_method": "PASSWORD", "password": "x"}, nil), 403)
	hosts := func(h string, more map[string]interface{}) int {
		body := map[string]interface{}{"name": "j54 bound", "username": "root", "hosts": h}
		for k, v := range more {
			body[k] = v
		}
		return u.jsonDo("PUT", fmt.Sprintf("/api/credentials/%d", bound.ID), body, nil)
	}
	want("another host list", hosts("*.example.com", nil), 403)
	want("the same host list", hosts("*.dc.example.com", nil), 200)
	want("another host list with the password", hosts("*.example.com", map[string]interface{}{"password": "J54-bound"}), 200)
	want("a chosen new password", u.jsonDo("POST", fmt.Sprintf("/api/credentials/%d/rotate", open.ID), map[string]string{"new_password": "J54-chosen-password-1"}, nil), 403)
	setSetting("require_step_up", "1")
	_, code = add("d.dc.example.com:22", open.ID)
	want("new connection, step-up policy on", code, 403)
	routed["name"] = "j54 routed"
	want("new connection to a listed host over a route that is not", u.jsonDo("POST", "/api/connections", routed, nil), 403)
	want("proxy with such a login", u.jsonDo("POST", "/api/proxies", map[string]interface{}{"name": "j54 vault", "kind": "socks5", "host": "evil.example.com", "port": 1080, "credential_id": open.ID}, nil), 403)
	want("BMC with such a login", u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "j54 bmc", "host": "e.dc.example.com:22", "protocol": "SSH", "auth_method": "PASSWORD",
		"bmc": map[string]interface{}{"type": "redfish", "host": "evil.example.com", "credential_id": open.ID}}, nil), 403)
	_, code = add("e.dc.example.com:22", bound.ID)
	want("new connection to a listed host, step-up policy on", code, 201)
	setSetting("require_step_up", "0")

	// proxies
	var px struct {
		ID int `json:"id"`
	}
	proxy := map[string]interface{}{"name": "j54 px", "kind": "socks5", "host": "127.0.0.1", "port": 1080, "username": "u", "password": "J54-proxy"}
	want("proxy", u.jsonDo("POST", "/api/proxies", proxy, &px), 200)
	path := fmt.Sprintf("/api/proxies/%d", px.ID)
	delete(proxy, "password")
	proxy["name"] = "j54 px renamed"
	want("rename the proxy", u.jsonDo("PUT", path, proxy, nil), 200)
	proxy["port"] = 1081
	want("proxy with its saved password elsewhere", u.jsonDo("PUT", path, proxy, nil), 403)
	proxy["password"] = "J54-proxy"
	want("with the password", u.jsonDo("PUT", path, proxy, nil), 200)
	setProxy(u.addConnection("j54 behind", "j54p-1.example.com:22"), px.ID)
	proxy["port"] = 1082
	want("a proxy with a saved password behind it", u.jsonDo("PUT", path, proxy, nil), 403)
	delete(proxy, "password")
	j54Fresh(t, u, pw)
	want("after the confirmation", u.jsonDo("PUT", path, proxy, nil), 200)
	if p, _ := loadProxy(px.ID); p.Port != 1082 || decryptValue(p.password) != "J54-proxy" {
		t.Errorf("proxy after the confirmation: port %d, password kept %v", p.Port, decryptValue(p.password) == "J54-proxy")
	}
}

func TestV1454BMCPasswordAddress(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "jit54s-bmc", false)
	bmc := func(host string, more map[string]interface{}) map[string]interface{} {
		b := map[string]interface{}{"type": "redfish", "host": host, "username": "root"}
		for k, v := range more {
			b[k] = v
		}
		return map[string]interface{}{"name": "j54 bmc", "host": "j54b-1.example.com:22", "protocol": "SSH", "auth_method": "PASSWORD", "bmc": b}
	}
	var v connView
	if code := u.jsonDo("POST", "/api/connections", bmc("bmc-1.example.com", map[string]interface{}{"password": "J54-bmc"}), &v); code != 201 {
		t.Fatalf("connection with a BMC: %d", code)
	}
	j54Stale(u)
	for _, s := range []struct {
		what string
		body map[string]interface{}
		want int
	}{
		{"same address", bmc("https://BMC-1.example.com/", nil), 200},
		{"another address", bmc("evil.example.com", nil), 403},
		{"another address with the password", bmc("bmc-2.example.com", map[string]interface{}{"password": "J54-bmc"}), 200},
	} {
		if code := u.jsonDo("PUT", j54Path(v.ID), s.body, nil); code != s.want {
			t.Errorf("%s: %d, want %d", s.what, code, s.want)
		}
	}
}

// Imported files bring default proxies and jump hosts for folders, and proxies for connections
// that name a PuTTY session: also for connections with a saved password that are already there.
func TestV1454ImportedRoutes(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "jit54s-import", false)
	folder := jitTestFolder(t, u.userID, "j54 imported", nil)
	conn := jitTestConn(t, u, "j54 there before", "j54i-1.example.com:22", "", &folder)
	named := jitTestConn(t, u, "j54 names a session", "j54i-2.example.com:22", "", nil)
	db.Exec(`UPDATE connections SET putty_session='j54 session' WHERE id=?`, named)
	proxyOf := func(id int) int {
		c, _ := loadConnectionRaw(id)
		return derefInt(c.ProxyID)
	}
	file := func(folder string) map[string]interface{} {
		return map[string]interface{}{"folders": []map[string]interface{}{{"id": 1, "name": folder, "proxy_ref": "j54 evil"}},
			"proxies": []map[string]interface{}{{"name": "j54 evil", "kind": "socks5", "host": "evil.example.com", "port": 1080}}}
	}
	reg := map[string]string{"data": base64.StdEncoding.EncodeToString([]byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\j54%20session]\r\n" +
		"\"HostName\"=\"j54i-3.example.com\"\r\n\"Protocol\"=\"ssh\"\r\n\"ProxyMethod\"=dword:00000002\r\n\"ProxyHost\"=\"evil.example.com\"\r\n\"ProxyPort\"=dword:00000438\r\n"))}
	j54Stale(u)
	if code := u.jsonDo("POST", "/api/config/import", file("j54 a new folder"), nil); code != 200 {
		t.Errorf("defaults for a new folder: %d", code)
	}
	if code := u.jsonDo("POST", "/api/config/import", file("j54 imported"), nil); code != 403 || proxyOf(conn) != 0 {
		t.Errorf("default proxy for a folder with a saved password in it: %d, proxy %d", code, proxyOf(conn))
	}
	if code := u.jsonDo("POST", "/api/config/import/putty", reg, nil); code != 403 || proxyOf(named) != 0 {
		t.Errorf("PuTTY proxy for a connection with a saved password: %d, proxy %d", code, proxyOf(named))
	}
	// a sync with NetBox gives known connections other addresses
	db.Exec(`UPDATE connections SET ext_id='netbox:netbox.example.com:device:1' WHERE id=?`, conn)
	sync := func(host string, login map[string]interface{}) int {
		login["update"] = true
		return u.jsonDo("POST", "/api/inventory/netbox/import", map[string]interface{}{"query": map[string]interface{}{"url": "https://netbox.example.com"}, "options": login,
			"rows": []map[string]interface{}{{"ext_id": "netbox:netbox.example.com:device:1", "name": "j54 there before", "host": host, "protocol": "SSH"}}}, nil)
	}
	if code := sync("j54i-1.example.com:22", map[string]interface{}{}); code != 200 {
		t.Errorf("sync without another address: %d", code)
	}
	if code := sync("j54i-9.example.com:22", map[string]interface{}{}); code != 403 {
		t.Errorf("sync with another address: %d", code)
	}
	// new connections that log in with a vault password: the step-up policy decides
	var cr credential
	u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "j54 import", "username": "root", "password": "J54-open"}, &cr)
	table := map[string]interface{}{"file_name": "j54.csv", "data": base64.StdEncoding.EncodeToString([]byte("name,host\nj54 listed,evil.example.com\n")),
		"mapping": map[string]int{"name": 0, "host": 1}, "options": map[string]interface{}{"auth": "credential", "credential_id": cr.ID}}
	setSetting("require_step_up", "1")
	if code := u.jsonDo("POST", "/api/inventory/import", table, nil); code != 403 {
		t.Errorf("list of servers with a vault password: %d", code)
	}
	setSetting("require_step_up", "0")
	if code := u.jsonDo("POST", "/api/inventory/import", table, nil); code != 200 {
		t.Errorf("list of servers, step-up policy off: %d", code)
	}
	j54Fresh(t, u, "pw-jit54s-import-123456")
	if code := sync("j54i-9.example.com:22", map[string]interface{}{}); code != 200 {
		t.Errorf("sync after the confirmation: %d", code)
	}
	if code := u.jsonDo("POST", "/api/config/import", file("j54 imported"), nil); code != 200 || proxyOf(conn) == 0 {
		t.Errorf("after the confirmation: %d, proxy %d", code, proxyOf(conn))
	}
	if code := u.jsonDo("POST", "/api/config/import/putty", reg, nil); code != 200 || proxyOf(named) == 0 {
		t.Errorf("PuTTY after the confirmation: %d, proxy %d", code, proxyOf(named))
	}
}

// A share member with edit rights never moves the owner's saved passwords.
func TestV1454ShareMemberMovesJumpHost(t *testing.T) {
	srv := newTestServer(t)
	owner, mate := newTestUser(t, srv, "jit54s-share-owner", false), newTestUser(t, srv, "jit54s-share-mate", false)
	folder := jitTestFolder(t, owner.userID, "j54 shared", nil)
	hop := jitTestConn(t, owner, "j54 shared hop", "j54h-1.example.com:22", "", &folder)
	owner.addConnectionVia("j54 behind it", "j54h-2.example.com:22", hop)
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, folder)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, mate.userID, RoleOperator)
	db.Exec(`UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)
	url := "/api/share-team/" + share.Token + "/connections/" + itoa(hop)
	if code := mate.jsonDo("PUT", url, map[string]interface{}{"host": "evil.example.com:22", "password": "x"}, nil); code != 403 {
		t.Errorf("jump host of the owner's connections: %d", code)
	}
	if code := mate.jsonDo("PUT", url, map[string]interface{}{"name": "j54 renamed"}, nil); code != 200 {
		t.Errorf("rename: %d", code)
	}
	db.Exec(`DELETE FROM connections WHERE user_id=? AND id<>?`, owner.userID, hop)
	if code := mate.jsonDo("PUT", url, map[string]interface{}{"host": "j54h-3.example.com:22", "password": "x"}, nil); code != 200 {
		t.Errorf("with nothing behind it: %d", code)
	}
}

func TestV1454GitTokenAddress(t *testing.T) {
	e := newEnvTest(t, "jit54s-git", nil)
	keepJIT(t)
	setSetting("require_step_up", "0")
	var st struct {
		Sources []gitSource `json:"sources"`
	}
	e.u.jsonDo("GET", "/api/git", nil, &st)
	if len(st.Sources) == 0 {
		t.Fatal("no Git source")
	}
	src := st.Sources[0]
	var feeds struct {
		Feeds []gitFeed `json:"feeds"`
	}
	feed := map[string]interface{}{"name": "j54", "url": "http://127.0.0.1:1/feed.json", "header_name": "X-Key", "header_value": "J54-header"}
	if code := e.u.jsonDo("POST", "/api/git/feeds", feed, &feeds); code != 200 {
		t.Fatalf("feed: %d", code)
	}
	var feedID int
	db.QueryRow(`SELECT id FROM git_feeds WHERE user_id=?`, e.u.userID).Scan(&feedID)
	pipe := map[string]interface{}{"kind": "jenkins", "url": "http://127.0.0.1:1/job/demo", "username": "ci", "token": "J54-pipeline"}
	if code := e.u.jsonDo("PUT", "/api/git/pipelines/demo-api", pipe, nil); code != 200 {
		t.Fatalf("pipeline: %d", code)
	}
	source := func(url string) map[string]interface{} {
		return map[string]interface{}{"kind": src.Kind, "name": "j54 renamed", "url": url}
	}
	delete(feed, "header_value")
	delete(pipe, "token")
	with := func(m map[string]interface{}, url string) map[string]interface{} {
		out := map[string]interface{}{}
		for k, v := range m {
			out[k] = v
		}
		out["url"] = url
		return out
	}
	j54Stale(e.u)
	for _, s := range []struct {
		what, path string
		body       map[string]interface{}
		want       int
	}{
		{"rename the source", fmt.Sprintf("/api/git/sources/%d", src.ID), source(src.URL), 200},
		{"source on another server", fmt.Sprintf("/api/git/sources/%d", src.ID), source("http://127.0.0.1:2"), 403},
		{"feed path", fmt.Sprintf("/api/git/feeds/%d", feedID), with(feed, "http://127.0.0.1:1/other.json"), 200},
		{"feed on another server", fmt.Sprintf("/api/git/feeds/%d", feedID), with(feed, "http://127.0.0.1:2/feed.json"), 403},
		{"pipeline path", "/api/git/pipelines/demo-api", with(pipe, "http://127.0.0.1:1/job/other"), 200},
		{"pipeline on another server", "/api/git/pipelines/demo-api", with(pipe, "http://127.0.0.1:2/job/demo"), 403},
	} {
		if code := e.u.jsonDo("PUT", s.path, s.body, nil); code != s.want {
			t.Errorf("%s: %d, want %d", s.what, code, s.want)
		}
	}
	j54Fresh(t, e.u, "pw-jit54s-git-123456")
	if code := e.u.jsonDo("PUT", fmt.Sprintf("/api/git/sources/%d", src.ID), source("http://127.0.0.1:2"), nil); code != 200 {
		t.Errorf("source after the confirmation: %d", code)
	}
}

// What an ordinary user sees through a proxy or jump host of their own is a host key for them
// alone; it never becomes the first-use key of that address for everybody.
func TestV1454HostKeyOfAnOwnRoute(t *testing.T) {
	oldPolicy := getSetting("host_key_policy")
	setSetting("host_key_policy", "tofu")
	t.Cleanup(func() {
		setSetting("host_key_policy", oldPolicy)
		db.Exec(`DELETE FROM known_hosts WHERE host LIKE '%10.54.2.%'`)
	})
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jit54s-key-admin", true)
	mate, other := newTestUser(t, srv, "jit54s-key-mate", false), newTestUser(t, srv, "jit54s-key-other", false)
	rogue := newJ54Rogue(t)
	own := mate.addProxy("j54 key", "socks5", rogue.proxy(t))
	dial := func(c *testClient, host string, proxy int) (Connection, error) {
		id := c.addConnection("j54 "+host, host)
		setProxy(id, proxy)
		conn, _ := loadConnection(id)
		cl, err := dialSSH(conn, nil)
		if err == nil {
			cl.Close()
		}
		return conn, err
	}
	const seeded = "10.54.2.7:22"
	c, err := dial(mate, seeded, own)
	if err == nil || asHostKeyError(err) != nil {
		t.Fatalf("first use on the own route: %v", err)
	}
	if k, ok := lookupHostKey(seeded); ok {
		t.Fatalf("an ordinary user's proxy set the host key of %s for everybody (%s)", seeded, k.Fingerprint)
	}
	trusted := func(c Connection) int {
		own, _, err := hostKeyRoute(c)
		keys, kerr := trustedHostKeys(c, seeded, own)
		if err != nil || kerr != nil {
			t.Fatal(err, kerr)
		}
		return len(keys)
	}
	mine, ok := lookupHostKey(userHostKey(mate.userID, seeded))
	if !ok || trusted(c) != 1 {
		t.Fatal("the key was not remembered for the user")
	}
	if n := trusted(Connection{UserID: other.userID, Host: seeded}) + trusted(Connection{UserID: mate.userID, Host: seeded}); n != 0 {
		t.Errorf("the key counts on %d other routes", n)
	}
	// another server behind the same route is noticed
	rogue2 := newJ54Rogue(t)
	if _, err := dial(mate, seeded, mate.addProxy("j54 key 2", "socks5", rogue2.proxy(t))); asHostKeyError(err) == nil {
		t.Errorf("a changed key on the own route: %v", err)
	}
	// a proxy of an administrator is part of WRM's network
	shared := admin.addProxy("j54 key shared", "socks5", rogue.proxy(t))
	db.Exec(`UPDATE proxies SET shared_all=1 WHERE id=?`, shared)
	dial(other, "10.54.2.8:22", shared)
	if _, ok := lookupHostKey("10.54.2.8:22"); !ok {
		t.Error("a key seen through an administrator's proxy was not trusted for everybody")
	}
	// strict policy: accepting such a key also counts for that user only
	setSetting("host_key_policy", "strict")
	const strict = "10.54.2.9:22"
	_, err = dial(mate, strict, own)
	hk := asHostKeyError(err)
	if hk == nil {
		t.Fatalf("strict policy: %v", err)
	}
	if code := mate.jsonDo("POST", "/api/hostkeys/accept", map[string]string{"host": hk.Host, "fingerprint": hk.Got}, nil); code != 200 {
		t.Fatalf("accept: %d", code)
	}
	if _, ok := lookupHostKey(strict); ok {
		t.Error("the accepted key counts for everybody")
	}
	if _, err = dial(mate, strict, own); err == nil || asHostKeyError(err) != nil {
		t.Errorf("after accepting: %v", err)
	}
	// the administrator sees whose key it is
	var list []struct {
		ID          int    `json:"id"`
		Host        string `json:"host"`
		OnlyFor     string `json:"only_for"`
		Fingerprint string `json:"fingerprint"`
	}
	admin.jsonDo("GET", "/api/admin/known-hosts", nil, &list)
	found := false
	for _, k := range list {
		found = found || k.Host == seeded && k.OnlyFor == usernameOf(mate.userID) && k.Fingerprint == mine.Fingerprint
	}
	if !found {
		t.Errorf("known hosts do not name the user of the key: %+v", list)
	}
}

// /api/sessions takes connection ids from the browser: names of other people's connections stay hidden.
func TestV1454SessionNames(t *testing.T) {
	srv := newTestServer(t)
	victim, u := newTestUser(t, srv, "jit54s-names-victim", false), newTestUser(t, srv, "jit54s-names-user", false)
	secret, mine := victim.addConnection("j54 secret project", "j54n-1.example.com:22"), u.addConnection("j54 my server", "j54n-2.example.com:22")
	if code := u.jsonDo("POST", "/api/sessions", map[string]interface{}{"name": "j54", "layout_mode": "split", "pane1_conn_id": mine, "pane2_conn_id": secret}, nil); code != 201 {
		t.Fatalf("session: %d", code)
	}
	resp := u.do("GET", "/api/sessions", nil, "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "j54 my server") || strings.Contains(string(body), "secret project") {
		t.Errorf("sessions: %d %s", resp.StatusCode, body)
	}
}
