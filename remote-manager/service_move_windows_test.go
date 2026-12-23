//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestWindowsMoveIntoProgramFiles runs the real program as a Windows service from a folder that
// others can write to, presses "Install there now" over its API and looks at what came out. It
// writes to Program Files and ProgramData, so it runs only where WRM_TEST_INSTALL=1 says that
// this computer is there for tests.
func TestWindowsMoveIntoProgramFiles(t *testing.T) {
	if os.Getenv("WRM_TEST_INSTALL") != "1" {
		t.Skip("WRM_TEST_INSTALL is not 1")
	}
	const name, port = "wrm_ci_move", "18791"
	data, program := systemServiceDataDir(), programFilesDir()
	for _, d := range []string{data, program} {
		if _, err := os.Stat(d); err == nil {
			t.Fatalf("%s is already there", d)
		}
	}
	old, err := os.MkdirTemp(os.Getenv("SystemDrive")+`\`, "wrm-old-") // everybody signed in may write below C:\
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(old, "wrm-old.exe")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	if out, err := exec.Command("icacls", old, "/grant", "*S-1-5-32-545:(OI)(CI)M").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	recording := filepath.Join(old, "recordings", "2026", "12", "a.cast.gz")
	os.MkdirAll(filepath.Dir(recording), 0o700)
	os.WriteFile(recording, []byte("recording"), 0o600)
	envFile := filepath.Join(old, name+".env")
	oldDB := filepath.Join(old, "remote_manager.db")
	if err := os.WriteFile(envFile, []byte(formatEnvFile(name, map[string]string{"DB_PATH": oldDB, "LISTEN_ADDR": "127.0.0.1:" + port})), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name="+name, "dir=in", "action=allow", "program="+exe, "profile=private").CombinedOutput(); err != nil {
		t.Fatalf("firewall rule: %v %s", err, out)
	}

	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	s := serviceSpec{Name: name, Exe: exe, WorkDir: old, EnvFile: envFile}
	ws, err := m.CreateService(name, exe, mgr.Config{DisplayName: name, StartType: mgr.StartManual}, serviceArgs(s, svcWindows)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ws.Control(svc.Stop)
		for i := 0; i < 60; i++ {
			if st, err := ws.Query(); err != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(time.Second)
		}
		ws.Delete()
		ws.Close()
		if t.Failed() {
			for _, d := range []string{old, data} {
				if b, err := os.ReadFile(filepath.Join(d, name+"-service.log")); err == nil {
					t.Logf("log in %s:\n%s", d, b)
				}
			}
		}
		exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name).Run()
		for _, d := range []string{old, data, program} { // all three were made by this test
			os.RemoveAll(d)
		}
	})
	if err := ws.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: time.Second}}, 3600); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		t.Fatal(err)
	}
	if err := ws.Start(); err != nil {
		t.Fatal(err)
	}

	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	base := "http://127.0.0.1:" + port
	call := func(method, path string, body, into interface{}) (int, string) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		req.Header.Set("X-WRM-Request", "1")
		resp, err := c.Do(req)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if into != nil {
			json.Unmarshal(raw, into)
		}
		return resp.StatusCode, string(raw)
	}
	wait := func(what string, limit time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(limit); !ok(); time.Sleep(500 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited %s for %s", limit, what)
			}
		}
	}
	up := func() bool { code, _ := call("GET", "/api/version", nil, nil); return code == 200 }
	wait("the service in the old folder", 2*time.Minute, up)
	const user, pass = "ci-admin", "Ci-demo-only-4711"
	if code, out := call("POST", "/api/auth/register", map[string]string{"username": user, "password": pass}, nil); code != 200 && code != 201 {
		t.Fatalf("register: %d %s", code, out)
	}
	call("POST", "/api/auth/login", map[string]string{"username": user, "password": pass}, nil)
	if code, out := call("POST", "/api/auth/step-up", map[string]string{"password": pass}, nil); code != 200 {
		t.Fatalf("confirm: %d %s", code, out)
	}
	var view struct {
		Move *movePlan `json:"move"`
		Old  *struct {
			Files []string `json:"files"`
		} `json:"old"`
		MoveError string `json:"move_error"`
	}
	if code, out := call("GET", "/api/admin/safety", nil, &view); code != 200 || view.Move == nil || view.Move.Blocked != "" ||
		view.Move.Mode != "service" || !sameCleanPath(view.Move.DataTo, data) || !sameCleanPath(filepath.Dir(view.Move.ExeTo), program) {
		t.Fatalf("offer: %d %s", code, out)
	}
	oldKey := v1452FileKey(t, serviceEncryptionKeyPath(oldDB))
	if code, out := call("POST", "/api/admin/safety/move", nil, nil); code != 202 {
		t.Fatalf("move: %d %s", code, out)
	}
	wait("the stop", time.Minute, func() bool { return !up() })
	wait("the service in the new folder", 4*time.Minute, up)

	view.Move, view.Old = nil, nil
	code, out := call("GET", "/api/admin/safety", nil, &view)
	if code != 200 || view.Move != nil || view.Old == nil || len(view.Old.Files) < 4 {
		t.Fatalf("after the move: %d %s", code, out)
	}
	cfg, err := ws.Config()
	if err != nil || !strings.Contains(strings.ToLower(cfg.BinaryPathName), strings.ToLower(filepath.Join(program, "wrm-pro.exe"))) || strings.Contains(cfg.BinaryPathName, old) {
		t.Errorf("service command: %q %v", cfg.BinaryPathName, err)
	}
	newDB := filepath.Join(data, "remote_manager.db")
	if got := v1452FileKey(t, serviceEncryptionKeyPath(newDB)); !bytes.Equal(got, oldKey) {
		t.Error("another key")
	}
	if b, err := os.ReadFile(filepath.Join(data, "recordings", "2026", "12", "a.cast.gz")); err != nil || string(b) != "recording" {
		t.Errorf("recording: %q %v", b, err)
	}
	for _, p := range []string{data, newDB, serviceEncryptionKeyPath(newDB), filepath.Join(data, "recordings", "2026", "12", "a.cast.gz")} {
		sddl, err := windowsPathSDDL(p)
		if err != nil {
			t.Fatal(err)
		}
		if read, write := windowsOthersAccess(sddl); read || write {
			t.Errorf("others can open %s: %s", p, sddl)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rules, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
		`Get-NetFirewallApplicationFilter | Where-Object { $_.Program -ieq '`+filepath.Join(program, "wrm-pro.exe")+`' } | Get-NetFirewallRule | ForEach-Object { "$($_.Direction) $($_.Action) $($_.Profile)" }`).Output()
	if err != nil || strings.TrimSpace(string(rules)) != "Inbound Allow Private" {
		t.Errorf("firewall rules of the new program: %q %v", rules, err)
	}

	// The old copies go when the administrator says so, with a new confirmation if needed.
	if code, out := call("POST", "/api/admin/safety/delete-old", nil, nil); code != 200 {
		t.Fatalf("delete the old copies: %d %s", code, out)
	}
	for _, p := range []string{oldDB, serviceEncryptionKeyPath(oldDB), filepath.Join(old, "recordings")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there", p)
		}
	}
	if !up() {
		t.Error("WRM does not answer after the old copies were deleted")
	}
}
