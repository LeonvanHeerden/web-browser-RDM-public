package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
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
	mine, ok := lookupHostKey(userHostKey(mate.userID, seeded))
	if !ok || len(trustedHostKeys(c, seeded)) != 1 {
		t.Fatal("the key was not remembered for the user")
	}
	if n := len(trustedHostKeys(Connection{UserID: other.userID, Host: seeded}, seeded)) + len(trustedHostKeys(Connection{UserID: mate.userID, Host: seeded}, seeded)); n != 0 {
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
