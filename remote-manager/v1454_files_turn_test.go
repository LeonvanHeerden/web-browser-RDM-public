//go:build !android

package main

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/turn/v4"
)

// v1454Relay starts the TURN relay on a free loopback port, with relayIP as its address.
func v1454Relay(t *testing.T, relayIP net.IP) string {
	t.Helper()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	minPort, maxPort, err := parsePortRange(getSetting("turn_relay_ports"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newTURNServer(udp, tcp, relayIP, minPort, maxPort, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return udp.LocalAddr().String()
}

// v1454Allocate logs in to the relay like a browser in a call and returns its relay socket.
func v1454Allocate(t *testing.T, addr, name string) net.PacketConn {
	t.Helper()
	user, pass, err := turn.GenerateLongTermTURNRESTCredentials(turnSecret(), name, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := turn.NewClient(&turn.ClientConfig{STUNServerAddr: addr, TURNServerAddr: addr, Conn: conn, Username: user, Password: pass, Realm: "wrm", LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Listen(); err != nil {
		t.Fatal(err)
	}
	relay, err := c.Allocate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { relay.Close(); c.Close(); conn.Close() })
	return relay
}

// The relay carries a call between two of its own sockets, but nothing to other services of
// this machine, on loopback or on its own address.
func TestV1454FilesTurnReachesOnlyItself(t *testing.T) {
	newTestServer(t)
	relayIP := outboundIP().To4()
	addr := v1454Relay(t, relayIP)
	a, b := v1454Allocate(t, addr, "f54-a"), v1454Allocate(t, addr, "f54-b")

	loop, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	own, err := net.ListenPacket("udp4", net.JoinHostPort(relayIP.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()

	if !relayIP.IsLoopback() {
		if _, err := a.WriteTo([]byte("to loopback"), loop.LocalAddr()); err == nil {
			t.Error("the relay accepted a loopback address as a peer")
		}
	}
	if _, err := a.WriteTo([]byte("to a service"), own.LocalAddr()); err != nil {
		t.Fatalf("write: %v", err)
	}
	// both directions between two relay sockets; needs the permission of each side
	buf := make([]byte, 100)
	if _, err := b.WriteTo([]byte("hello"), a.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WriteTo([]byte("call"), b.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	b.SetReadDeadline(time.Now().Add(10 * time.Second))
	if n, _, err := b.ReadFrom(buf); err != nil || string(buf[:n]) != "call" {
		t.Fatalf("relay to relay: %q %v", buf[:n], err)
	}
	// "call" was sent after the packets for the services, so those would be here by now
	for name, pc := range map[string]net.PacketConn{"loopback": loop, "own address": own} {
		pc.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if n, _, err := pc.ReadFrom(buf); err == nil {
			t.Errorf("the relay carried %q to a service on the %s", buf[:n], name)
		}
	}
}

func TestV1454FilesTurnPeers(t *testing.T) {
	relayIP := net.ParseIP("198.51.100.7").To4()
	own := map[string]bool{"127.0.0.1": true, "::1": true, "10.0.0.5": true, "203.0.113.9": true}
	for _, c := range []struct {
		peer             string
		public, allowAll bool // expected without and with turn_allow_private
	}{
		{"198.51.100.7", true, true},
		{"1.1.1.1", true, true},
		{"10.0.0.8", false, true},
		{"100.64.0.9", false, true},
		{"::ffff:10.0.0.8", false, true},
		{"10.0.0.5", false, false},
		{"203.0.113.9", false, false},
		{"127.0.0.1", false, false},
		{"127.8.8.8", false, false},
		{"::ffff:127.0.0.1", false, false},
		{"::1", false, false},
		{"0.0.0.0", false, false},
		{"169.254.169.254", false, false},
		{"224.0.0.1", false, false},
	} {
		ip := net.ParseIP(c.peer)
		if got := turnPeerAllowed(ip, relayIP, own, false); got != c.public {
			t.Errorf("%s: %v, want %v", c.peer, got, c.public)
		}
		if got := turnPeerAllowed(ip, relayIP, own, true); got != c.allowAll {
			t.Errorf("%s with turn_allow_private: %v, want %v", c.peer, got, c.allowAll)
		}
	}
}

// Every participant who joins a room asks for the secret; run with -race.
func TestV1454FilesTurnSecretShared(t *testing.T) {
	newTestServer(t)
	var wg sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		wg.Go(func() { got[i] = turnSecret() })
	}
	wg.Wait()
	for _, s := range got {
		if s != got[0] || len(s) != 48 {
			t.Fatalf("secrets differ: %q", got)
		}
	}
}
