package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// v1454RDP is an RDP server up to the TLS handshake: it answers the negotiation with selected
// (0: only the old RDP security) and shows cert.
type v1454RDP struct {
	addr     string
	mu       sync.Mutex
	cert     tls.Certificate
	selected uint32
	asked    []uint32 // protocols each client asked for
	leaked   int      // bytes received after the handshake
}

func v1454StartRDP(t *testing.T) *v1454RDP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &v1454RDP{addr: ln.Addr().String(), selected: rdpProtocolNLA}
	s.newCert(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *v1454RDP) newCert(t *testing.T) (fingerprint string) {
	cert, _ := selfSignedTLS(t, "win-01.example.com")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cert = cert
	sum := sha256.Sum256(cert.Certificate[0])
	h := hex.EncodeToString(sum[:])
	parts := []string{}
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return "sha256:" + strings.Join(parts, ":")
}

func (s *v1454RDP) selects(p uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selected = p
}

func (s *v1454RDP) clients() []uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

func (s *v1454RDP) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	req := make([]byte, 19)
	if _, err := io.ReadFull(c, req); err != nil || !bytes.Equal(req[:15], []byte{3, 0, 0, 19, 14, 0xE0, 0, 0, 0, 0, 0, 1, 0, 8, 0}) {
		return
	}
	s.mu.Lock()
	s.asked = append(s.asked, binary.LittleEndian.Uint32(req[15:]))
	selected, cert := s.selected, s.cert
	s.mu.Unlock()
	c.Write(append([]byte{3, 0, 0, 19, 14, 0xD0, 0, 0, 0x12, 0x34, 0, 2, 0, 8, 0}, binary.LittleEndian.AppendUint32(nil, selected)...))
	if selected == 0 {
		return
	}
	tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
	if tc.Handshake() != nil {
		return
	}
	b, _ := io.ReadAll(tc)
	s.mu.Lock()
	s.leaked += len(b)
	s.mu.Unlock()
}

func v1454Policy(t *testing.T, v string) {
	t.Helper()
	old := getSetting("host_key_policy")
	setSetting("host_key_policy", v)
	t.Cleanup(func() { setSetting("host_key_policy", old) })
}

// v1454Open opens the desktop and returns the parameters guacd got, or nil and the output when
// guacd was not asked.
func v1454Open(t *testing.T, u *testClient, g *fakeGuacd, id int) (map[string]string, string) {
	t.Helper()
	g.mu.Lock()
	g.params = nil
	g.mu.Unlock()
	dc := u.openDesktop(id)
	waitUntil(t, "an answer", func() bool {
		s := dc.text()
		return strings.Contains(s, "4.sync,") || strings.Contains(s, "5.error,")
	})
	dc.ws.Close()
	return g.v1454Params(), dc.text()
}

// A new RDP connection checks the certificate of the server: the first one is remembered,
// guacd may only accept this one, and a changed one is refused until an administrator agrees.
func TestV1454FilesRDPCertificate(t *testing.T) {
	v1454Policy(t, "tofu")
	g, rdp := v1454Guacd(t), v1454StartRDP(t)
	srv := newTestServer(t)
	u, admin := newTestUser(t, srv, "f54-rdp", false), newTestUser(t, srv, "f54-rdp-admin", true)
	fp := rdp.newCert(t)
	id := v1454RDPConn(t, u, rdp.addr, nil)
	if o := must(loadConnectionOptions(id)); o["ignore_cert"] != "false" {
		t.Fatalf("options of a new connection: %v", o)
	}
	p, out := v1454Open(t, u, g, id)
	if p == nil || p["ignore-cert"] != "" || p["cert-fingerprints"] != fp || p["cert-tofu"] != "" || p["security"] != "nla" {
		t.Fatalf("guacd got %v, want the fingerprint %s; output %q", p, fp, out)
	}
	if k, ok := lookupHostKey("rdp://" + rdp.addr); !ok || k.KeyType != "tls-cert" {
		t.Fatalf("the certificate was not remembered: %+v", k)
	}

	// The server offers TLS without NLA: "any" would let somebody in between choose less.
	rdp.selects(rdpProtocolTLS)
	if p, _ = v1454Open(t, u, g, id); p["security"] != "tls" || p["cert-fingerprints"] != fp {
		t.Fatalf("TLS only: %v", p)
	}
	rdp.selects(0)
	if p, out = v1454Open(t, u, g, id); p != nil || !strings.Contains(out, "old RDP security without a certificate") {
		t.Fatalf("RDP security accepted: %v %q", p, out)
	}
	rdp.selects(rdpProtocolNLA)

	// guacd before 1.6.0 cannot compare: WRM's check stands alone.
	g.is16(false)
	if p, _ = v1454Open(t, u, g, id); p["ignore-cert"] != "true" || p["security"] != "nla" {
		t.Fatalf("old guacd: %v", p)
	}
	g.is16(true)

	fp = rdp.newCert(t)
	p, out = v1454Open(t, u, g, id)
	if p != nil || !strings.Contains(out, "11.wrm-hostkey,8.mismatch,") {
		t.Fatalf("changed certificate: guacd got %v, output %q", p, out)
	}
	k, _ := lookupHostKey("rdp://" + rdp.addr)
	_, ins, err := v1454Instruction(out, "wrm-hostkey")
	if err != nil || ins[2] != "rdp://"+rdp.addr || ins[4] != k.Fingerprint || ins[6] != "true" {
		t.Fatalf("wrm-hostkey: %v %v", ins, err)
	}
	accept := map[string]string{"host": ins[2], "fingerprint": ins[5]}
	if code := u.jsonDo("POST", "/api/hostkeys/accept", accept, nil); code != 403 {
		t.Fatalf("a user replaced a trusted certificate: %d", code)
	}
	if code := admin.jsonDo("POST", "/api/hostkeys/accept", accept, nil); code != 200 {
		t.Fatalf("administrator: %d", code)
	}
	if p, out = v1454Open(t, u, g, id); p["cert-fingerprints"] != fp {
		t.Fatalf("after accepting: %v %q", p, out)
	}

	// Nothing of the login goes to a server before guacd connects.
	rdp.mu.Lock()
	leaked := rdp.leaked
	rdp.mu.Unlock()
	if leaked != 0 {
		t.Fatalf("WRM sent %d bytes after the handshake", leaked)
	}
}

