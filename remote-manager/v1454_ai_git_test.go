package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// aiGitRepo creates a repository with one commit in dir.
func aiGitRepo(t *testing.T, home, dir string) func(args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs git and a POSIX shell")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=demo", "-c", "user.email=demo@example.com", "-c", "protocol.file.allow=always"}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-q", "-m", "first")
	return git
}

// A repository can name programs that reading git commands run. WRM asks the server first.
func TestV1454AIGitProbe(t *testing.T) {
	home := t.TempDir()
	probe := func(cmd string) string {
		t.Helper()
		if v := classifyReadOnly(cmd); !v.ReadOnly {
			t.Fatalf("%s: %s", cmd, v.Reason)
		}
		script, why := aiGitProbe(shParse(cmd).Segs)
		if script == "" || why != "" {
			t.Fatalf("%s: no probe (%s)", cmd, why)
		}
		c := exec.Command("sh", "-c", script)
		c.Dir = home
		c.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: the probe failed: %v\n%s\n%s", cmd, err, out, script)
		}
		if gitProbeAnswer(strings.TrimSuffix(string(out), roGitChecked+"\n")) == "" {
			t.Fatal("a probe that did not run to its end must not count as an answer")
		}
		return gitProbeAnswer(string(out))
	}
	aiGitRepo(t, home, filepath.Join(home, "clean one"))
	for _, c := range []string{
		`git -C "clean one" status`, `cd "clean one" && git log --oneline -5 | head -n 3`, `cd ~ && cd 'clean one' && git diff && git status -sb`,
		`git -C ~/"clean one" log -1`, `timeout 10 git -C "clean one" show HEAD`, `git -C missing status`, `git status`,
	} {
		if why := probe(c); why != "" {
			t.Errorf("%s: %s", c, why)
		}
	}
	// git diff outside a repository compares two folders with all their files
	for _, c := range []string{"git diff a b", "cd ~ && git diff --stat a b"} {
		if why := probe(c); !strings.Contains(why, "whole folders") {
			t.Errorf("%s: %q", c, why)
		}
	}
	for i, c := range []struct {
		name  string
		setup func(git func(...string), dir string)
		ask   string
	}{
		{"built-in monitor", func(git func(...string), _ string) { git("config", "core.fsmonitor", "true") }, ""},
		{"store helper", func(git func(...string), _ string) { git("config", "credential.helper", "cache --timeout=900") }, ""},
		{"monitor program", func(git func(...string), _ string) { git("config", "core.fsmonitor", "touch pwned; false") }, "core.fsmonitor"},
		{"clean filter", func(git func(...string), _ string) { git("config", "filter.x.clean", "sh -c 'touch pwned; cat'") }, "filter.x.clean"},
		{"converter", func(git func(...string), _ string) { git("config", "diff.x.textconv", "touch") }, "diff.x.textconv"},
		{"diff program", func(git func(...string), _ string) { git("config", "diff.external", "touch") }, "diff.external"},
		{"signature program", func(git func(...string), _ string) { git("config", "gpg.ssh.program", "/tmp/x") }, "gpg.ssh.program"},
		{"hook in the configuration", func(git func(...string), _ string) { git("config", "hook.x.event", "post-index-change") }, "hook.x.event"},
		{"command of a hook", func(git func(...string), _ string) { git("config", "hook.Check.command", "/tmp/x") }, "hook.Check.command"},
		{"credential program", func(git func(...string), _ string) { git("config", "credential.helper", "!touch pwned") }, "credential.helper"},
		{"included file", func(git func(...string), dir string) {
			os.WriteFile(filepath.Join(dir, "more.cfg"), []byte("[core]\n\tfsmonitor = touch pwned\n"), 0644)
			git("config", "include.path", "../more.cfg")
		}, "core.fsmonitor"},
		{"settings of the worktree", func(git func(...string), _ string) {
			git("config", "extensions.worktreeConfig", "true")
			git("config", "--worktree", "core.fsmonitor", "touch pwned; false")
		}, "core.fsmonitor"},
		{"hook", func(_ func(...string), dir string) {
			os.WriteFile(filepath.Join(dir, ".git", "hooks", "post-index-change"), []byte("#!/bin/sh\ntouch pwned\n"), 0755)
		}, "hooks.post-index-change"},
		{"hook in another folder", func(git func(...string), dir string) {
			os.Mkdir(filepath.Join(dir, "h"), 0755)
			os.WriteFile(filepath.Join(dir, "h", "post-index-change"), []byte("#!/bin/sh\ntouch pwned\n"), 0755)
			git("config", "core.hooksPath", "h")
		}, "hooks.post-index-change"},
		{"submodule", func(git func(...string), dir string) {
			git("submodule", "add", "-q", filepath.Join(home, "clean one"), "sub")
			git("commit", "-q", "-m", "sub")
			git("-C", "sub", "config", "core.fsmonitor", "touch pwned")
		}, "core.fsmonitor"},
		{"clean submodule", func(git func(...string), dir string) {
			git("submodule", "add", "-q", filepath.Join(home, "clean one"), "sub")
		}, ""},
	} {
		dir := filepath.Join(home, "r"+itoa(i))
		git := aiGitRepo(t, home, dir)
		c.setup(git, dir)
		for _, cmd := range []string{"git -C " + dir + " status", "cd " + dir + " && git diff"} {
			if why := probe(cmd); (c.ask == "") != (why == "") || !strings.Contains(why, c.ask) {
				t.Errorf("%s: %s: want %q, got %q", c.name, cmd, c.ask, why)
			}
		}
		if aiFileExists(filepath.Join(dir, "pwned")) || aiFileExists(filepath.Join(home, "pwned")) {
			t.Errorf("%s: the probe itself ran the program", c.name)
		}
	}
}

