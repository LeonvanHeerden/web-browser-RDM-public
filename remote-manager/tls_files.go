package main

// The certificate WRM serves HTTPS with (v14.63.2): read from its files again when they change,
// so that a renewed one counts without a restart, and the self-signed one of WRM, which WRM
// renews itself.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// certFiles is a certificate and its key in files.
type certFiles struct {
	certFile, keyFile string

	mu     sync.Mutex
	pair   *tls.Certificate
	stamp  string    // of the files that pair was read from
	failed string    // of files that did not load; said once
	looked time.Time // when the files were last looked at
}

const certFilesEvery = 30 * time.Second

// tlsFromFiles is the TLS setup for the servers of WRM. It fails when the files cannot be used now.
func tlsFromFiles(certFile, keyFile string) (*tls.Config, error) {
	f := &certFiles{certFile: certFile, keyFile: keyFile, looked: time.Now()}
	f.stamp = f.stampNow() // before reading, so that a change meanwhile is seen
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	f.pair = &pair
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return f.current(time.Now()), nil }}, nil
}

func (f *certFiles) stampNow() string {
	stamp := ""
	for _, name := range []string{f.certFile, f.keyFile} {
		if st, err := os.Stat(name); err == nil {
			stamp += fmt.Sprintf("%d %d|", st.Size(), st.ModTime().UnixNano())
		}
	}
	return stamp
}

// current is the certificate for a new connection. Files that do not belong together (the
// program that renews them is still writing) or cannot be read leave the one that worked.
func (f *certFiles) current(now time.Time) *tls.Certificate {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := now.Sub(f.looked); d >= 0 && d < certFilesEvery {
		return f.pair
	}
	f.looked = now
	stamp := f.stampNow()
	if stamp == f.stamp {
		return f.pair
	}
	// Tried again each time: when only the rights of a file change, its size and time stay.
	pair, err := tls.LoadX509KeyPair(f.certFile, f.keyFile)
	if err != nil {
		if stamp != f.failed {
			log.Printf("HTTPS: the changed certificate %s cannot be used, the previous one stays: %v", f.certFile, err)
		}
		f.failed = stamp
		return f.pair
	}
	f.pair, f.stamp, f.failed = &pair, stamp, ""
	log.Printf("HTTPS: the changed certificate %s is in use now", f.certFile)
	return f.pair
}

// ─── SELF-SIGNED TLS (HTTPS_SELF_SIGNED=1) ───────────
//
// Browsers only allow the microphone on HTTPS pages (or localhost). For a quick LAN setup
// without a certificate WRM can create a self-signed one; browsers show a warning once.

const (
	selfSignedOrg = "Web Remote Manager PRO"
	// Some browsers accept no certificate that is valid for more than 825 days.
	selfSignedValid = 2 * 365 * 24 * time.Hour
	selfSignedRenew = 30 * 24 * time.Hour // before it ends
)

func selfSignedFiles() (certFile, keyFile string) {
	dir := filepath.Dir(resolveDBPath())
	return filepath.Join(dir, "wrm-selfsigned.crt"), filepath.Join(dir, "wrm-selfsigned.key")
}

// ensureSelfSignedCert returns the files of the self-signed certificate. It makes them when there
// are none, and a new certificate for the same key when the one of WRM is about to end. Files that
// somebody put there instead are used as they are.
func ensureSelfSignedCert() (string, string, error) {
	certFile, keyFile := selfSignedFiles()
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	switch {
	case err == nil && !selfSignedEnds(pair.Leaf, time.Now()):
		return certFile, keyFile, nil
	case err == nil:
		key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
		if !ok {
			return certFile, keyFile, nil
		}
		if err := writeSelfSigned(certFile, key); err != nil {
			if time.Now().Before(pair.Leaf.NotAfter) { // it still works; the next try is tomorrow
				log.Printf("self-signed certificate: it ends on %s and could not be renewed: %v", pair.Leaf.NotAfter.Format("2006-01-02"), err)
				return certFile, keyFile, nil
			}
			return "", "", err
		}
		return certFile, keyFile, nil
	}
	for _, name := range []string{certFile, keyFile} { // one is missing: make both
		if _, serr := os.Stat(name); errors.Is(serr, fs.ErrNotExist) {
			err = nil
		}
	}
	if err != nil {
		return "", "", fmt.Errorf("%s and %s cannot be used (move them away and WRM makes new ones): %w", certFile, keyFile, err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	return certFile, keyFile, writeSelfSigned(certFile, key)
}

// selfSignedEnds: c is a certificate that WRM made, and it ends soon.
func selfSignedEnds(c *x509.Certificate, now time.Time) bool {
	return c != nil && slices.Contains(c.Subject.Organization, selfSignedOrg) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil && now.Add(selfSignedRenew).After(c.NotAfter)
}

func writeSelfSigned(certFile string, key *ecdsa.PrivateKey) error {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return err
	}
	hostname, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Web Remote Manager (" + hostname + ")", Organization: []string{selfSignedOrg}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(selfSignedValid),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	if hostname != "" {
		tpl.DNSNames = append(tpl.DNSNames, hostname)
	}
	for _, h := range strings.Split(os.Getenv("HTTPS_SELF_SIGNED_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h == "" {
			continue
		} else if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
				tpl.IPAddresses = append(tpl.IPAddresses, ipn.IP)
			}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	next := certFile + ".new"
	if err := os.WriteFile(next, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil { // #nosec G306 -- a certificate is public
		return err
	}
	if err := os.Rename(next, certFile); err != nil {
		os.Remove(next)
		return err
	}
	sum := sha256.Sum256(der)
	log.Printf("Created self-signed certificate %s, valid until %s (SHA-256 %s)", certFile, tpl.NotAfter.Format("2006-01-02"), strings.ToUpper(hex.EncodeToString(sum[:])))
	return nil
}

// selfSignedLoop renews the certificate of WRM while it runs.
func selfSignedLoop() {
	for {
		time.Sleep(24 * time.Hour)
		if _, _, err := ensureSelfSignedCert(); err != nil {
			log.Printf("self-signed certificate: %v", err)
		}
	}
}
