package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A command of the AI waits for a free place on the connection while others run there. A server
// that allows no commands at all is not blamed on them, and the AI hears of it soon.
func TestV14632CommandsOnAFullConnection(t *testing.T) {
	h := startFakeHost(t, "root", "pw")
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-full", false)
	s := &aiSession{UID: randomToken(8), UserID: u.userID, ConnID: u.addConnection("full", h.addr)}
	polExec(t, `UPDATE connections SET username='root', password=? WHERE id=?`, encryptValue("pw"), s.ConnID)
	if out, _, err := s.execLogin(context.Background(), "echo ready", "", 5*time.Second); err != nil || strings.TrimSpace(out) != "ready" {
		t.Fatalf("%q %v", out, err)
	}
	h.full.Store(true)
	began := time.Now()
	if _, _, err := s.execLogin(context.Background(), "echo never", "", 5*time.Second); err == nil || !strings.Contains(err.Error(), "does not allow commands") || time.Since(began) > 6*time.Second {
		t.Errorf("no commands at all: %v after %s", err, time.Since(began))
	}
	s.running.Add(1) // another call works
	time.AfterFunc(2500*time.Millisecond, func() { h.full.Store(false) })
	if out, _, err := s.execLogin(context.Background(), "echo later", "", 5*time.Second); err != nil || strings.TrimSpace(out) != "later" {
		t.Errorf("a place that becomes free: %q %v", out, err)
	}
	if s.running.Add(-1) != 0 {
		t.Error("the number of running commands is wrong")
	}
}

// Every file operation looks whether the way to the server is still the same. A key in Bitwarden
// is not read for that.
func TestV14632RouteWithABitwardenKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Bitwarden CLI of this test is a shell script")
	}
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14632-bwroute", false)
	target, bastion := u.addConnection("bw-target", "192.0.2.1:22"), u.addConnection("bw-bastion", "192.0.2.2:22")
	polExec(t, `UPDATE connections SET jump_conn_id=? WHERE id=?`, bastion, target)
	polExec(t, `UPDATE connections SET auth_method='BITWARDEN', options=? WHERE id=?`, `{"bitwarden_item":"5b1c6f0e-0000-4000-8000-000000000001"}`, bastion)
	dir := t.TempDir()
	called := filepath.Join(dir, "called")
	if err := os.WriteFile(filepath.Join(dir, "bw"), []byte("#!/bin/sh\ntouch '"+called+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRM_BITWARDEN_CLI", filepath.Join(dir, "bw"))
	s := bitwardenState(u.userID)
	s.mu.Lock()
	s.key, s.used = "demo-session", time.Now()
	s.mu.Unlock()
	t.Cleanup(func() { s.mu.Lock(); s.key = ""; s.mu.Unlock() })
	c, err := loadConnectionRaw(target)
	if err != nil {
		t.Fatal(err)
	}
	first := routeFingerprint(c)
	if again := routeFingerprint(c); first == "" || again != first {
		t.Errorf("the same route: %q, %q", first, again)
	}
	if _, err := os.Stat(called); err == nil {
		t.Error("the Bitwarden CLI ran")
	}
	polExec(t, `UPDATE connections SET options=? WHERE id=?`, `{"bitwarden_item":"5b1c6f0e-0000-4000-8000-000000000002"}`, bastion)
	if routeFingerprint(c) == first {
		t.Error("another key of the jump host does not count")
	}
}
