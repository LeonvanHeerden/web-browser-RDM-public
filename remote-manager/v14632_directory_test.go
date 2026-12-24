package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The identity provider ends the last active administrator: WRM keeps the account, says so to
// the provider and to the administrators, and the repeated request works once another
// administrator is there.
func TestV14632TheProviderEndsTheLastAdministrator(t *testing.T) {
	for _, method := range []string{"PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			a := newV1456Accounts(t)
			polSettings(t, map[string]string{})
			token := scimClientKeyPrefix + "v14632-" + method
			a.exec(`INSERT INTO scim_clients (name, token_hash, rules, created_at, last_used_at) VALUES ('idp',?,'[]',?,?)`, sha256Hex(token), nowRFC(), nowRFC())
			idp := &scimTestClient{t: t, srv: a.srv, token: token}
			name := "v14632-only-" + strings.ToLower(method)
			var out struct {
				ID string `json:"id"`
			}
			if code := idp.do("POST", "/Users", map[string]interface{}{"userName": name, "active": true}, &out); code != 201 {
				t.Fatal("create:", code)
			}
			uid := a.num(`SELECT user_id FROM scim_users WHERE scim_id=?`, out.ID)
			a.exec(`UPDATE users SET is_admin=0, role='user' WHERE is_admin=1`)
			a.exec(`UPDATE users SET is_admin=1, role='admin' WHERE id=?`, uid)
			var body interface{}
			if method == "PATCH" {
				body = map[string]interface{}{"Operations": []map[string]interface{}{{"op": "replace", "path": "active", "value": false}}}
			}
			alerts := func() int {
				return a.num(`SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND target='scim_last_admin' AND details LIKE ?`, "%"+name+"%")
			}
			for i := 0; i < 3; i++ {
				var answer struct {
					Detail string `json:"detail"`
				}
				if code := idp.do(method, "/Users/"+out.ID, body, &answer); code != 409 || !strings.Contains(answer.Detail, "last active administrator") {
					t.Fatalf("the provider hears %d %q", code, answer.Detail)
				}
			}
			if a.num(`SELECT disabled FROM users WHERE id=?`, uid) != 0 || a.num(`SELECT active FROM scim_users WHERE user_id=? AND deleted=0`, uid) != 1 {
				t.Error("the account did not stay as it was")
			}
			waitUntil(t, "the alert", func() bool { return alerts() == 1 })
			if n := a.num(`SELECT COUNT(*) FROM audit_log WHERE action=? AND target=?`, scimRefusedAction, name); n != 3 {
				t.Errorf("%d audit entries, want one for each request", n)
			}
			a.user("v14632-next-"+strings.ToLower(method), true, "")
			if code := idp.do(method, "/Users/"+out.ID, body, nil); code >= 300 || a.num(`SELECT disabled FROM users WHERE id=?`, uid) != 1 {
				t.Errorf("with another administrator: %d", code)
			}
			if alerts() != 1 {
				t.Error("more than one alert a day for the same account")
			}
		})
	}
}

