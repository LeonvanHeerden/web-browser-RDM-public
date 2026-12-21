package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// P2: WinRM never sends an NTLM answer to an unverified server once winrm_require_tls is
// on, and a pinned HTTPS certificate is accepted while a wrong pin is refused.

func fakeWinrmTarget(port string, https bool) winrmTarget {
	return winrmTarget{Host: "127.0.0.1", Port: atoiOr(port, 0), HTTPS: https, User: "admin", Password: "x",
		Dial: func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}}
}

func TestWinrmTLSPin(t *testing.T) {
	winrmTestNoAuth = true
	defer func() { winrmTestNoAuth = false }()
	setSetting("winrm_require_tls", "0")
	t.Cleanup(func() { setSetting("winrm_require_tls", "0") })
	f, srv := startFakeWinRMServer(t, true)
	pin := winrmCertPin(srv.Certificate())
	run := func(tg winrmTarget) error {
		_, _, err := winrmRunPS(context.Background(), tg, "Get-Date", 10*time.Second)
		return err
	}

	// Fetching the certificate sends no credentials and returns its pin.
	info, err := winrmFetchCert(context.Background(), fakeWinrmTarget(f.port, true))
	if err != nil || info.Pin != pin || info.Trusted {
		t.Fatalf("fetch: %+v %v", info, err)
	}

	// Existing connections without verification keep working while the setting is off.
	if err := run(fakeWinrmTarget(f.port, true)); err != nil {
		t.Fatalf("unverified HTTPS with winrm_require_tls=0: %v", err)
	}
	// A self-signed certificate is not trusted by the system roots.
	tg := fakeWinrmTarget(f.port, true)
	tg.Verify = true
	if err := run(tg); err == nil || !strings.Contains(err.Error(), "not trusted") || !strings.Contains(err.Error(), "pin it") {
		t.Fatalf("verify against system roots should fail: %v", err)
	}
	// The right pin is accepted, also together with Verify.
	tg.Pin = pin
	if err := run(tg); err != nil {
		t.Fatalf("pinned: %v", err)
	}
	tg.Verify = false
	if err := run(tg); err != nil {
		t.Fatalf("pinned without verify: %v", err)
	}
	// A wrong pin is refused before any WS-Management message.
	tg.Pin = strings.Repeat("ab", 32)
	if err := run(tg); err == nil || !strings.Contains(err.Error(), "does not match the pinned key") {
		t.Fatalf("wrong pin should fail: %v", err)
	}

	// winrm_require_tls=1: plain HTTP and unverified HTTPS are refused, pinned HTTPS works.
	if _, err := setSetting("winrm_require_tls", "1"); err != nil {
		t.Fatal(err)
	}
	if err := run(fakeWinrmTarget(f.port, false)); err == nil || !strings.Contains(err.Error(), "plain HTTP") {
		t.Fatalf("http with winrm_require_tls=1: %v", err)
	}
	if err := run(fakeWinrmTarget(f.port, true)); err == nil || !strings.Contains(err.Error(), "without a verified or pinned") {
		t.Fatalf("unverified https with winrm_require_tls=1: %v", err)
	}
	tg.Pin = pin
	if err := run(tg); err != nil {
		t.Fatalf("pinned with winrm_require_tls=1: %v", err)
	}
	if levelNeed("business", "winrm_require_tls") != "1" || levelNeed("enterprise", "winrm_require_tls") != "1" {
		t.Fatal("Business and Enterprise must force winrm_require_tls")
	}
}

func TestWinrmPinOptionAndPosture(t *testing.T) {
	up := strings.ToUpper(strings.Repeat("ab:", 31)) + "AB"
	opts, err := normalizeDesktopOptions("RDP", map[string]string{"winrm": "https", "winrm_pin": "sha256:" + up})
	if err != nil || opts["winrm_pin"] != strings.Repeat("ab", 32) {
		t.Fatalf("pin not normalised: %v %v", opts, err)
	}
	if _, err := normalizeDesktopOptions("RDP", map[string]string{"winrm_pin": "abc"}); err == nil {
		t.Fatal("a short pin must be refused")
	}
	for in, want := range map[[2]string]bool{{`DEMO\admin`, ""}: true, {`.\admin`, ""}: false, {"admin", "DEMO"}: true,
		{"admin", "."}: false, {"admin@demo.example.com", ""}: true, {"admin", ""}: false} {
		if winrmDomainAccount(in[0], in[1]) != want {
			t.Fatalf("winrmDomainAccount(%q, %q) != %v", in[0], in[1], want)
		}
	}
	n0, d0 := winrmInsecureConnections()
	ins := func(user, opts string) {
		if _, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, user_id, options) VALUES (?,?,?,?,?,?,?,?)`,
			"demo-win-posture", "RDP", "192.0.2.10", user, "PASSWORD", "", 1, opts); err != nil {
			t.Fatal(err)
		}
	}
	ins("admin", `{"winrm":"http","domain":"DEMO"}`)
	ins(`.\admin`, `{"winrm":"https","winrm_verify":"false"}`)
	ins("admin", `{"winrm":"https","winrm_pin":"`+strings.Repeat("cd", 32)+`"}`)
	ins("admin", `{"winrm":"https","winrm_verify":"true"}`)
	t.Cleanup(func() { db.Exec(`DELETE FROM connections WHERE name='demo-win-posture'`) })
	n, d := winrmInsecureConnections()
	if n-n0 != 2 || d-d0 != 1 {
		t.Fatalf("insecure WinRM connections: %d (domain %d), want +2 (+1)", n-n0, d-d0)
	}
}
