package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v1454Desktop creates a desktop connection and returns the client of an opened session.
func v1454Desktop(t *testing.T, u *testClient, proto, host string, opts map[string]string) *desktopClient {
	t.Helper()
	var v connView
	if code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "f54 desktop", "host": host, "protocol": proto,
		"auth_method": "PASSWORD", "username": "x", "password": "x", "options": opts}, &v); code != 201 {
		t.Fatalf("create %s %s: %d", proto, host, code)
	}
	return u.openDesktop(v.ID)
}

func v1454UseGuacd(t *testing.T, addr string) {
	t.Helper()
	setSetting("guacd_address", addr)
	t.Cleanup(func() { setSetting("guacd_address", "127.0.0.1:4822") })
}

func (f *fakeGuacd) v1454Params() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.params
}

// A desktop connection may not lead into another user's tunnel, to a metadata service or to
// guacd itself; guacd is not even asked.
func TestV1454FilesDesktopTargetsRefused(t *testing.T) {
	g := startFakeGuacd(t, true)
	v1454UseGuacd(t, g.addr)
	srv := newTestServer(t)
	victim, other := newTestUser(t, srv, "f54-desk-victim", false), newTestUser(t, srv, "f54-desk-other", false)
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
			io.WriteString(c, "INTERNAL-DB-BANNER\n")
			c.Close()
		}
	}()
	registerTestTunnelOwner(t, ln.Addr().String(), victim.userID)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_, guacdPort, _ := net.SplitHostPort(g.addr)

	for _, c := range []struct {
		proto, host, say string
		opts             map[string]string
	}{
		{"TELNET", "127.0.0.1:" + port, "another user", nil},
		{"VNC", "localhost:" + port, "another user", nil},
		{"VNC", "[::1]:" + port, "another user", nil},
		{"VNC", "[::ffff:127.0.0.1]:" + port, "another user", nil},
		{"RDP", "0.0.0.0:" + port, "another user", nil},
		{"VNC", "host.docker.internal:" + port, "another user", nil},
		{"TELNET", g.addr, "guacd", nil},
		{"TELNET", "localhost:" + guacdPort, "guacd", nil},
		{"TELNET", "127.0.0.1:4822", "guacd", nil},
		{"TELNET", "169.254.169.254:80", "metadata", nil},
		{"TELNET", "[64:ff9b::a9fe:a9fe]:80", "metadata", nil},
		{"TELNET", "169.254.7.7:80", "link-local", nil},
		{"RDP", "192.0.2.10", "metadata", map[string]string{"gateway_host": "169.254.169.254"}},
		{"RDP", "192.0.2.10", "another user", map[string]string{"gateway_host": "localhost", "gateway_port": port}},
	} {
		dc := v1454Desktop(t, other, c.proto, c.host, c.opts)
		dc.wait(t)
		if txt := dc.text(); !strings.Contains(txt, "refused") || !strings.Contains(txt, c.say) || strings.Contains(txt, "BANNER") {
			t.Errorf("%s %s %v: %q", c.proto, c.host, c.opts, txt)
		}
	}
	if p := g.v1454Params(); p != nil {
		t.Errorf("guacd was told to connect: %v", p)
	}

	// the owner of the tunnel still gets there, by name too
	for _, host := range []string{"127.0.0.1:" + port, "localhost:" + port} {
		dc := v1454Desktop(t, victim, "TELNET", host, nil)
		waitUntil(t, "banner from "+host, func() bool { return strings.Contains(dc.text(), "INTERNAL-DB-BANNER") })
		if p := g.v1454Params(); net.ParseIP(p["hostname"]) == nil {
			t.Errorf("guacd got the name %q, not the checked address", p["hostname"])
		}
		dc.ws.Close()
	}
}

func TestV1454FilesDesktopTargetAddress(t *testing.T) {
	newTestServer(t)
	ctx := context.Background()
	c := Connection{UserID: 1, Protocol: "RDP"}
	for _, tc := range []struct {
		host   string
		opts   map[string]string
		routed bool
		want   string
	}{
		{host: "192.0.2.10", want: "192.0.2.10"},
		{host: "2001:db8::7", want: "2001:db8::7"},
		{host: "Host.Docker.Internal", want: "host.docker.internal"},
		// WRM's own relay of a routed connection
		{host: "127.0.0.1", routed: true, want: "127.0.0.1"},
		// only the gateway is contacted; it resolves the target
		{host: "pc-1.corp.example.com", opts: map[string]string{"gateway_host": "192.0.2.20"}, want: "pc-1.corp.example.com"},
	} {
		if got, err := desktopTarget(ctx, c, tc.opts, tc.host, 3389, tc.routed); err != nil || got != tc.want {
			t.Errorf("%s: %q %v, want %q", tc.host, got, err, tc.want)
		}
	}
	if _, err := desktopTarget(ctx, c, nil, "f54-no-such-host.invalid", 3389, false); err == nil || !strings.Contains(err.Error(), "IP address") {
		t.Errorf("name that does not resolve: %v", err)
	}
	// an administrator may allow a link-local target, never the metadata service
	setSetting("egress_allow_hosts", "169.254.0.0/16")
	t.Cleanup(func() { setSetting("egress_allow_hosts", "") })
	if got, err := desktopTarget(ctx, c, nil, "169.254.7.7", 3389, false); err != nil || got != "169.254.7.7" {
		t.Errorf("allowed link-local target: %q %v", got, err)
	}
	if _, err := desktopTarget(ctx, c, nil, "169.254.169.254", 3389, false); err == nil {
		t.Error("the metadata service was allowed")
	}
}

