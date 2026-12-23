package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ─── PROGRAMS THAT WRM STARTS ────────────────────────
//
// WRM's environment holds its secrets (ENCRYPTION_KEY, the login of the key store, WRM_*
// passwords). A program that WRM starts gets an allow list of it, never os.Environ(): some
// run for a long time and listen on the network (ollama serve), some run code of third
// parties (pip, Docker plugins).

var childEnvNames = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields(`PATH HOME USER LOGNAME SHELL LANG LANGUAGE TZ TERM TMPDIR TEMP TMP
		DBUS_SESSION_BUS_ADDRESS SSH_AUTH_SOCK LD_LIBRARY_PATH
		HTTP_PROXY HTTPS_PROXY NO_PROXY ALL_PROXY http_proxy https_proxy no_proxy all_proxy
		SSL_CERT_FILE SSL_CERT_DIR REQUESTS_CA_BUNDLE CURL_CA_BUNDLE NODE_EXTRA_CA_CERTS
		CONTAINER_HOST CONTAINERS_CONF REGISTRY_AUTH_FILE
		PREFIX LD_PRELOAD
		SYSTEMROOT SYSTEMDRIVE WINDIR COMSPEC PATHEXT OS PROGRAMFILES PROGRAMFILES(X86) PROGRAMW6432
		COMMONPROGRAMFILES COMMONPROGRAMFILES(X86) COMMONPROGRAMW6432 PROGRAMDATA ALLUSERSPROFILE
		APPDATA LOCALAPPDATA USERPROFILE USERNAME USERDOMAIN COMPUTERNAME HOMEDRIVE HOMEPATH PUBLIC
		PSMODULEPATH NUMBER_OF_PROCESSORS`) {
		m[n] = true
	}
	return m
}()

// ANDROID_, PREFIX and LD_PRELOAD are for Termux.
var childEnvPrefixes = []string{"LC_", "XDG_", "DOCKER_", "BUILDX_", "BUILDKIT_", "PIP_", "ANDROID_", "PROCESSOR_"}

// inheritEnv returns the variables of WRM's environment that keep accepts.
func inheritEnv(keep func(name string) bool) []string {
	var out []string
	for _, kv := range os.Environ() {
		n, _, ok := strings.Cut(kv, "=")
		if runtime.GOOS == "windows" {
			n = strings.ToUpper(n)
		}
		if ok && keep(n) {
			out = append(out, kv)
		}
	}
	return out
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// childEnv is the environment of a program that WRM starts: the allow list and extra
// (NAME=value). docker run -e NAME takes the value from here too, so it must be in extra.
func childEnv(extra ...string) []string {
	return append(inheritEnv(func(n string) bool { return childEnvNames[n] || hasAnyPrefix(n, childEnvPrefixes) }), extra...)
}

// childWaitDelay limits the wait for the output of a program that has ended or was stopped.
// Without a limit Run waits as long as any process it left behind holds the pipe, whatever
// the timeout of the context says.
const childWaitDelay = 5 * time.Second

// childCommand is exec.CommandContext for every program that WRM starts. A caller adds
// variables with cmd.Env = childEnv(…).
func childCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	// #nosec G204 -- callers use fixed programs or paths set by the administrator, and separate arguments
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = childEnv()
	cmd.WaitDelay = childWaitDelay
	return cmd
}

// dockerPathEnv puts the folder of the docker command first in PATH: Docker Desktop's
// credential helper is there.
func dockerPathEnv(cli string) string {
	return "PATH=" + filepath.Dir(cli) + string(os.PathListSeparator) + os.Getenv("PATH")
}
