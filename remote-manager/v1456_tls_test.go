package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// v1456TLSFront accepts PostgreSQL connections with TLS for the test server behind it. With a nil
// certificate it says, as a server without TLS does, that it has none.
func v1456TLSFront(t *testing.T, cert *tls.Certificate) (port int, plain func() int) {
	t.Helper()
	c, err := pgConfig(testPG.base)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	seen := make(chan struct{}, 100)
	serve := func(front net.Conn) {
		defer front.Close()
		front.SetDeadline(time.Now().Add(20 * time.Second))
		req := make([]byte, 8) // SSLRequest
		if _, err := io.ReadFull(front, req); err != nil {
			return
		}
		if cert == nil {
			front.Write([]byte("N"))
			if n, _ := front.Read(make([]byte, 1)); n > 0 {
				seen <- struct{}{} // the client goes on without TLS
			}
			return
		}
		front.Write([]byte("S"))
		enc := tls.Server(front, &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12})
		if enc.Handshake() != nil {
			return
		}
		network, addr := pgconn.NetworkAddress(c.ConnConfig.Host, c.ConnConfig.Port)
		back, err := net.Dial(network, addr)
		if err != nil {
			return
		}
		defer back.Close()
		go func() { io.Copy(back, enc); back.Close() }()
		io.Copy(enc, back)
	}
	go func() {
		for {
			front, err := l.Accept()
			if err != nil {
				return
			}
			go serve(front)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() int { return len(seen) }
}

func v1456Cert(t *testing.T, name string) (file string, cert *tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "demo database"}, DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(t.TempDir(), name+".pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// TestV1456TLS connects through real TLS: only a certificate of the right CA and name is accepted.
func TestV1456TLS(t *testing.T) {
	v1456DB(t)
	base, err := pgConfig(testPG.base)
	if err != nil {
		t.Fatal(err)
	}
	ca, cert := v1456Cert(t, "localhost")
	otherCA, _ := v1456Cert(t, "localhost")
	wrongCA, wrongName := v1456Cert(t, "db.example.com")
	open := func(port int, ca string) error {
		t.Helper()
		u := url.URL{Scheme: "postgres", User: url.UserPassword(base.ConnConfig.User, base.ConnConfig.Password), Host: fmt.Sprintf("localhost:%d", port), Path: "/" + base.ConnConfig.Database, RawQuery: url.Values{"sslrootcert": {ca}}.Encode()}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		d, err := openPostgres(ctx, u.String(), true)
		if err == nil {
			d.Close()
		}
		return err
	}
	port, _ := v1456TLSFront(t, cert)
	if err := open(port, ca); err != nil {
		t.Errorf("a good certificate: %v", err)
	}
	if err := open(port, otherCA); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate of another CA: %v", err)
	}
	port, _ = v1456TLSFront(t, wrongName)
	if err := open(port, wrongCA); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate for another name: %v", err)
	}
	port, plain := v1456TLSFront(t, nil)
	if err := open(port, ca); err == nil {
		t.Error("connected without TLS")
	}
	if n := plain(); n > 0 {
		t.Errorf("%d connections sent something without TLS", n)
	}
}