// One table for the egress policy and the HTTP requests of addons.
func TestV1454FilesPublicOnlyAddresses(t *testing.T) {
	newTestServer(t)
	setSetting("egress_policy", "public_only")
	setSetting("egress_allow_hosts", "")
	t.Cleanup(func() { setSetting("egress_policy", "allow_private"); setSetting("egress_allow_hosts", "") })
	for _, a := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "0.0.0.0", "0.1.2.3", "100.64.0.1", "100.127.255.254",
		"168.63.129.16", "192.0.0.8", "198.18.0.1", "198.19.255.255", "240.0.0.1", "255.255.255.255", "224.0.0.1",
		"::1", "::", "fc00::1", "fe80::1", "fec0::1", "ff02::1", "::ffff:10.0.0.1", "::10.0.0.1",
		"64:ff9b::a00:1", "64:ff9b:1::a00:1", "2002:a00:1::1", "2002:7f00:1::"} {
		ip := net.ParseIP(a)
		if !nonPublicIP(ip) {
			t.Errorf("%s counts as public", a)
		}
		if err := guardEgressIP("f54.example.com", ip); err == nil {
			t.Errorf("public_only lets %s through", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "100.63.255.255", "100.128.0.1", "198.17.0.1", "198.20.0.1", "2606:4700::1", "64:ff9b::101:101", "2002:101:101::1"} {
		if err := guardEgressIP("f54.example.com", net.ParseIP(a)); err != nil {
			t.Errorf("public_only refuses %s: %v", a, err)
		}
	}
	setSetting("egress_allow_hosts", "100.64.0.0/10")
	if err := guardEgressIP("f54.example.com", net.ParseIP("100.64.0.1")); err != nil {
		t.Errorf("an allowed address is refused: %v", err)
	}
	// the metadata service stays closed under every policy and in every notation
	setSetting("egress_policy", "allow_private")
	for _, a := range []string{"169.254.169.254", "::ffff:169.254.169.254", "64:ff9b::a9fe:a9fe", "2002:a9fe:a9fe::1", "100.100.100.200", "fd00:ec2::254"} {
		if err := guardEgressIP("f54.example.com", net.ParseIP(a)); err == nil {
			t.Errorf("%s is let through", a)
		}
	}
}

// ping, traceroute and ipmitool get the address that was checked, and Serial-over-LAN is
// checked like the other IPMI commands.
func TestV1454FilesToolsGetCheckedAddress(t *testing.T) {
	dir, logFile := writeFakeIpmitool(t, "ipmi-secret")
	for _, n := range []string{"ping", "traceroute"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho \""+n+" $*\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := ipmitoolPath
	ipmitoolPath = filepath.Join(dir, "ipmitool")
	t.Cleanup(func() { ipmitoolPath = old })
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-tools", true)

	for _, tool := range []string{"ping", "traceroute"} {
		var out map[string]interface{}
		if code := u.jsonDo("POST", "/api/nettools", map[string]interface{}{"tool": tool, "target": "localhost"}, &out); code != 200 {
			t.Fatalf("%s: %d %v", tool, code, out)
		}
		if s := fmt.Sprint(out["output"]); !strings.HasPrefix(s, tool) || strings.Contains(s, "localhost") || !strings.Contains(s, "127.0.0.1") && !strings.Contains(s, "::1") {
			t.Errorf("%s was started with %q", tool, s)
		}
	}

	var v connView
	if code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "f54-bmc", "host": "192.0.2.5", "bmc": map[string]interface{}{"type": "ipmi",
		"host": "localhost:6230", "username": "ADMIN", "password": "ipmi-secret"}}, &v); code != 201 {
		t.Fatalf("create: %d", code)
	}
	c, err := loadConnection(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := loadBMC(c.ID)
	if _, err := runIPMI(c, b, "chassis", "status"); err != nil {
		t.Fatal(err)
	}
	if calls, _ := os.ReadFile(logFile); strings.Contains(string(calls), "localhost") || !strings.Contains(string(calls), "1 -p 6230") {
		t.Errorf("ipmitool was started with %q", calls)
	}
	os.Remove(logFile)
	db.Exec(`UPDATE connections SET bmc=replace(bmc,'localhost:6230','169.254.169.254') WHERE id=?`, c.ID) // saved before the check existed
	if _, err := openConsole(c, "sol", 80, 24, "xterm", nil); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("SOL to a metadata address: %v", err)
	}
	if calls, _ := os.ReadFile(logFile); len(calls) > 0 {
		t.Errorf("ipmitool ran: %s", calls)
	}
}

// The connection check says nothing about another user's tunnel.
func TestV1454FilesDiagnosisRespectsTunnelOwner(t *testing.T) {
	srv := newTestServer(t)
	victim, other := newTestUser(t, srv, "f54-diag-victim", false), newTestUser(t, srv, "f54-diag-other", false)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	registerTestTunnelOwner(t, ln.Addr().String(), victim.userID)
	c := Connection{UserID: other.userID, Host: ln.Addr().String(), Protocol: "SSH", Username: "x", AuthMethod: "PASSWORD", Password: "x"}
	steps, _, err := diagnoseSSH(context.Background(), other.userID, c, "")
	if err == nil {
		t.Fatal("no error")
	}
	for _, s := range steps {
		if s["id"] == "tcp" && (s["status"] != "fail" || !strings.Contains(fmt.Sprint(s["detail"]), "another user")) {
			t.Errorf("tcp step: %+v", s)
		}
	}
}
