package main

import (
	"testing"
)

// v14.24.0: connection sandbox Phase 0/A — safe defaults, shell layering and desktop
// clipboard/file transfer opt-in.
func TestV1424ConnectionSandboxDefaults(t *testing.T) {
	want := map[string]string{
		"terminal_clipboard_write": "0",
		"terminal_links":           "confirm",
		"terminal_inline_images":   "0",
		"desktop_clipboard":        "0",
		"desktop_file_transfer":    "0",
		"tunnel_remote_forward":    "off",
	}
	for key, v := range want {
		spec, ok := settingSpecFor(key)
		if !ok || spec.Default != v {
			t.Errorf("%s default = %q, want %q", key, spec.Default, v)
		}
	}
	for _, key := range []string{"terminal_clipboard_write", "terminal_inline_images", "desktop_clipboard", "desktop_file_transfer"} {
		if levelNeed("business", key) != "0" || levelNeed("enterprise", key) != "0" {
			t.Errorf("%s is not forced off at Business/Enterprise: %q %q", key, levelNeed("business", key), levelNeed("enterprise", key))
		}
	}
	if levelNeed("business", "terminal_links") != "confirm" || levelNeed("enterprise", "terminal_links") != "confirm" {
		t.Errorf("terminal_links level requirement: %q %q", levelNeed("business", "terminal_links"), levelNeed("enterprise", "terminal_links"))
	}
}

func TestV1424DesktopClipboardAndFileDefaults(t *testing.T) {
	oldClip, oldFile := getSetting("desktop_clipboard"), getSetting("desktop_file_transfer")
	t.Cleanup(func() {
		setSetting("desktop_clipboard", oldClip)
		setSetting("desktop_file_transfer", oldFile)
	})

	setSetting("desktop_clipboard", "0")
	setSetting("desktop_file_transfer", "0")
	if desktopClientOpAllowed("clipboard") || desktopClientOpAllowed("file") || desktopClientOpAllowed("put") || desktopClientOpAllowed("get") {
		t.Fatal("desktop clipboard/file transfer allowed by default")
	}
	if !desktopClientOpAllowed("key") {
		t.Fatal("desktop keyboard input was blocked")
	}
	c := Connection{Protocol: "RDP"}
	p := guacParams(c, map[string]string{"clipboard": "true", "audio": "true"}, "10.0.0.1", 3389, "UTC")
	if p["disable-copy"] != "true" || p["disable-paste"] != "true" {
		t.Fatalf("desktop clipboard enabled while policy is off: %v", p)
	}
	if p["disable-audio"] != "" {
		t.Fatalf("explicit connection audio opt-in was not honoured: %q", p["disable-audio"])
	}
	p = guacParams(c, nil, "10.0.0.1", 3389, "UTC")
	if p["disable-audio"] != "true" {
		t.Fatalf("desktop audio is on by default: %q", p["disable-audio"])
	}

	setSetting("desktop_clipboard", "1")
	if !desktopClientOpAllowed("clipboard") {
		t.Fatal("desktop clipboard still blocked after administrator opt-in")
	}
	p = guacParams(c, map[string]string{"clipboard": "false"}, "10.0.0.1", 3389, "UTC")
	if p["disable-copy"] != "true" || p["disable-paste"] != "true" {
		t.Fatal("connection with its clipboard switch off got clipboard access")
	}
	p = guacParams(c, map[string]string{"clipboard": "true"}, "10.0.0.1", 3389, "UTC")
	if p["disable-copy"] != "" || p["disable-paste"] != "" {
		t.Fatalf("setting and connection switch did not enable clipboard: %v", p)
	}
	p = guacParams(Connection{Protocol: "VNC"}, map[string]string{"clipboard": "true"}, "10.0.0.1", 5900, "UTC")
	if p["disable-copy"] != "" || p["disable-paste"] != "" {
		t.Fatalf("VNC double opt-in did not enable clipboard: %v", p)
	}

	setSetting("desktop_file_transfer", "1")
	if !desktopClientOpAllowed("file") || !desktopClientOpAllowed("put") || !desktopClientOpAllowed("get") {
		t.Fatal("desktop file transfer still blocked after administrator opt-in")
	}
}

func TestV1424SandboxPolicyInMeAndTunnels(t *testing.T) {
	srv := newTestServer(t)
	user := newTestUser(t, srv, "sandbox-user", false)
	var me map[string]interface{}
	if code := user.jsonDo("GET", "/api/auth/me", nil, &me); code != 200 {
		t.Fatalf("me: %d", code)
	}
	pol, _ := me["policy"].(map[string]interface{})
	if pol["terminal_links"] != "confirm" || pol["terminal_clipboard_write"] != false || pol["terminal_inline_images"] != false ||
		pol["desktop_clipboard"] != false || pol["desktop_file_transfer"] != false {
		t.Fatalf("me policy: %v", pol)
	}
	old := getSetting("tunnel_remote_forward")
	t.Cleanup(func() { setSetting("tunnel_remote_forward", old) })
	setSetting("tunnel_remote_forward", "off")
	d := &tunnelDef{Name: "rf", Kind: "remote", BindHost: "127.0.0.1", BindPort: 9090, TargetHost: "localhost", TargetPort: 22}
	if err := validateTunnelDef(d, user.userID); err == nil {
		t.Fatal("remote port forwarding accepted while policy is off")
	}
}
