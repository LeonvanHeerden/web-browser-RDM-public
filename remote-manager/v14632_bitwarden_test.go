package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Bitwarden CLI comes with exactly the packages of the lock file: every one has a version, a
// strong checksum and the address of the npm registry, and the versions named elsewhere agree.
func TestV14632BitwardenPackagesAreLocked(t *testing.T) {
	read := func(name string, out interface{}) {
		t.Helper()
		b, err := bitwardenLockFiles.ReadFile("bitwarden_cli/" + name)
		if err != nil || json.Unmarshal(b, out) != nil {
			t.Fatal(name, err)
		}
	}
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	read("package.json", &pkg)
	if len(pkg.Dependencies) != 1 || pkg.Dependencies["@bitwarden/cli"] != bitwardenCLIVersion {
		t.Errorf("package.json asks for %v, WRM expects %s", pkg.Dependencies, bitwardenCLIVersion)
	}
	var lock struct {
		Packages map[string]struct {
			Version, Resolved, Integrity string
			Link                         bool
		} `json:"packages"`
	}
	read("package-lock.json", &lock)
	if got := lock.Packages["node_modules/@bitwarden/cli"].Version; got != bitwardenCLIVersion {
		t.Errorf("the lock file has version %q of the CLI", got)
	}
	if len(lock.Packages) < 100 {
		t.Errorf("only %d packages", len(lock.Packages))
	}
	for name, p := range lock.Packages {
		if name != "" && (p.Version == "" || p.Link || !strings.HasPrefix(p.Integrity, "sha512-") || !strings.HasPrefix(p.Resolved, "https://registry.npmjs.org/")) {
			t.Errorf("%s is not locked: %+v", name, p)
		}
	}
	docker, err := os.ReadFile("../Dockerfile")
	if err != nil {
		t.Skip("no Dockerfile here")
	}
	if !regexp.MustCompile(`npm ci --prefix /opt/bitwarden-cli [^\n]*--ignore-scripts`).Match(docker) || strings.Contains(string(docker), "npm install") {
		t.Error("the container image installs the CLI without the lock file")
	}
}

// An upgrade of WRM does not stop the connections with Bitwarden keys.
func TestV14632BitwardenEarlierRuntimeGoesOn(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DB_PATH", root+"/wrm.db")
	dir := bitwardenRuntimeRoot()
	os.MkdirAll(dir, 0o700)
	for _, name := range []string{"node", "bw.js"} {
		os.WriteFile(dir+"/"+name, []byte("x"), 0o700)
	}
	st := bitwardenRuntimeState{NodeVersion: bitwardenNodeVersion, CLIVersion: bitwardenCLIVersion, NodePath: "node", BWJSPath: "bw.js", LockSHA: bitwardenLockSum()}
	// One that an earlier WRM prepared (without lock_sha256 before v14.63.2) goes on working.
	for _, c := range []struct {
		lock, cli string
		outdated  bool
	}{{bitwardenLockSum(), bitwardenCLIVersion, false}, {"", bitwardenCLIVersion, true}, {"other", bitwardenCLIVersion, true}, {bitwardenLockSum(), "2025.1.0", true}} {
		st.LockSHA, st.CLIVersion = c.lock, c.cli
		os.WriteFile(dir+"/installed.json", jsonMarshal(st), 0o600)
		if _, ok := bitwardenRuntimeLoad(); !ok {
			t.Errorf("packages %q, CLI %s: not usable", c.lock, c.cli)
		}
		if s := bitwardenRuntimeStatus(); s["outdated"] != c.outdated || s["installed_cli_version"] != c.cli {
			t.Errorf("packages %q, CLI %s: status %v", c.lock, c.cli, s)
		}
	}
	os.Remove(dir + "/bw.js")
	if _, ok := bitwardenRuntimeLoad(); ok {
		t.Error("usable without its files")
	}
}
