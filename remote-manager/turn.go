//go:build !android

package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/logging"
	"github.com/pion/turn/v4"
)

// ─── BUILT-IN TURN RELAY FOR VOICE CALLS ─────────────
//
// Voice calls are peer-to-peer WebRTC (low latency, end-to-end DTLS-SRTP encryption).
// When two browsers cannot reach each other directly (strict NAT, corporate firewall),
// audio is relayed through TURN. WRM contains a TURN server (UDP + TCP, port 3478 by
// default) so calls work without extra software. It only accepts short-lived credentials
// that WRM hands to participants of a room, and by default refuses to relay to private,
// loopback and link-local addresses (no access to internal networks through the relay).
// The machine WRM runs on is reached only at the relay's own sockets, for calls in which
// both sides use the relay.
//
// Admin → Voice: turn_enabled, turn_port, turn_public_ip (when WRM is behind NAT),
// turn_host (name browsers use to reach it), turn_relay_ports, turn_allow_private.
// External STUN/TURN servers (e.g. coturn on 443/TLS) can be added in ice_servers.

type turnState struct {
	mu        sync.Mutex
	server    *turn.Server
	port      int
	relayIP   net.IP
	err       string
	startedAt time.Time
}

var turnSrv = &turnState{}

func turnSecret() string {
	return hex.EncodeToString([]byte(signValue("turn-secret")))[:48]
}

// relaySockets hands out the relay's sockets and knows the ports of the open ones. The
// permission of a peer (turnPeerAllowed) has only its address; a socket drops what is sent
// to a port of this machine that is not the relay's.
type relaySockets struct {
	turn.RelayAddressGenerator
	ip net.IP

	mu    sync.Mutex
	ports map[int]bool
}

func (g *relaySockets) AllocatePacketConn(network string, port int) (net.PacketConn, net.Addr, error) {
	pc, addr, err := g.RelayAddressGenerator.AllocatePacketConn(network, port)
	if err != nil {
		return nil, nil, err
	}
	c := &relaySocket{PacketConn: pc, relay: g}
	if ua, ok := addr.(*net.UDPAddr); ok {
		c.port = ua.Port
	}
	g.set(c.port, true)
	return c, addr, nil
}

func (g *relaySockets) set(port int, open bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if open {
		g.ports[port] = true
	} else {
		delete(g.ports, port)
	}
}

func (g *relaySockets) has(port int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ports[port]
}

type relaySocket struct {
	net.PacketConn
	relay *relaySockets
	port  int
	once  sync.Once
}

func (c *relaySocket) WriteTo(p []byte, addr net.Addr) (int, error) {
	if ua, ok := addr.(*net.UDPAddr); !ok || ua.IP.Equal(c.relay.ip) && !c.relay.has(ua.Port) {
		return len(p), nil // dropped, like a firewall would
	}
	return c.PacketConn.WriteTo(p, addr)
}

func (c *relaySocket) Close() error {
	c.once.Do(func() { c.relay.set(c.port, false) })
	return c.PacketConn.Close()
}

// turnPeerAllowed reports whether the relay sends to and receives from peer. own are the
// addresses of this machine.
func turnPeerAllowed(peer, relayIP net.IP, own map[string]bool, allowPrivate bool) bool {
	if peer.Equal(relayIP) {
		return true // relay ↔ relay; relaySocket checks the port
	}
	if own[peer.String()] || isMetadataIP(peer) || peer.IsLoopback() || peer.IsUnspecified() || peer.IsMulticast() || peer.IsLinkLocalUnicast() {
		return false
	}
	return allowPrivate || !nonPublicIP(peer)
}

// outboundIP finds the address of the interface used for outgoing traffic.
func outboundIP() net.IP {
	c, err := net.Dial("udp4", "192.0.2.1:9") // TEST-NET address, no packet is sent
	if err != nil {
		return net.IPv4(127, 0, 0, 1)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}

func localIPs() map[string]bool {
	out := map[string]bool{}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				out[ipn.IP.String()] = true
			}
		}
	}
	return out
}

