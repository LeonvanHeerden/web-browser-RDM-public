package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestV1458ServiceCommands: the installer prints commands that work as they are, with its own
// program, environment file and account.
func TestV1458ServiceCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the printed shell commands")
	}
	dir := filepath.Join(t.TempDir(), "it's here")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "wrm-pro-v1.2.3-linux-amd64")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s|' \"$@\"\n"), 0o700); err != nil { // #nosec G306 -- a fake program
		t.Fatal(err)
	}
	s := serviceSpec{Name: "wrm", Exe: exe, EnvFile: filepath.Join(dir, "wrm.env"), User: "ana"}
	text := serviceCommandsText(s, "linux")
	var commands []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "  sudo ") {
			commands = append(commands, strings.TrimSpace(l))
		}
	}
	if len(commands) != 3 || commands[2] != "sudo -u ana wrm …" {
		t.Fatalf("commands %q", commands)
	}
	bin := t.TempDir()
	run := func(command string) string {
		t.Helper()
		command = strings.ReplaceAll(strings.TrimPrefix(command, "sudo "), "/usr/local/bin/", shQuote(bin)+"/")
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
		return string(out)
	}
	run(commands[0])
	run(commands[0]) // again after an update
	if got, want := run(commands[1]), "-env-file|"+s.EnvFile+"|-doctor|"; got != want {
		t.Errorf("the program got %q, want %q", got, want)
	}

	s.User = ""
	if text := serviceCommandsText(s, "linux"); strings.Contains(text, "sudo -u") {
		t.Errorf("a service that runs as root:\n%s", text)
	}
	win := serviceCommandsText(serviceSpec{Exe: `C:\Program Files\WRM\wrm's.exe`, EnvFile: `C:\ProgramData\WRM\wrm.env`}, "windows")
	for _, want := range []string{`Set-Alias wrm 'C:\Program Files\WRM\wrm''s.exe'`, `wrm -env-file 'C:\ProgramData\WRM\wrm.env' -doctor`} {
		if !strings.Contains(win, want) {
			t.Errorf("Windows: %q is missing in\n%s", want, win)
		}
	}
}

// TestV1458GuidesAccount: no guide uses the account "wrm", which the installer does not make,
// and those that call the program "wrm" as root say how to get that name.
func TestV1458GuidesAccount(t *testing.T) {
	files, _ := filepath.Glob("../docs/*.md")
	help, _ := filepath.Glob("help/*/*.md")
	files = append(files, help...)
	if len(files) < 50 {
		t.Fatalf("%d files", len(files))
	}
	account := regexp.MustCompile(`sudo -u wrm\b|--user wrm\b`)
	for _, f := range files {
		if n := filepath.Base(f); n == "UPGRADING.md" || n == "WHATS-NEW.md" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if m := account.FindString(text); m != "" {
			t.Errorf("%s: %q: -install-service makes no such account", f, m)
		}
		if strings.Contains(text, "wrm -env-file ") && !strings.Contains(text, "/usr/local/bin/wrm") {
			t.Errorf("%s calls the program \"wrm\", but does not say where the name comes from", f)
		}
	}
}
