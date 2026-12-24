package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func f632PublicKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(p)))
}

func TestV14632PublicKeyWithLimits(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-k-user", false)
	add := func(text string) (int, string) {
		var out map[string]interface{}
		code := u.jsonDo("POST", "/api/keys", map[string]string{"key": text}, &out)
		return code, fmt.Sprint(out["error"], out["public_key"])
	}
	key := f632PublicKey(t)
	if code, out := add(`restrict,command="/usr/bin/backup now",from="10.0.0.0/8" ` + key + ` backup@demo`); code != 400 || !strings.Contains(out, "/usr/bin/backup now") || !strings.Contains(out, "ssh-ed25519") {
		t.Errorf("a key with limits: %d %s", code, out)
	}
	if code, out := add(key + " a@demo\n# another\n" + f632PublicKey(t) + " b@demo\n"); code != 400 || !strings.Contains(out, "more than one") {
		t.Errorf("two keys: %d %s", code, out)
	}
	if code, out := add("# laptop\n" + key + " a@demo\n\n# end\n"); code != 200 || !strings.Contains(out, key) {
		t.Errorf("one key with comments: %d %s", code, out)
	}
}

func TestV14632KeyChangesThatFail(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-k-db", false)
	var k sshKey
	if code := u.jsonDo("POST", "/api/keys", map[string]string{"name": "one", "key": f632PublicKey(t)}, &k); code != 200 {
		t.Fatal(code)
	}
	db.Exec(`UPDATE ssh_keys SET certificate='x' WHERE id=?`, k.ID)
	stored := func() (name, cert string, audits int) {
		// an audit entry that met the end of an earlier test's outage is stored a little later
		for begun := time.Now(); time.Since(begun) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
			pendingWrites.Lock()
			waiting := len(pendingWrites.list)
			pendingWrites.Unlock()
			if waiting == 0 {
				break
			}
		}
		db.QueryRow(`SELECT name, certificate FROM ssh_keys WHERE id=?`, k.ID).Scan(&name, &cert)
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE user_id=? AND action IN ('ssh_key.certificate_removed','ssh_key.renamed')`, u.userID).Scan(&audits)
		return
	}
	path := fmt.Sprintf("/api/keys/%d", k.ID)
	// A name that is refused leaves the certificate.
	if code := u.jsonDo("PUT", path, map[string]string{"certificate": "", "name": " "}, nil); code != 400 {
		t.Errorf("empty name: %d", code)
	}
	if n, c, a := stored(); n != "one" || c != "x" || a != 0 {
		t.Errorf("after an empty name: %q %q %d", n, c, a)
	}
	if _, err := db.Exec(`CREATE TRIGGER f632_k BEFORE UPDATE ON ssh_keys BEGIN SELECT RAISE(ABORT,'disk error'); END`); err == nil {
		if code := u.jsonDo("PUT", path, map[string]string{"certificate": "", "name": "two"}, nil); code != 503 {
			t.Errorf("not stored: %d", code)
		}
		if n, c, a := stored(); n != "one" || c != "x" || a != 0 {
			t.Errorf("after a write that failed: %q %q %d", n, c, a)
		}
		db.Exec(`DROP TRIGGER f632_k`)
	}
	if code := u.jsonDo("PUT", path, map[string]string{"certificate": "", "name": "two"}, nil); code != 200 {
		t.Errorf("rename: %d", code)
	}
	if n, c, a := stored(); n != "two" || c != "" || a != 2 {
		t.Errorf("after the change: %q %q %d", n, c, a)
	}
}

// A line that is commented out gives no access and is the administrator's note.
func TestV14632CommentedKeys(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	file, line := filepath.Join(home, ".ssh", "authorized_keys"), f632PublicKey(t)
	run := func(script, stdin string) string {
		t.Helper()
		c := exec.Command("sh", "-c", script)
		c.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		c.Stdin = strings.NewReader(stdin + "\n")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	content := func() string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	notes := "# " + line + " old\n \t#" + line + "\n"
	if err := os.WriteFile(file, []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := run(scriptRemoveKey, keyBlob(line)); out != "WRM_REMOVED 0" || content() != notes {
		t.Errorf("remove with notes only: %s\n%s", out, content())
	}
	if out := run(scriptAddKey, line+" new"); out != "WRM_ADDED" || content() != notes+line+" new\n" {
		t.Errorf("add: %s\n%s", out, content())
	}
	if out := run(scriptAddKey, line+" new"); out != "WRM_ALREADY" {
		t.Errorf("add again: %s", out)
	}
	if out := run(scriptRemoveKey, keyBlob(line)); out != "WRM_REMOVED 1" || content() != notes {
		t.Errorf("remove: %s\n%s", out, content())
	}
}
