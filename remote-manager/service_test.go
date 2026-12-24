package main

import (
	"crypto/sha256"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files in testdata/service")

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "service", name+".golden")
	if *updateGolden {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -run TestServiceFilesGolden -update-golden)", err)
	}
	if string(want) != got {
		t.Fatalf("%s differs from %s:\n--- got ---\n%s\n--- want ---\n%s", name, path, got, want)
	}
}

// TestServiceFilesGolden checks the service definitions for every OS against golden files.
func TestServiceFilesGolden(t *testing.T) {
	linux := serviceSpec{Name: "wrm", Exe: "/opt/wrm/wrm-pro-v11.7.0-linux-amd64", WorkDir: "/opt/wrm", DataDir: "/var/lib/wrm",
		EnvFile: "/var/lib/wrm/wrm.env", User: "wrm", Scope: "system", RWPaths: []string{"/opt/wrm", "/var/lib/wrm"},
		LogFile: "/var/lib/wrm/wrm-service.log"}
	checkGolden(t, "systemd.service", systemdUnit(linux))

	spaces := linux
	spaces.Exe, spaces.WorkDir, spaces.DataDir = "/srv/remote tools/wrm-pro-v11.7.0-linux-arm64", "/srv/remote tools", "/srv/remote tools"
	spaces.EnvFile, spaces.RWPaths, spaces.LowPort, spaces.User = "/srv/remote tools/wrm.env", []string{"/srv/remote tools"}, true, "ops"
	checkGolden(t, "systemd-spaces-lowport.service", systemdUnit(spaces))

	mac := serviceSpec{Name: "wrm", Exe: "/Users/demo/wrm/wrm-pro-v11.7.0-darwin-arm64", WorkDir: "/Users/demo/wrm", DataDir: "/Users/demo/wrm",
		EnvFile: "/Users/demo/wrm/wrm.env", User: "demo", Scope: "system", LogFile: "/Users/demo/wrm/wrm-service.log"}
	checkGolden(t, "launchd-daemon.plist", launchdPlist(mac))
	mac.Scope = "user"
	checkGolden(t, "launchd-agent.plist", launchdPlist(mac))

	bsd := serviceSpec{Name: "wrm", Exe: "/usr/local/wrm/wrm-pro-v11.7.0-freebsd-amd64", WorkDir: "/usr/local/wrm", DataDir: "/var/db/wrm",
		EnvFile: "/var/db/wrm/wrm.env", User: "wrm", LogFile: "/var/db/wrm/wrm-service.log"}
	checkGolden(t, "freebsd.rc", freebsdRCScript(bsd))
	bsd.Exe = "/usr/local/wrm/wrm-pro-v11.7.0-openbsd-amd64"
	checkGolden(t, "openbsd.rc", openbsdRCScript(bsd))

	win := serviceSpec{Name: "wrm", Exe: `C:\Program Files\WRM\wrm-pro-v11.7.0-windows-amd64.exe`, WorkDir: `C:\ProgramData\WRM`,
		DataDir: `C:\ProgramData\WRM`, EnvFile: `C:\ProgramData\WRM\wrm.env`, LogFile: `C:\ProgramData\WRM\wrm-service.log`}
	checkGolden(t, "windows.txt", windowsServiceConfig(win))

	env := formatEnvFile("wrm", map[string]string{"PORT": "8443", "DB_PATH": "/var/lib/wrm/remote_manager.db", "HTTPS_SELF_SIGNED": "1",
		"WRM_UPDATE_CHECK": "off", "WRM_GIT_BACKUP_WORDS": `a "quoted" value`})
	checkGolden(t, "wrm.env", env)
}

func TestEnvFileRoundTrip(t *testing.T) {
	in := map[string]string{"A": "plain", "B": "with spaces", "C": `quote " and back\slash`, "D": "$HOME#x", "E": "ünïcode"}
	out := parseEnvFile(formatEnvFile("wrm", in))
	for k, v := range in {
		if out[k] != v {
			t.Fatalf("%s: got %q, want %q", k, out[k], v)
		}
	}
	got := parseEnvFile("# comment\nexport X=1\r\nY = 'single quoted'\nbad line\n=empty\n")
	if got["X"] != "1" || got["Y"] != "single quoted" || len(got) != 2 {
		t.Fatalf("parse: %v", got)
	}

	dir := t.TempDir()
	f := filepath.Join(dir, "wrm.env")
	os.WriteFile(f, []byte("WRM_TEST_ENV_A=from-file\nWRM_TEST_ENV_B=from-file\n"), 0o600)
	t.Setenv("WRM_TEST_ENV_A", "from-environment")
	os.Unsetenv("WRM_TEST_ENV_B")
	defer os.Unsetenv("WRM_TEST_ENV_B")
	if err := loadEnvFile(f); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("WRM_TEST_ENV_A") != "from-environment" || os.Getenv("WRM_TEST_ENV_B") != "from-file" {
		t.Fatalf("environment wins over the file: A=%q B=%q", os.Getenv("WRM_TEST_ENV_A"), os.Getenv("WRM_TEST_ENV_B"))
	}
}

