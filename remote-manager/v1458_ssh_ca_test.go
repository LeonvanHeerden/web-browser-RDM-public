package main

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeSSHD writes a program that answers "sshd -t" and "sshd -T" for the configuration in root the
// way sshd_config(5) describes it: the first value counts, one inside a Match block only there, and
// Include reads the files in alphabetical order. With the file sshd-fail it refuses everything.
func fakeSSHD(t *testing.T, root string) string {
	t.Helper()
	p := filepath.Join(root, "fake-sshd.sh")
	script := `#!/bin/sh
[ -f '` + root + `/sshd-fail' ] && { echo 'fake sshd: bad configuration' >&2; exit 1; }
[ "$1" = -T ] || exit 0
files() { eval "ls $1" 2>/dev/null; }
# read FILE IN_MATCH: prints every TrustedUserCAKeys outside Match blocks
read_config() {
  while read -r key value; do
    case "$key" in
      Match) set -- "$1" 1; [ "$value" = all ] && set -- "$1" 0 ;;
      Include) for f in $(files "$(echo "$value" | sed 's|^/etc/ssh|` + root + `|')"); do (read_config "$f" "$2"); done ;;
      TrustedUserCAKeys) [ "$2" = 0 ] && echo "$value" ;;
    esac
  done < "$1"
}
ca=$(read_config '` + root + `/sshd_config' 0 2>/dev/null | head -n 1)
printf 'port 22\ntrustedusercakeys %s\nusedns no\n' "${ca:-none}"
`
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil { // #nosec G306 -- a program of this test
		t.Fatal(err)
	}
	return p
}

