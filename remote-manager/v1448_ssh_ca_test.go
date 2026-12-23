package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// ─── test helpers ────────────────────────────────────

func keepSSHCASettings(t *testing.T) {
	t.Helper()
	keys := []string{"ssh_ca_enabled", "ssh_ca_ttl_seconds", "ssh_ca_principals", "ssh_ca_source_address",
		"ssh_ca_users", "ssh_ca_user_principals", "require_step_up", "step_up_minutes", "security_level", "tunnels_enabled", "tunnel_users"}
	vals := map[string]string{}
	had := map[string]bool{}
	for _, k := range keys {
		vals[k] = getSetting(k)
		settingsStore.RLock()
		_, had[k] = settingsStore.values[k]
		settingsStore.RUnlock()
	}
	t.Cleanup(func() {
		sshCATimeNow = time.Now
		for _, k := range keys {
			if had[k] {
				setSetting(k, vals[k])
				continue
			}
			settingsStore.Lock()
			delete(settingsStore.values, k)
			settingsStore.Unlock()
			db.Exec(`DELETE FROM app_settings WHERE key=?`, k)
		}
	})
	// The connections of these tests belong to ordinary users.
	mustSetSetting(t, "ssh_ca_users", "all")
	mustSetSetting(t, "ssh_ca_user_principals", "ca-*")
}

func resetSSHCATables(t *testing.T) {
	t.Helper()
	db.Exec(`DELETE FROM ssh_ca_keys`)
	db.Exec(`DELETE FROM ssh_ca_revocations`)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM ssh_ca_keys`)
		db.Exec(`DELETE FROM ssh_ca_revocations`)
	})
}

func mustSetSetting(t *testing.T, key, value string) {
	t.Helper()
	if _, err := setSetting(key, value); err != nil {
		t.Fatalf("setSetting(%s=%q): %v", key, value, err)
	}
}

func insertTestCAConnection(t *testing.T, userID int, name, host, username, auth string) int {
	t.Helper()
	res, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, private_key, user_id) VALUES (?,?,?,?,?,?,'',?)`,
		name, "SSH", host, username, auth, "", userID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec(`DELETE FROM connections WHERE id=?`, id) })
	return int(id)
}

func parseTrustedKeysText(t *testing.T, text string) []ssh.PublicKey {
	t.Helper()
	var out []ssh.PublicKey
	for len(bytes.TrimSpace([]byte(text))) > 0 {
		pub, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(text))
		if err != nil {
			t.Fatalf("parse trusted key: %v\n%s", err, text)
		}
		out = append(out, pub)
		text = string(rest)
	}
	return out
}

// caTestServer is an in-process SSH server that trusts a dynamic list of CA
// public keys through ssh.CertChecker and records every accepted certificate.
// It also serves direct-tcpip so jump-host chains can be tested.
type caTestServer struct {
	addr string

	mu          sync.Mutex
	authorities []ssh.PublicKey
	certs       []*ssh.Certificate
}

func startCATestServer(t *testing.T, authorities ...ssh.PublicKey) *caTestServer {
	t.Helper()
	s := &caTestServer{authorities: append([]ssh.PublicKey{}, authorities...)}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			s.mu.Lock()
			auths := append([]ssh.PublicKey{}, s.authorities...)
			s.mu.Unlock()
			checker := &ssh.CertChecker{
				IsUserAuthority: func(a ssh.PublicKey) bool {
					for _, b := range auths {
						if bytes.Equal(a.Marshal(), b.Marshal()) {
							return true
						}
					}
					return false
				},
			}
			perms, err := checker.Authenticate(c, key)
			if err != nil {
				return nil, err
			}
			if cert, ok := key.(*ssh.Certificate); ok {
				s.mu.Lock()
				s.certs = append(s.certs, cert)
				s.mu.Unlock()
			}
			return perms, nil
		},
	}
	cfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s.addr = ln.Addr().String()
	if db != nil {
		db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(s.addr))
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					switch nch.ChannelType() {
					case "direct-tcpip":
						var p struct {
							Host     string
							Port     uint32
							OrigHost string
							OrigPort uint32
						}
						if ssh.Unmarshal(nch.ExtraData(), &p) != nil {
							nch.Reject(ssh.ConnectionFailed, "bad payload")
							continue
						}
						out, err := net.DialTimeout("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))), 5*time.Second)
						if err != nil {
							nch.Reject(ssh.ConnectionFailed, err.Error())
							continue
						}
						ch, creqs, err := nch.Accept()
						if err != nil {
							out.Close()
							continue
						}
						go ssh.DiscardRequests(creqs)
						go func() {
							defer ch.Close()
							defer out.Close()
							done := make(chan struct{}, 2)
							go func() { io.Copy(ch, out); done <- struct{}{} }()
							go func() { io.Copy(out, ch); done <- struct{}{} }()
							<-done
						}()
					default:
						nch.Reject(ssh.UnknownChannelType, "not needed")
					}
				}
			}()
		}
	}()
	return s
}

func (s *caTestServer) setAuthorities(pubs ...ssh.PublicKey) {
	s.mu.Lock()
	s.authorities = append([]ssh.PublicKey{}, pubs...)
	s.mu.Unlock()
}

func (s *caTestServer) lastCert() *ssh.Certificate {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.certs) == 0 {
		return nil
	}
	return s.certs[len(s.certs)-1]
}

func testCARowKey(t *testing.T, id int) (ssh.PublicKey, ssh.Signer) {
	t.Helper()
	var pubLine, encPriv string
	if err := db.QueryRow(`SELECT public_key, private_key FROM ssh_ca_keys WHERE id=?`, id).Scan(&pubLine, &encPriv); err != nil {
		t.Fatal(err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubLine))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(decryptValue(encPriv)))
	if err != nil {
		t.Fatal(err)
	}
	return pub, signer
}

