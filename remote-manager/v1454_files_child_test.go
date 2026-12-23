package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// v1454Programs puts fake programs first in PATH. Each appends its arguments and environment
// to the returned file.
func v1454Programs(t *testing.T, names ...string) (dir, dump string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
	dir = t.TempDir()
	dump = filepath.Join(dir, "dump.txt")
	for _, n := range names {
		script := "#!/bin/sh\n{ echo \"== " + n + " $*\"; env; } >> '" + dump + "'\n"
		if err := os.WriteFile(filepath.Join(dir, n), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir, dump
}

// No program that WRM starts gets WRM's secrets; what it needs stays.
func TestV1454FilesChildEnvironment(t *testing.T) {
	newTestServer(t)
	dir, dump := v1454Programs(t, "ping", "docker", "ollama", "ipmitool", "wrm")
	for k, v := range map[string]string{"ENCRYPTION_KEY": "LEAK-1", "WRM_KEYSTORE_TOKEN": "LEAK-2", "WRM_SMTP_PASSWORD": "LEAK-3", "HTTPS_KEY_FILE": "LEAK-4",
		"AWS_SECRET_ACCESS_KEY": "LEAK-5", "HTTPS_PROXY": "http://proxy.example.com:3128", "DOCKER_CONTEXT": "f54-context", "OLLAMA_MODELS": "/f54/models", "LC_ALL": "C"} {
		t.Setenv(k, v)
	}
	oldIPMI, oldCLI := ipmitoolPath, guacdDockerCLI
	ipmitoolPath, guacdDockerCLI = filepath.Join(dir, "ipmitool"), func() string { return filepath.Join(dir, "docker") }
	t.Cleanup(func() { ipmitoolPath, guacdDockerCLI = oldIPMI, oldCLI })
	ctx := context.Background()
	for _, c := range []struct {
		name string
		run  func()
		want []string
	}{
		{"ping", func() { localCommand(20*time.Second, "ping", "-c", "1", "192.0.2.1") }, []string{"PATH=", "LC_ALL=C"}},
		{"medium", func() { mediumCommand(ctx, dir, filepath.Join(dir, "docker"), "version") }, []string{"DOCKER_CONTEXT=f54-context", "HTTPS_PROXY=http://proxy.example.com:3128", "PIP_DISABLE_PIP_VERSION_CHECK=1"}},
		{"guacd", func() { guacdDockerCommand(ctx, "version") }, []string{"DOCKER_CONTEXT=f54-context", "PATH=" + dir + ":"}},
		{"ollama pull", func() { ollamaRun(ctx, filepath.Join(dir, "ollama"), "pull", "x") }, []string{"OLLAMA_MODELS=/f54/models"}},
		{"ipmitool", func() {
			runIPMI(Connection{}, bmcConfig{Type: "ipmi", Host: "192.0.2.9", Username: "ADMIN", Password: "f54-bmc"}, "mc", "info")
		}, []string{"IPMI_PASSWORD=f54-bmc"}},
		{"version probe", func() { probeBinaryVersion(filepath.Join(dir, "wrm")) }, []string{"WRM_VERSION_PROBE=1"}},
	} {
		os.Remove(dump)
		c.run()
		b, _ := os.ReadFile(dump)
		if len(b) == 0 {
			t.Errorf("%s: the fake program did not run", c.name)
			continue
		}
		if s := regexp.MustCompile(`(?m)^.*LEAK-\d.*$`).FindAllString(string(b), -1); s != nil {
			t.Errorf("%s got WRM's secrets: %v", c.name, s)
		}
		for _, w := range c.want {
			if !strings.Contains("\n"+string(b), "\n"+w) {
				t.Errorf("%s misses %s:\n%s", c.name, w, b)
			}
		}
	}
	for _, kv := range mdBuildEnv() {
		if strings.Contains(kv, "LEAK-") && !strings.Contains(kv, "LEAK-5") { // AWS_* is WRM's own only with that key store
			t.Errorf("a build gets %s", kv)
		}
	}
}

// Every program is started through childCommand, and nothing else copies the environment.
func TestV1454FilesChildCommandEverywhere(t *testing.T) {
	allowed := map[string]string{
		"child_env.go exec.CommandContext": "childCommand itself",
		"child_env.go os.Environ":          "the allow list",
		"service_windows.go exec.Command":  "execBinary starts WRM itself",
		"service_unix.go syscall.Exec":     "execBinary replaces this process with WRM",
		"service_unix.go os.Environ":       "execBinary",
		"service.go os.Environ":            "reads WRM_* for the service file, starts nothing",
		"rotation_list.go os.Environ":      "lists the names of secrets, starts nothing",
		"env_names.go os.Environ":          "lists unknown names, starts nothing",
	}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 100 {
		t.Fatalf("source files: %d %v", len(files), err)
	}
	watched := map[string]bool{"exec.Command": true, "exec.CommandContext": true, "exec.Cmd": true, "os.Environ": true, "os.StartProcess": true,
		"syscall.Exec": true, "syscall.ForkExec": true, "syscall.StartProcess": true}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		report := func(n ast.Expr) {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return
			}
			if name := pkg.Name + "." + sel.Sel.Name; watched[name] && allowed[f+" "+name] == "" {
				t.Errorf("%s uses %s: start programs with childCommand (child_env.go), it keeps WRM's secrets out of their environment", fset.Position(n.Pos()), name)
			}
		}
		ast.Inspect(af, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				report(n.Fun)
			case *ast.CompositeLit:
				report(n.Type)
			}
			return true
		})
	}
}