func TestServiceEnvironmentAndSpec(t *testing.T) {
	t.Setenv("PORT", "443")
	t.Setenv("WRM_UPDATE_CHECK", "off")
	t.Setenv("WRM_SWITCHED_FROM", "/old/binary")
	env := serviceEnvironment("/data/remote_manager.db")
	if env["DB_PATH"] != "/data/remote_manager.db" || env["PORT"] != "443" || env["WRM_UPDATE_CHECK"] != "off" {
		t.Fatalf("env: %v", env)
	}
	if _, ok := env["WRM_SWITCHED_FROM"]; ok {
		t.Fatal("WRM_SWITCHED_FROM must not reach the service")
	}

	dir := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(dir) })
	t.Setenv("DB_PATH", filepath.Join(dir, "remote_manager.db"))
	s, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if s.EnvFile != filepath.Join(dir, "wrm_test.env") || s.DataDir != dir || !s.LowPort || s.Scope != "system" {
		t.Fatalf("spec: %+v", s)
	}
	fi, err := os.Stat(s.EnvFile)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("env file mode %v", fi.Mode().Perm())
	}
	data, _ := os.ReadFile(s.EnvFile)
	if got := parseEnvFile(string(data)); got["DB_PATH"] != filepath.Join(dir, "remote_manager.db") || got["PORT"] != "443" {
		t.Fatalf("env file: %s", data)
	}
	for _, bad := range []string{"", "1wrm", "wrm-pro", "wrm service", strings.Repeat("a", 41)} {
		if _, err := buildServiceSpec(serviceOptions{Name: bad, DataDir: dir}); err == nil {
			t.Fatalf("service name %q accepted", bad)
		}
	}
	if _, err := buildServiceSpec(serviceOptions{Name: "wrm", Scope: "galaxy", DataDir: dir}); err == nil {
		t.Fatal("bad scope accepted")
	}

	// The prompt's answer is remembered next to the database; tests have no terminal on stdin.
	if serviceAnswerRemembered() {
		t.Fatal("no answer yet")
	}
	rememberServiceAnswer("never")
	if !serviceAnswerRemembered() {
		t.Fatal("answer not remembered")
	}
	if _, err := os.Stat(filepath.Join(dir, "remote_manager.db.service.json")); err != nil {
		t.Fatal(err)
	}
	if shouldPromptService(false, "wrm") || shouldPromptService(true, "wrm") {
		t.Fatal("no prompt without a terminal / with -no-service-prompt")
	}
	if a := readAnswer(strings.NewReader("Yes\n"), time.Second); a != "yes" {
		t.Fatalf("answer %q", a)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v11.7.0", "v11.6.1", 1},
		{"v11.6.1", "v11.7.0", -1},
		{"v11.10.0", "v11.9.9", 1},
		{"v12.0.0", "v11.99.99", 1},
		{"11.7.0", "v11.7.0", 0},
		{"v11.7.0-1a2b3c4", "v11.7.0", -1},
		{"v11.7.0", "v11.7.0-rc.1", 1},
		{"v11.7.0-rc.2", "v11.7.0-rc.10", -1},
		{"v11.7.0-alpha", "v11.7.0-beta", -1},
		{"v11.7.0-rc.1", "v11.7.0-rc", 1},
		{"v11.7.0+build.5", "v11.7.0", 0},
		{"dev", "v11.7.0", 0},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, bad := range []string{"", "dev", "v1.2", "v1.2.3.4", "1.2.x"} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("parseVersion(%q) accepted", bad)
		}
	}
	if !versionAnswerMatches("v11.8.0", "v11.8.0") || !versionAnswerMatches("v11.8.0-1a2b3c4", "v11.8.0") || versionAnswerMatches("v11.7.0", "v11.8.0") || versionAnswerMatches("", "v11.8.0") {
		t.Fatal("versionAnswerMatches")
	}
}

