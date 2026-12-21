package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// P3 of docs/SECURITY-PLAN-2026-12.md: self-update fails closed without a release key.
func TestV14410UpdateFailsClosedWithoutKey(t *testing.T) {
	setSetting("update_repo", "demo/wrm")
	t.Cleanup(func() {
		setSetting("update_repo", defaultUpdateRepo)
		setSetting("update_allow_unsigned", "0")
		setSetting("update_signing_keys", "")
	})
	rel := &releaseInfo{Tag: "v99.0.0"}
	if got, err := checkReleaseSignature(context.Background(), rel, []byte("x")); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("custom repo without a key: %q %v", got, err)
	}
	setSetting("update_allow_unsigned", "1")
	if got, err := checkReleaseSignature(context.Background(), rel, []byte("x")); err != nil || got != unsignedUpdate {
		t.Fatalf("with update_allow_unsigned: %q %v", got, err)
	}
	// The default repository in another spelling still gets the built-in key.
	setSetting("update_allow_unsigned", "0")
	setSetting("update_repo", strings.ToUpper(defaultUpdateRepo))
	if len(builtinReleaseKeys) > 0 && len(releaseTrustedKeys()) == 0 {
		t.Fatal("mixed-case default repository lost the built-in release key")
	}
}

func TestV14410UpdateAllowUnsignedLevel(t *testing.T) {
	for _, r := range levelRules {
		if r.Key == "update_allow_unsigned" && r.Need[1] == "0" && r.Need[2] == "0" {
			return
		}
	}
	t.Fatal("update_allow_unsigned must be forced off on Business and Enterprise")
}

func withTrustedProxies(t *testing.T, list string, any bool) {
	t.Helper()
	oldNets, oldTrust := trustedProxyNets, trustProxy
	nets, err := parseTrustedProxies(list)
	if err != nil {
		t.Fatal(err)
	}
	trustedProxyNets, trustProxy = nets, any || len(nets) > 0
	t.Cleanup(func() { trustedProxyNets, trustProxy = oldNets, oldTrust })
}

func TestV14410TrustedProxies(t *testing.T) {
	req := func(remote string, hdr map[string]string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		return r
	}
	if _, err := parseTrustedProxies("10.0.0.0/8, nope"); err == nil {
		t.Fatal("invalid entry accepted")
	}
	withTrustedProxies(t, "10.0.0.5, 192.168.10.0/24", false)
	spoof := map[string]string{"X-Real-IP": "1.2.3.4", "X-Forwarded-For": "1.2.3.4", "X-Forwarded-Proto": "https"}
	// From an untrusted address the headers are ignored.
	if ip := clientIP(req("203.0.113.9:5000", spoof)); ip != "203.0.113.9" {
		t.Fatalf("spoofed header used: %s", ip)
	}
	if isHTTPS(req("203.0.113.9:5000", spoof)) {
		t.Fatal("spoofed X-Forwarded-Proto used")
	}
	// From a trusted proxy they are used.
	if ip := clientIP(req("10.0.0.5:5000", map[string]string{"X-Real-IP": "198.51.100.7"})); ip != "198.51.100.7" {
		t.Fatalf("trusted X-Real-IP: %s", ip)
	}
	if !isHTTPS(req("10.0.0.5:5000", spoof)) {
		t.Fatal("trusted X-Forwarded-Proto ignored")
	}
	// Chain: the right-most address that is not a trusted proxy; a client-prepended value loses.
	chain := map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7, 192.168.10.3", "X-Real-IP": "6.6.6.6"}
	if ip := clientIP(req("10.0.0.5:5000", chain)); ip != "198.51.100.7" {
		t.Fatalf("chain: %s", ip)
	}
	two := req("10.0.0.5:5000", nil)
	two.Header.Add("X-Forwarded-For", "6.6.6.6")
	two.Header.Add("X-Forwarded-For", "198.51.100.8")
	if ip := clientIP(two); ip != "198.51.100.8" {
		t.Fatalf("second header line: %s", ip)
	}
	// Old mode: WRM_TRUST_PROXY=1 without a list trusts everyone on Home, nobody on Business.
	withTrustedProxies(t, "", true)
	if ip := clientIP(req("203.0.113.9:5000", spoof)); ip != "1.2.3.4" {
		t.Fatalf("old mode on Home: %s", ip)
	}
	setSetting("security_level", "business")
	t.Cleanup(func() { setSetting("security_level", "home") })
	if ip := clientIP(req("203.0.113.9:5000", spoof)); ip != "203.0.113.9" {
		t.Fatalf("old mode on Business: %s", ip)
	}
}

