package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// The connection that file work keeps open is not used any more once the way to the server
// changed: another jump host or proxy, or another address of one of them.
func TestV14632FileWorkFollowsTheRoute(t *testing.T) {
	addr := startTestSSHServer(t)
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-route", false)
	target := u.addConnection("route-target", addr)
	bastion := u.addConnection("route-bastion", addr)
	socks, other := startTestProxy(t, "socks5", "", ""), startTestProxy(t, "socks5", "", "")
	proxyID := u.addProxy("route-proxy", "socks5", socks)

	var last *pooledSFTP
	open := func(what string, wantNew bool) {
		t.Helper()
		c, err := loadConnection(target)
		if err != nil {
			t.Fatal(err)
		}
		p, err := acquireSFTP(c)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		releaseSFTP(p, nil)
		if (p != last) != wantNew {
			t.Errorf("%s: new connection %v, want %v", what, p != last, wantNew)
		}
		last = p
	}
	open("first", true)
	open("again", false)
	set := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	set(`UPDATE connections SET proxy_id=? WHERE id=?`, proxyID, target)
	open("a proxy", true)
	if len(socks.seen()) != 1 {
		t.Errorf("not over the proxy: %v", socks.seen())
	}
	open("the same proxy", false)
	_, port, _ := net.SplitHostPort(other.addr)
	set(`UPDATE proxies SET port=? WHERE id=?`, port, proxyID)
	open("the proxy moved", true)
	if len(other.seen()) != 1 {
		t.Errorf("not over the new address of the proxy: %v", other.seen())
	}
	set(`UPDATE connections SET proxy_id=NULL, jump_conn_id=? WHERE id=?`, bastion, target)
	n := directTCPIPCount.Load()
	open("a jump host", true)
	if directTCPIPCount.Load() == n {
		t.Error("not over the jump host")
	}
	open("the same jump host", false)
	set(`UPDATE connections SET proxy_id=? WHERE id=?`, proxyID, bastion)
	open("a proxy before the jump host", true)
	set(`UPDATE connections SET host=? WHERE id=?`, startTestSSHServer(t), bastion)
	open("the jump host moved", true)
	set(`UPDATE connections SET jump_conn_id=? WHERE id=?`, 1<<30, target)
	c, err := loadConnection(target)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := acquireSFTP(c); err == nil {
		releaseSFTP(p, nil)
		t.Error("file work goes on although the jump host is gone")
	} else if !strings.Contains(err.Error(), "jump host") {
		t.Errorf("the error does not say why: %v", err)
	}
}

// Tunnels of a connection, and the copy of a connection, are stored as a whole or not at all.
func TestV14632TunnelsAndCopiesAsAWhole(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-whole", false)
	id := u.addConnection("whole", "h.example.com")
	path := "/api/connections/" + strconv.Itoa(id)
	tun := func(name string, port int) map[string]interface{} {
		return map[string]interface{}{"name": name, "kind": "local", "bind_host": "127.0.0.1", "bind_port": port, "target_host": "127.0.0.1", "target_port": 80, "start_mode": "manual"}
	}
	var defs []tunnelDef
	if code := u.jsonDo("PUT", path+"/tunnels", []interface{}{tun("one", 0), tun("two", 0)}, &defs); code != 200 || len(defs) != 2 {
		t.Fatalf("%d %v", code, defs)
	}
	for _, q := range []string{
		`INSERT INTO snippets (user_id, name, command, description, grp, scope, scope_id, auto_run, shared, sort, created_at, updated_at) VALUES (?,'s','ls','','','connection',?,0,1,3,'','')`,
		`INSERT INTO bookmarks (user_id, name, path, scope, scope_id, start_dir, sort) VALUES (?,'b','/srv','connection',?,1,4)`,
		`INSERT INTO visual_labels (user_id, kind, ref_id, color, icon) VALUES (?,'connection',?,'#112233','linux')`,
	} {
		if _, err := db.Exec(q, u.userID, id); err != nil {
			t.Fatal(err)
		}
	}
	names := func() string {
		var list []string
		for _, d := range loadTunnelDefs("conn_id=?", id) {
			list = append(list, d.Name)
		}
		return strings.Join(list, ",")
	}
	broken := func(when string, f func()) {
		t.Helper()
		if _, err := db.Exec(`CREATE TRIGGER f632_whole ` + when + ` BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
			t.Skip("needs SQLite: ", err)
		}
		defer db.Exec(`DROP TRIGGER f632_whole`)
		f()
	}
	first := tun("one renamed", 0)
	first["id"] = defs[0].ID
	for _, when := range []string{
		"BEFORE INSERT ON connection_tunnels WHEN NEW.name='three'",
		"BEFORE UPDATE ON connection_tunnels",
		"BEFORE DELETE ON connection_tunnels",
	} {
		broken(when, func() {
			if code := u.jsonDo("PUT", path+"/tunnels", []interface{}{first, tun("three", 0)}, nil); code != 503 {
				t.Errorf("%s: %d", when, code)
			}
		})
		if got := names(); got != "one,two" {
			t.Errorf("%s: %s is stored", when, got)
		}
	}
	copies := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM connections WHERE user_id=? AND name LIKE '%(copy)'`, u.userID).Scan(&n)
		return n
	}
	for _, table := range []string{"connection_tunnels", "visual_labels", "snippets", "bookmarks"} {
		broken("BEFORE INSERT ON "+table, func() {
			if code := u.jsonDo("POST", path+"/duplicate", nil, nil); code != 503 {
				t.Errorf("%s: %d", table, code)
			}
		})
		if copies() != 0 {
			t.Fatalf("%s: a part of a connection was stored", table)
		}
	}
}

