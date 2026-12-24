package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The card of a write names the file that is written, not only the link that leads to it.
func TestV14632WriteThroughALinkNamesTheFile(t *testing.T) {
	e := newAIEnv(t, nil)
	s := e.start("ask", nil)
	dir := t.TempDir()
	real, link := filepath.Join(dir, "sudoers.txt"), filepath.Join(dir, "motd")
	if err := os.WriteFile(real, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	done := make(chan aiToolResult, 1)
	input, _ := json.Marshal(map[string]string{"path": link, "content": "two\n", "reason": "test"})
	go func() {
		done <- s.CallTool(context.Background(), aiToolCall{ID: "c1", Name: "write_file", Input: input})
	}()
	a := waitPendingApproval(t, s)
	if !strings.Contains(a.Path, link) || !strings.Contains(a.Path, real) || !strings.Contains(a.Diff, real) {
		t.Errorf("path %q, diff:\n%s", a.Path, a.Diff)
	}
	if err := s.Resolve(a.ID, e.user.userID, true, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.IsError {
		t.Errorf("write: %s", res.Content)
	}
	if b, _ := os.ReadFile(real); string(b) != "two\n" {
		t.Errorf("content %q", b)
	}
}

func TestV14632StorageSecretsAreHidden(t *testing.T) {
	u, stub, _ := storageTestEnv(t, "f632-storage", func(b map[string]interface{}) {
		b["allow_write"], b["allow_delete"], b["allow_upload"] = true, true, true
	})
	stub.put("team-a/app.conf", []byte("name=demo\npassword=hunter2x-demo\n"))
	g := &mcpGrant{ID: 1, UserID: u.userID, Mode: aiModeAuto, Auto: storageAuto("*"), Scopes: []string{"storage_read", "storage_write"}}
	out, err := mcpStorageRead(g, map[string]interface{}{"storage": "hetzner", "key": "app.conf"})
	if err != nil {
		t.Fatal(err)
	}
	text := fmt.Sprint(out["content"])
	if strings.Contains(text, "hunter2x") || !strings.Contains(text, aiRedacted) || !strings.Contains(text, "name=demo") || out["note"] == nil {
		t.Errorf("read: %v", out)
	}
	if _, err := mcpStorageWrite(g, map[string]interface{}{"storage": "hetzner", "key": "app.conf", "content": text}); !errors.Is(err, errWritesRedacted) {
		t.Errorf("the mark was written over the secret: %v", err)
	}
	t.Setenv("WRM_AI_REDACT_OUTPUT", "0")
	if out, err = mcpStorageRead(g, map[string]interface{}{"storage": "hetzner", "key": "app.conf"}); err != nil || !strings.Contains(fmt.Sprint(out["content"]), "hunter2x-demo") {
		t.Errorf("with the setting off: %v %v", out, err)
	}
}

// Stop on a Windows server reaches the server, which would go on with the command otherwise.
func TestV14632StopReachesWindows(t *testing.T) {
	winrmTestNoAuth = true
	defer func() { winrmTestNoAuth = false }()
	var mu sync.Mutex
	var seen []string
	receiving := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s := string(b)
		answer := ""
		note := func(what string) {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, what)
		}
		switch {
		case strings.Contains(s, "transfer/Create<"):
			answer = `<rsp:Shell><rsp:ShellId>S1</rsp:ShellId></rsp:Shell>`
		case strings.Contains(s, "shell/Command<"):
			answer = `<rsp:CommandResponse><rsp:CommandId>C7</rsp:CommandId></rsp:CommandResponse>`
		case strings.Contains(s, "shell/Receive<"):
			receiving <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Second):
			}
			return
		case strings.Contains(s, "shell/Signal<"):
			if strings.Contains(s, "signal/terminate") && strings.Contains(s, `CommandId="C7"`) && strings.Contains(s, "S1") {
				note("terminate")
			}
		case strings.Contains(s, "transfer/Delete<"):
			note("delete")
		}
		io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Body>`+answer+`</s:Body></s:Envelope>`)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, err := winrmRunPS(ctx, fakeWinrmTarget(port, false), "Start-Sleep 600", time.Minute)
		done <- err
	}()
	select {
	case <-receiving:
	case err := <-done:
		t.Fatalf("ended early: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not start")
	}
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err == nil || time.Since(start) > 3*time.Second {
			t.Errorf("stop answered after %s: %v", time.Since(start), err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Stop waits for the server")
	}
	aiWaitUntil(t, "the server to be told", 10*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(seen, ",") == "terminate,delete"
	})
}

// Calls that start together share one login, and a dropped connection leads to one new login.
func TestV14632CallsShareOneLogin(t *testing.T) {
	e := newAIEnv(t, nil)
	s := e.start("ask", nil)
	together := func() (clients map[interface{}]bool) {
		clients = map[interface{}]bool{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 12 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cl, err := s.sshClient()
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				defer mu.Unlock()
				clients[cl] = true
			}()
		}
		wg.Wait()
		return clients
	}
	if got := together(); len(got) != 1 {
		t.Errorf("%d logins at the start", len(got))
	}
	cl, err := s.sshClient()
	if err != nil {
		t.Fatal(err)
	}
	cl.Close()
	got := together()
	if len(got) != 1 || got[cl] {
		t.Errorf("%d logins after the connection dropped (the old one again: %v)", len(got), got[cl])
	}
}

func TestV14632AddonSheetInTheApproval(t *testing.T) {
	e := newAIEnv(t, nil)
	code, v := e.admin.aiDo("POST", "/api/ai/sessions", map[string]interface{}{"conn_id": e.admin.addConnection("f632-sheet", e.host.addr), "provider_id": e.provID, "mode": "ask"})
	if code != 200 {
		t.Fatalf("session: %d %v", code, v)
	}
	s := aiGet(int64(asMap(v)["id"].(float64)))
	const name = "demo.grant"
	install := func(version, paths string) {
		t.Helper()
		if r := addonPost(e.admin, "/api/addons/install", f632HTTPAddon(t, version, "https://api.example.com", paths, `"GET","POST"`)); r.Code != 200 {
			t.Fatalf("install %s: %d %s", version, r.Code, r.Raw)
		}
	}
	install("1.0.0", `"/v1/"`)
	enable := func() (*aiApproval, chan aiToolResult) {
		done := make(chan aiToolResult, 1)
		go func() {
			done <- s.CallTool(context.Background(), aiToolCall{ID: "c1", Name: "addon_enable", Input: json.RawMessage(`{"id":"` + name + `","reason":"test"}`)})
		}()
		return waitPendingApproval(t, s), done
	}
	a, done := enable()
	for _, want := range []string{"version 1.0.0", "https://api.example.com", "/v1/", "POST"} {
		if !strings.Contains(a.Diff, want) {
			t.Errorf("the approval does not name %q:\n%s", want, a.Diff)
		}
	}
	// Another version is installed while the card is open: what was approved is not there any more.
	install("1.1.0", `"/admin/"`)
	if err := s.Resolve(a.ID, e.admin.userID, true, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if res := <-done; !res.IsError {
		t.Errorf("a version that nobody saw was enabled: %s", res.Content)
	}
	if rec, _ := addonGet(name); rec.Enabled {
		t.Error("enabled")
	}
	a, done = enable()
	if !strings.Contains(a.Diff, "version 1.1.0") || !strings.Contains(a.Diff, "/admin/") {
		t.Errorf("the second approval:\n%s", a.Diff)
	}
	if err := s.Resolve(a.ID, e.admin.userID, true, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.IsError || !strings.Contains(res.Content, "web access waits") {
		t.Errorf("enable: %+v", res)
	}
	if rec, _ := addonGet(name); !rec.Enabled {
		t.Error("not enabled")
	}
}

func TestV14632AddonProxyFollowsThePort(t *testing.T) {
	rt, conf := &addonAppRuntime{iid: 632001}, addonAppConf{ConnID: 5}
	first := addonAppProxy(rt, conf, 8080)
	if addonAppProxy(rt, conf, 8080) != first {
		t.Error("the same target gets a new proxy")
	}
	if addonAppProxy(rt, conf, 8081) == first {
		t.Error("the proxy goes on to the earlier port")
	}
}

// A directory that does not answer says nothing about the password.
func TestV14632DirectoryDownIsNotAWrongPassword(t *testing.T) {
	keepRoleSettings(t)
	keepDirectorySettings(t)
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "f632-l-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	f.user("mia", "pw-mia-demo", f.group("WRM Operators"))
	newLDAPDirectory(t, admin, f, nil)
	code, _, mia := passwordLogin(t, srv, "mia", "pw-mia-demo")
	if code != 200 {
		t.Fatalf("sign in: %d", code)
	}
	if code := mia.jsonDo("POST", "/api/auth/lock", map[string]string{}, nil); code != 200 {
		t.Fatalf("lock: %d", code)
	}
	moreAttempts := func() { // the limit of five a minute is not what this test is about
		lockAttempts.Lock()
		defer lockAttempts.Unlock()
		delete(lockAttempts.m, mia.userID)
	}
	up := ldapDialHook
	ldapDialHook = func(network, addr string) (net.Conn, error) { return nil, errors.New("no route to host") }
	defer func() { ldapDialHook = up }()
	for i := range 12 {
		var out map[string]interface{}
		moreAttempts()
		if code := mia.jsonDo("POST", "/api/auth/lock/verify", map[string]string{"password": "pw-mia-demo"}, &out); code != 503 || !strings.Contains(fmt.Sprint(out["error"]), "directory") {
			t.Fatalf("unlock %d while the directory is down: %d %v", i, code, out)
		}
	}
	ldapDialHook = up
	moreAttempts()
	if code := mia.jsonDo("POST", "/api/auth/lock/verify", map[string]string{"password": "pw-mia-demo"}, nil); code != 200 {
		t.Fatalf("unlock with the directory back: %d", code)
	}
	var fails int
	if db.QueryRow(`SELECT COALESCE(MAX(lock_failures),0) FROM auth_sessions WHERE user_id=?`, mia.userID).Scan(&fails); fails != 0 {
		t.Errorf("%d wrong attempts counted", fails)
	}
	ldapDialHook = func(network, addr string) (net.Conn, error) { return nil, errors.New("no route to host") }
	u, err := loadUser("id=?", mia.userID)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.AddCookie(mia.cookie)
	for range 12 {
		if got := checkPasswordLimited(r, u, "pw-mia-demo"); got != pwUnknown {
			t.Fatalf("confirmation: %v", got)
		}
	}
	w := httptest.NewRecorder()
	if passwordNotChecked(w, pwUnknown); w.Code != 503 {
		t.Errorf("answer %d", w.Code)
	}
}

func TestV14632LDAPMessageLimits(t *testing.T) {
	packet := func(tag byte, body []byte) string {
		return string(append([]byte{tag, 0x84, byte(len(body) >> 24), byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}, body...))
	}
	nested := []byte{0x30, 0}
	for range 200 {
		nested = append([]byte{0x30, 0x84}, append(binary.BigEndian.AppendUint32(nil, uint32(len(nested))), nested...)...)
	}
	if _, err := berRead(strings.NewReader(string(nested))); err == nil {
		t.Error("200 levels accepted")
	}
	for name, raw := range map[string]string{
		"empty parts":       packet(0x30, make([]byte, 3<<20)),
		"a length too long": "\x30\x05\x30\x7f\x00",
		"half a header":     "\x30\x03\x30\x84\x00",
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := berRead(strings.NewReader(raw))
		runtime.ReadMemStats(&after)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; err == nil || mb > 400 {
			t.Errorf("%s: %v, %d MB", name, err, mb)
		}
	}
	p, err := berRead(strings.NewReader("\x30\x08\x02\x01\x07\x30\x03\x04\x01a"))
	if err != nil || len(p.Children) != 2 || len(p.Children[1].Children) != 1 {
		t.Errorf("a plain message: %+v %v", p, err)
	}
}

// A credential is also the login of a BMC and of a proxy: they count when it is deleted, listed
// and rotated.
func TestV14632CredentialOfBMCAndProxy(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-c-user", false)
	var cr struct {
		ID int `json:"id"`
	}
	if code := u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "f632 vault", "username": "ops", "auth_method": "PASSWORD", "password": "hunter2x-demo"}, &cr); code != 200 {
		t.Fatal(code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), u.userID)
	conn := u.addConnection("f632-server", "192.0.2.10:22")
	if _, err := db.Exec(`UPDATE connections SET bmc=? WHERE id=?`, fmt.Sprintf(`{"type":"redfish","host":"192.0.2.11","username":"","credential_id":%d}`, cr.ID), conn); err != nil {
		t.Fatal(err)
	}
	var proxy struct {
		ID int `json:"id"`
	}
	if code := u.jsonDo("POST", "/api/proxies", map[string]interface{}{"name": "f632-proxy", "kind": "socks5", "host": "192.0.2.12", "port": 1080, "credential_id": cr.ID}, &proxy); code != 200 {
		t.Fatalf("proxy: %d", code)
	}
	path := fmt.Sprintf("/api/credentials/%d", cr.ID)
	var uses []credentialUse
	if code := u.jsonDo("GET", path+"/usage", nil, &uses); code != 200 || len(uses) != 2 {
		t.Fatalf("usage: %d %+v", code, uses)
	}
	if fmt.Sprint(uses[0].Kind, uses[0].Host, uses[1].Kind, uses[1].Host, uses[1].Mine) != "proxy192.0.2.12:1080bmc192.0.2.11true" {
		t.Errorf("usage: %+v", uses)
	}
	var list []credential
	if code := u.jsonDo("GET", "/api/credentials", nil, &list); code != 200 || len(list) != 1 || list[0].UsedBy != 2 {
		t.Errorf("list: %d %+v", code, list)
	}
	var out map[string]interface{}
	if code := u.jsonDo("DELETE", path, nil, &out); code != 409 || !strings.Contains(fmt.Sprint(out["error"]), "the BMC of f632-server") || !strings.Contains(fmt.Sprint(out["error"]), "the proxy f632-proxy") {
		t.Errorf("delete: %d %v", code, out)
	}
	c, err := loadCredential(cr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startRotation(httptest.NewRequest("POST", "/", nil), u.userID, c, "rotate", "hunter2x-next"); err == nil || !strings.Contains(err.Error(), "the BMC of f632-server; the proxy") && !strings.Contains(err.Error(), "the proxy f632-proxy; the BMC") {
		t.Errorf("rotation: %v", err)
	}
	items := []rotationItem{{Kind: "credential", ID: fmt.Sprint(cr.ID)}}
	if err := rotationUsage(context.Background(), db, items); err != nil || items[0].UsedCount != 2 || strings.Join(items[0].UsedBy, ",") != "BMC: f632-server,proxy: f632-proxy" {
		t.Errorf("rotation list: %v %+v", err, items)
	}
	db.Exec(`UPDATE connections SET bmc='' WHERE id=?`, conn)
	if code := u.jsonDo("DELETE", fmt.Sprintf("/api/proxies/%d", proxy.ID), nil, nil); code != 200 {
		t.Fatal(code)
	}
	if code := u.jsonDo("DELETE", path, nil, &out); code != 200 {
		t.Errorf("delete the unused one: %d %v", code, out)
	}
}

// The address of a Slack, Teams or Discord channel is its secret, which the browser never gets:
// an edit without it keeps it.
func TestV14632WebhookChannelCanBeEdited(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-n-admin", true)
	for _, kind := range []string{"slack", "teams", "discord"} {
		address := "https://hooks.example.com/" + kind + "/one"
		id := createChannel(t, admin, map[string]interface{}{"name": kind, "kind": kind, "config": map[string]string{"webhook_url": address}}).ID
		path := fmt.Sprintf("/api/admin/notify/channels/%d", id)
		put := func(in map[string]interface{}) (int, notifyChannel) {
			t.Helper()
			var out map[string]interface{}
			code := admin.jsonDo("PUT", path, in, &out)
			ch, err := loadNotifyChannel(id)
			if err != nil {
				t.Fatal(err)
			}
			return code, ch
		}
		if code, ch := put(map[string]interface{}{"name": kind + " off", "kind": kind, "enabled": false, "config": map[string]string{"webhook_url": ""}}); code != 200 || ch.Enabled || ch.Name != kind+" off" || ch.cfg["webhook_url"] != address {
			t.Errorf("%s: turn off without the address: %d %+v", kind, code, ch)
		}
		if code, ch := put(map[string]interface{}{"name": kind, "kind": kind, "enabled": true, "config": map[string]string{"webhook_url": address + "2"}}); code != 200 || !ch.Enabled || ch.cfg["webhook_url"] != address+"2" {
			t.Errorf("%s: a new address: %d %+v", kind, code, ch)
		}
		if code := admin.jsonDo("DELETE", path, nil, nil); code != 200 {
			t.Errorf("%s: delete: %d", kind, code)
		}
	}
	// A secret still does not follow a changed address.
	id := createChannel(t, admin, map[string]interface{}{"name": "hook", "kind": "webhook", "config": map[string]string{"url": "https://a.example.com/x", "hmac_secret": "demo-hmac"}}).ID
	if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/notify/channels/%d", id), map[string]interface{}{"name": "hook", "kind": "webhook", "config": map[string]string{"url": "https://b.example.com/x"}}, nil); code != 400 {
		t.Errorf("the secret went to another address: %d", code)
	}
}

// A client that has sent everything still gets the whole answer, also through an HTTP proxy.
func TestV14632TunnelAfterOneSideIsDone(t *testing.T) {
	defer halfClosedIdle.Store(halfClosedIdle.Swap(int64(400 * time.Millisecond)))
	listen := func(serve func(c *net.TCPConn)) string {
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
					serve(c.(*net.TCPConn))
				}()
			}
		}()
		return ln.Addr().String()
	}
	slow := listen(func(c *net.TCPConn) { // answers once the question is complete, for longer than halfClosedIdle
		q, _ := io.ReadAll(c)
		for range 12 {
			time.Sleep(100 * time.Millisecond)
			fmt.Fprintf(c, "%s.", q)
		}
	})
	silent := listen(func(c *net.TCPConn) {
		io.Copy(io.Discard, c)
		time.Sleep(20 * time.Second)
	})
	breaks := listen(func(c *net.TCPConn) {
		c.Read(make([]byte, 1))
		c.SetLinger(0)
	})
	proxied := func(target string) (net.Conn, error) {
		c, err := net.Dial("tcp", listen(func(c *net.TCPConn) {
			head := make([]byte, 4096)
			if n, _ := c.Read(head); !strings.HasPrefix(string(head[:n]), "CONNECT ") {
				return
			}
			out, err := net.Dial("tcp", target)
			if err != nil {
				return
			}
			io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			go func() {
				io.Copy(out, c)
				out.(*net.TCPConn).CloseWrite()
			}()
			io.Copy(c, out)
		}))
		if err != nil {
			return nil, err
		}
		return httpConnect(c, target, "", "", true)
	}
	run := func(out net.Conn, err error) (string, time.Duration) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		tunnel := listen(func(in *net.TCPConn) {
			var up, down atomic.Int64
			pipeConns(in, out, &up, &down, func() {})
		})
		c, err := net.Dial("tcp", tunnel)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(15 * time.Second))
		start := time.Now()
		io.WriteString(c, "ab")
		c.(*net.TCPConn).CloseWrite()
		b, _ := io.ReadAll(c)
		return string(b), time.Since(start)
	}
	want := strings.Repeat("ab.", 12)
	if got, _ := run(net.Dial("tcp", slow)); got != want {
		t.Errorf("answer %q", got)
	}
	if got, _ := run(proxied(slow)); got != want {
		t.Errorf("answer through a proxy %q", got)
	}
	if got, took := run(net.Dial("tcp", silent)); got != "" || took < 300*time.Millisecond || took > 5*time.Second {
		t.Errorf("a side that says nothing: %q after %s", got, took)
	}
	halfClosedIdle.Store(int64(time.Minute))
	if _, took := run(net.Dial("tcp", breaks)); took > 5*time.Second {
		t.Errorf("a side that broke off: after %s", took)
	}
}

func TestV14632NetBoxPages(t *testing.T) {
	newTestServer(t)
	var mu sync.Mutex
	var asked []string
	next := func(r *http.Request) string { return "" }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Token demo" {
			w.WriteHeader(403)
			return
		}
		asked = append(asked, r.URL.Query().Get("offset"))
		page := map[string]interface{}{"count": 4, "results": []interface{}{}, "next": nil}
		if len(asked) < 4 {
			page["results"] = []interface{}{map[string]interface{}{"id": len(asked), "name": "n", "primary_ip6": map[string]string{"address": "2001:db8::5/64"},
				"platform": map[string]string{"name": "Windows Server 2022", "slug": "windows"}}}
		}
		if n := next(r); n != "" {
			page["next"] = n
		}
		json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()
	fetch := func(ctx context.Context) ([]netboxRow, []string, error) {
		mu.Lock()
		asked = nil
		mu.Unlock()
		rows, _, err := netboxFetch(ctx, netboxQuery{URL: srv.URL, Token: "demo", Devices: true})
		mu.Lock()
		defer mu.Unlock()
		return rows, asked, err
	}
	// NetBox behind a proxy names itself by an address that the browser and WRM do not use.
	next = func(r *http.Request) string {
		if len(asked) < 3 {
			return fmt.Sprintf("http://internal.example.com%s?offset=%d", r.URL.Path, len(asked)*500)
		}
		return ""
	}
	rows, pages, err := fetch(context.Background())
	if err != nil || len(rows) != 3 || strings.Join(pages, ",") != ",500,1000" {
		t.Errorf("%d rows, pages %q: %v", len(rows), pages, err)
	}
	if len(rows) > 0 && (rows[0].Protocol != "RDP" || rows[0].Host != "[2001:db8::5]:3389") {
		t.Errorf("a Windows server with IPv6: %+v", rows[0])
	}
	// The same page for ever, and new pages without anything on them.
	next = func(r *http.Request) string { return srv.URL + r.URL.Path + "?offset=500" }
	if _, pages, err := fetch(context.Background()); err == nil || len(pages) != 2 {
		t.Errorf("the same page: %d requests, %v", len(pages), err)
	}
	next = func(r *http.Request) string {
		return fmt.Sprintf("%s%s?offset=%d", srv.URL, r.URL.Path, len(asked)*500)
	}
	if rows, pages, err := fetch(context.Background()); err != nil || len(rows) != 3 || len(pages) != 4 {
		t.Errorf("empty pages: %d rows, %d requests, %v", len(rows), len(pages), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, pages, err := fetch(ctx); err == nil || len(pages) != 0 {
		t.Errorf("after the browser left: %d requests, %v", len(pages), err)
	}
}

func TestV14632YAMLAliases(t *testing.T) {
	var b strings.Builder
	b.WriteString("a0: &a0 [x,x,x,x,x,x,x,x,x,x]\n")
	for i := 1; i < 9; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d,", i-1), 10), ","))
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := mdParseYAML([]byte(b.String()), "projects/demo-api.yaml")
	runtime.ReadMemStats(&after)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; err == nil || !strings.Contains(err.Error(), "aliases") || mb > 200 {
		t.Errorf("%d bytes: %v, %d MB", b.Len(), err, mb)
	}
	v, err := mdParseYAML([]byte("base: &base {host: h, port: 22}\none:\n  <<: *base\n  port: 23\nlist: [*base, *base]\n"), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	one, _ := v.get("one")
	if port, _ := one.get("port"); port.i != 23 || len(one.keys) != 2 {
		t.Errorf("a plain merge: %s", v.repr())
	}
}
