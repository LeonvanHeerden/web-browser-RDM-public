package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func v1458Setting(e *v1452Env, name string) (v string) {
	d := e.open()
	defer d.Close()
	d.QueryRow(`SELECT value FROM app_settings WHERE key=?`, "_"+name).Scan(&v)
	return v
}

// v1458Exec leaves no open database behind: the commands want to be alone with it.
func v1458Exec(e *v1452Env, q string, args ...interface{}) {
	e.t.Helper()
	d := e.open()
	defer d.Close()
	v1452Exec(e.t, d, q, args...)
}

// A database full of secrets whose key file is gone, empty or cut off: WRM does not start, says
// where the key belongs, and leaves the file as it is. With the key back everything is there.
func TestV1458MissingKeyFile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		check   bool   // the check value is stored, as after a start with this version
		content string // of the key file; "-" = no file
	}{
		{"gone", true, "-"}, {"gone, database of an older version", false, "-"},
		{"empty", true, ""}, {"empty, database of an older version", false, ""},
		{"cut off", false, "0a1b2c3d4e5f"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newV1452Env(t)
			e.start()
			file := e.db + ".key"
			key, _ := os.ReadFile(file)
			e.seed(v1452FileKey(t, file))
			if v1458Setting(e, keyCheckSetting) != keyCheckValue(v1452FileKey(t, file)) {
				t.Fatal("the first start did not store the check value")
			}
			if !tc.check {
				v1458Exec(e, `DELETE FROM app_settings WHERE key=?`, "_"+keyCheckSetting)
			}
			os.Remove(file)
			if tc.content != "-" {
				os.WriteFile(file, []byte(tc.content), 0o600)
			}
			out := e.refuses(tc.name, "was not found", "WRM_LOG=1")
			if !strings.Contains(out, file) || !strings.Contains(out, "-new-encryption-key") {
				t.Errorf("the message does not say what to do:\n%s", out)
			}
			if b, err := os.ReadFile(file); (err != nil) != (tc.content == "-") || string(b) != strings.TrimPrefix(tc.content, "-") {
				t.Fatalf("the key file was changed: %q %v", b, err)
			}
			if code, out := e.main("-reset-password nobody"); code == 0 || !strings.Contains(out, "was not found") {
				t.Errorf("a command made a key: %d\n%s", code, out)
			}
			os.WriteFile(file, key, 0o600)
			e.wantReadable("with the key back", e.start())
		})
	}
}

// An empty key file is not replaced even when nothing is encrypted yet.
func TestV1458EmptyKeyFileStays(t *testing.T) {
	e := newV1452Env(t)
	os.WriteFile(e.db+".key", []byte("\n"), 0o600)
	e.refuses("an empty key file", "does not overwrite it")
	if b, _ := os.ReadFile(e.db + ".key"); string(b) != "\n" {
		t.Fatalf("the file was changed: %q", b)
	}
	os.Remove(e.db + ".key")
	e.start()
}

// Another key than the one of the database. An installation whose key opens some of the values,
// or that worked with this key before, starts as before; nothing is stored about its key.
func TestV1458ForeignKey(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	file := e.db + ".key"
	key := v1452FileKey(t, file)
	e.seed(key)
	other := v1452Random(32)
	forget := func() { v1458Exec(e, `DELETE FROM app_settings WHERE key=?`, "_"+keyCheckSetting) }

	os.WriteFile(file, []byte(hex.EncodeToString(other)), 0o600)
	e.refuses("another key", "is not the key this database is encrypted with")
	forget()
	e.refuses("another key, database of an older version", "does not open any of the")
	// The variable was set later: the key file is the one that fits.
	os.WriteFile(file, []byte(hex.EncodeToString(key)), 0o600)
	forget()
	e.start()
	r := e.start("ENCRYPTION_KEY=" + strings.Repeat("later", 8))
	e.wantReadable("ENCRYPTION_KEY set later", r)

	// Some values from an earlier key.
	v1458Exec(e, `INSERT INTO connections (name, host, password) VALUES ('v1458-lost','192.0.2.9',?)`, v1452Encrypt(t, v1452Random(32), "lost"))
	forget()
	e.start()
	if v := v1458Setting(e, keyCheckSetting); v != "" {
		t.Errorf("a check value for a key that opens only some values: %s", v)
	}
	// None of them, but the audit log was signed with this key: it was in use here.
	v1458Exec(e, `UPDATE connections SET password='', private_key='', options='' WHERE name != 'v1458-lost'`)
	v1458Exec(e, `DELETE FROM app_settings WHERE key='v1452'`)
	v1458Exec(e, `DELETE FROM monitor_profiles`)
	v1458Exec(e, `DROP TRIGGER file_edits_no_delete`)
	v1458Exec(e, `DELETE FROM file_edits`)
	e.start()
	if v := v1458Setting(e, keyCheckSetting); v != "" {
		t.Errorf("a check value for a key that opens nothing: %s", v)
	}
}