func TestV14632CopyOfAConnection(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-copy", false)
	stranger := newTestUser(t, srv, "v14632-copy2", false)
	id := u.addConnection("orig", "h.example.com")
	path := "/api/connections/" + strconv.Itoa(id)
	if code := u.jsonDo("PUT", path+"/tunnels", []map[string]interface{}{{"name": "tun", "kind": "dynamic", "bind_host": "127.0.0.1", "start_mode": "connect"}}, nil); code != 200 {
		t.Fatal(code)
	}
	for _, q := range []string{
		`INSERT INTO snippets (user_id, name, command, description, grp, scope, scope_id, auto_run, shared, sort, created_at, updated_at) VALUES (?,'s','ls','','','connection',?,0,1,3,'','')`,
		`INSERT INTO bookmarks (user_id, name, path, scope, scope_id, start_dir, sort) VALUES (?,'b','/srv','connection',?,1,4)`,
		`INSERT INTO visual_labels (user_id, kind, ref_id, color, icon) VALUES (?,'connection',?,'#112233','linux')`,
	} {
		if _, err := db.Exec(q, u.userID, id); err != nil {
			t.Fatal(err)
		}
	}
	var v connView
	if code := u.jsonDo("POST", path+"/duplicate", nil, &v); code != 200 || v.ID == id || v.Name != "orig (copy)" {
		t.Fatalf("%d %+v", code, v)
	}
	if d := loadTunnelDefs("conn_id=?", v.ID); len(d) != 1 || d[0].Name != "tun" || d[0].StartMode != "manual" || d[0].UserID != u.userID {
		t.Errorf("tunnels %+v", d)
	}
	if s := loadSnippets("scope='connection' AND scope_id=?", v.ID); len(s) != 1 || s[0].Command != "ls" || s[0].Sort != 3 || s[0].Shared {
		t.Errorf("snippets %+v", s)
	}
	if b := loadBookmarks("scope='connection' AND scope_id=?", v.ID); len(b) != 1 || b[0].Path != "/srv" || !b[0].StartDir {
		t.Errorf("bookmarks %+v", b)
	}
	if l := loadVisualLabel("connection", v.ID); l == nil || l.Color != "#112233" || l.Icon != "linux" {
		t.Errorf("label %+v", l)
	}
	if code := stranger.jsonDo("POST", path+"/duplicate", nil, nil); code != 404 && code != 403 {
		t.Errorf("a stranger copies the connection: %d", code)
	}
}

// noShellServer takes the login and refuses every shell.
func noShellServer(t *testing.T) string {
	cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(ln.Addr().String()))
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, creqs, err := nch.Accept()
					if err != nil {
						return
					}
					go func() {
						defer ch.Close()
						for r := range creqs {
							r.Reply(r.Type == "pty-req", nil)
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// A terminal whose shell does not start leaves nothing behind.
func TestV14632TerminalWithoutShell(t *testing.T) {
	addr := noShellServer(t)
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-noshell", false)
	id := u.addConnection("noshell", addr)
	left := func() int {
		buf := make([]byte, 4<<20)
		return strings.Count(string(buf[:runtime.Stack(buf, true)]), "created by webremotemanager.sshHandler")
	}
	before := left()
	for i := 0; i < 5; i++ {
		tc := u.openTerminal(id)
		tc.waitFor("Shell error")
		<-tc.closed
	}
	for end := time.Now().Add(10 * time.Second); left() > before; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d goroutines of terminals that never started are left", left()-before)
		}
	}
}

