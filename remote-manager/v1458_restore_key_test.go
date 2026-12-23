package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v1458RestoreDir is the data directory of an installed service that has started once: the
// database, and a key of its own in keys/wrm.key.
func v1458RestoreDir(t *testing.T) (dir, target, serviceKey string) {
	t.Helper()
	dir = t.TempDir()
	target, serviceKey = filepath.Join(dir, backupDBName), filepath.Join(dir, "keys", "wrm.key")
	if err := os.Mkdir(filepath.Dir(serviceKey), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{serviceKey, target + ".key"} {
		if err := os.WriteFile(f, []byte(hex.EncodeToString(v1452Random(32))+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, target, serviceKey
}

func v1458Restore(t *testing.T, file, identity, dir string, force bool) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runRestoreCLI(file, identity, dir, force, &out, &errOut)
	return out.String() + errOut.String(), code
}

// The guide word for word: install the service, stop it, restore with -force, put the key where
// the command says, start.
func TestV1458RestoreOverServiceKey(t *testing.T) {
	clearKeystoreEnv(t)
	e := newBackupEnv(t, "v1458restore")
	e.on(t)
	_, file := e.fetch(t, "manual")
	right := []byte(hex.EncodeToString(encryptionKey) + "\n")
	dir, target, serviceKey := v1458RestoreDir(t)

	msg, code := v1458Restore(t, file, e.identity, dir, false)
	if code == 0 || !strings.Contains(msg, "another installation") {
		t.Fatalf("without -force: %d\n%s", code, msg)
	}
	if msg, code = v1458Restore(t, file, e.identity, dir, true); code != 0 {
		t.Fatal(msg)
	}
	_, important, _ := strings.Cut(msg, "IMPORTANT: the encryption key")
	if !strings.Contains(important, serviceKey) || strings.Contains(important, target+".key") {
		t.Errorf("the service reads %s; the text says:\n%s", serviceKey, msg)
	}
	for _, f := range []string{serviceKey, target + ".key"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s still lies where WRM looks: %v", f, err)
		}
		if kept := filesStartingWith(f + ".before-restore-"); len(kept) != 1 {
			t.Errorf("%s: kept %v", f, kept)
		}
	}

	w := newV1452Env(t)
	w.db = target
	w.refuses("without the key", "was not found")
	os.WriteFile(serviceKey, []byte(hex.EncodeToString(v1452Random(32))), 0o600)
	w.refuses("with a wrong key", "is not the key this database is encrypted with")
	os.WriteFile(serviceKey, right, 0o600)
	if r := w.start(); r.Check != keyCheckValue(encryptionKey) || !r.Audit.OK {
		t.Fatalf("with the right key: %+v", r)
	}
	if v1458Setting(w, keyCheckSetting) != keyCheckValue(encryptionKey) || v1458Setting(w, keyIDSetting) != "" {
		t.Error("the first start with the key did not store its check value")
	}
}

// The key is known: it lies next to a foreign one, comes from the environment, or is in the backup.
func TestV1458RestoreKnownKey(t *testing.T) {
	clearKeystoreEnv(t)
	e := newBackupEnv(t, "v1458known")
	e.on(t)
	_, file := e.fetch(t, "manual")
	setSetting("backup_include_key", "1")
	_, bundled := e.fetch(t, "manual")
	right := []byte(hex.EncodeToString(encryptionKey) + "\n")
	starts := func(t *testing.T, target string, env ...string) {
		t.Helper()
		w := newV1452Env(t)
		w.db = target
		if got := v1458Setting(w, keyCheckSetting); got != keyCheckValue(encryptionKey) {
			t.Errorf("the restored database does not name its key: %q", got)
		}
		if r := w.start(env...); r.Check != keyCheckValue(encryptionKey) || !r.Audit.OK {
			t.Fatalf("start: %+v", r)
		}
	}
	t.Run("next to a foreign one", func(t *testing.T) {
		dir, target, serviceKey := v1458RestoreDir(t)
		os.WriteFile(target+".key", right, 0o600)
		msg, code := v1458Restore(t, file, e.identity, dir, false)
		if code != 0 || strings.Contains(msg, "IMPORTANT") || !strings.Contains(msg, "complete") {
			t.Fatalf("%d\n%s", code, msg)
		}
		if _, err := os.Stat(serviceKey); !os.IsNotExist(err) {
			t.Error("the foreign key is still the one a service reads first")
		}
		starts(t, target)
	})
	t.Run("in the environment", func(t *testing.T) {
		dir, target, serviceKey := v1458RestoreDir(t)
		useKey(t)
		msg, code := v1458Restore(t, file, e.identity, dir, true)
		if code != 0 || !strings.Contains(msg, "ENCRYPTION_KEY_FILE") || !strings.Contains(msg, serviceKey) {
			t.Fatalf("%d\n%s", code, msg)
		}
		starts(t, target, "ENCRYPTION_KEY_FILE="+os.Getenv("ENCRYPTION_KEY_FILE"))
	})
	t.Run("in the backup", func(t *testing.T) {
		dir, target, serviceKey := v1458RestoreDir(t)
		if msg, code := v1458Restore(t, bundled, e.identity, dir, true); code != 0 {
			t.Fatal(msg)
		}
		if !bytes.Equal(v1452FileKey(t, serviceKey), encryptionKey) {
			t.Error("the key is not where a service reads it first")
		}
		starts(t, target)
	})
}