// wrm -new-encryption-key: only when the key is really not there; afterwards WRM starts, new
// secrets can be stored, and the next rotation works.
func TestV1458NewEncryptionKey(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	file := e.db + ".key"
	key := v1452FileKey(t, file)
	e.seed(key)
	quiet := func() { v1458Exec(e, `DELETE FROM server_heartbeat`) }
	if code, out := e.run("rotate"); code != 0 { // leaves records that only the present key opens
		t.Fatal(out)
	}
	quiet()
	if code, out := e.run("newkey"); code == 0 || !strings.Contains(out, "nothing was changed: the key of this database is here") {
		t.Fatalf("with the key in place: %d\n%s", code, out)
	}
	for _, f := range filesStartingWith(file) {
		os.Remove(f)
	}
	e.refuses("without the key", "was not found")
	code, out := e.run("newkey")
	if code != 0 || !strings.Contains(out, "Lost: ") || !strings.Contains(out, "connections.password (1)") || !strings.Contains(out, "-reset-2fa") {
		t.Fatalf("new key: %d\n%s", code, out)
	}
	fresh := v1452FileKey(t, file)
	if bytes.Equal(fresh, key) || v1458Setting(e, keyCheckSetting) != keyCheckValue(fresh) {
		t.Fatal("the database does not know the new key")
	}
	if r := e.start(); r.Values["password"] != "" || r.Check != keyCheckValue(fresh) {
		t.Fatalf("start: %+v", r)
	}
	var n int
	d := e.open()
	d.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.key_replaced' AND username='cli'`).Scan(&n)
	d.Close()
	if n != 1 {
		t.Errorf("%d audit entries", n)
	}
	v1458Exec(e, `UPDATE connections SET password=? WHERE name='v1452-plain'`, v1452Encrypt(t, fresh, "entered again"))
	quiet()
	if code, out := e.run("rotate"); code != 0 {
		t.Fatalf("the next rotation: %d\n%s", code, out)
	}
	if r := e.start(); r.Values["password"] != "entered again" {
		t.Fatalf("after the next rotation: %+v", r.Values)
	}

	// The key that the environment names is taken over instead.
	quiet()
	for _, f := range filesStartingWith(file) {
		os.Remove(f)
	}
	mine := "ENCRYPTION_KEY=" + strings.Repeat("0123456789", 4)
	e.refuses("another key in the environment", "is not the key this database", mine)
	if code, out := e.run("newkey", mine); code != 0 || !strings.Contains(out, "environment (ENCRYPTION_KEY)") {
		t.Fatalf("with the key of the environment: %d\n%s", code, out)
	}
	e.start(mine)
	if left := filesStartingWith(file); len(left) != 0 {
		t.Errorf("key files made: %v", left)
	}
}

// With a key store: a wrapped key that cannot be opened now is no reason for another key.
func TestV1458NewEncryptionKeyWithKeystore(t *testing.T) {
	c := newFakeCloud(t)
	newFakeVault(c, fakeVaultOrigin)
	e := newV1452Env(t, c.env()...)
	e.env = append(e.env, vaultEnv(e.dir)...)
	if code, out := e.run("wrap"); code != 0 {
		t.Fatal(out)
	}
	r := e.start()
	wrapped := filepath.Join(e.dir, "encryption.key.wrapped")
	b, _ := os.ReadFile(wrapped)
	os.WriteFile(wrapped, bytes.Replace(b, []byte("vault:v1:"), []byte("vault:v1:AAAA"), 1), 0o600)
	if code, out := e.run("newkey"); code == 0 || !strings.Contains(out, "nothing was changed: there is a wrapped key") {
		t.Fatalf("with a wrapped key: %d\n%s", code, out)
	}
	os.Remove(wrapped)
	if code, out := e.run("newkey"); code != 0 {
		t.Fatalf("without one: %d\n%s", code, out)
	}
	if now := e.start(); now.Kind != keyKindKeystore || now.Check == r.Check {
		t.Fatalf("start: %+v", now)
	}
	if m := filesStartingWith(e.db + ".key"); len(m) != 0 {
		t.Fatalf("plain key files: %v", m)
	}
}

// The same on the database of the tests, so that it also runs on PostgreSQL.
func TestV1458KeyCheckInDatabase(t *testing.T) {
	newV1454DB(t)
	key, source, current := encryptionKey, encryptionKeySource, currentDataKey
	t.Cleanup(func() { encryptionKey, encryptionKeySource, currentDataKey = key, source, current })
	for _, v := range []string{"WRM_KEYSTORE", "ENCRYPTION_KEY_FILE", "ENCRYPTION_KEY"} {
		t.Setenv(v, "")
	}
	if err := startEncryptionKey(); err != nil {
		t.Fatal(err)
	}
	file, first := resolveDBPath()+".key", encryptionKey
	if getInternal(keyCheckSetting) != keyCheckValue(first) {
		t.Fatal("the check value is missing")
	}
	polExec(t, `UPDATE users SET totp_secret=? WHERE id=?`, encryptValue("JBSWY3DPEHPK3PXP"), polUser(t, "v1458-key", false))
	for _, check := range []string{keyCheckValue(first), "", "id"} {
		setInternal(keyCheckSetting, strings.TrimSuffix(check, "id"))
		setInternal(keyIDSetting, map[bool]string{true: encryptionKeyID(first)}[check == "id"])
		if err := os.Rename(file, file+".away"); err != nil {
			t.Fatal(err)
		}
		if err := startEncryptionKey(); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("check %q, no key file: %v", check, err)
		}
		if _, err := os.Stat(file); err == nil {
			t.Fatal("a new key was made")
		}
		if err := os.Rename(file+".away", file); err != nil {
			t.Fatal(err)
		}
		if err := startEncryptionKey(); err != nil || !bytes.Equal(encryptionKey, first) {
			t.Fatalf("check %q, with the key: %v", check, err)
		}
		if id, _ := readInternalSetting(context.Background(), db, keyIDSetting); id != "" || getInternal(keyCheckSetting) != keyCheckValue(first) {
			t.Errorf("check %q: the start did not store the check value", check)
		}
	}
}
