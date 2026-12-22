package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Protected backups (backup.go) of an installation whose key is in a key store.

// useKeystoreKey wraps the key of the test database and makes it the loaded key.
func useKeystoreKey(t *testing.T, c *fakeCloud) (wrappedFile string) {
	t.Helper()
	clearKeystoreEnv(t)
	c.use()
	setenvs(t, append(vaultEnv(t.TempDir()), "WRM_KEYSTORE_CA_FILE="+c.ca)...)
	ks, err := keystoreFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	data, err := ks.wrap(encryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	wrappedFile = filepath.Join(t.TempDir(), "encryption.key.wrapped")
	if err := os.WriteFile(wrappedFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	was := currentDataKey
	t.Cleanup(func() { currentDataKey = was })
	currentDataKey = &dataKey{Key: encryptionKey, Kind: keyKindKeystore, Path: wrappedFile}
	return wrappedFile
}

func TestV1452BackupWithKeystore(t *testing.T) {
	e := newBackupEnv(t, "bk-keystore")
	e.on(t)
	c := newFakeCloud(t)
	newFakeVault(c, fakeVaultOrigin)
	wrapped := useKeystoreKey(t, c)
	auditLogAs(nil, 0, "v1452", "admin.v1452_backup", "", nil) // a signed entry, whatever ran before
	_, file := e.fetch(t, "manual")

	// The isolated test host has no access to the key store: said, not claimed.
	t.Run("without the key store", func(t *testing.T) {
		t.Setenv("WRM_KEYSTORE", "")
		rep, _ := restoreTest(t, file, e.identity)
		if !rep.OK || rep.EncryptionKey != "not_available" || rep.Checks["audit_entries"] != checkNotChecked || !strings.Contains(rep.Note, "vault-transit") {
			t.Fatalf("report %+v", rep)
		}
		if rep.Backup.WrappedKey != nil {
			t.Fatal("the wrapped key does not belong in a report")
		}
		dir := t.TempDir()
		var out, errOut bytes.Buffer
		if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code != 0 {
			t.Fatalf("restore: %s", errOut.String())
		}
		w, err := readWrappedKey(filepath.Join(dir, "encryption.key.wrapped"))
		if err != nil || w.KeyCheck != keyCheckValue(encryptionKey) || !strings.Contains(out.String(), "WRM_KEYSTORE variables") {
			t.Fatalf("wrapped key %+v %v\n%s", w, err, out.String())
		}
	})

	t.Run("with the key store", func(t *testing.T) {
		rep, _ := restoreTest(t, file, e.identity)
		if !rep.OK || rep.EncryptionKey != "keystore" || rep.Checks["audit_entries"] != checkOK {
			t.Fatalf("report %+v", rep)
		}
		dir := t.TempDir()
		target := filepath.Join(dir, "encryption.key.wrapped")
		os.WriteFile(target, []byte("the wrapped key of something else"), 0o600)
		var out, errOut bytes.Buffer
		if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code != 0 {
			t.Fatalf("restore: %s", errOut.String())
		}
		if _, err := os.Stat(filepath.Join(dir, backupDBName+".key")); err == nil {
			t.Fatal("a plain key was written")
		}
		if kept, _ := filepath.Glob(target + ".before-restore-*"); len(kept) != 1 {
			t.Fatalf("the replaced wrapped key was not kept: %v", kept)
		}
		t.Setenv("DB_PATH", filepath.Join(dir, backupDBName))
		k, err := loadDataKey("", keyLoadOptions{attempts: 1})
		if err != nil || !bytes.Equal(k.Key, encryptionKey) {
			t.Fatalf("the restored installation cannot load its key: %v", err)
		}
	})

	t.Run("key store gone", func(t *testing.T) {
		c.setDown(true)
		defer c.setDown(false)
		dir := t.TempDir()
		var out, errOut bytes.Buffer
		if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "did not unwrap") {
			t.Fatalf("restore: %s", errOut.String())
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Fatalf("a refused restore left %v", left)
		}
		// Only a backup that contains the key can be opened now.
		setSetting("backup_include_key", "1")
		defer setSetting("backup_include_key", "0")
		_, bundled := e.fetch(t, "manual")
		if rep, _ := restoreTest(t, bundled, e.identity); !rep.OK || rep.EncryptionKey != "bundled" || !strings.Contains(rep.Note, "503") {
			t.Fatalf("report %+v", rep)
		}
		if code := runRestoreCLI(bundled, e.identity, dir, false, &out, &errOut); code != 0 {
			t.Fatalf("restore: %s", errOut.String())
		}
		b, err := os.ReadFile(filepath.Join(dir, backupDBName+".key"))
		if err != nil || !bytes.Equal(keyFromFileContent(b), encryptionKey) || !strings.Contains(out.String(), "-keystore-wrap") {
			t.Fatalf("plain key: %v\n%s", err, out.String())
		}
	})

	t.Run("bundled, key store works", func(t *testing.T) {
		setSetting("backup_include_key", "1")
		defer setSetting("backup_include_key", "0")
		_, bundled := e.fetch(t, "manual")
		dir := t.TempDir()
		var out, errOut bytes.Buffer
		if code := runRestoreCLI(bundled, e.identity, dir, false, &out, &errOut); code != 0 {
			t.Fatalf("restore: %s", errOut.String())
		}
		if _, err := os.Stat(filepath.Join(dir, backupDBName+".key")); err == nil {
			t.Fatal("the key store works, so the plain key must not reach the disk")
		}
	})

	// A backup that nobody could open is refused while there is still a way out.
	t.Run("wrapped key lost", func(t *testing.T) {
		good, _ := os.ReadFile(wrapped)
		os.Remove(wrapped)
		defer os.WriteFile(wrapped, good, 0o600)
		if _, err := runBackup(t.Context(), "manual", 0); err == nil || !strings.Contains(err.Error(), "Include the encryption key") {
			t.Fatalf("backup without the wrapped key: %v", err)
		}
		setSetting("backup_include_key", "1")
		defer setSetting("backup_include_key", "0")
		if _, err := runBackup(t.Context(), "manual", 0); err != nil {
			t.Fatal(err)
		}
	})
}

// A backup from before a rotation: the restore takes the kept earlier key.
func TestV1452RestoreUsesKeptKey(t *testing.T) {
	clearKeystoreEnv(t)
	e := newBackupEnv(t, "bk-kept")
	e.on(t)
	_, file := e.fetch(t, "manual")
	dir := t.TempDir()
	keyFile := filepath.Join(dir, backupDBName+".key")
	newer := hex.EncodeToString(v1452Random(32)) + "\n"
	os.WriteFile(keyFile, []byte(newer), 0o600)
	os.WriteFile(keyFile+keyFileOldInfix+"00000000", []byte(hex.EncodeToString(v1452Random(32))), 0o600)
	os.WriteFile(keyFile+keyFileOldInfix+"11111111", []byte(hex.EncodeToString(encryptionKey)+"\n"), 0o600)
	var out, errOut bytes.Buffer
	if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code != 0 {
		t.Fatalf("restore: %s", errOut.String())
	}
	if !strings.Contains(out.String(), "complete") || strings.Contains(out.String(), "IMPORTANT") {
		t.Fatalf("output:\n%s", out.String())
	}
	if !bytes.Equal(v1452FileKey(t, keyFile), encryptionKey) {
		t.Fatal("the key of the backup is not in place")
	}
	kept, _ := filepath.Glob(keyFile + ".before-restore-*")
	if len(kept) != 1 {
		t.Fatalf("the newer key was not kept: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != newer {
		t.Fatal("the kept file is not the newer key")
	}
}