// testSignedCert signs a user certificate directly with a CA signer, for the
// overlap / retired-key scenarios where it is not the active key.
func testSignedCert(t *testing.T, caSigner ssh.Signer, principal, keyID string, serial uint64, notAfter time.Time) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	userSigner, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cert := &ssh.Certificate{
		Key: userSigner.PublicKey(), Serial: serial, CertType: ssh.UserCert, KeyId: keyID,
		ValidPrincipals: []string{principal},
		ValidAfter:      uint64(time.Now().Add(-2 * time.Minute).Unix()),
		ValidBefore:     uint64(notAfter.Unix()),
		Permissions:     ssh.Permissions{Extensions: map[string]string{"permit-pty": ""}},
	}
	if err := cert.SignCert(rand.Reader, caSigner); err != nil {
		t.Fatal(err)
	}
	cs, err := ssh.NewCertSigner(cert, userSigner)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// dialWithCert connects directly with one certificate signer and normal host-key checking.
func dialWithCert(t *testing.T, addr, user string, userID int, cs ssh.Signer) (*ssh.Client, error) {
	t.Helper()
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(cs)},
		HostKeyCallback: sshHostKeyCallback(Connection{Host: ensurePort(addr, "SSH"), UserID: userID}, nil),
		Timeout:         5 * time.Second,
	}
	return ssh.Dial("tcp", addr, cfg)
}

func lastAuditDetails(t *testing.T, action string) (string, map[string]interface{}) {
	t.Helper()
	var details string
	if err := db.QueryRow(`SELECT details FROM audit_log WHERE action=? ORDER BY id DESC LIMIT 1`, action).Scan(&details); err != nil {
		t.Fatalf("audit %s: %v", action, err)
	}
	var m map[string]interface{}
	_ = json.Unmarshal([]byte(details), &m)
	return details, m
}

// ─── tests ───────────────────────────────────────────

func TestV1448SSHCASettingsAndSchema(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)

	if getSetting("ssh_ca_enabled") != "0" || getSetting("ssh_ca_ttl_seconds") != "300" ||
		getSetting("ssh_ca_principals") != "{conn_user}" || getSetting("ssh_ca_source_address") != "" {
		t.Fatalf("unsafe CA defaults: enabled=%q ttl=%q principals=%q source=%q",
			getSetting("ssh_ca_enabled"), getSetting("ssh_ca_ttl_seconds"), getSetting("ssh_ca_principals"), getSetting("ssh_ca_source_address"))
	}
	for _, bad := range []string{"59", "3601", "abc"} {
		if _, err := setSetting("ssh_ca_ttl_seconds", bad); err == nil {
			t.Errorf("invalid TTL accepted: %q", bad)
		}
	}
	for _, bad := range []string{"", "plain text", "{unknown}", "{team:bad/name}", "{conn_user", "a,b c"} {
		if _, err := setSetting("ssh_ca_principals", bad); err == nil {
			t.Errorf("invalid principals accepted: %q", bad)
		}
	}
	if v, err := setSetting("ssh_ca_principals", " {conn_user}, wrm-{wrm_user}, {team:ops} "); err != nil || v != "{conn_user},wrm-{wrm_user},{team:ops}" {
		t.Fatalf("valid principals refused: %q %v", v, err)
	}
	for _, bad := range []string{"not-an-ip", "192.0.2.0/33", "192.0.2.1, bad"} {
		if _, err := setSetting("ssh_ca_source_address", bad); err == nil {
			t.Errorf("invalid source address accepted: %q", bad)
		}
	}
	if v, err := setSetting("ssh_ca_source_address", "192.0.2.10, 198.51.100.0/24"); err != nil || v != "192.0.2.10,198.51.100.0/24" {
		t.Fatalf("valid source address refused: %q %v", v, err)
	}

	// Additive schema and idempotent init.
	initSSHCASchema()
	for _, col := range []string{"id", "public_key", "private_key", "state", "created_at", "retired_at", "next_serial"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('ssh_ca_keys') WHERE name=?`, col).Scan(&n)
		if n != 1 {
			t.Errorf("ssh_ca_keys lacks column %s", col)
		}
	}
	var old int
	db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'ssh_ca_keys_old_%'`).Scan(&old)
	if old != 0 {
		t.Fatalf("initSSHCASchema set a table aside (%d old tables)", old)
	}
}