func v1454Instruction(out, op string) (raw []byte, el []string, err error) {
	gr := newGuacReader(strings.NewReader(out))
	for {
		if raw, el, err = gr.next(); err != nil || el[0] == op {
			return
		}
	}
}

// With the strict policy the owner of the connection approves the first certificate.
func TestV1454FilesRDPCertificateStrict(t *testing.T) {
	v1454Policy(t, "strict")
	g, rdp := v1454Guacd(t), v1454StartRDP(t)
	srv := newTestServer(t)
	u, other := newTestUser(t, srv, "f54-rdp-strict", false), newTestUser(t, srv, "f54-rdp-strict2", false)
	id := v1454RDPConn(t, u, rdp.addr, nil)
	p, out := v1454Open(t, u, g, id)
	_, ins, err := v1454Instruction(out, "wrm-hostkey")
	if p != nil || err != nil || ins[1] != "unknown" {
		t.Fatalf("unknown certificate: %v %q", p, out)
	}
	accept := map[string]string{"host": ins[2], "fingerprint": ins[5]}
	if code := other.jsonDo("POST", "/api/hostkeys/accept", accept, nil); code != 403 {
		t.Fatalf("somebody else accepted it: %d", code)
	}
	if code := u.jsonDo("POST", "/api/hostkeys/accept", accept, nil); code != 200 {
		t.Fatalf("owner: %d", code)
	}
	if p, out = v1454Open(t, u, g, id); p["cert-fingerprints"] == "" {
		t.Fatalf("after approval: %v %q", p, out)
	}
}