func TestV1458SSHCAInstallCounts(t *testing.T) {
	const match = "Port 22\nPermitRootLogin no\n\nMatch Group sftponly\n  ChrootDirectory /srv/sftp\n  ForceCommand internal-sftp\n"
	const block = "# BEGIN WRM SSH CA\nTrustedUserCAKeys ROOT/wrm_user_ca.pub\n# END WRM SSH CA\n"
	const dropin = "# Managed by WRM SSH certificate authority\nTrustedUserCAKeys ROOT/wrm_user_ca.pub\n"
	for name, c := range map[string]struct {
		cfg, corp  string // sshd_config ("-": none) and an earlier drop-in
		want       string // in the output
		cfg2, inc2 string // afterwards; "" for the drop-in: there is none
	}{
		"a Match block at the end":         {match, "", "WRM_CA_INSTALLED block", block + match, ""},
		"an earlier run wrote into Match":  {match + block, "", "WRM_CA_INSTALLED block", block + match, ""},
		"a second run":                     {block + match, "", "WRM_CA_INSTALLED block", block + match, ""},
		"no newline at the end":            {"Port 22", "", "WRM_CA_INSTALLED block", block + "Port 22\n", ""},
		"drop-ins":                         {"Include /etc/ssh/sshd_config.d/*.conf\n" + match, "", "WRM_CA_INSTALLED dropin", "Include /etc/ssh/sshd_config.d/*.conf\n" + match, dropin},
		"Include inside a Match block":     {match + "  Include /etc/ssh/sshd_config.d/*.conf\n", "", "WRM_CA_INSTALLED block", block + match + "  Include /etc/ssh/sshd_config.d/*.conf\n", ""},
		"a CA of the company below":        {"Include /etc/ssh/sshd_config.d/*.conf\nTrustedUserCAKeys /etc/ssh/corp_user_ca.pub\n", "", "WRM_CA_OTHER_CA: nothing was changed. This server already trusts the SSH CA keys in /etc/ssh/corp_user_ca.pub", "", ""},
		"a CA of the company in a drop-in": {"Include /etc/ssh/sshd_config.d/*.conf\n", "TrustedUserCAKeys /etc/ssh/corp_user_ca.pub\n", "WRM_CA_OTHER_CA", "", ""},
		"a CA for one group":               {match + "  TrustedUserCAKeys /etc/ssh/sftp_ca.pub\n", "", "WRM_CA_INSTALLED block", block + match + "  TrustedUserCAKeys /etc/ssh/sftp_ca.pub\n", ""},
		"drop-ins that nothing reads":      {"-", "", "WRM_CA_NOT_USED", "-", ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			in := func(s string) string { return strings.ReplaceAll(s, "ROOT", root) }
			read := func(name string) string {
				b, _ := os.ReadFile(filepath.Join(root, name))
				return string(b)
			}
			write := func(name, text string) {
				if err := os.WriteFile(filepath.Join(root, name), []byte(in(text)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(root, "sshd_config.d"), 0o700); err != nil {
				t.Fatal(err)
			}
			if c.cfg != "-" {
				write("sshd_config", c.cfg)
			}
			if c.corp != "" {
				write("sshd_config.d/10-corp.conf", c.corp)
			}
			if c.cfg2 == "" {
				c.cfg2 = c.cfg
			}
			old := []string{sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload}
			sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload = root, "SU=", "sh "+fakeSSHD(t, root), "echo x >> '"+root+"/reloaded'"
			script := sshCAInstallScript()
			sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload = old[0], old[1], old[2], old[3]
			cmd := exec.Command("sh", "-c", script) // #nosec G204 -- the script under test
			cmd.Stdin = strings.NewReader("ssh-ed25519 AAAA wrm\n")
			out, err := cmd.CombinedOutput()
			installed := strings.HasPrefix(c.want, "WRM_CA_INSTALLED")
			if !strings.Contains(string(out), c.want) || (err == nil) != installed {
				t.Fatalf("%v, want %q:\n%s", err, c.want, out)
			}
			if got := read("sshd_config"); c.cfg2 != "-" && got != in(c.cfg2) || c.cfg2 == "-" && got != "" {
				t.Errorf("sshd_config:\n%s\nwant:\n%s", got, in(c.cfg2))
			}
			if got := read("sshd_config.d/50-wrm-ca.conf"); got != in(c.inc2) {
				t.Errorf("drop-in: %q, want %q", got, in(c.inc2))
			}
			if keys, reloaded := read("wrm_user_ca.pub") != "", read("reloaded") != ""; keys != installed || reloaded != installed {
				t.Errorf("keys written: %v, sshd reloaded: %v, want %v", keys, reloaded, installed)
			}
		})
	}
}

// krlRevokes applies a KRL as OpenSSH does (krl.c, is_key_revoked and ssh_krl_check_key): the CA key
// of a certificate is looked up among the revoked keys, then its serial in the sections of that CA.
func krlRevokes(t *testing.T, krl []byte, cert *ssh.Certificate) bool {
	t.Helper()
	str := func(b *[]byte) []byte {
		n := binary.BigEndian.Uint32(*b)
		out := (*b)[4 : 4+n]
		*b = (*b)[4+n:]
		return out
	}
	if !bytes.HasPrefix(krl, []byte("SSHKRL\n\x00")) {
		t.Fatal("not a KRL")
	}
	b := krl[8+4+8+8+8:]
	str(&b)
	str(&b)
	ca := cert.SignatureKey.Marshal()
	for len(b) > 0 {
		typ := b[0]
		b = b[1:]
		data := str(&b)
		switch typ {
		case 1:
			owner := str(&data)
			str(&data)
			for len(data) > 0 {
				kind := data[0]
				data = data[1:]
				list := str(&data)
				if len(owner) > 0 && !bytes.Equal(owner, ca) {
					continue
				}
				switch kind {
				case 0x20:
					for ; len(list) > 0; list = list[8:] {
						if binary.BigEndian.Uint64(list) == cert.Serial {
							return true
						}
					}
				case 0x21:
					if binary.BigEndian.Uint64(list) <= cert.Serial && cert.Serial <= binary.BigEndian.Uint64(list[8:]) {
						return true
					}
				default:
					t.Fatalf("unknown certificate section %#x", kind)
				}
			}
		case 2:
			for len(data) > 0 {
				if bytes.Equal(str(&data), ca) {
					return true
				}
			}
		default:
			t.Fatalf("unknown section %d", typ)
		}
	}
	return false
}

func TestV1458SSHCARotationKeepsLogins(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	mustSetSetting(t, "require_step_up", "0")
	old, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	oldPub, oldSigner := testCARowKey(t, old.ID)
	target := startCATestServer(t, oldPub)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1458-ca-admin", true)
	id := insertTestCAConnection(t, admin.userID, "v1458-ca-conn", target.addr, "ca-remote-1458", "WRM_CA")
	issued := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='ssh_ca.issue' AND conn_id=?`, id).Scan(&n)
		return n
	}
	login := func() (code int, oldKey bool, by ssh.PublicKey) {
		t.Helper()
		var out struct {
			OldKey bool `json:"old_key"`
		}
		code = admin.jsonDo("POST", "/api/admin/ssh-ca/test-login", map[string]int{"conn_id": id}, &out)
		if code == http.StatusOK {
			by = target.lastCert().SignatureKey
		}
		return code, out.OldKey, by
	}
	if code, oldKey, by := login(); code != 200 || oldKey || !bytes.Equal(by.Marshal(), oldPub.Marshal()) {
		t.Fatalf("login before the rotation: %d, old key %v", code, oldKey)
	}

	var rotated struct{ Key sshCAKey }
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/rotate", nil, &rotated); code != 200 {
		t.Fatalf("rotate: %d", code)
	}
	newPub, _ := testCARowKey(t, rotated.Key.ID)

	// The server has only the old key: the login works, and the answer says by which key.
	if code, oldKey, by := login(); code != 200 || !oldKey || !bytes.Equal(by.Marshal(), oldPub.Marshal()) {
		t.Fatalf("login on a server that has only the old key: %d, old key %v", code, oldKey)
	}
	if _, m := lastAuditDetails(t, "ssh_ca.issue"); m["ca"] != old.Fingerprint || m["ca_state"] != sshCAStateTrusted {
		t.Errorf("the audit log does not show the old key: %v", m)
	}
	// It has both: the new key signs, and no certificate of the old key is made.
	target.setAuthorities(oldPub, newPub)
	before := issued()
	if code, oldKey, by := login(); code != 200 || oldKey || !bytes.Equal(by.Marshal(), newPub.Marshal()) {
		t.Fatalf("login on a server that has both keys: %d, old key %v", code, oldKey)
	}
	if n := issued() - before; n != 1 {
		t.Errorf("%d certificates for one login with the active key", n)
	}
	// Retire ends the old key, also on a server that still trusts it.
	target.setAuthorities(oldPub)
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/retire", map[string]int{"id": old.ID}, nil); code != 200 {
		t.Fatalf("retire: %d", code)
	}
	if code, _, _ := login(); code != 502 {
		t.Fatalf("login with a retired key: %d", code)
	}

	// The KRL covers the retired key itself: also a serial that WRM never gave out.
	krl, err := buildSSHCAKRL()
	if err != nil {
		t.Fatal(err)
	}
	cert := func(ca ssh.Signer, serial uint64) *ssh.Certificate {
		return testSignedCert(t, ca, "root", "v1458", serial, time.Now().Add(time.Hour)).PublicKey().(*ssh.Certificate)
	}
	_, newSigner := testCARowKey(t, rotated.Key.ID)
	for serial, c := range map[uint64]*ssh.Certificate{1: cert(oldSigner, 1), 1000: cert(oldSigner, 1000), 0: cert(oldSigner, 0)} {
		if !krlRevokes(t, krl, c) {
			t.Errorf("serial %d of the retired key is not revoked", serial)
		}
	}
	if krlRevokes(t, krl, cert(newSigner, 1)) || krlRevokes(t, krl, cert(newSigner, 1000)) {
		t.Error("the KRL revokes certificates of the active key")
	}
}