func TestPlatformLabelsAndAssetNames(t *testing.T) {
	if l := platformLabels("darwin", "arm64", ""); strings.Join(l, ",") != "darwin-arm64,darwin-universal" {
		t.Fatal(l)
	}
	if l := platformLabels("linux", "arm", "6"); strings.Join(l, ",") != "linux-armv6" {
		t.Fatal(l)
	}
	if l := platformLabels("linux", "arm", "7"); strings.Join(l, ",") != "linux-armv7,linux-armv6" {
		t.Fatal(l)
	}
	if n := releaseAssetName("v11.7.0", "windows-amd64"); n != "wrm-pro-v11.7.0-windows-amd64.exe" {
		t.Fatal(n)
	}
	if n := releaseAssetName("v11.7.0", "linux-386"); n != "wrm-pro-v11.7.0-linux-386" {
		t.Fatal(n)
	}
}

// writeFakeBinary writes a shell script that answers -version like a WRM binary.
func writeFakeBinary(t *testing.T, path, answer string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+answer+"\n"), mode); err != nil {
		t.Fatal(err)
	}
}

func TestNewestBinaryInFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as fake binaries")
	}
	dir := t.TempDir()
	labels := platformLabels("linux", "amd64", "")
	self := filepath.Join(dir, "wrm-pro-v11.7.0-linux-amd64")
	writeFakeBinary(t, self, "v11.7.0", 0o755)
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v11.6.0-linux-amd64"), "v11.6.0", 0o755)         // older
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v11.9.0-linux-amd64"), "v11.7.0", 0o755)         // answers the wrong version
	os.WriteFile(filepath.Join(dir, "wrm-pro-v12.0.0-linux-amd64"), []byte("not a program"), 0o755) // does not run
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v13.0.0-linux-arm64"), "v13.0.0", 0o755)         // other architecture
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v13.0.0-windows-amd64.exe"), "v13.0.0", 0o755)   // other OS
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v13.0.0-linux-amd64.bak"), "v13.0.0", 0o755)     // not a release name
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v13-linux-amd64"), "v13.0.0", 0o755)             // not a semantic version
	os.Mkdir(filepath.Join(dir, "wrm-pro-v14.0.0-linux-amd64"), 0o755)                              // a directory
	writeFakeBinary(t, filepath.Join(dir, "wrm-pro-v11.8.0-linux-amd64"), "v11.8.0", 0o644)         // copied in without +x

	// The installation folder's candidate binaries must match a signed SHA256SUMS.txt.
	newTestServer(t)
	pub, priv := testReleaseKey(t)
	if _, err := setSetting("update_signing_keys", formatReleasePublicKey(pub)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting("update_signing_keys", "") })
	var sums strings.Builder
	for _, name := range []string{"wrm-pro-v11.7.0-linux-amd64", "wrm-pro-v11.6.0-linux-amd64", "wrm-pro-v11.9.0-linux-amd64", "wrm-pro-v13.0.0-linux-arm64", "wrm-pro-v13.0.0-windows-amd64.exe", "wrm-pro-v11.8.0-linux-amd64"} {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
	}
	manifest := []byte(sums.String())
	os.WriteFile(filepath.Join(dir, checksumsAsset), manifest, 0o644)
	os.WriteFile(filepath.Join(dir, checksumsAsset+releaseSignatureExt), signRelease(priv, checksumsAsset, manifest), 0o644)

	nb := findNewerBinary(dir, "v11.7.0", self, labels)
	if nb == nil || nb.Version != "v11.8.0" || nb.File != "wrm-pro-v11.8.0-linux-amd64" {
		t.Fatalf("newest valid binary: %+v", nb)
	}
	if fi, _ := os.Stat(nb.Path); fi.Mode()&0o100 == 0 {
		t.Fatal("the copied-in binary was not made executable")
	}
	if nb := findNewerBinary(dir, "v11.8.0", self, labels); nb != nil {
		t.Fatalf("nothing newer than v11.8.0 is valid, got %+v", nb)
	}
	// A branch build of the same version is older than the release.
	if nb := findNewerBinary(dir, "v11.8.0-1a2b3c4", self, labels); nb == nil || nb.Version != "v11.8.0" {
		t.Fatalf("release after branch build: %+v", nb)
	}
	// The running binary itself is never chosen, whatever its name says.
	if nb := findNewerBinary(dir, "v11.0.0", filepath.Join(dir, "wrm-pro-v11.8.0-linux-amd64"), labels); nb == nil || nb.Version != "v11.7.0" {
		t.Fatalf("self excluded: %+v", nb)
	}
	if nb := findNewerBinary(filepath.Join(dir, "missing"), "v11.7.0", self, labels); nb != nil {
		t.Fatal("missing folder")
	}
	// An unsigned binary dropped into a folder is refused before it is probed.
	unsigned := t.TempDir()
	writeFakeBinary(t, filepath.Join(unsigned, "wrm-pro-v99.0.0-linux-amd64"), "v99.0.0", 0o755)
	if nb := findNewerBinary(unsigned, "v11.7.0", self, labels); nb != nil {
		t.Fatalf("unsigned local binary was accepted: %+v", nb)
	}
}

