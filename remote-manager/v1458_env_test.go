package main

import (
	"bytes"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// v1458NotVariables look like variables in the sources, but are marks in the output of commands
// that WRM runs on servers, variables of such a script itself, or examples.
var v1458NotVariables = strings.Fields(`
	WRM_ADDED WRM_ALREADY WRM_BEGIN WRM_BRIDGE_EOF WRM_BUSY WRM_CA WRM_CHANGED WRM_DATE_FORMATS WRM_DEMO_TOKEN
	WRM_DEMO_TOKEN_FILE WRM_DONE WRM_END WRM_EXISTS WRM_FILE WRM_GONE WRM_HOSTNAME WRM_LINK WRM_LOCKED WRM_META
	WRM_NOFILE WRM_NONE WRM_NOREAD WRM_NOTFILE WRM_NOT_MINE WRM_N_BODY WRM_N_TITLE WRM_N_URL WRM_OK WRM_OUTSIDE
	WRM_Q WRM_RELEASED WRM_REMOVED WRM_REPORT_TOKEN WRM_RUNTIME_DONE WRM_SERVICES WRM_TOOBIG`)

// TestV1458EnvNames: every WRM_* name in the sources, the scripts, docker-compose.yml and the
// documentation is known to the check at the start. Without this a correct variable would be
// called unknown.
func TestV1458EnvNames(t *testing.T) {
	name := regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(WRM_[A-Z0-9_]*[A-Z0-9])(?:[^A-Za-z0-9_*…<{]|$)`)
	// Documents of the past name variables of the past.
	skip := []string{"CHANGELOG.md", "RELEASE_NOTES.md", "UPGRADING.md", "WHATS-NEW.md", "ROADMAP.md"}
	known, told := map[string]bool{}, map[string]bool{}
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !oneOf(filepath.Ext(p), ".go", ".js", ".cjs", ".mjs", ".sh", ".ps1", ".py", ".yml", ".yaml", ".html", ".md", ".json", "") ||
			strings.HasSuffix(p, "_test.go") || slices.Contains(skip, d.Name()) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			return err
		}
		for _, m := range name.FindAllSubmatch(b, -1) {
			n := string(m[1])
			known[n] = true
			if !wrmEnvKnown(n, "1") && !slices.Contains(v1458NotVariables, n) && !strings.HasPrefix(n, "WRM_CA_") && !strings.HasPrefix(n, "WRM_REAL_") && !told[n] {
				told[n] = true
				t.Errorf("%s names %s: add it to wrmEnvNames in env_names.go when WRM or one of its scripts reads it", p, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range wrmEnvNames {
		if !known[n] {
			t.Errorf("nothing names %s any more: remove it from wrmEnvNames", n)
		}
	}
	for _, n := range []string{"WRM_TURN_RELAY_PORTS", "WRM_TRUSTED_PROXIES", "WRM_KEYSTORE_TOKEN_FILE", "WRM_JIT_ENABLED"} {
		if !known[n] {
			t.Errorf("the search does not find %s", n)
		}
	}
}

func TestV1458UnknownEnv(t *testing.T) {
	got := unknownEnvNames([]string{
		"WRM_JIT_ENABLE=1", "WRM_ZZ=secret-value", "WRM_JIT_ENABLED=1", "WRM_NODE=a", "WRM_KEYSTORE=aws-kms", "WRM_ADDON_SECRET_API=x",
		"WRM_EMPTY=", "PATH=/bin", "WRMX=1", "WRM_PORT=8443",
		// a Kubernetes service "wrm"
		"WRM_SERVICE_HOST=10.0.0.1", "WRM_SERVICE_PORT=8080", "WRM_SERVICE_PORT_HTTP=8080", "WRM_PRO_PORT=tcp://10.0.0.1:8080",
		"WRM_PORT_8080_TCP=tcp://10.0.0.1:8080", "WRM_PORT_8080_TCP_PROTO=tcp", "WRM_PORT_8080_TCP_ADDR=10.0.0.1",
	})
	if want := []string{"WRM_JIT_ENABLE", "WRM_PORT", "WRM_ZZ"}; !slices.Equal(got, want) {
		t.Errorf("unknown: %v, want %v", got, want)
	}

	var b bytes.Buffer
	log.SetOutput(&b)
	defer log.SetOutput(os.Stderr)
	t.Setenv("WRM_V1458_MISSPELLED", "secret-value")
	warnUnknownEnv()
	log.SetOutput(os.Stderr)
	if s := b.String(); !strings.Contains(s, "WRM_V1458_MISSPELLED") || strings.Contains(s, "secret-value") {
		t.Errorf("log: %q", s)
	}
}
