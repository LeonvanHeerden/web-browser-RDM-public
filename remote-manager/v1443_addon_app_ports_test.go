package main

import (
	"net"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestAddonAppPortsAcceptLowAndSinglePort(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "0.0.0.0:65530")
	spec, ok := settingSpecFor("addon_app_ports")
	if !ok {
		t.Fatal("addon_app_ports setting missing")
	}
	good := []struct {
		in     string
		lo, hi uint16
	}{
		{"84", 84, 84},
		{"84-84", 84, 84},
		{"84-85", 84, 85},
		{"1-1000", 1, 1000},
		{"18780-18879", 18780, 18879},
		{" 84 ", 84, 84},
	}
	for _, tc := range good {
		got, err := validateSetting(spec, tc.in)
		if err != nil {
			t.Errorf("%q refused: %v", tc.in, err)
			continue
		}
		if got != strings.TrimSpace(tc.in) {
			t.Errorf("%q normalized to %q", tc.in, got)
		}
		lo, hi, err := parseAddonAppPorts(tc.in)
		if err != nil || lo != tc.lo || hi != tc.hi {
			t.Errorf("parse %q: %d-%d %v, want %d-%d", tc.in, lo, hi, err, tc.lo, tc.hi)
		}
	}
	bad := []string{"0", "65536", "85-84", "abc", "84-", "-84", "84-85-86", "1-65535", "65529-65531", "65530"}
	for _, in := range bad {
		if _, err := validateSetting(spec, in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	if _, err := validateSetting(spec, "65529-65531"); err == nil || !strings.Contains(err.Error(), "65530") {
		t.Errorf("own port error does not name port 65530: %v", err)
	}
	if v, err := validateSetting(spec, ""); err != nil || v != "" {
		t.Errorf("empty App ports must stay off: %q %v", v, err)
	}
	// Other port-range settings keep the 1024 minimum and range-only form.
	if _, _, err := parsePortRange("84-84"); err == nil {
		t.Error("parsePortRange accepted a low port")
	}
	if _, _, err := parsePortRange("49152-65535"); err != nil {
		t.Errorf("parsePortRange rejected 49152-65535: %v", err)
	}
}

func TestAddonAppBindFailureExplainsPort(t *testing.T) {
	if r := addonAppBindReason(syscall.EACCES, 84, false); !strings.Contains(r, "below 1024") || !strings.Contains(r, "CAP_NET_BIND_SERVICE") {
		t.Errorf("low-port permission reason: %q", r)
	}
	if r := addonAppBindReason(syscall.EADDRINUSE, 84, false); !strings.Contains(r, "already in use") {
		t.Errorf("port-in-use reason: %q", r)
	}
	if r := addonAppBindReason(nil, 84, true); !strings.Contains(r, "already in use") {
		t.Errorf("app-instance port reason: %q", r)
	}
}

func TestAddonAppSinglePortFailureMessage(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "127.0.0.1:65530")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot occupy a loopback port: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	old := getSetting("addon_app_ports")
	if _, err := setSetting("addon_app_ports", strconv.Itoa(port)); err != nil {
		t.Fatalf("single port setting: %v", err)
	}
	t.Cleanup(func() {
		addonAppStop(987654, "")
		setSetting("addon_app_ports", old)
	})
	_, err = addonAppEnsureListener(987654, &addonAppConf{ConnID: 1})
	if err == nil || !strings.Contains(err.Error(), "Port "+strconv.Itoa(port)) || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("single occupied port error = %v", err)
	}
}

func TestAddonLocalPortDenylistSinglePort(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "127.0.0.1:65530")
	old := getSetting("addon_app_ports")
	t.Cleanup(func() { setSetting("addon_app_ports", old) })
	if _, err := setSetting("addon_app_ports", "41700"); err != nil {
		t.Fatalf("single App port setting: %v", err)
	}
	if addonLocalPortRefused(41700) == nil {
		t.Error("a local instance may dial a single App port")
	}
	if addonLocalPortRefused(1023) == nil {
		t.Error("a local instance may dial a target port below 1024")
	}
	if err := addonLocalPortRefused(41701); err != nil {
		t.Errorf("neighbouring port refused: %v", err)
	}
}