func TestServiceDataDirDefaults(t *testing.T) {
	if got := defaultServiceDataDir("windows", func(k string) string {
		if k == "ProgramData" {
			return `C:\ProgramData`
		}
		return ""
	}); got != `C:\ProgramData\WRM` {
		t.Fatalf("windows data dir: %q", got)
	}
	if got := defaultServiceDataDir("windows", func(string) string { return "" }); got != `C:\ProgramData\WRM` {
		t.Fatalf("windows data dir fallback: %q", got)
	}
	for _, goos := range []string{"linux", "freebsd", "openbsd"} {
		if got := defaultServiceDataDir(goos, func(string) string { return "" }); got != "/var/lib/wrm" {
			t.Fatalf("%s data dir: %q", goos, got)
		}
	}
	if got := defaultServiceDataDir("darwin", func(string) string { return "" }); got != "/Library/Application Support/WRM" {
		t.Fatalf("darwin data dir: %q", got)
	}

	dir := t.TempDir()
	oldDB := filepath.Join(dir, "remote_manager.db")
	t.Setenv("DB_PATH", oldDB)
	userSpec, err := collectServiceSpec(serviceOptions{Name: "wrm_test", Scope: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if userSpec.DataDir != dir || userSpec.DBPath != oldDB || userSpec.EnvFile != filepath.Join(dir, "wrm_test.env") {
		t.Fatalf("user service must keep the database folder: %+v", userSpec)
	}
	sysSpec, err := collectServiceSpec(serviceOptions{Name: "wrm_test"})
	if err != nil {
		t.Fatal(err)
	}
	wantDir := systemServiceDataDir()
	if sysSpec.DataDir != wantDir || sysSpec.DBPath != filepath.Join(wantDir, "remote_manager.db") ||
		sysSpec.EnvFile != filepath.Join(wantDir, "wrm_test.env") || sysSpec.SourceDBPath != oldDB {
		t.Fatalf("system service spec: %+v (want data dir %s)", sysSpec, wantDir)
	}
	custom := t.TempDir()
	customSpec, err := collectServiceSpec(serviceOptions{Name: "wrm_test", DataDir: custom})
	if err != nil {
		t.Fatal(err)
	}
	if customSpec.DataDir != custom || customSpec.DBPath != filepath.Join(custom, "remote_manager.db") {
		t.Fatalf("-data-dir ignored: %+v", customSpec)
	}
}

func TestServiceInstallMigratesDatabaseKeyAndEnv(t *testing.T) {
	base := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	oldDir := filepath.Join(base, "old")
	newDir := filepath.Join(base, "new")
	secretDir := filepath.Join(base, "secrets")
	for _, d := range []string{oldDir, secretDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	oldDB := filepath.Join(oldDir, "remote_manager.db")
	seed, err := sql.Open("sqlite", oldDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Exec(`CREATE TABLE note (v TEXT); INSERT INTO note VALUES ('migrated-row')`); err != nil {
		t.Fatal(err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	keyData := []byte(strings.Repeat("ab", 32) + "\n")
	if err := os.WriteFile(oldDB+".key", keyData, 0o600); err != nil {
		t.Fatal(err)
	}
	envKey := filepath.Join(secretDir, "wrm-env.key")
	envKeyData := []byte(strings.Repeat("cd", 32) + "\n")
	if err := os.WriteFile(envKey, envKeyData, 0o600); err != nil {
		t.Fatal(err)
	}
	// The old service's environment file keeps settings the installer shell does not set.
	if err := os.WriteFile(filepath.Join(oldDir, "wrm_test.env"),
		[]byte("PORT=9999\nENCRYPTION_KEY_FILE="+envKey+"\nWRM_TEST_OLD_SETTING=from-old-env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_PATH", oldDB)
	t.Setenv("PORT", "8443")

	s, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: newDir})
	if err != nil {
		t.Fatal(err)
	}
	endMove(s)
	if s.DataDir != newDir || s.DBPath != filepath.Join(newDir, "remote_manager.db") || s.SourceDBPath != oldDB {
		t.Fatalf("spec: %+v", s)
	}
	copied, err := sql.Open("sqlite", s.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	var row string
	if err := copied.QueryRow(`SELECT v FROM note`).Scan(&row); err != nil || row != "migrated-row" {
		copied.Close()
		t.Fatalf("copied database row %q: %v", row, err)
	}
	copied.Close()
	if _, err := os.Stat(oldDB); err != nil {
		t.Fatalf("old database must stay: %v", err)
	}
	newKey := filepath.Join(newDir, "keys", "wrm.key")
	if got, err := os.ReadFile(newKey); err != nil || string(got) != string(keyData) {
		t.Fatalf("copied key file: %q %v", got, err)
	}
	if _, err := os.Stat(oldDB + ".key"); err != nil {
		t.Fatalf("old key file must stay: %v", err)
	}
	newEnvKey := filepath.Join(newDir, "wrm-env.key")
	if got, err := os.ReadFile(newEnvKey); err != nil || string(got) != string(envKeyData) {
		t.Fatalf("copied ENCRYPTION_KEY_FILE: %q %v", got, err)
	}
	if _, err := os.Stat(envKey); err != nil {
		t.Fatalf("old ENCRYPTION_KEY_FILE must stay: %v", err)
	}
	envData, err := os.ReadFile(s.EnvFile)
	if err != nil {
		t.Fatal(err)
	}
	env := parseEnvFile(string(envData))
	if env["DB_PATH"] != s.DBPath || env["ENCRYPTION_KEY_FILE"] != newEnvKey || env["PORT"] != "8443" || env["WRM_TEST_OLD_SETTING"] != "from-old-env" {
		t.Fatalf("service env file: %v", env)
	}
	notes, err := os.ReadDir(oldDir)
	if err != nil {
		t.Fatal(err)
	}
	foundNote := false
	for _, e := range notes {
		if strings.HasPrefix(e.Name(), "MOVED-TO-") && strings.HasSuffix(e.Name(), ".txt") {
			foundNote = true
			body, err := os.ReadFile(filepath.Join(oldDir, e.Name()))
			if err != nil || !strings.Contains(string(body), newDir) {
				t.Fatalf("MOVED-TO note %s: %q %v", e.Name(), body, err)
			}
		}
	}
	if !foundNote {
		t.Fatal("MOVED-TO-<dir>.txt note was not written in the old data folder")
	}
	if runtime.GOOS != "windows" {
		for _, tc := range []struct {
			path string
			mode os.FileMode
		}{{newDir, 0o700}, {s.DBPath, 0o600}, {newKey, 0o600}, {newEnvKey, 0o600}, {s.EnvFile, 0o600}} {
			fi, err := os.Stat(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != tc.mode {
				t.Fatalf("%s mode %04o, want %04o", tc.path, fi.Mode().Perm(), tc.mode)
			}
		}
	}
	// A second install over the same destination refuses to overwrite the database.
	if _, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: newDir}); err == nil || !strings.Contains(err.Error(), "already contains a database") {
		t.Fatalf("existing destination database not refused: %v", err)
	}
}

func TestServiceInstallRefusesRunningOldDatabase(t *testing.T) {
	base := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	oldDir := filepath.Join(base, "old")
	newDir := filepath.Join(base, "new")
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldDB := filepath.Join(oldDir, "remote_manager.db")
	holder, err := sql.Open("sqlite", oldDB)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if _, err := holder.Exec(`CREATE TABLE IF NOT EXISTS note (v TEXT)`); err != nil {
		t.Fatal(err)
	}
	// An open write transaction is what a running WRM (or its WAL writer) holds.
	tx, err := holder.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO note VALUES ('running')`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_PATH", oldDB)
	_, err = buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: newDir})
	if err == nil || !strings.Contains(err.Error(), "stop WRM first") || !strings.Contains(err.Error(), oldDB) {
		t.Fatalf("locked old database was not refused with instructions: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(newDir, "remote_manager.db")); !os.IsNotExist(statErr) {
		t.Fatalf("database copied while the old one was locked: %v", statErr)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	holder.Close()
	if _, err := buildServiceSpec(serviceOptions{Name: "wrm_test", DataDir: newDir}); err != nil {
		t.Fatalf("install after stopping WRM: %v", err)
	}
}