func TestV14410ZabbixEgressAndToken(t *testing.T) {
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	u := newTestUser(t, srv, "p3-zabbix", false)
	id := u.addConnection("demo-api", "10.0.0.9")
	put := func(cfg monitorConfig) int {
		return u.jsonDo("PUT", fmt.Sprintf("/api/monitoring/config?id=%d", id), cfg, nil)
	}
	cfg := defaultMonitorConfig()
	cfg.Mode, cfg.Address = "direct", "169.254.169.254:10050"
	if code := put(cfg); code != 400 {
		t.Fatalf("direct mode to cloud metadata: %d", code)
	}
	c, _ := loadConnectionRaw(id)
	if err := monitorEgressCheck(c, cfg); err == nil {
		t.Fatal("egress check passed for metadata")
	}
	cfg = defaultMonitorConfig()
	cfg.Mode, cfg.APIURL, cfg.APIHost, cfg.APIToken = "api", "https://zbx.example.com/api_jsonrpc.php", "10101", "tok-1"
	if code := put(cfg); code != 200 {
		t.Fatalf("api config: %d", code)
	}
	cfg.APIToken = ""
	cfg.APIURL = "https://ZBX.example.com/zabbix/api_jsonrpc.php"
	if code := put(cfg); code != 200 || loadMonitorConfig(id).APIToken != "tok-1" {
		t.Fatalf("same host must keep the token: %d", code)
	}
	cfg.APIURL = "https://evil.example.net/api_jsonrpc.php"
	if code := put(cfg); code != 400 || loadMonitorConfig(id).APIToken != "tok-1" {
		t.Fatalf("API host change without a token: %d", code)
	}
	cfg.APIURL = "https://169.254.169.254/api_jsonrpc.php"
	cfg.APIToken = "tok-2"
	if code := put(cfg); code != 400 {
		t.Fatalf("API URL to metadata: %d", code)
	}
}

func TestV14410ShareSessionNoAutoRun(t *testing.T) {
	sshAddr := startTestSSHServer(t)
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	owner := newTestUser(t, srv, "p3-owner", false)
	member := newTestUser(t, srv, "p3-member", false)
	conn := owner.addConnection("demo-web", sshAddr)
	owner.jsonDo("POST", "/api/snippets", map[string]interface{}{"name": "own", "command": "echo owner-secret", "auto_run": true}, &map[string]interface{}{})
	owner.jsonDo("POST", "/api/bookmarks", map[string]interface{}{"name": "S", "path": "/srv/start", "start_dir": true}, &map[string]interface{}{})
	member.jsonDo("POST", "/api/snippets", map[string]interface{}{"name": "mine", "command": "echo member-own", "auto_run": true}, &map[string]interface{}{})
	sh := mustShare(t, owner.userID, "members", RoleOperator, "")
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, sh.ID, member.userID, RoleOperator)
	db.Exec(`INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, sh.ID, conn)

	tc := member.openTerminalQ(conn, "&share_token="+sh.Token)
	tc.send("echo marker-" + strconv.Itoa(conn) + "\r")
	tc.waitFor("you typed: echo marker-" + strconv.Itoa(conn))
	time.Sleep(1500 * time.Millisecond) // longer than the quiet wait before auto-run
	tc.mu.Lock()
	out := tc.out.String()
	ctl := tc.ctl
	tc.mu.Unlock()
	if strings.Contains(out, "owner-secret") || strings.Contains(out, "member-own") || strings.Contains(out, "/srv/start") {
		t.Fatalf("share session ran auto-run snippets:\n%s", out)
	}
	for _, m := range ctl {
		if m["type"] == "autorun" {
			t.Fatalf("autorun control message in a share session: %v", m)
		}
	}
	tc.send("exit\r")
	select {
	case <-tc.closed:
	case <-time.After(5 * time.Second):
	}
}