// Connections from before keep connecting without a check, and so do those that turned it off.
func TestV1454FilesRDPCertificateChoice(t *testing.T) {
	v1454Policy(t, "tofu")
	g, rdp := v1454Guacd(t), v1454StartRDP(t)
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-rdp-choice", false)
	unchecked := func(what string, id int) {
		t.Helper()
		if p, out := v1454Open(t, u, g, id); p["ignore-cert"] != "true" || p["cert-fingerprints"] != "" || p["security"] != "any" {
			t.Fatalf("%s: %v %q", what, p, out)
		}
	}
	choice := func(what string, id int, want string) {
		t.Helper()
		if o := must(loadConnectionOptions(id)); o["ignore_cert"] != want {
			t.Fatalf("%s: ignore_cert %q, want %q", what, o["ignore_cert"], want)
		}
	}
	old := v1454RDPConn(t, u, rdp.addr, nil)
	db.Exec(`UPDATE connections SET options='' WHERE id=?`, old)
	unchecked("connection without options", old)
	unchecked("turned off", v1454RDPConn(t, u, rdp.addr, map[string]string{"ignore_cert": "true"}))
	if n := len(rdp.clients()); n != 0 {
		t.Fatalf("WRM contacted the server %d times", n)
	}

	put := func(id int, proto string, opts map[string]string) {
		t.Helper()
		body := map[string]interface{}{"name": "f54 rdp", "protocol": proto, "host": rdp.addr, "auth_method": "PASSWORD", "username": "x"}
		if opts != nil {
			body["options"] = opts
		}
		if code := u.jsonDo("PUT", fmt.Sprintf("/api/connections/%d", id), body, nil); code != 200 {
			t.Fatalf("change: %d", code)
		}
	}
	put(old, "RDP", map[string]string{"domain": "CORP"})
	choice("old connection, changed", old, "")
	checked := v1454RDPConn(t, u, rdp.addr, nil)
	put(checked, "RDP", map[string]string{"domain": "CORP"})
	choice("changed by a client that does not know the option", checked, "false")
	put(checked, "RDP", map[string]string{"ignore_cert": "true"})
	choice("turned off later", checked, "true")
	put(checked, "VNC", nil)
	put(checked, "RDP", nil)
	put(checked, "VNC", map[string]string{})
	put(checked, "RDP", map[string]string{})
	choice("VNC became RDP", checked, "false")

	var v connView
	if code := u.jsonDo("POST", "/api/connections/quick", map[string]string{"target": "x@" + rdp.addr, "protocol": "RDP"}, &v); code != 200 {
		t.Fatalf("quick connection: %d", code)
	}
	choice("quick connection", v.ID, "false")

	if code := u.jsonDo("POST", "/api/config/import", map[string]interface{}{"connections": []map[string]interface{}{
		{"id": 1, "name": "f54 imported", "protocol": "RDP", "host": "win-03.example.com", "auth_method": "PASSWORD"}}}, nil); code != 200 {
		t.Fatalf("import: %d", code)
	}
	choice("import", connByName(t, u.userID, "f54 imported").ID, "false")

	// A connection that a team member adds to a shared folder, or changes to RDP.
	member := newTestUser(t, srv, "f54-rdp-member", false)
	res, err := db.Exec(`INSERT INTO folders (name, user_id) VALUES ('f54-team', ?)`, u.userID)
	if err != nil {
		t.Fatal(err)
	}
	folder, _ := res.LastInsertId()
	share := mustShare(t, u.userID, "members", RoleViewer, "")
	db.Exec(`UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, folder)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, member.userID, RoleOperator)
	base := "/api/share-team/" + share.Token + "/connections"
	if code := member.jsonDo("POST", base, map[string]interface{}{"name": "f54 shared", "protocol": "VNC", "host": "10.9.8.7", "folder_id": folder}, nil); code/100 != 2 {
		t.Fatalf("shared folder: %d", code)
	}
	shared := connByName(t, u.userID, "f54 shared").ID
	choice("shared VNC", shared, "")
	if code := member.jsonDo("PUT", fmt.Sprintf("%s/%d", base, shared), map[string]interface{}{"protocol": "RDP"}, nil); code != 200 {
		t.Fatalf("shared connection: %d", code)
	}
	choice("shared, VNC became RDP", shared, "false")
	if code := member.jsonDo("POST", base, map[string]interface{}{"name": "f54 shared rdp", "protocol": "RDP", "host": "10.9.8.7", "folder_id": folder}, nil); code/100 != 2 {
		t.Fatalf("shared folder: %d", code)
	}
	choice("shared RDP", connByName(t, u.userID, "f54 shared rdp").ID, "false")
}

// Behind an RD Gateway WRM sees the gateway's certificate only; guacd remembers the server's.
func TestV1454FilesRDPGatewayCertificate(t *testing.T) {
	v1454Policy(t, "tofu")
	g := v1454Guacd(t)
	cert, _ := selfSignedTLS(t, "rdgw.example.com")
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	gw := &http.Server{Handler: http.NotFoundHandler()}
	go gw.Serve(ln)
	t.Cleanup(func() { gw.Close() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	u := newTestUser(t, newTestServer(t), "f54-rdp-gw", false)
	id := v1454RDPConn(t, u, "win-02.example.com", map[string]string{"gateway_host": "127.0.0.1", "gateway_port": port})
	sum := sha256.Sum256(cert.Certificate[0])
	fp := "sha256:" + strings.ReplaceAll(fmt.Sprintf("% x", sum), " ", ":")
	p, out := v1454Open(t, u, g, id)
	if p["cert-fingerprints"] != fp || p["cert-tofu"] != "true" || p["ignore-cert"] != "" || p["security"] != "nla" {
		t.Fatalf("gateway: %v %q", p, out)
	}
	if _, ok := lookupHostKey("rdgw://" + ln.Addr().String()); !ok {
		t.Fatal("the certificate of the gateway was not remembered")
	}
	setSetting("host_key_policy", "strict") // guacd may not remember anything by itself
	if p, out = v1454Open(t, u, g, id); p == nil || p["cert-tofu"] != "" || p["ignore-cert"] != "" {
		t.Fatalf("strict: %v %q", p, out)
	}
	// An old guacd that cannot be told the certificate has to refuse what it cannot verify.
	setSetting("host_key_policy", "tofu")
	g.is16(false)
	if p, out = v1454Open(t, u, g, id); p == nil || p["ignore-cert"] != "" {
		t.Fatalf("old guacd: %v %q", p, out)
	}
}

// Behind a jump host the certificate is read through the tunnel that guacd uses, and remembered
// under the address of the server, not of the tunnel.
func TestV1454FilesRDPCertificateBehindJumpHost(t *testing.T) {
	v1454Policy(t, "tofu")
	g, rdp := v1454Guacd(t), v1454StartRDP(t)
	fp := rdp.newCert(t)
	u := newTestUser(t, newTestServer(t), "f54-rdp-jump", false)
	jump := u.addConnection("f54 bastion", startTestSSHServer(t))
	id := v1454RDPConn(t, u, rdp.addr, nil)
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jump, id)
	for range 2 { // the second time through another tunnel
		p, out := v1454Open(t, u, g, id)
		if p == nil || p["cert-fingerprints"] != fp || net.JoinHostPort(p["hostname"], p["port"]) == rdp.addr {
			t.Fatalf("guacd got %v; output %q", p, out)
		}
	}
	rdp.newCert(t)
	if p, out := v1454Open(t, u, g, id); p != nil || !strings.Contains(out, "rdp://"+rdp.addr) {
		t.Fatalf("changed certificate: %v %q", p, out)
	}
	var steps map[string]interface{}
	if code := u.jsonDo("POST", "/api/connections/test", map[string]interface{}{"name": "x", "protocol": "RDP", "host": rdp.addr, "jump_id": jump,
		"auth_method": "PASSWORD", "password": "x", "options": map[string]string{"ignore_cert": "false"}}, &steps); code != 200 || steps["hostkey"] == nil {
		t.Fatalf("connection test: %d %v", code, steps)
	}
}

// The connection test shows the certificate and offers to trust a new one.
func TestV1454FilesRDPCertificateInConnectionTest(t *testing.T) {
	v1454Policy(t, "strict")
	v1454Guacd(t)
	rdp := v1454StartRDP(t)
	u := newTestUser(t, newTestServer(t), "f54-rdp-test", false)
	v1454RDPConn(t, u, rdp.addr, nil)
	test := func() map[string]interface{} {
		t.Helper()
		var d map[string]interface{}
		if code := u.jsonDo("POST", "/api/connections/test", map[string]interface{}{"name": "x", "protocol": "RDP", "host": rdp.addr,
			"auth_method": "PASSWORD", "password": "x", "options": map[string]string{"ignore_cert": "false"}}, &d); code != 200 {
			t.Fatalf("test: %d", code)
		}
		return d
	}
	d := test()
	hk, _ := d["hostkey"].(map[string]interface{})
	if s := diagStepByID(t, d["steps"], "certificate"); d["ok"] != false || hk["host"] != "rdp://"+rdp.addr || s["status"] != "fail" {
		t.Fatalf("unknown certificate: %v", d)
	}
	if code := u.jsonDo("POST", "/api/hostkeys/accept", map[string]interface{}{"host": hk["host"], "fingerprint": hk["fingerprint"]}, nil); code != 200 {
		t.Fatalf("accept: %d", code)
	}
	d = test()
	if s := diagStepByID(t, d["steps"], "certificate"); d["ok"] != true || s["status"] != "ok" || s["detail"] != "NLA, "+fmt.Sprint(hk["fingerprint"]) {
		t.Fatalf("trusted certificate: %v", d)
	}
}

func TestV1454FilesRDPNegotiation(t *testing.T) {
	for _, c := range []struct {
		name, answer string // hex
		want         uint32
		noTLS        bool
	}{
		{"NLA", "03000013 0ed000001234000200080002000000", 2, false},
		{"TLS", "03000013 0ed000001234000200080001000000", 1, false},
		{"old server without negotiation", "0300000b 06d00000123400", 0, true},
		{"RDP security chosen", "03000013 0ed000001234000200080000000000", 0, true},
		{"TLS not allowed", "03000013 0ed000001234000300080002000000", 0, true},
		{"NLA required", "03000013 0ed000001234000300080005000000", 0, false},
		{"disconnect request", "0300000b 06800000123400", 0, false},
		{"another service", "5353482d322e302d4f70656e535348", 0, false},
		{"length too small", "03000004", 0, false},
		{"cut", "03000013 0ed0", 0, false},
	} {
		b, err := hex.DecodeString(strings.ReplaceAll(c.answer, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		a, z := net.Pipe()
		go func() {
			io.ReadFull(z, make([]byte, 19))
			z.Write(b)
			z.Close()
		}()
		got, err := rdpNegotiate(a, rdpProtocolTLS|rdpProtocolNLA)
		a.Close()
		if got != c.want || (err == nil) != (c.want != 0) || errors.Is(err, errRDPNoTLS) != c.noTLS {
			t.Errorf("%s: %d, %v", c.name, got, err)
		}
	}
}