func TestV1448SSHCALifecycleAPIAndStepUp(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "require_step_up", "1")
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	admin := newTestUser(t, srv, "ca-admin-1448", true)
	other := newTestUser(t, srv, "ca-plain-1448", false)
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)

	// Non-administrator: every endpoint refused.
	if code := other.jsonDo("GET", "/api/admin/ssh-ca", nil, nil); code != 403 {
		t.Fatalf("non-admin GET status: %d", code)
	}
	if code := other.jsonDo("POST", "/api/admin/ssh-ca", nil, nil); code != 403 {
		t.Fatalf("non-admin POST status: %d", code)
	}
	if code := other.jsonDo("GET", "/api/admin/ssh-ca/trusted", nil, nil); code != 403 {
		t.Fatalf("non-admin trusted status: %d", code)
	}
	if code := other.jsonDo("GET", "/api/admin/ssh-ca/krl", nil, nil); code != 403 {
		t.Fatalf("non-admin krl status: %d", code)
	}

	// Administrator without fresh step-up gets the step_up challenge.
	var ch map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca", nil, &ch); code != 403 || ch["step_up"] != true {
		t.Fatalf("create without step-up: %d %v", code, ch)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)

	var created struct {
		OK  bool     `json:"ok"`
		Key sshCAKey `json:"key"`
	}
	raw := admin.do("POST", "/api/admin/ssh-ca", nil, "")
	body, _ := io.ReadAll(raw.Body)
	raw.Body.Close()
	if raw.StatusCode != 200 {
		t.Fatalf("create: %d %s", raw.StatusCode, body)
	}
	if err := json.Unmarshal(body, &created); err != nil || !created.OK || created.Key.ID == 0 || created.Key.State != sshCAStateActive {
		t.Fatalf("create response: %s %v", body, err)
	}
	for _, forbidden := range []string{"PRIVATE KEY", "private_key"} {
		if bytes.Contains(body, []byte(forbidden)) {
			t.Fatalf("create response exposes %q: %s", forbidden, body)
		}
	}
	if created.Key.Fingerprint == "" || !strings.HasPrefix(created.Key.PublicKey, "ssh-ed25519 ") {
		t.Fatalf("CA key view incomplete: %+v", created.Key)
	}
	var encPriv string
	if err := db.QueryRow(`SELECT private_key FROM ssh_ca_keys WHERE id=?`, created.Key.ID).Scan(&encPriv); err != nil || encPriv == "" {
		t.Fatalf("private key not stored: %v", err)
	}
	if strings.Contains(encPriv, "PRIVATE KEY") || strings.Contains(string(body), encPriv) {
		t.Fatal("private CA key stored or returned in clear text")
	}
	if _, err := ssh.ParsePrivateKey([]byte(decryptValue(encPriv))); err != nil {
		t.Fatalf("stored private key does not decrypt/parse: %v", err)
	}
	// Issue one certificate with the first CA key, so retiring it has a serial to revoke in the KRL.
	mustSetSetting(t, "ssh_ca_enabled", "1")
	lifeConn := Connection{ID: 424242, Name: "ca-lifecycle-1448", Username: "ca-lifecycle-remote-1448"}
	if cs, cert, err := sshCAIssueCert(lifeConn, sshCAActorForUser(admin.userID, "lifecycle")); err != nil || cs == nil || cert == nil || cert.Serial != 1 {
		t.Fatalf("issue with the first CA key: %v %+v", err, cert)
	}

	// Second create refused; rotate needs step-up and produces overlap.
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca", nil, nil); code != 409 {
		t.Fatalf("second create status: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/rotate", nil, nil); code != 403 {
		t.Fatalf("rotate without step-up: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	var rotated struct {
		OK       bool     `json:"ok"`
		Key      sshCAKey `json:"key"`
		Previous sshCAKey `json:"previous"`
	}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/rotate", nil, &rotated); code != 200 || !rotated.OK ||
		rotated.Key.State != sshCAStateActive || rotated.Previous.State != sshCAStateActive || rotated.Previous.ID != created.Key.ID {
		t.Fatalf("rotate: %d %+v", code, rotated)
	}
	var list struct {
		Keys []sshCAKey `json:"keys"`
	}
	if code := admin.jsonDo("GET", "/api/admin/ssh-ca", nil, &list); code != 200 || len(list.Keys) != 2 {
		t.Fatalf("list after rotate: %d %+v", code, list)
	}
	states := map[int]string{}
	for _, k := range list.Keys {
		states[k.ID] = k.State
	}
	if states[rotated.Key.ID] != sshCAStateActive || states[created.Key.ID] != sshCAStateTrusted {
		t.Fatalf("rotation states: %+v", states)
	}
	// TrustedUserCAKeys has both keys during the overlap.
	tr := admin.do("GET", "/api/admin/ssh-ca/trusted", nil, "")
	trustedBody, _ := io.ReadAll(tr.Body)
	tr.Body.Close()
	if tr.StatusCode != 200 {
		t.Fatalf("trusted: %d %s", tr.StatusCode, trustedBody)
	}
	if !bytes.Contains(trustedBody, []byte(created.Key.PublicKey)) || !bytes.Contains(trustedBody, []byte(rotated.Key.PublicKey)) {
		t.Fatalf("trusted keys missing overlap: %s", trustedBody)
	}
	if bytes.Contains(trustedBody, []byte("PRIVATE KEY")) {
		t.Fatal("trusted endpoint returned private key material")
	}
	// Retiring the active key is refused; retiring the trusted old key works.
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/retire", map[string]int{"id": rotated.Key.ID}, nil); code != 409 {
		t.Fatalf("retire active status: %d", code)
	}
	var retired struct {
		OK  bool     `json:"ok"`
		Key sshCAKey `json:"key"`
	}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/retire", map[string]int{"id": created.Key.ID}, &retired); code != 200 || !retired.OK || retired.Key.State != sshCAStateRetired {
		t.Fatalf("retire trusted: %d %+v", code, retired)
	}
	tr = admin.do("GET", "/api/admin/ssh-ca/trusted", nil, "")
	trustedBody, _ = io.ReadAll(tr.Body)
	tr.Body.Close()
	if bytes.Contains(trustedBody, []byte(created.Key.PublicKey)) || !bytes.Contains(trustedBody, []byte(rotated.Key.PublicKey)) {
		t.Fatalf("retired key still trusted: %s", trustedBody)
	}
	// KRL has the retired key as a certificate section.
	kr := admin.do("GET", "/api/admin/ssh-ca/krl", nil, "")
	krl, _ := io.ReadAll(kr.Body)
	kr.Body.Close()
	if kr.StatusCode != 200 || !bytes.HasPrefix(krl, []byte("SSHKRL\n\x00")) {
		t.Fatalf("krl: %d %q", kr.StatusCode, krl)
	}
	if len(krl) < 40 {
		t.Fatalf("krl too short: %d", len(krl))
	}
	version := binary.BigEndian.Uint32(krl[8:12])
	if version != 1 {
		t.Fatalf("krl format version: %d", version)
	}
	oldPub, _ := testCARowKey(t, created.Key.ID)
	if !bytes.Contains(krl, oldPub.Marshal()) {
		t.Fatal("KRL does not name the retired CA key")
	}

	// Audit entries exist and carry no private key material.
	for _, action := range []string{"ssh_ca.create", "ssh_ca.rotate", "ssh_ca.retire"} {
		details, _ := lastAuditDetails(t, action)
		if strings.Contains(details, "PRIVATE KEY") || strings.Contains(details, encPriv) || strings.Contains(details, "private_key") {
			t.Fatalf("%s audit leaks private key: %s", action, details)
		}
	}
}