func startTURN() {
	turnSrv.mu.Lock()
	defer turnSrv.mu.Unlock()
	turnSrv.err = ""
	if !settingBool("turn_enabled") || !settingBool("voice_enabled") {
		return
	}
	port := settingInt("turn_port")
	relayIP := net.ParseIP(getSetting("turn_public_ip"))
	if relayIP == nil {
		relayIP = outboundIP()
	}
	relayIP = relayIP.To4()
	if relayIP == nil {
		turnSrv.err = "turn_public_ip must be an IPv4 address"
		return
	}
	minPort, maxPort, err := parsePortRange(getSetting("turn_relay_ports"))
	if err != nil {
		turnSrv.err = err.Error()
		return
	}
	bindIP := strings.TrimSpace(getSetting("turn_bind"))
	if bindIP == "" {
		bindIP = "127.0.0.1"
	}
	if ip := net.ParseIP(bindIP); ip == nil {
		turnSrv.err = "turn_bind must be an IP address (127.0.0.1 for local-only or 0.0.0.0 for network access)"
		log.Printf("TURN: %s", turnSrv.err)
		return
	}
	bindAddr := net.JoinHostPort(bindIP, strconv.Itoa(port))
	udp, err := net.ListenPacket("udp4", bindAddr)
	if err != nil {
		turnSrv.err = fmt.Sprintf("cannot listen on UDP %d: %v", port, err)
		log.Printf("TURN: %s — voice calls will only work peer-to-peer", turnSrv.err)
		return
	}
	tcp, err := net.Listen("tcp4", bindAddr)
	if err != nil {
		udp.Close()
		turnSrv.err = fmt.Sprintf("cannot listen on TCP %d: %v", port, err)
		log.Printf("TURN: %s — voice calls will only work peer-to-peer", turnSrv.err)
		return
	}
	srv, err := newTURNServer(udp, tcp, relayIP, minPort, maxPort, settingBool("turn_allow_private"))
	if err != nil {
		udp.Close()
		tcp.Close()
		turnSrv.err = err.Error()
		log.Printf("TURN: %v", err)
		return
	}
	turnSrv.server, turnSrv.port, turnSrv.relayIP, turnSrv.startedAt = srv, port, relayIP, time.Now()
	log.Printf("TURN relay for voice calls on UDP/TCP %d (relay address %s, ports %d-%d)", port, relayIP, minPort, maxPort)
}

func newTURNServer(udp net.PacketConn, tcp net.Listener, relayIP net.IP, minPort, maxPort uint16, allowPrivate bool) (*turn.Server, error) {
	own := localIPs()
	permission := func(clientAddr net.Addr, peer net.IP) bool {
		return turnPeerAllowed(peer, relayIP, own, allowPrivate)
	}
	gen := &relaySockets{ip: relayIP, ports: map[int]bool{},
		RelayAddressGenerator: &turn.RelayAddressGeneratorPortRange{RelayAddress: relayIP, Address: "0.0.0.0", MinPort: minPort, MaxPort: maxPort}}
	lf := logging.NewDefaultLoggerFactory()
	lf.DefaultLogLevel = logging.LogLevelError
	quota := map[string]int{}
	var quotaMu sync.Mutex
	return turn.NewServer(turn.ServerConfig{
		Realm:         "wrm",
		LoggerFactory: lf,
		AuthHandler:   turn.LongTermTURNRESTAuthHandler(turnSecret(), lf.NewLogger("turn")),
		QuotaHandler: func(username, realm string, srcAddr net.Addr) bool {
			quotaMu.Lock()
			defer quotaMu.Unlock()
			if len(quota) > 10000 {
				quota = map[string]int{}
			}
			quota[username]++
			return quota[username] <= 200
		},
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: udp, RelayAddressGenerator: gen, PermissionHandler: permission}},
		ListenerConfigs:   []turn.ListenerConfig{{Listener: tcp, RelayAddressGenerator: gen, PermissionHandler: permission}},
	})
}

func stopTURN() {
	turnSrv.mu.Lock()
	defer turnSrv.mu.Unlock()
	if turnSrv.server != nil {
		turnSrv.server.Close()
		turnSrv.server = nil
	}
}

func restartTURN() {
	stopTURN()
	startTURN()
}

func turnStatus() map[string]interface{} {
	turnSrv.mu.Lock()
	defer turnSrv.mu.Unlock()
	st := map[string]interface{}{"enabled": settingBool("turn_enabled"), "running": turnSrv.server != nil, "error": turnSrv.err}
	if turnSrv.server != nil {
		st["port"] = turnSrv.port
		st["relay_ip"] = turnSrv.relayIP.String()
		st["allocations"] = turnSrv.server.AllocationCount()
		st["since"] = turnSrv.startedAt.UTC().Format(time.RFC3339)
	}
	return st
}

// iceServersFor returns the STUN/TURN configuration for one participant: the configured
// servers plus the built-in relay with credentials valid for 12 hours.
func iceServersFor(r *http.Request, pid string) []map[string]interface{} {
	out := []map[string]interface{}{}
	var configured []map[string]interface{}
	if json.Unmarshal([]byte(getSetting("ice_servers")), &configured) == nil {
		out = append(out, configured...)
	}
	turnSrv.mu.Lock()
	running, port := turnSrv.server != nil, turnSrv.port
	turnSrv.mu.Unlock()
	if running {
		host := strings.TrimSpace(getSetting("turn_host"))
		if host == "" {
			host = hostOnly(r.Host)
			if proxyTrusted(r) && r.Header.Get("X-Forwarded-Host") != "" {
				host = hostOnly(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]))
			}
		}
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		user, pass, err := turn.GenerateLongTermTURNRESTCredentials(turnSecret(), pid, 12*time.Hour)
		if err == nil {
			p := strconv.Itoa(port)
			out = append(out, map[string]interface{}{
				"urls":       []string{"stun:" + host + ":" + p, "turn:" + host + ":" + p + "?transport=udp", "turn:" + host + ":" + p + "?transport=tcp"},
				"username":   user,
				"credential": pass,
			})
		}
	}
	return out
}
