package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// firstRunKeys are the settings the first-run screen stores with the account.
var firstRunKeys = []string{"install_profile", "access_mode", "access_allow_cidrs", "security_level"}

// firstRunFixture is a fresh database without accounts, the setup code of a new install, and
// a service environment file of its own. It returns the path of that file.
func firstRunFixture(t *testing.T) string {
	t.Helper()
	replaceDB(t)
	// The security-level rules and the level itself are put back by the shared helper.
	keepSecuritySettings(t)
	// The in-memory first-run settings are put back as they were, so no later test sees an
	// address allowlist or a level that this test stored.
	type memValue struct {
		value string
		set   bool
	}
	saved := map[string]memValue{}
	settingsStore.Lock()
	for _, k := range firstRunKeys {
		v, ok := settingsStore.values[k]
		saved[k] = memValue{value: v, set: ok}
		delete(settingsStore.values, k)
	}
	settingsStore.Unlock()
	t.Cleanup(func() {
		settingsStore.Lock()
		for k, m := range saved {
			if m.set {
				settingsStore.values[k] = m.value
			} else {
				delete(settingsStore.values, k)
			}
		}
		settingsStore.Unlock()
	})
	t.Cleanup(clearSetupCode)
	t.Cleanup(func() { firstRunBeforeCommit = func() error { return nil } })
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fresh.db")
	t.Setenv("DB_PATH", dbPath)
	envFile := filepath.Join(dir, "wrm.env")
	t.Setenv("WRM_SERVICE_ENV_FILE", envFile)
	initDB()
	initSetupCode(dbPath)
	return envFile
}

// firstRunPost sends the first-run screen with the setup code of this install, asking for
// HTTPS, an address allowlist and the Business level.
func firstRunPost(t *testing.T) int {
	t.Helper()
	setupCode.Lock()
	code := setupCode.code
	setupCode.Unlock()
	raw, _ := json.Marshal(map[string]interface{}{
		"username": "first-admin", "password": "First-Admin-Passw0rd-1471", "setup_code": code,
		"https_self_signed": true, "install_profile": "server", "access_mode": "allowlist",
		"access_allow_cidrs": "127.0.0.0/8", "security_level": "business",
	})
	r := httptest.NewRequest("POST", "/api/auth/register", bytes.NewReader(raw))
	r.RemoteAddr = "127.0.0.1:5000"
	w := httptest.NewRecorder()
	apiAuthRegisterHandler(w, r)
	return w.Code
}

// firstRunState counts the accounts and the stored first-run choices.
func firstRunState(t *testing.T) (users, choices int) {
	t.Helper()
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE key IN ('install_profile','access_mode','access_allow_cidrs','security_level')`).Scan(&choices); err != nil {
		t.Fatal(err)
	}
	return users, choices
}

func setupCodeLeft() bool {
	setupCode.Lock()
	defer setupCode.Unlock()
	return setupCode.code != ""
}

// A failure at the last step of the first-run setup leaves nothing behind: no account, no stored
// choices, the setup code still valid, and the HTTPS file as it was. The same setup then completes
// with every choice stored and the setup code used up.
func TestFirstRunSetupIsAllOrNothing(t *testing.T) {
	envFile := firstRunFixture(t)
	const original = "PORT=9123\n"
	if err := os.WriteFile(envFile, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	usersBefore, choicesBefore := firstRunState(t)

	firstRunBeforeCommit = func() error { return errors.New("simulated failure before the commit") }
	if code := firstRunPost(t); code != 500 {
		t.Fatalf("setup with a failing write: %d, want 500", code)
	}
	if users, choices := firstRunState(t); users != usersBefore || choices != choicesBefore {
		t.Fatalf("a failed setup left %d accounts and %d stored choices (before: %d and %d)", users, choices, usersBefore, choicesBefore)
	}
	if !setupCodeLeft() {
		t.Fatal("a failed setup used up the setup code")
	}
	if got, _ := os.ReadFile(envFile); string(got) != original {
		t.Fatalf("the HTTPS file was not put back: %q", got)
	}
	settingsStore.RLock()
	for _, k := range firstRunKeys {
		if _, ok := settingsStore.values[k]; ok {
			t.Errorf("memory holds %s after a failed setup", k)
		}
	}
	settingsStore.RUnlock()
	if levelChosen() {
		t.Fatal("a failed setup chose the security level in memory")
	}

	// The same setup, without the failure, completes.
	firstRunBeforeCommit = func() error { return nil }
	if code := firstRunPost(t); code != 200 {
		t.Fatalf("setup after the failure: %d, want 200", code)
	}
	if users, choices := firstRunState(t); users != 1 || choices != len(firstRunKeys) {
		t.Fatalf("after the setup: %d accounts and %d stored choices", users, choices)
	}
	for k, want := range map[string]string{"install_profile": "server", "access_mode": "allowlist", "access_allow_cidrs": "127.0.0.0/8", "security_level": "business"} {
		if got := getSetting(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if got, _ := os.ReadFile(envFile); !strings.Contains(string(got), "HTTPS_SELF_SIGNED=1") || !strings.Contains(string(got), "PORT=9123") {
		t.Fatalf("HTTPS file after the setup: %q", got)
	}
	if setupCodeLeft() {
		t.Fatal("the setup code is still valid after the administrator was created")
	}
}

// When the HTTPS file cannot be used, the setup stops before any account is created, and the
// setup code stays valid for the next attempt.
func TestFirstRunHTTPSFileErrorCreatesNoAccount(t *testing.T) {
	envFile := firstRunFixture(t)
	// A regular file where the folder of the environment file should be makes the file unusable.
	blocker := filepath.Join(filepath.Dir(envFile), "not-a-folder")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRM_SERVICE_ENV_FILE", filepath.Join(blocker, "wrm.env"))
	usersBefore, choicesBefore := firstRunState(t)
	if code := firstRunPost(t); code != 500 {
		t.Fatalf("setup with an unusable HTTPS file: %d, want 500", code)
	}
	if users, choices := firstRunState(t); users != usersBefore || choices != choicesBefore {
		t.Fatalf("the setup left %d accounts and %d stored choices (before: %d and %d)", users, choices, usersBefore, choicesBefore)
	}
	if !setupCodeLeft() {
		t.Fatal("the setup code was used up by a setup that failed")
	}
}

// Without an HTTPS file before the setup, a failed setup leaves none behind.
func TestFirstRunFailureRemovesNewHTTPSFile(t *testing.T) {
	envFile := firstRunFixture(t)
	firstRunBeforeCommit = func() error { return errors.New("simulated failure before the commit") }
	if code := firstRunPost(t); code != 500 {
		t.Fatalf("setup with a failing write: %d, want 500", code)
	}
	if _, err := os.Stat(envFile); !os.IsNotExist(err) {
		t.Fatalf("a failed setup left the HTTPS file behind: %v", err)
	}
}
