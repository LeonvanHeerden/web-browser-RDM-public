package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// TestV1458StorageConnectionsAreShared: a client for each object, as the file storage makes them,
// does not open a connection for each object.
func TestV1458StorageConnectionsAreShared(t *testing.T) {
	v1454Setting(t, "egress_policy", "allow_private")
	var opened atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("ETag", `"x"`) }))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			opened.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	st := Storage{Endpoint: srv.URL, Region: "us-east-1", Bucket: "demo", PathStyle: true, AccessKey: "a"}
	put := func(s Storage, secret, key string) error {
		t.Helper()
		c, err := s.clientForSecret(secret)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.head(context.Background(), key)
		return err
	}
	for i := range 20 {
		if err := put(st, "secret-"+strconv.Itoa(i%2), "file-"+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if n := opened.Load(); n != 1 {
		t.Errorf("%d connections for 20 objects one after the other", n)
	}
	// What was allowed when the connection was opened may be refused now.
	v1454Setting(t, "egress_policy", "public_only")
	if err := put(st, "secret", "file"); err == nil || !strings.Contains(err.Error(), "private address") {
		t.Errorf("the egress policy changed: %v", err)
	}
	if n := opened.Load(); n != 1 {
		t.Errorf("%d connections", n)
	}
}

// A pinned certificate belongs to the connection: another fingerprint for the same address does
// not use one that is open.
func TestV1458StorageConnectionsAndFingerprints(t *testing.T) {
	v1454Setting(t, "egress_policy", "allow_private")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("ETag", `"x"`) }))
	t.Cleanup(srv.Close)
	st := Storage{Endpoint: srv.URL, Region: "us-east-1", Bucket: "demo", PathStyle: true, AccessKey: "a"}
	head := func(fingerprint string) error {
		s := st
		s.CAFingerprint = fingerprint
		c, err := s.clientForSecret("secret")
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.head(context.Background(), "file")
		return err
	}
	right := sha256Hex(string(srv.Certificate().Raw))
	if err := head(strings.ToUpper(right)); err != nil {
		t.Fatalf("the right fingerprint: %v", err)
	}
	for _, wrong := range []string{"", strings.Repeat("0", 64)} {
		if err := head(wrong); err == nil {
			t.Errorf("fingerprint %q: accepted over the open connection", wrong)
		}
	}
}

// Addresses that people try do not pile up.
func TestV1458StorageTransportsAreBounded(t *testing.T) {
	for i := range 3 * s3TransportsMax {
		if _, err := newS3Client(s3Config{Endpoint: "https://s3-" + strconv.Itoa(i) + ".example.com", Bucket: "demo"}); err != nil {
			t.Fatal(err)
		}
	}
	s3Transports.Lock()
	defer s3Transports.Unlock()
	if n := len(s3Transports.m); n > s3TransportsMax {
		t.Errorf("%d transports", n)
	}
}

// A client builds two transports in a row, and the second may evict the first while the map is
// full. The client then keeps a transport that is no longer shared, and its next request opens a
// connection the one before it did not need. The victim must be a transport that was not just
// given out.
func TestV1458StorageClientKeepsItsTransport(t *testing.T) {
	for i := range s3TransportsMax {
		s3TransportFor(&url.URL{Scheme: "https", Host: "filler-" + strconv.Itoa(i) + ".example.com"}, "", s3AnswerWait)
	}
	for trial := range 1000 {
		c, err := newS3Client(s3Config{Endpoint: "https://client-" + strconv.Itoa(trial) + ".example.com", Bucket: "demo"})
		if err != nil {
			t.Fatal(err)
		}
		own := c.http.Transport.(*http.Transport)
		s3Transports.Lock()
		kept := false
		for _, tr := range s3Transports.m {
			kept = kept || tr == own
		}
		s3Transports.Unlock()
		if !kept {
			t.Fatalf("trial %d: the transport of a new client was evicted by the second one it built", trial)
		}
	}
}
