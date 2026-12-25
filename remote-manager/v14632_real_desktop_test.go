package main

import (
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Faults that only showed up against real servers (xrdp, TigerVNC, guacd, OpenSSH).

// guacd is told that the desktop ends. It notices a closed connection only when it next draws
// something, or after 15 seconds, and stays signed in to the server until then.
func TestV14632DesktopEndsInGuacdAtOnce(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-desk", true)
	g := startFakeGuacd(t, false)
	setSetting("guacd_address", g.addr)
	defer setSetting("guacd_address", "127.0.0.1:4822")
	var c Connection
	if code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "demo-vnc", "protocol": "VNC", "host": "192.0.2.10:5900",
		"auth_method": "PASSWORD", "password": "demo"}, &c); code != 201 {
		t.Fatalf("connection: %d", code)
	}
	ended := func() int {
		g.mu.Lock()
		defer g.mu.Unlock()
		n := 0
		for _, r := range g.received {
			if r == "disconnect" {
				n++
			}
		}
		return n
	}
	for i := 1; i <= 2; i++ {
		d := u.openDesktop(c.ID)
		waitUntil(t, "desktop open", func() bool { return strings.Contains(d.text(), "4.sync,4.1000;") })
		if i == 1 {
			d.ws.UnderlyingConn().Close() // the browser is gone without a word: a closed or reloaded page
		} else {
			killTerminals(func(s *termSession) bool { return s.UserID == u.userID }, "ended by a test")
		}
		waitUntil(t, "disconnect in guacd", func() bool { return ended() == i })
	}
	// A wrong password must be tried once only: a VNC server blocks the address after a few.
	g.mu.Lock()
	defer g.mu.Unlock()
	if v, ok := g.params["autoretry"]; ok {
		t.Errorf("autoretry=%s", v)
	}
}

func TestV14632VNCClipboardEncoding(t *testing.T) {
	c := Connection{Protocol: "VNC"}
	for want, opts := range map[string]map[string]string{"UTF-8": {}, "ISO8859-1": {"clipboard_encoding": "ISO8859-1"}} {
		p := guacParams(c, opts, "192.0.2.10", 5900, "")
		if _, retry := p["autoretry"]; p["clipboard-encoding"] != want || retry {
			t.Errorf("%v: %v", opts, p)
		}
	}
	if !slices.Contains(desktopOptionSpec["VNC"]["clipboard_encoding"], "ISO8859-1") {
		t.Error("the option is not accepted")
	}
}

// Linux takes at most 128 KiB in one argument, and sshd gives the command to the shell as one.
func TestV14632LongRemoteScript(t *testing.T) {
	h := startFakeHost(t, testSSHUser, testSSHPass)
	cl, err := dialSSH(Connection{Protocol: "SSH", Host: h.addr, Username: testSSHUser, AuthMethod: "PASSWORD", Password: testSSHPass}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	script := strings.Repeat("true 'čćšđž; it'\\''s'\n", 8000) + "echo begin; cat; echo end"
	for _, stdin := range []string{"", "line 1\nčć line 2\n"} {
		out, err := runRemoteScript(cl, script, stdin, time.Minute)
		if err != nil || out != "begin\n"+stdin+"end\n" {
			t.Errorf("stdin %q: %q %v", stdin, truncateStr(out, 200), err)
		}
		if _, err := runRemoteScript(cl, script+"\nexit 3", stdin, time.Minute); err == nil {
			t.Error("the exit code of a long script is lost")
		}
	}
	// a script that arrives cut off does not run at all
	mark := h.home + "/ran"
	arg, input := fitRemoteScript("touch "+shellQuote(mark)+"\n"+script, "")
	s, err := cl.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Stdin = strings.NewReader(input[:len(input)/2/20*20])
	if err := s.Run("sh -c " + shellQuote(arg)); err == nil || fileExists(mark) {
		t.Errorf("half a script ran: %v", err)
	}
}

// cutProxy passes TCP connections on until cut closes them; the next ones work again.
type cutProxy struct {
	addr  string
	mu    sync.Mutex
	conns []net.Conn
}

func newCutProxy(t *testing.T, target string) *cutProxy {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	p := &cutProxy{addr: ln.Addr().String()}
	// an earlier test server may have had this port, with another host key (see startTestSSHServer)
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(p.addr))
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", target)
			if err != nil {
				a.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, a, b)
			p.mu.Unlock()
			go func() { io.Copy(a, b); a.Close() }()
			go func() { io.Copy(b, a); b.Close() }()
		}
	}()
	return p
}