func TestV1448SSHCACertificateAuthAndKeyIDs(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	mustSetSetting(t, "ssh_ca_ttl_seconds", "300")
	caKey, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	caPub, _ := testCARowKey(t, caKey.ID)
	srv := startCATestServer(t, caPub)

	httpSrv := httptest.NewServer(newRouter())
	defer httpSrv.Close()
	user := newTestUser(t, httpSrv, "ca-login-user-1448", false)
	connName := "ca-conn-1448-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	connUser := "ca-remote-1448"
	connID := insertTestCAConnection(t, user.userID, connName, srv.addr, connUser, "WRM_CA")

	// Human acting user comes through authorizeConnection.
	req := httptest.NewRequest("GET", "/ws/ssh?id="+strconv.Itoa(connID), nil)
	req.AddCookie(user.cookie)
	req.RemoteAddr = "127.0.0.1:5555"
	acc, code, msg := authorizeConnection(req, connID, PermTerminal)
	if acc == nil {
		t.Fatalf("authorizeConnection: %d %s", code, msg)
	}
	c, err := loadConnection(connID)
	if err != nil {
		t.Fatal(err)
	}
	c = acc.withConnection(c, "t42")
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatalf("WRM_CA human dial: %v", err)
	}
	cl.Close()
	cert1 := srv.lastCert()
	if cert1 == nil {
		t.Fatal("server saw no certificate")
	}
	if want := "wrm:ca-login-user-1448:t42"; cert1.KeyId != want {
		t.Fatalf("human key id = %q, want %q", cert1.KeyId, want)
	}
	if cert1.Serial != 1 {
		t.Fatalf("first serial = %d, want 1", cert1.Serial)
	}
	if len(cert1.ValidPrincipals) != 1 || cert1.ValidPrincipals[0] != connUser {
		t.Fatalf("principals = %v", cert1.ValidPrincipals)
	}
	if _, ok := cert1.Extensions["permit-pty"]; !ok {
		t.Fatal("permit-pty missing")
	}
	if _, ok := cert1.Extensions["permit-port-forwarding"]; !ok {
		t.Fatal("permit-port-forwarding missing when tunnels are allowed")
	}
	for _, bad := range []string{"permit-agent-forwarding", "permit-X11-forwarding", "permit-user-rc"} {
		if _, ok := cert1.Extensions[bad]; ok {
			t.Fatalf("forbidden extension present: %s", bad)
		}
	}
	now := time.Now().Unix()
	if int64(cert1.ValidAfter) > now-55 || int64(cert1.ValidAfter) < now-65 {
		t.Fatalf("ValidAfter = %d (now %d)", cert1.ValidAfter, now)
	}
	if int64(cert1.ValidBefore) < now+290 || int64(cert1.ValidBefore) > now+310 {
		t.Fatalf("ValidBefore = %d (now %d)", cert1.ValidBefore, now)
	}

	// Second dial: serial increments and both are audited with neutral details.
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("second WRM_CA dial: %v", err)
	}
	cl.Close()
	cert2 := srv.lastCert()
	if cert2 == nil || cert2.Serial != 2 {
		t.Fatalf("second serial: %+v", cert2)
	}
	rows, err := db.Query(`SELECT details FROM audit_log WHERE action='ssh_ca.issue' ORDER BY id DESC LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	serials := []float64{}
	for rows.Next() {
		var details string
		rows.Scan(&details)
		var m map[string]interface{}
		json.Unmarshal([]byte(details), &m)
		if m["key_id"] != "wrm:ca-login-user-1448:t42" || m["conn"] != connName || m["user"] != "ca-login-user-1448" {
			t.Fatalf("issue audit details: %s", details)
		}
		if s, ok := m["serial"].(float64); ok {
			serials = append(serials, s)
		}
		if strings.Contains(details, "private_key") || strings.Contains(details, "PRIVATE KEY") {
			t.Fatalf("issue audit leaks key: %s", details)
		}
	}
	rows.Close()
	if len(serials) != 2 || !((serials[0] == 2 && serials[1] == 1) || (serials[0] == 1 && serials[1] == 2)) {
		t.Fatalf("audited serials: %v", serials)
	}

	// Source address critical option is written into the certificate.
	mustSetSetting(t, "ssh_ca_source_address", "127.0.0.1/32, 192.0.2.0/24")
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("dial with allowed source address: %v", err)
	}
	cl.Close()
	if got := srv.lastCert().CriticalOptions["source-address"]; got != "127.0.0.1/32,192.0.2.0/24" {
		t.Fatalf("source-address option = %q", got)
	}

	// Tunnels disabled for this user: no permit-port-forwarding.
	mustSetSetting(t, "ssh_ca_source_address", "")
	mustSetSetting(t, "tunnel_users", "admins")
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("dial without tunnels: %v", err)
	}
	cl.Close()
	if _, ok := srv.lastCert().Extensions["permit-port-forwarding"]; ok {
		t.Fatal("permit-port-forwarding present although tunnels are not allowed")
	}
	mustSetSetting(t, "tunnel_users", "all")

	// Principal templates: {wrm_user} and literal text work; a template that
	// does not name the connection user fails the server's principal check.
	mustSetSetting(t, "ssh_ca_principals", "wrm-{wrm_user}")
	if _, err := dialSSH(c, nil); err == nil {
		t.Fatal("certificate with wrong principal was accepted")
	}
	mustSetSetting(t, "ssh_ca_principals", "{conn_user},{wrm_user},wrm-{wrm_user}")
	mustSetSetting(t, "ssh_ca_user_principals", "ca-*,wrm-ca-*")
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("dial with extra principals: %v", err)
	}
	cl.Close()
	gotPrincipals := srv.lastCert().ValidPrincipals
	if len(gotPrincipals) != 3 || gotPrincipals[1] != "ca-login-user-1448" || gotPrincipals[2] != "wrm-ca-login-user-1448" {
		t.Fatalf("expanded principals: %v", gotPrincipals)
	}
	// A template naming only a team the user is not in must issue no certificate
	// (no silent fallback to the connection user).
	mustSetSetting(t, "ssh_ca_principals", "{team:ca-missing-team-1448}")
	if _, err := dialSSH(c, nil); err == nil {
		t.Fatal("team-restricted principal template fell back to the connection user")
	}
	mustSetSetting(t, "ssh_ca_principals", "{conn_user}")

	// Expired certificate: issue with the clock two hours in the past.
	sshCATimeNow = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	if _, err := dialSSH(c, nil); err == nil {
		t.Fatal("expired WRM CA certificate was accepted")
	}
	sshCATimeNow = time.Now

	// AI and MCP session key IDs use the wrm-ai prefix and the AI session id.
	ai := &aiSession{ID: 77, UID: "ai-uid-1448", UserID: user.userID, Username: "ca-ai-user-1448", ConnID: connID}
	aiClient, err := ai.sshClient()
	if err != nil {
		t.Fatalf("AI WRM_CA dial: %v", err)
	}
	aiClient.Close()
	ai.mu.Lock()
	ai.client = nil
	ai.mu.Unlock()
	aiCert := srv.lastCert()
	if wantPrefix := "wrm-ai:ca-ai-user-1448:"; aiCert == nil || !strings.HasPrefix(aiCert.KeyId, wantPrefix) {
		t.Fatalf("AI key id = %+v, want prefix %q", aiCert, wantPrefix)
	}
	if !strings.Contains(aiCert.KeyId, "77") {
		t.Fatalf("AI key id lacks session id: %q", aiCert.KeyId)
	}
	ai.Transport = "mcp"
	aiClient, err = ai.sshClient()
	if err != nil {
		t.Fatalf("MCP WRM_CA dial: %v", err)
	}
	aiClient.Close()
	ai.mu.Lock()
	ai.client = nil
	ai.mu.Unlock()
	if got := srv.lastCert(); got == nil || !strings.HasPrefix(got.KeyId, "wrm-ai:ca-ai-user-1448:") {
		t.Fatalf("MCP key id = %+v", got)
	}
}

func TestV1448SSHCARotationOverlapAndRetiredKey(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	ca1, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub1, signer1 := testCARowKey(t, ca1.ID)
	srv := startCATestServer(t, pub1)
	httpSrv := httptest.NewServer(newRouter())
	defer httpSrv.Close()
	user := newTestUser(t, httpSrv, "ca-rotate-user-1448", false)
	connUser := "ca-rotate-remote-1448"
	connID := insertTestCAConnection(t, user.userID, "ca-rotate-conn-1448-"+strconv.FormatInt(time.Now().UnixNano(), 10), srv.addr, connUser, "WRM_CA")

	req := httptest.NewRequest("GET", "/ws/ssh?id="+strconv.Itoa(connID), nil)
	req.AddCookie(user.cookie)
	acc, _, _ := authorizeConnection(req, connID, PermTerminal)
	if acc == nil {
		t.Fatal("authorizeConnection failed")
	}
	c, _ := loadConnection(connID)
	c = acc.withConnection(c, "t1")

	// Active CA1 works and issues serial 1.
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatalf("CA1 dial: %v", err)
	}
	cl.Close()

	// Rotate: CA1 becomes trusted, CA2 is active.
	ca2, prev, err := sshCARotateKey()
	if err != nil || prev.ID != ca1.ID || ca2.State != sshCAStateActive {
		t.Fatalf("rotate: %+v %+v %v", ca2, prev, err)
	}
	if k, _ := loadSSHCAKey(ca1.ID); k.State != sshCAStateTrusted {
		t.Fatalf("old key not trusted: %+v", k)
	}
	pub2, _ := testCARowKey(t, ca2.ID)
	// A server that only knows CA1 refuses the new active CA2.
	if _, err := dialSSH(c, nil); err == nil {
		t.Fatal("CA2 certificate was accepted by a server trusting only CA1")
	}
	// During the overlap, TrustedUserCAKeys has both keys and both work.
	srv.setAuthorities(pub1, pub2)
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("overlap active CA2 dial: %v", err)
	}
	cl.Close()
	// A still-valid certificate signed by the trusted old CA1 also works.
	oldCert := testSignedCert(t, signer1, connUser, "test-old-ca", 1, time.Now().Add(time.Minute))
	cl, err = dialWithCert(t, srv.addr, connUser, user.userID, oldCert)
	if err != nil {
		t.Fatalf("certificate from trusted old CA1 refused: %v", err)
	}
	cl.Close()

	trusted, err := sshCATrustedKeysText()
	if err != nil {
		t.Fatal(err)
	}
	if len(parseTrustedKeysText(t, trusted)) != 2 {
		t.Fatalf("trusted file during overlap:\n%s", trusted)
	}

	// Retire CA1: now the server that follows the trusted file trusts only CA2,
	// the old CA1 certificate fails and the active CA2 login still works.
	if _, err := sshCARetireKey(ca1.ID); err != nil {
		t.Fatal(err)
	}
	trusted, _ = sshCATrustedKeysText()
	pubs := parseTrustedKeysText(t, trusted)
	if len(pubs) != 1 || !bytes.Equal(pubs[0].Marshal(), pub2.Marshal()) {
		t.Fatalf("trusted file after retire:\n%s", trusted)
	}
	srv.setAuthorities(pubs...)
	if cl, err := dialWithCert(t, srv.addr, connUser, user.userID, oldCert); err == nil {
		cl.Close()
		t.Fatal("certificate signed by retired CA1 was accepted")
	}
	cl, err = dialSSH(c, nil)
	if err != nil {
		t.Fatalf("active CA2 dial after retiring CA1: %v", err)
	}
	cl.Close()

	// KRL revokes CA1's issued serial range (serial 1 was issued by CA1).
	krl, err := buildSSHCAKRL()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(krl, pub1.Marshal()) {
		t.Fatal("KRL lacks retired CA1 key blob")
	}
	if bytes.Contains(krl, pub2.Marshal()) {
		t.Fatal("KRL revokes the active CA2 without any revoked serial")
	}
	// The KRL serial range is 1..1 (CA1 issued serial 1 before rotation):
	// sub-section 0x21, string length 16, uint64 1, uint64 1.
	rangeSub := []byte{0x21, 0, 0, 0, 16, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1}
	if !bytes.Contains(krl, rangeSub) {
		t.Fatal("KRL lacks the retired CA's 1..1 certificate serial range")
	}
}

func TestV1448SSHCAPrivateKeyNeverLeaks(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	var logs bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(io.MultiWriter(&logs, oldWriter))
	defer log.SetOutput(oldWriter)

	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	admin := newTestUser(t, srv, "ca-leak-admin-1448", true)
	var created struct {
		Key sshCAKey `json:"key"`
	}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca", nil, &created); code != 200 {
		t.Fatalf("create: %d", code)
	}
	var encPriv string
	db.QueryRow(`SELECT private_key FROM ssh_ca_keys WHERE id=?`, created.Key.ID).Scan(&encPriv)
	plain := decryptValue(encPriv)
	if plain == "" || encPriv == "" {
		t.Fatal("CA key not stored encrypted")
	}
	// Issue one certificate so the audit path is exercised too.
	connID := insertTestCAConnection(t, admin.userID, "ca-leak-conn-1448-"+strconv.FormatInt(time.Now().UnixNano(), 10), "127.0.0.1:1", "ca-leak-user", "WRM_CA")
	c, _ := loadConnection(connID)
	c.caActor = sshCAActorForUser(admin.userID, "leak-test")
	_, _, _ = sshCAIssueCert(c, c.caActor)

	needles := []string{"PRIVATE KEY", encPriv, strings.Split(strings.TrimSpace(plain), "\n")[1]}
	for _, path := range []string{"/api/admin/ssh-ca", "/api/admin/ssh-ca/trusted", "/api/admin/ssh-ca/krl"} {
		resp := admin.do("GET", path, nil, "")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		for _, needle := range needles {
			if needle != "" && bytes.Contains(body, []byte(needle)) {
				t.Fatalf("%s leaks private key material (%q)", path, needle)
			}
		}
	}
	rows, err := db.Query(`SELECT details FROM audit_log WHERE action LIKE 'ssh_ca.%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var details string
		rows.Scan(&details)
		for _, needle := range needles {
			if needle != "" && strings.Contains(details, needle) {
				t.Fatalf("audit leaks private key material: %s", details)
			}
		}
	}
	for _, needle := range needles {
		if needle != "" && strings.Contains(logs.String(), needle) {
			t.Fatal("server log contains private key material")
		}
	}
}

