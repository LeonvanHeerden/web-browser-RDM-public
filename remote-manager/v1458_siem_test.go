package main

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func v1458Cert(t *testing.T) (ca string, pair tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "siem.example.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// v1458Syslog is a syslog server over TLS; serve gets every connection after the handshake.
func v1458Syslog(t *testing.T, cfg *tls.Config, serve func(*tls.Conn)) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				if c.(*tls.Conn).Handshake() == nil {
					serve(c.(*tls.Conn))
				}
			}()
		}
	}()
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	return ln.Addr().String()
}

// A server that refuses the client certificate, or that goes away without reading, must not count
// as one that took the entries. With TLS 1.3 only reading shows that.
func TestV1458SyslogNotTaken(t *testing.T) {
	ca, pair := v1458Cert(t)
	admin := newTestUser(t, newTestServer(t), "v1458-siem", true)
	confirmStepUp(admin)
	for name, addr := range map[string]string{
		"client certificate refused": v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}, func(c *tls.Conn) { io.Copy(io.Discard, c) }),
		"closed without reading":     v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}}, func(c *tls.Conn) { c.NetConn().(*net.TCPConn).SetLinger(0) }),
	} {
		t.Run(name, func(t *testing.T) {
			sid := newSIEM(t, admin, map[string]interface{}{"name": "v1458 " + name, "kind": "syslog", "url": addr, "config": map[string]interface{}{"ca_pem": ca}})
			before, _ := loadSIEM(sid)
			auditLogAs(nil, admin.userID, "v1458-siem", "auth.login_failed", name, nil)
			siemFlush()
			d, _ := loadSIEM(sid)
			if d.Cursor != before.Cursor || d.Sent != 0 || !strings.Contains(d.LastError, "refused the connection") || d.LastOKAt != "" {
				t.Errorf("cursor %d -> %d, sent %d, error %q, ok %q", before.Cursor, d.Cursor, d.Sent, d.LastError, d.LastOKAt)
			}
			if name == "client certificate refused" && siemTest(d, "v1458-siem") == nil {
				t.Error("the test says that the server works")
			}
			db.Exec(`DELETE FROM siem_destinations WHERE id=?`, sid)
		})
	}
}

// Servers that work: one that closes after WRM did, and one that says nothing at all.
func TestV1458SyslogTaken(t *testing.T) {
	saved := siemSyslogWait
	siemSyslogWait = 300 * time.Millisecond
	defer func() { siemSyslogWait = saved }()
	ca, pair := v1458Cert(t)
	admin := newTestUser(t, newTestServer(t), "v1458-siem-ok", true)
	confirmStepUp(admin)
	got := make(chan string, 10)
	quiet := make(chan struct{})
	defer close(quiet)
	read := func(c *tls.Conn) {
		b, _ := io.ReadAll(c)
		got <- string(b)
	}
	for name, addr := range map[string]string{
		"closes": v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert}, read),
		"quiet":  v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert}, func(c *tls.Conn) { read(c); <-quiet }),
	} {
		cert, key := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})), v1458KeyPEM(t, pair)
		sid := newSIEM(t, admin, map[string]interface{}{"name": "v1458 " + name, "kind": "syslog", "url": addr, "secret": key, "config": map[string]interface{}{"ca_pem": ca, "client_cert": cert}})
		auditLogAs(nil, admin.userID, "v1458-siem-ok", "auth.login_failed", "taken by "+name, nil)
		siemFlush()
		d, _ := loadSIEM(sid)
		if d.LastError != "" || d.Sent == 0 {
			t.Errorf("%s: sent %d, error %q", name, d.Sent, d.LastError)
		}
		if b := <-got; !strings.Contains(b, "taken by "+name) {
			t.Errorf("%s got %q", name, b)
		}
		db.Exec(`DELETE FROM siem_destinations WHERE id=?`, sid)
	}
}

func v1458KeyPEM(t *testing.T, pair tls.Certificate) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// v1458Elastic stores what it is sent, unless refuse has an answer for a document.
type v1458Elastic struct {
	sync.Mutex
	stored []string // targets, in order
	refuse func(target string) (status int, kind string)
	reply  string
}

func (e *v1458Elastic) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.Lock()
	defer e.Unlock()
	body, _ := io.ReadAll(r.Body)
	if e.reply != "" {
		io.WriteString(w, e.reply)
		return
	}
	var items []interface{}
	bad := false
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() { // the action, then the document
		if !sc.Scan() {
			break
		}
		var doc struct{ Target string }
		json.Unmarshal(sc.Bytes(), &doc)
		if st, kind := e.refuse(doc.Target); st != 0 {
			bad = true
			items = append(items, map[string]interface{}{"create": map[string]interface{}{"_index": "wrm-audit", "status": st,
				"error": map[string]string{"type": kind, "reason": "failed to parse field [details.size] of type [long]" + strings.Repeat(" ", 400)}}})
			continue
		}
		e.stored = append(e.stored, doc.Target)
		items = append(items, map[string]interface{}{"create": map[string]interface{}{"_index": "wrm-audit", "status": 201}})
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"took": 1, "errors": bad, "items": items})
}

func (e *v1458Elastic) count(target string) (n int) {
	e.Lock()
	defer e.Unlock()
	for _, s := range e.stored {
		if s == target {
			n++
		}
	}
	return n
}