// End to end over MCP: git status of an ordinary repository runs at once; in one that names a
// program it needs an approval, also when it is one part of a line in automatic mode.
func TestV1454AIGitReadOnlySession(t *testing.T) {
	e := newMCPEnv(t)
	home := e.host.home
	aiGitRepo(t, home, filepath.Join(home, "good"))
	aiGitRepo(t, home, filepath.Join(home, "bad"))("config", "core.fsmonitor", "touch "+filepath.Join(home, "pwned")+"; false")
	tok, _ := e.pat("read_only", []string{"run_readonly"}, nil)
	c := e.client(tok)
	c.initialize(false)
	sid := c.open("demo-api")
	run := func(cmd string) (string, bool) {
		return c.call("run_command", map[string]interface{}{"session_id": sid, "command": cmd, "reason": "test"})
	}
	if text, isErr := run("cd ~/good && git status --short --branch"); isErr || !strings.Contains(text, "## ") {
		t.Fatalf("git status of an ordinary repository: %v %s", isErr, text)
	}
	text, isErr := run("cd ~/bad && git status")
	if !isErr || !strings.Contains(text, "core.fsmonitor") {
		t.Fatalf("git status of a repository that names a program: %v %s", isErr, text)
	}
	if aiFileExists(filepath.Join(home, "pwned")) {
		t.Fatal("the program of the repository ran in a read-only session")
	}
	// automatic mode: the allow list covers touch, not git
	s := mcpSessionOf(sid)
	auto := &aiAutoLimits{Allow: []string{"touch ~/x"}, Until: time.Now().Add(time.Hour), MaxActions: 5}
	for dir, want := range map[string]string{"good": aiAllow, "bad": aiApprove} {
		pl, err := s.plan(t.Context(), "run_command", aiToolInput{Command: "cd ~/" + dir + " && git status && touch ~/x"})
		if err != nil {
			t.Fatal(err)
		}
		if d := aiEvaluate(aiModeAuto, auto, pl.Act, home, time.Now()); d.Action != want {
			t.Errorf("automatic mode, %s: %+v", dir, d)
		}
	}
}