func TestV1448SSHCACAJumpHost(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "ssh_ca_enabled", "1")
	caKey, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	caPub, _ := testCARowKey(t, caKey.ID)
	jumpSrv := startCATestServer(t, caPub)
	targetSrv := startCATestServer(t, caPub)
	httpSrv := httptest.NewServer(newRouter())
	defer httpSrv.Close()
	user := newTestUser(t, httpSrv, "ca-jump-user-1448", false)
	jumpID := insertTestCAConnection(t, user.userID, "ca-jump-1448-"+strconv.FormatInt(time.Now().UnixNano(), 10), jumpSrv.addr, "ca-jump-account-1448", "WRM_CA")
	targetID := insertTestCAConnection(t, user.userID, "ca-target-1448-"+strconv.FormatInt(time.Now().UnixNano(), 10), targetSrv.addr, "ca-target-account-1448", "WRM_CA")
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jumpID, targetID)
	c, err := loadConnection(targetID)
	if err != nil {
		t.Fatal(err)
	}
	c.caActor = sshCAActorForUser(user.userID, "jump-session")
	cl, err := dialSSH(c, nil)
	if err != nil {
		t.Fatalf("jump chain WRM_CA dial: %v", err)
	}
	cl.Close()
	if jumpSrv.lastCert() == nil || targetSrv.lastCert() == nil {
		t.Fatal("jump or target did not receive a certificate")
	}
	for _, cert := range []*ssh.Certificate{jumpSrv.lastCert(), targetSrv.lastCert()} {
		if !strings.HasPrefix(cert.KeyId, "wrm:ca-jump-user-1448:") {
			t.Fatalf("jump chain key id = %q", cert.KeyId)
		}
	}
	if got := jumpSrv.lastCert().ValidPrincipals; len(got) != 1 || got[0] != "ca-jump-account-1448" {
		t.Fatalf("jump principals: %v", got)
	}
	if got := targetSrv.lastCert().ValidPrincipals; len(got) != 1 || got[0] != "ca-target-account-1448" {
		t.Fatalf("target principals: %v", got)
	}
}