func newV1458Elastic(t *testing.T, name string) (*v1458Elastic, *testClient, int) {
	t.Helper()
	e := &v1458Elastic{refuse: func(string) (int, string) { return 0, "" }}
	srv := httptest.NewTLSServer(e)
	t.Cleanup(srv.Close)
	admin := newTestUser(t, newTestServer(t), "v1458-"+name, true)
	confirmStepUp(admin)
	sid := newSIEM(t, admin, map[string]interface{}{"name": "v1458 " + name, "kind": "elastic", "url": srv.URL,
		"config": map[string]interface{}{"ca_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))}})
	return e, admin, sid
}

func TestV1458ElasticSkipsRefusedDocument(t *testing.T) {
	e, admin, sid := newV1458Elastic(t, "elastic")
	name := fmt.Sprintf("v1458-%d", sid)
	var badID int64
	e.refuse = func(target string) (int, string) {
		if target == name+"-bad" {
			return 400, "document_parsing_exception"
		}
		return 0, ""
	}
	for _, s := range []string{"-before", "-bad", "-after"} {
		auditLogAs(nil, admin.userID, "v1458-elastic", "connection.created", name+s, nil)
	}
	db.QueryRow(`SELECT id FROM audit_log WHERE target=?`, name+"-bad").Scan(&badID)
	start := lastAuditID()
	for i := 1; i < siemDocTries; i++ {
		siemFlush()
		if d, _ := loadSIEM(sid); !strings.Contains(d.LastError, fmt.Sprintf("audit entry %d: HTTP 400 document_parsing_exception", badID)) || d.Cursor >= badID {
			t.Fatalf("after try %d: cursor %d, error %q", i, d.Cursor, d.LastError)
		}
	}
	if e.count(name+"-before") != 1 || e.count(name+"-after") != 1 {
		t.Errorf("the documents around the refused one were stored %d and %d times", e.count(name+"-before"), e.count(name+"-after"))
	}
	siemFlush()
	d, _ := loadSIEM(sid)
	if d.LastError != "" || d.Cursor <= badID {
		t.Fatalf("still blocked: cursor %d, entry %d, error %q", d.Cursor, badID, d.LastError)
	}
	var det string
	db.QueryRow(`SELECT details FROM audit_log WHERE action=? AND target=? AND id > ?`, siemSkippedAction, d.Name, start).Scan(&det)
	if !strings.Contains(det, fmt.Sprintf(`"entry_ids":"%d"`, badID)) || !strings.Contains(det, "document_parsing_exception") {
		t.Errorf("audit entry: %q", det)
	}
	if a := waitAlert(t, siemSkippedRule, start); !strings.Contains(fmt.Sprint(a["summary"]), fmt.Sprint(badID)) {
		t.Errorf("alert: %v", a)
	}
	// What follows goes out as before.
	auditLogAs(nil, admin.userID, "v1458-elastic", "connection.created", name+"-later", nil)
	siemFlush()
	if e.count(name+"-later") != 1 {
		t.Error("the export does not go on")
	}
}

// What is wrong with the index or the server concerns every entry, and none may be left out.
func TestV1458ElasticWaitsForTheIndex(t *testing.T) {
	e, admin, sid := newV1458Elastic(t, "elastic-index")
	name := fmt.Sprintf("v1458-%d", sid)
	auditLogAs(nil, admin.userID, "v1458-elastic-index", "connection.created", name+"-one", nil)
	for _, answer := range []struct {
		status int
		kind   string
	}{{404, "index_not_found_exception"}, {403, "security_exception"}, {429, "es_rejected_execution_exception"}, {400, "strict_dynamic_mapping_exception"}} {
		e.Lock()
		e.refuse = func(string) (int, string) { return answer.status, answer.kind }
		e.Unlock()
		for i := 0; i < siemDocTries+2; i++ {
			siemFlush()
		}
		if d, _ := loadSIEM(sid); d.Sent != 0 || !strings.Contains(d.LastError, answer.kind) {
			t.Fatalf("%s: sent %d, error %q", answer.kind, d.Sent, d.LastError)
		}
	}
	// An answer that is not from Elasticsearch, such as the page of a proxy, stores nothing.
	e.Lock()
	e.reply = "<html>Please sign in</html>"
	e.Unlock()
	siemFlush()
	if d, _ := loadSIEM(sid); d.Sent != 0 || !strings.Contains(d.LastError, "not one of Elasticsearch") {
		t.Fatalf("a foreign answer: sent %d, error %q", d.Sent, d.LastError)
	}
	e.Lock()
	e.reply, e.refuse = "", func(string) (int, string) { return 0, "" }
	e.Unlock()
	siemFlush()
	if d, _ := loadSIEM(sid); d.LastError != "" || e.count(name+"-one") != 1 {
		t.Errorf("after the repair: stored %d times, error %q", e.count(name+"-one"), d.LastError)
	}
}

// An index that refuses the report about a refused entry does not make WRM write reports for ever.
func TestV1458ElasticReportsEndSomewhere(t *testing.T) {
	d := &siemDest{ID: -1, Name: "v1458 loop"}
	p := siemPartsOf(d)
	defer siemForgetParts(d.ID)
	start := lastAuditID()
	siemReportSkipped(d, []siemRow{{ID: 1, Action: siemSkippedAction}, {ID: 2, Action: "security.alert", Target: siemSkippedRule}}, p)
	siemReportSkipped(d, nil, p)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=? AND target=? AND id > ?`, siemSkippedAction, d.Name, start).Scan(&n)
	if n != 0 {
		t.Errorf("%d reports about reports", n)
	}
}