func readCert(t *testing.T, name string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(p.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The self-signed certificate of WRM is renewed before it ends, for the same key; one that
// somebody else made is left alone.
func TestV14632SelfSignedCertificateIsRenewed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DB_PATH", filepath.Join(dir, "wrm.db"))
	t.Setenv("HTTPS_SELF_SIGNED_HOSTS", "wrm.example.com, 192.0.2.7")
	certFile, keyFile, err := ensureSelfSignedCert()
	if err != nil || filepath.Dir(certFile) != dir {
		t.Fatal(certFile, err)
	}
	first := readCert(t, certFile)
	if first.VerifyHostname("wrm.example.com") != nil || first.VerifyHostname("192.0.2.7") != nil || first.VerifyHostname("localhost") != nil {
		t.Error("names:", first.DNSNames, first.IPAddresses)
	}
	if d := first.NotAfter.Sub(first.NotBefore); d > 825*24*time.Hour {
		t.Error("valid for", d)
	}
	same := func(what string) {
		t.Helper()
		if _, _, err := ensureSelfSignedCert(); err != nil || !readCert(t, certFile).Equal(first) {
			t.Fatalf("%s: the certificate changed (%v)", what, err)
		}
	}
	same("a certificate that is still good")
	if !selfSignedEnds(first, first.NotAfter.Add(-29*24*time.Hour)) || selfSignedEnds(first, first.NotAfter.Add(-31*24*time.Hour)) {
		t.Error("renewed at the wrong time")
	}

	// the same certificate, about to end
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ending := func(c *x509.Certificate, left time.Duration) *x509.Certificate {
		t.Helper()
		tpl := *c
		tpl.NotAfter = time.Now().Add(left)
		tpl.NotBefore = tpl.NotAfter.AddDate(-3, 0, 0)
		der, err := x509.CreateCertificate(nil, &tpl, &tpl, first.PublicKey, pair.PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
			t.Fatal(err)
		}
		return readCert(t, certFile)
	}
	key, _ := os.ReadFile(keyFile)
	for _, left := range []time.Duration{10 * 24 * time.Hour, -time.Hour} {
		old := ending(first, left)
		if _, _, err := ensureSelfSignedCert(); err != nil {
			t.Fatal(err)
		}
		now := readCert(t, certFile)
		if now.Equal(old) || time.Until(now.NotAfter) < 700*24*time.Hour || now.VerifyHostname("wrm.example.com") != nil {
			t.Errorf("%v before the end: not renewed", left)
		}
		if after, _ := os.ReadFile(keyFile); string(after) != string(key) {
			t.Error("the key changed")
		}
		if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
			t.Error(err)
		}
	}

	foreign := *first
	foreign.RawSubject, foreign.Subject.Organization = nil, []string{"Example Ltd"}
	first = ending(&foreign, 24*time.Hour)
	same("a certificate of somebody else")

	// files that cannot be used are not replaced: the key may be the only copy
	os.WriteFile(keyFile, []byte("broken"), 0o600)
	if _, _, err := ensureSelfSignedCert(); err == nil || !strings.Contains(err.Error(), keyFile) {
		t.Error("a broken key:", err)
	}
	if b, _ := os.ReadFile(keyFile); string(b) != "broken" {
		t.Error("the broken key was replaced")
	}
}

// A renewed certificate counts for new connections without a restart, and files that do not
// belong together (the renewal is still writing) leave the one that worked.
func TestV14632RenewedCertificateWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DB_PATH", filepath.Join(dir, "wrm.db"))
	certFile, keyFile, err := ensureSelfSignedCert()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tlsFromFiles(certFile, filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing key was accepted at the start")
	}
	conf, err := tlsFromFiles(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })}
	go srv.ServeTLS(ln, "", "")
	t.Cleanup(func() { srv.Close() })
	served := func() *x509.Certificate {
		t.Helper()
		c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- the test compares the certificate itself
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.ConnectionState().PeerCertificates[0]
	}
	first := readCert(t, certFile)
	if !served().Equal(first) {
		t.Fatal("another certificate is served")
	}

	f := &certFiles{certFile: certFile, keyFile: keyFile}
	pair, _ := tls.LoadX509KeyPair(certFile, keyFile)
	f.pair, f.stamp, f.looked = &pair, f.stampNow(), time.Now()
	now := time.Now()
	at := func(after time.Duration) *x509.Certificate {
		now = now.Add(after)
		return f.current(now).Leaf
	}
	oldKey, _ := os.ReadFile(keyFile)
	os.Remove(certFile)
	if !at(time.Minute).Equal(first) {
		t.Error("a missing file ended HTTPS")
	}
	if _, _, err := ensureSelfSignedCert(); err != nil { // another key and certificate
		t.Fatal(err)
	}
	second, newKey := readCert(t, certFile), []byte(nil)
	newKey, _ = os.ReadFile(keyFile)
	os.WriteFile(keyFile, oldKey, 0o600)
	if !at(time.Minute).Equal(first) {
		t.Error("the new certificate with the old key was taken")
	}
	os.WriteFile(keyFile, append(newKey, '\n'), 0o600)
	if !at(time.Second).Equal(first) {
		t.Error("the files were looked at again at once")
	}
	if !at(time.Minute).Equal(second) {
		t.Error("the renewed certificate is not in use")
	}
}