func (p *cutProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = nil
}

// A connection that is cut in the middle of an update: WRM signs in again and puts the files back.
func TestV14632DeployConnectionCut(t *testing.T) {
	e := newDeployEnv(t, "v14632-cut")
	writeFile(t, e.dir+"/run.py", runV19)
	writeFile(t, e.dir+"/lib/util.py", utilV1)
	p := newCutProxy(t, e.h.addr)
	if _, err := db.Exec(`UPDATE connections SET host=? WHERE id=?`, p.addr, e.conn); err != nil {
		t.Fatal(err)
	}
	in := e.check(t)
	checking := e.h.home + "/checking"
	go func() {
		for i := 0; i < 1000 && !fileExists(checking); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		p.cut()
	}()
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}},
		"checks": map[string]string{"demo-api": "touch " + shellQuote(checking) + "; sleep 2"}})
	if code != 200 || v.Items[0].State != "rolled_back" || readFile(t, e.dir+"/run.py") != runV19 {
		t.Fatalf("cut: %d %+v", code, v.Items[0])
	}
	if left, _ := os.ReadDir(e.dir + "/.deploy-bak"); len(left) != 0 {
		t.Errorf("the backup of the cut update stayed: %v", left)
	}
	if v, _ = e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}}); v.State != "done" || readFile(t, e.dir+"/run.py") != runV110 {
		t.Fatalf("the next update: %+v", v.Items[0])
	}
}

// A file name may begin with a dash: no command may take it for an option.
func TestV14632DeployNameWithDash(t *testing.T) {
	e := newDeployEnv(t, "v14632-dash")
	e.g.mu.Lock()
	for tag, content := range map[string]string{"v1.9": "echo 1\n", "v1.10": "echo 2\n"} {
		e.g.tags[tag].files["linux/-dash.sh"], e.g.blobs[blobSHA(content)] = content, content
	}
	e.g.mu.Unlock()
	writeFile(t, e.dir+"/run.py", runV19)
	writeFile(t, e.dir+"/lib/util.py", utilV1)
	writeFile(t, e.dir+"/-dash.sh", "echo 1\n")
	in := e.check(t)
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if code != 200 || v.State != "done" || readFile(t, e.dir+"/-dash.sh") != "echo 2\n" {
		t.Fatalf("update: %d %+v", code, v.Items[0])
	}
}

// The status monitor does not connect to a VNC server: a few connections without a sign-in, and
// the server refuses the address, so that a desktop would not open any more.
func TestV14632StatusLeavesVNCAlone(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var seen atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			seen.Add(1)
			c.Close()
		}
	}()
	u := newTestUser(t, newTestServer(t), "v14632-status", false)
	id := u.addConnection("demo-vnc", ln.Addr().String())
	db.Exec(`UPDATE connections SET protocol='VNC' WHERE id=?`, id)
	db.Exec(`DELETE FROM connections WHERE host=? AND id<>?`, ln.Addr().String(), id) // of an earlier test that had this port
	statusMon.round()
	if n := seen.Load(); n != 0 {
		t.Fatalf("%d connections to the VNC server", n)
	}
	db.Exec(`UPDATE connections SET options=? WHERE id=?`, `{"clipboard":"false","status_check":"true"}`, id)
	statusMon.round()
	if n := seen.Swap(0); n != 1 {
		t.Fatalf("with the option: %d connections to the VNC server", n)
	}
	db.Exec(`UPDATE connections SET options='{"status_check":"false"}' WHERE id=?`, id)
	statusMon.round()
	var st map[string]hostStatus
	if u.jsonDo("POST", "/api/status/check", map[string]interface{}{"ids": []int{id}}, &st); seen.Load() != 1 {
		t.Fatalf("check now: %d connections, %v", seen.Load(), st)
	}
}