// v1454Holder is a script whose background child holds the output open and writes its
// process id to pidFile. The returned function ends that child and reports whether it ran.
func v1454Holder(t *testing.T) (script string, alive func() bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	pid := func() int {
		b, _ := os.ReadFile(pidFile)
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	t.Cleanup(func() {
		if p := pid(); p > 1 {
			if pr, err := os.FindProcess(p); err == nil {
				pr.Kill()
			}
		}
	})
	alive = func() bool {
		p := pid()
		if p <= 1 {
			t.Fatal("the background child did not start")
		}
		pr, err := os.FindProcess(p)
		return err == nil && pr.Signal(syscall.Signal(0)) == nil && !v1454Zombie(p)
	}
	return "sleep 300 & echo $! > '" + pidFile + "'; echo done", alive
}

// v1454Zombie reports a process that has ended but was not collected by its parent yet.
func v1454Zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, rest, _ := strings.Cut(string(b), ") ")
	return strings.HasPrefix(rest, "Z")
}

// A background process that holds the output does not hold WRM: neither after the program
// has ended nor after its time is over. Without the limit these calls take 300 seconds.
func TestV1454FilesChildOutputIsNotAwaitedForever(t *testing.T) {
	newTestServer(t)
	script, _ := v1454Holder(t)
	limit := 60 * time.Second
	start := time.Now()
	if out, err := localCommand(20*time.Second, "sh", "-c", script); err != nil || strings.TrimSpace(out) != "done" {
		t.Errorf("program with a background child: %q %v", out, err)
	}
	script2, _ := v1454Holder(t)
	if _, err := localCommand(500*time.Millisecond, "sh", "-c", script2+"; wait"); err == nil || !strings.Contains(err.Error(), "stopped after") {
		t.Errorf("timeout: %v", err)
	}
	script3, _ := v1454Holder(t)
	if out, err := ollamaRun(context.Background(), "sh", "-c", script3); strings.TrimSpace(out) != "done" {
		t.Errorf("ollama: %q %v", out, err)
	}
	if d := time.Since(start); d > limit {
		t.Errorf("the calls took %s", d.Round(time.Second))
	}
}

// A host build that leaves something running succeeds at once, and what it left is ended.
func TestV1454FilesBuildLeavesNothingRunning(t *testing.T) {
	newTestServer(t)
	if ok, why := mdHostBuildSupported(); !ok {
		t.Skip(why)
	}
	script, alive := v1454Holder(t)
	start := time.Now()
	out, err := mdBuildOnHost(mdTestTree(t, map[string]string{"a.txt": "x"}), &mdProject{Name: "demo-web", SourceDir: ".", Build: &script})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	out.Close()
	if d := time.Since(start); d > 60*time.Second {
		t.Errorf("the build took %s", d.Round(time.Second))
	}
	waitUntil(t, "end of the background process", func() bool { return !alive() })
}