func TestV1448SSHCAInstallHelper(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "require_step_up", "0")
	mustSetSetting(t, "ssh_ca_enabled", "1")
	if _, err := sshCACreateKey(); err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(newRouter())
	defer httpSrv.Close()
	admin := newTestUser(t, httpSrv, "ca-install-admin-1448", true)

	fake := startFakeHost(t, "cainstall", "pw-cainstall-1448")
	connID := insertTestCAConnection(t, admin.userID, "ca-install-conn-1448-"+strconv.FormatInt(time.Now().UnixNano(), 10), fake.addr, fake.user, "PASSWORD")
	db.Exec(`UPDATE connections SET password=? WHERE id=?`, encryptValue("pw-cainstall-1448"), connID)

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sshd_config.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "sshd_config")
	origCfg := "Include /etc/ssh/sshd_config.d/*.conf\nPermitRootLogin no\n"
	if err := os.WriteFile(cfgPath, []byte(origCfg), 0o644); err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(root, "wrm_user_ca.pub")
	origPub := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOldFixtureKeyOld cainstall\n"
	if err := os.WriteFile(pubPath, []byte(origPub), 0o600); err != nil {
		t.Fatal(err)
	}
	dropinPath := filepath.Join(root, "sshd_config.d", "50-wrm-ca.conf")
	failFlag := filepath.Join(root, "sshd-fail")
	reloadLog := filepath.Join(root, "reload.log")
	sshdScript := filepath.Join(root, "fake-sshd.sh")
	if err := os.WriteFile(sshdScript, []byte("#!/bin/sh\nif [ -f '"+failFlag+"' ]; then echo 'fake sshd: bad configuration' >&2; exit 1; fi\necho 'fake sshd -t ok'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	reloadScript := filepath.Join(root, "fake-reload.sh")
	if err := os.WriteFile(reloadScript, []byte("#!/bin/sh\necho reload >> '"+reloadLog+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	oldDir, oldPriv, oldTest, oldReload := sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHDTest, sshCAInstallSSHDReload
	sshCAInstallDir = root
	sshCAInstallPrivilege = "SU="
	sshCAInstallSSHDTest = "sh " + sshdScript + " -t"
	sshCAInstallSSHDReload = "sh " + reloadScript
	t.Cleanup(func() {
		sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHDTest, sshCAInstallSSHDReload = oldDir, oldPriv, oldTest, oldReload
	})

	// Preview shows the commands and changes nothing.
	var plan sshCAInstallResult
	if code := admin.jsonDo("GET", "/api/admin/ssh-ca/install?conn_id="+strconv.Itoa(connID), nil, &plan); code != 200 || !plan.OK || len(plan.Commands) == 0 {
		t.Fatalf("install preview: %d %+v", code, plan)
	}
	joined := strings.Join(plan.Commands, "\n")
	// The default paths are shown in the commands; with the test root they carry the temp directory.
	if !strings.Contains(joined, "TrustedUserCAKeys "+pubPath) || !strings.Contains(joined, dropinPath) || !strings.Contains(joined, "sshd -t") {
		t.Fatalf("preview commands:\n%s", joined)
	}
	if got, _ := os.ReadFile(pubPath); string(got) != origPub {
		t.Fatal("preview modified the trusted key file")
	}
	if _, err := os.Stat(dropinPath); err == nil {
		t.Fatal("preview created the drop-in")
	}

	// Simulated sshd -t failure restores all previous files and does not reload.
	if err := os.WriteFile(failFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/install", map[string]int{"conn_id": connID}, nil); code < 500 {
		t.Fatalf("failed install status: %d", code)
	}
	if got, _ := os.ReadFile(pubPath); string(got) != origPub {
		t.Fatalf("pub file not restored after sshd -t failure: %q", got)
	}
	if _, err := os.Stat(dropinPath); err == nil {
		t.Fatal("drop-in left behind after sshd -t failure")
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != origCfg {
		t.Fatalf("sshd_config changed after failure: %q", got)
	}
	if _, err := os.Stat(reloadLog); err == nil {
		t.Fatal("sshd was reloaded although sshd -t failed")
	}
	if _, m := lastAuditDetails(t, "ssh_ca.install_failed"); m["conn_id"] == nil {
		t.Fatal("install failure not audited")
	}

	// Successful install in drop-in mode.
	if err := os.Remove(failFlag); err != nil {
		t.Fatal(err)
	}
	var installed sshCAInstallResult
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/install", map[string]int{"conn_id": connID}, &installed); code != 200 || !installed.OK || installed.Mode != "drop-in" {
		t.Fatalf("install drop-in: %d %+v", code, installed)
	}
	trusted, _ := sshCATrustedKeysText()
	if got, _ := os.ReadFile(pubPath); string(got) != trusted {
		t.Fatalf("pub file content = %q, want %q", got, trusted)
	}
	dropin, err := os.ReadFile(dropinPath)
	if err != nil || !strings.Contains(string(dropin), "TrustedUserCAKeys "+pubPath) {
		t.Fatalf("drop-in content = %q (%v)", dropin, err)
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != origCfg {
		t.Fatalf("drop-in mode changed sshd_config: %q", got)
	}
	if reload, err := os.ReadFile(reloadLog); err != nil || !strings.Contains(string(reload), "reload") {
		t.Fatalf("sshd was not reloaded: %q %v", reload, err)
	}
	if _, m := lastAuditDetails(t, "ssh_ca.install"); m["mode"] != "drop-in" {
		t.Fatalf("install audit: %v", m)
	}

	// Block mode: no Include line -> marked block in sshd_config; failure restores it.
	root2 := t.TempDir()
	cfg2 := filepath.Join(root2, "sshd_config")
	origCfg2 := "PermitRootLogin no"
	if err := os.WriteFile(cfg2, []byte(origCfg2), 0o644); err != nil {
		t.Fatal(err)
	}
	failFlag2 := filepath.Join(root2, "sshd-fail")
	if err := os.WriteFile(failFlag2, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	sshCAInstallDir = root2
	sshCAInstallSSHDTest = "sh " + sshdScript + " -t"
	// Point the fake script at root2's fail flag through a second script.
	sshdScript2 := filepath.Join(root2, "fake-sshd.sh")
	if err := os.WriteFile(sshdScript2, []byte("#!/bin/sh\nif [ -f '"+failFlag2+"' ]; then echo 'fake sshd: bad configuration' >&2; exit 1; fi\necho ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	reloadLog2 := filepath.Join(root2, "reload.log")
	reloadScript2 := filepath.Join(root2, "fake-reload.sh")
	if err := os.WriteFile(reloadScript2, []byte("#!/bin/sh\necho reload >> '"+reloadLog2+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	sshCAInstallSSHDTest = "sh " + sshdScript2 + " -t"
	sshCAInstallSSHDReload = "sh " + reloadScript2
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/install", map[string]int{"conn_id": connID}, nil); code < 500 {
		t.Fatalf("block mode failed install status: %d", code)
	}
	if got, _ := os.ReadFile(cfg2); string(got) != origCfg2 {
		t.Fatalf("sshd_config not restored in block mode: %q", got)
	}
	if err := os.Remove(failFlag2); err != nil {
		t.Fatal(err)
	}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/install", map[string]int{"conn_id": connID}, &installed); code != 200 || installed.Mode != "block" {
		t.Fatalf("install block mode: %d %+v", code, installed)
	}
	cfgText, _ := os.ReadFile(cfg2)
	if !strings.Contains(string(cfgText), "# BEGIN WRM SSH CA") || !strings.Contains(string(cfgText), "TrustedUserCAKeys "+filepath.Join(root2, "wrm_user_ca.pub")) ||
		!strings.HasSuffix(string(cfgText), "# END WRM SSH CA\n") {
		t.Fatalf("sshd_config marked block:\n%s", cfgText)
	}
	if _, err := os.ReadFile(reloadLog2); err != nil {
		t.Fatalf("block mode did not reload sshd: %v", err)
	}
}

func TestV1448SSHCATestLoginAndPosture(t *testing.T) {
	keepSSHCASettings(t)
	resetSSHCATables(t)
	mustSetSetting(t, "require_step_up", "0")
	mustSetSetting(t, "ssh_ca_enabled", "1")
	caKey, err := sshCACreateKey()
	if err != nil {
		t.Fatal(err)
	}
	caPub, _ := testCARowKey(t, caKey.ID)
	srv := startCATestServer(t, caPub)
	httpSrv := httptest.NewServer(newRouter())
	defer httpSrv.Close()
	admin := newTestUser(t, httpSrv, "ca-test-admin-1448", true)
	user := newTestUser(t, httpSrv, "ca-posture-user-1448", false)
	dyn := strconv.FormatInt(time.Now().UnixNano(), 10)
	caConnID := insertTestCAConnection(t, user.userID, "ca-posture-ca-1448-"+dyn, srv.addr, "ca-posture-remote-1448", "WRM_CA")
	staticID := insertTestCAConnection(t, admin.userID, "ca-posture-static-1448-"+dyn, "127.0.0.1:2200", "root", "PASSWORD")
	db.Exec(`UPDATE connections SET password=? WHERE id=?`, encryptValue("pw-ca-posture-1448"), staticID)

	// Test login connects once with WRM_CA although the connection login is PASSWORD.
	db.Exec(`UPDATE connections SET host=? WHERE id=?`, srv.addr, staticID)
	var testRes map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/ssh-ca/test-login", map[string]int{"conn_id": staticID}, &testRes); code != 200 || testRes["ok"] != true {
		t.Fatalf("test login with WRM_CA: %d %v", code, testRes)
	}
	if cert := srv.lastCert(); cert == nil || !strings.HasPrefix(cert.KeyId, "wrm:") {
		t.Fatalf("test login certificate: %+v", cert)
	}
	if _, m := lastAuditDetails(t, "ssh_ca.test_login"); m["conn_id"] == nil {
		t.Fatal("test login not audited")
	}
	_ = caConnID

	// Posture counts SSH connections that still use a static login when CA is on.
	mustSetSetting(t, "security_level", "business")
	var baseline int
	db.QueryRow(`SELECT COUNT(*) FROM connections WHERE UPPER(protocol) IN ('SSH','SFTP') AND UPPER(COALESCE(auth_method,'')) <> 'WRM_CA'`).Scan(&baseline)
	extraStatic := insertTestCAConnection(t, user.userID, "ca-posture-extra-static-1448-"+dyn, "127.0.0.1:2201", "root", "KEY")
	_ = extraStatic
	posture := securityPosture(httptest.NewRequest("GET", "/api/admin/security", nil))
	found := false
	for _, item := range posture["checks"].([]postureCheck) {
		if item.ID == "ssh_static_secrets" {
			found = true
			if item.Count != baseline+1 {
				t.Fatalf("ssh_static_secrets count = %d, want %d", item.Count, baseline+1)
			}
			if item.Status != "bad" {
				t.Fatalf("Business posture status = %q, want bad", item.Status)
			}
		}
	}
	if !found {
		t.Fatal("ssh_static_secrets posture check missing")
	}
	mustSetSetting(t, "ssh_ca_enabled", "0")
	posture = securityPosture(httptest.NewRequest("GET", "/api/admin/security", nil))
	for _, item := range posture["checks"].([]postureCheck) {
		if item.ID == "ssh_static_secrets" && (item.Status != "info" || item.Value != "off") {
			t.Fatalf("disabled CA posture = %+v", item)
		}
	}
}