// brokenListener fails to accept with the errors it is given, then hands out a connection.
type brokenListener struct {
	net.Listener
	mu   sync.Mutex
	errs []error
}

func (b *brokenListener) Accept() (net.Conn, error) {
	b.mu.Lock()
	if len(b.errs) > 0 {
		err := b.errs[0]
		b.errs = b.errs[1:]
		b.mu.Unlock()
		return nil, &net.OpError{Op: "accept", Err: err}
	}
	b.mu.Unlock()
	return b.Listener.Accept()
}

// A tunnel that cannot accept connections any more does not go on as "up"; one that could not for
// a moment works again.
func TestV14632TunnelThatStoppedListening(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-listen", false)
	run := func(errs ...error) (*tunnelRun, net.Listener) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		tr := &tunnelRun{key: "t-14632-" + randomToken(4), def: tunnelDef{Kind: "dynamic", StartMode: "manual"}, ownerID: u.userID, startedByID: u.userID,
			state: "up", stopCh: make(chan struct{}), lost: make(chan *ssh.Client), ln: ln, startedAt: time.Now()}
		tunnelMgr.mu.Lock()
		tunnelMgr.runs[tr.key] = tr
		tunnelMgr.mu.Unlock()
		t.Cleanup(func() { tr.close("test"); tunnelMgr.remove(tr) })
		go tr.acceptLoop(&brokenListener{Listener: ln, errs: errs})
		return tr, ln
	}
	tr, ln := run(syscall.EMFILE, syscall.EMFILE, syscall.ECONNABORTED)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	waitUntil(t, "the connection after the errors", func() bool { return tr.total.Load() == 1 })
	if tunnelMgr.get(tr.key) != tr {
		t.Error("a moment without free files ended the tunnel")
	}
	after := lastAuditID()
	tr, ln = run(errors.New("the network is gone"))
	waitUntil(t, "the end of the tunnel", func() bool { return tunnelMgr.get(tr.key) == nil })
	waitUntil(t, "the audit entry", func() bool {
		var d string
		db.QueryRow(`SELECT details FROM audit_log WHERE action='tunnel.stop' AND id>? ORDER BY id DESC`, after).Scan(&d)
		return strings.Contains(d, "the network is gone")
	})
	if c, err := net.Dial("tcp", ln.Addr().String()); err == nil {
		c.Close()
		t.Error("the port is still open")
	}
}

// cutter is a server address whose connections can be cut.
type cutter struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
	total atomic.Int64
}

func newCutter(t *testing.T, to string) *cutter {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	x := &cutter{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			x.total.Add(1)
			out, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				continue
			}
			x.mu.Lock()
			x.conns = append(x.conns, c, out)
			x.mu.Unlock()
			go io.Copy(c, out)
			go io.Copy(out, c)
		}
	}()
	return x
}

func (x *cutter) cut() {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, c := range x.conns {
		c.Close()
	}
	x.conns = nil
}

// A tunnel notices at once that its SSH connection ended, and does not ask a server that ends
// every connection again and again.
func TestV14632TunnelLosesItsConnection(t *testing.T) {
	x := newCutter(t, startTestSSHServer(t))
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(x.ln.Addr().String()))
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-lost", false)
	id := u.addConnection("lost", x.ln.Addr().String())
	c, err := loadConnection(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"dynamic", "remote"} {
		key := "t-14632-lost-" + kind
		def := tunnelDef{ConnID: id, UserID: u.userID, Name: kind, Kind: kind, BindHost: "127.0.0.1", TargetHost: "127.0.0.1", TargetPort: 9, StartMode: "manual"}
		tr, err := tunnelMgr.start(key, def, c, u.userID, "manual", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tunnelMgr.stop(key, 0, "test") })
		state := func(want string) func() bool { return func() bool { return tr.view().State == want } }
		// The connection has worked for a while.
		tr.mu.Lock()
		tr.adopted = time.Now().Add(-time.Minute)
		tr.mu.Unlock()
		n := x.total.Load()
		x.cut()
		waitUntil(t, kind+": a new connection", func() bool { return x.total.Load() > n && state("up")() })
		// It ends again right after the login: WRM shows it and waits.
		n = x.total.Load()
		x.cut()
		waitUntil(t, kind+": the loss is shown", state("reconnecting"))
		time.Sleep(time.Second)
		if got := x.total.Load() - n; got != 0 {
			t.Errorf("%s: %d new connections at once", kind, got)
		}
	}
}
