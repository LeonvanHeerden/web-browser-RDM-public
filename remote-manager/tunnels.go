package main

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// ─── SSH TUNNELS (port forwarding) ───────────────────
//
// A connection can carry any number of tunnels. They work like OpenSSH -L / -R / -D and
// like the SSH tunnels of PuTTY and mRemoteNG:
//
//   local    -L  a port on the WRM machine  → (SSH) → target host:port as seen from the server
//                e.g. 127.0.0.1:2443 → 10.0.0.5:443 opens an internal web interface
//   remote   -R  a port on the SSH server   → (SSH) → target host:port as seen from WRM
//   dynamic  -D  a SOCKS5 proxy on the WRM machine; every destination is reached via the server
//
// Tunnels go through the connection's jump hosts too. Each running tunnel keeps its own
// SSH connection, checks it every 30 seconds and reconnects automatically. Start modes:
// manual, "connect" (while a terminal of the connection is open) and "always" (from the
// start of WRM). Listening on other addresses than loopback needs an administrator or the
// tunnel_bind_any policy, remote forwards need the tunnel_remote_forward policy. Every
// start, stop and failure is audited with the transferred bytes.

type tunnelDef struct {
	ID         int    `json:"id"`
	ConnID     int    `json:"conn_id"`
	UserID     int    `json:"-"`
	Name       string `json:"name"`
	Kind       string `json:"kind"` // local | remote | dynamic
	BindHost   string `json:"bind_host"`
	BindPort   int    `json:"bind_port"` // 0 = choose a free port automatically
	TargetHost string `json:"target_host"`
	TargetPort int    `json:"target_port"`
	OpenScheme string `json:"open_scheme"` // http | https | "" — "Open in browser" button
	OpenPath   string `json:"open_path"`
	StartMode  string `json:"start_mode"` // manual | connect | always
	Sort       int    `json:"sort"`
}

const tunnelCols = `id, conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort`

func scanTunnelDef(sc interface{ Scan(...interface{}) error }) (tunnelDef, error) {
	var d tunnelDef
	err := sc.Scan(&d.ID, &d.ConnID, &d.UserID, &d.Name, &d.Kind, &d.BindHost, &d.BindPort, &d.TargetHost, &d.TargetPort,
		&d.OpenScheme, &d.OpenPath, &d.StartMode, &d.Sort)
	return d, err
}

func loadTunnelDefs(where string, args ...interface{}) []tunnelDef {
	out, err := readTunnelDefs(where, args...)
	if err != nil {
		logLine("tunnels: %v", err)
	}
	return out
}

func readTunnelDefs(where string, args ...interface{}) ([]tunnelDef, error) {
	return readRows(`SELECT `+tunnelCols+` FROM connection_tunnels WHERE `+where+` ORDER BY conn_id, sort, id`, scanTunnelDef, args...)
}

func loadTunnelDef(id int) (tunnelDef, error) {
	return scanTunnelDef(db.QueryRow(`SELECT `+tunnelCols+` FROM connection_tunnels WHERE id=?`, id))
}

// ── policies ──

func tunnelsAllowedFor(userID int) error {
	if !settingBool("tunnels_enabled") {
		return fmt.Errorf("SSH tunnels are turned off by the administrator")
	}
	if v := getSetting("tunnel_users"); !policyAllows(userID, v) {
		return fmt.Errorf("SSH tunnels are limited to %s", policyLimitText(v))
	}
	return nil
}

func isLoopbackHost(h string) bool {
	h = strings.Trim(strings.TrimSpace(h), "[]")
	if h == "" || strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func validHostName(h string) bool {
	if h == "" || len(h) > 253 || strings.ContainsAny(h, " /\\@\t\r\n") {
		return false
	}
	return true
}

// validateTunnelDef normalises a tunnel and checks it against the policies.
func validateTunnelDef(d *tunnelDef, userID int) error {
	d.Name = truncateStr(strings.TrimSpace(d.Name), 80)
	d.Kind = strings.ToLower(strings.TrimSpace(d.Kind))
	d.BindHost = strings.Trim(strings.TrimSpace(d.BindHost), "[]")
	d.TargetHost = strings.Trim(strings.TrimSpace(d.TargetHost), "[]")
	d.OpenScheme = strings.ToLower(strings.TrimSpace(d.OpenScheme))
	d.OpenPath = strings.TrimSpace(d.OpenPath)
	d.StartMode = strings.ToLower(strings.TrimSpace(d.StartMode))
	switch d.Kind {
	case "local", "remote", "dynamic":
	default:
		return fmt.Errorf("unknown tunnel type %q", d.Kind)
	}
	if d.BindHost == "" || d.BindHost == "localhost" {
		d.BindHost = "127.0.0.1"
	}
	if d.BindHost == "*" {
		d.BindHost = "0.0.0.0"
	}
	if net.ParseIP(d.BindHost) == nil {
		return fmt.Errorf("listen address must be an IP address (127.0.0.1, 0.0.0.0, …)")
	}
	if d.BindPort < 0 || d.BindPort > 65535 {
		return fmt.Errorf("invalid listen port %d", d.BindPort)
	}
	if d.Kind != "remote" {
		if d.BindPort != 0 && d.BindPort < 1024 {
			return fmt.Errorf("listen port must be 1024–65535 (or 0 for automatic)")
		}
		if !isLoopbackHost(d.BindHost) && !isAdminUser(userID) && !settingBool("tunnel_bind_any") {
			return fmt.Errorf("only administrators may listen on %s (others: 127.0.0.1)", d.BindHost)
		}
	} else {
		switch v := getSetting("tunnel_remote_forward"); {
		case v == "off":
			return fmt.Errorf("remote port forwarding is turned off by the administrator")
		case !policyAllows(userID, v):
			return fmt.Errorf("remote port forwarding is limited to %s", policyLimitText(v))
		}
	}
	if d.Kind == "dynamic" {
		d.TargetHost, d.TargetPort = "", 0
	} else {
		if !validHostName(d.TargetHost) {
			return fmt.Errorf("invalid target host")
		}
		if d.TargetPort < 1 || d.TargetPort > 65535 {
			return fmt.Errorf("invalid target port")
		}
	}
	if d.Kind != "local" || (d.OpenScheme != "http" && d.OpenScheme != "https") {
		d.OpenScheme, d.OpenPath = "", ""
	}
	if d.OpenPath != "" && !strings.HasPrefix(d.OpenPath, "/") {
		d.OpenPath = "/" + d.OpenPath
	}
	if len(d.OpenPath) > 500 || strings.ContainsAny(d.OpenPath, " \t\r\n\\") {
		return fmt.Errorf("invalid path")
	}
	switch d.StartMode {
	case "", "manual":
		d.StartMode = "manual"
	case "connect", "always":
	default:
		return fmt.Errorf("unknown start mode %q", d.StartMode)
	}
	if d.Name == "" {
		d.Name = defaultTunnelName(*d)
	}
	return nil
}

func defaultTunnelName(d tunnelDef) string {
	switch d.Kind {
	case "dynamic":
		return "SOCKS proxy"
	case "remote":
		return fmt.Sprintf("Remote %d → %s", d.BindPort, net.JoinHostPort(d.TargetHost, strconv.Itoa(d.TargetPort)))
	}
	return net.JoinHostPort(d.TargetHost, strconv.Itoa(d.TargetPort))
}

func (d tunnelDef) describe() string {
	bind := net.JoinHostPort(d.BindHost, strconv.Itoa(d.BindPort))
	switch d.Kind {
	case "dynamic":
		return "SOCKS5 " + bind
	case "remote":
		return "server " + bind + " → " + net.JoinHostPort(d.TargetHost, strconv.Itoa(d.TargetPort))
	}
	return bind + " → " + net.JoinHostPort(d.TargetHost, strconv.Itoa(d.TargetPort))
}

// ── runtime ──

type tunnelRun struct {
	key         string
	def         tunnelDef
	conn        Connection
	route       string
	ownerID     int
	access      liveAccess // who started it and through what; the tunnel ends with it (guarded by mu)
	startedByID int
	startedBy   string
	reason      string // manual | connect | always | web
	ephemeral   bool
	useRoute    bool       // dial the target over shown's route (jump hosts and / or proxy), not over conn's SSH
	forConn     int        // web connection a temporary tunnel was opened for
	shown       Connection // connection shown in lists (the web connection, not the jump host it runs over)
	idleLimit   time.Duration
	startedAt   time.Time
	ip          string

	mu        sync.Mutex
	state     string // starting | up | reconnecting | error | stopped
	lastErr   string
	boundAddr string
	ln        net.Listener
	client    *ssh.Client
	rt        *targetRoute     // with useRoute
	adopted   time.Time        // when client was connected
	lost      chan *ssh.Client // an SSH connection that ended (supervise)
	stopCh    chan struct{}
	stopped   bool
	endReason string
	others    []liveAccess // who else connected through a proxy tunnel (join)

	active, total     atomic.Int64
	bytesUp, bytesDwn atomic.Int64
	lastActivity      atomic.Int64
}

type tunnelManager struct {
	mu      sync.Mutex
	runs    map[string]*tunnelRun
	holds   map[int]int    // connection → open terminals (for start mode "connect")
	waiting map[int]string // tunnel with start mode "always" → why its owner has no access right now
	halted  map[int]bool   // tunnel with start mode "always" that somebody stopped (followHomes)
	retry   map[int]tunnelRetry
}

func newTunnelManager() *tunnelManager {
	return &tunnelManager{runs: map[string]*tunnelRun{}, holds: map[int]int{}, waiting: map[int]string{}, halted: map[int]bool{}, retry: map[int]tunnelRetry{}}
}

var tunnelMgr = newTunnelManager()

// proxyTunnelIdle: a tunnel started for a proxy stops after this time without traffic.
var proxyTunnelIdle = 30 * time.Minute

// tunnelConnectGrace: "connect" tunnels stop this long after the last terminal closed.
var tunnelConnectGrace = 15 * time.Second

// localListenerOwner returns the owner of a tunnel that listens on the WRM machine on port
// (0 = none), also while it still connects.
func (m *tunnelManager) localListenerOwner(port int) int {
	m.mu.Lock()
	runs := make([]*tunnelRun, 0, len(m.runs))
	for _, t := range m.runs {
		runs = append(runs, t)
	}
	m.mu.Unlock()
	ps := strconv.Itoa(port)
	for _, t := range runs {
		if t.def.Kind == "remote" { // listens on the SSH server
			continue
		}
		t.mu.Lock()
		a, by := t.boundAddr, t.access
		t.mu.Unlock()
		if _, p, err := net.SplitHostPort(a); err == nil && p == ps {
			if t.reason == "proxy" && (by.background || by.UserID != t.ownerID) {
				return -1 // it runs for connections that name the proxy; straight to its port nobody was checked
			}
			return t.ownerID
		}
	}
	return 0
}

// guardLoopbackTunnel refuses a connection target that is a loopback port currently held
// by another user's tunnel. Without it, any user could reach that tunnel (and the owner's
// SSH login and network position) through an ordinary connection or a connection test.
func guardLoopbackTunnel(c Connection) error {
	host, portStr, err := net.SplitHostPort(ensurePort(c.Host, c.Protocol))
	if err != nil {
		return nil
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		if !strings.EqualFold(host, "localhost") {
			return nil
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil
	}
	if owner := tunnelMgr.localListenerOwner(port); owner != 0 && owner != c.UserID {
		return fmt.Errorf("port %d on this host belongs to another user's tunnel", port)
	}
	return nil
}

// dialLocalForUser checks the address the TCP dial actually reached. Checking the
// requested hostname separately would allow DNS aliases (or a changed DNS answer)
// to enter another user's tunnel. Call this only for dials made by the WRM host;
// loopback addresses reached through an SSH hop belong to that remote host.
func dialLocalForUser(userID int, network, addr string, timeout time.Duration) (net.Conn, error) {
	conn, err := net.DialTimeout(network, addr, timeout)
	if err != nil {
		return nil, err
	}
	if err := guardLocalTunnelConn(conn, userID); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func guardLocalTunnelConn(conn net.Conn, userID int) error {
	addr, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || !isLocalIP(addr.IP) {
		return nil
	}
	owner := tunnelMgr.localListenerOwner(addr.Port)
	if owner == 0 || owner == userID || userID == egressAdmins && owner > 0 && isAdminUser(owner) {
		return nil
	}
	return foreignTunnelError{addr.Port}
}

type foreignTunnelError struct{ port int }

func (e foreignTunnelError) Error() string {
	return fmt.Sprintf("port %d on this host belongs to another user's tunnel", e.port)
}

func (m *tunnelManager) get(key string) *tunnelRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[key]
}

func (m *tunnelManager) notify(userID int) {
	if userID > 0 {
		hub.sendTo(userID, []byte(`{"type":"tunnels_changed"}`))
	}
}

func (t *tunnelRun) setState(state, errMsg string) {
	t.mu.Lock()
	t.state, t.lastErr = state, errMsg
	t.mu.Unlock()
	t.notify()
}

// notify tells the owner, and the share member who started it, that the tunnel changed.
func (t *tunnelRun) notify() {
	tunnelMgr.notify(t.ownerID)
	if t.startedByID != t.ownerID {
		tunnelMgr.notify(t.startedByID)
	}
}

func (t *tunnelRun) touch() { t.lastActivity.Store(time.Now().Unix()) }

func (t *tunnelRun) isStopped() bool {
	select {
	case <-t.stopCh:
		return true
	default:
		return false
	}
}

func (t *tunnelRun) auditRef() auditRef { return auditRef{ConnID: t.conn.ID} }

func (t *tunnelRun) auditDetails() map[string]interface{} {
	d := map[string]interface{}{"tunnel": t.def.Name, "type": t.def.Kind, "listen": t.boundAddr, "mode": t.reason}
	if t.def.Kind != "dynamic" {
		d["target"] = net.JoinHostPort(t.def.TargetHost, strconv.Itoa(t.def.TargetPort))
	}
	if t.route != "" {
		d["route"] = t.route
	}
	return d
}

// start launches a tunnel for the owner of the connection, outside any sign-in session, and
// waits until it runs (or fails). The tunnel then keeps itself alive until it is stopped.
func (m *tunnelManager) start(key string, def tunnelDef, c Connection, startedByID int, reason string, r *http.Request) (*tunnelRun, error) {
	if startedByID != c.UserID {
		return nil, fmt.Errorf("only the owner of the connection can start its tunnels")
	}
	return m.startAs(key, def, c, ownLive(startedByID, c.ID), reason, r)
}

// startAs is start for the access by, which may go through a share. The tunnel policies of the
// owner and of who starts it must allow it, and it runs as long as by is given.
func (m *tunnelManager) startAs(key string, def tunnelDef, c Connection, by liveAccess, reason string, r *http.Request) (*tunnelRun, error) {
	actor := by.UserID
	if reason == "proxy" {
		actor = c.UserID // whoever connects through a proxy opens no tunnel of their own
	}
	for _, uid := range []int{c.UserID, actor} {
		if err := tunnelsAllowedFor(uid); err != nil {
			return nil, err
		}
	}
	if !isSSHProtocol(c) {
		return nil, fmt.Errorf("tunnels need an SSH connection")
	}
	if c.caActor == nil {
		c.caActor = sshCAActorForUser(actor, "tunnel"+strconv.Itoa(def.ID))
	}
	by.forward = &def
	c.by = &by
	t := &tunnelRun{key: key, def: def, conn: c, route: jumpPath(c), ownerID: c.UserID, access: by, startedByID: by.UserID,
		startedBy: by.name(), reason: reason, startedAt: time.Now(), state: "starting", stopCh: make(chan struct{}), lost: make(chan *ssh.Client)}
	if r != nil {
		t.ip = clientIP(r)
	}
	// The idle limit applies to tunnels started by hand; "connect" tunnels end with their
	// terminal and "always" tunnels are meant to stay up.
	if mins := settingInt("tunnel_idle_minutes"); mins > 0 && reason == "manual" {
		t.idleLimit = time.Duration(mins) * time.Minute
	}
	// A SOCKS tunnel started for a "WRM SOCKS tunnel" proxy stops when it is no longer used.
	if reason == "proxy" && (def.StartMode != "always" || !runsHere(c.UserID)) {
		t.idleLimit = proxyTunnelIdle
	}
	return m.launch(t, r)
}

// launch registers a tunnel and opens it. Its access is checked once it is registered: a later
// withdrawal finds it there and stops it, also while it still connects.
func (m *tunnelManager) launch(t *tunnelRun, r *http.Request) (*tunnelRun, error) {
	t.access.GrantID = jitActiveGrantID(t.access.UserID, t.access.ConnID)
	if t.access.GrantID == 0 && t.access.forward != nil {
		t.access.GrantID, _ = (&jitRound{}).allowsForward(t.access.UserID, *t.access.forward)
	}
	t.touch()
	m.mu.Lock()
	if old := m.runs[t.key]; old != nil {
		m.mu.Unlock()
		return old, nil // already running
	}
	m.runs[t.key] = t
	delete(m.waiting, t.def.ID)
	m.mu.Unlock()
	t.notify()

	shown := t.conn
	if t.shown.ID > 0 {
		shown = t.shown
	}
	ref := auditRef{ConnID: shown.ID}
	var err error
	if why := t.access.refusedNow(); why != "" {
		err = errors.New(why)
	} else {
		err = t.open()
	}
	if err != nil {
		t.close(err.Error())
		m.remove(t)
		t.setState("error", err.Error())
		if t.def.StartMode == "always" && !t.ephemeral {
			m.waitIfRefused(t.def)
		}
		auditLogRef(r, t.startedByID, t.startedBy, "tunnel.error", shown.Name, mergeMap(t.auditDetails(), map[string]interface{}{"error": truncateStr(err.Error(), 300)}), ref)
		return nil, err
	}
	t.setState("up", "")
	m.halt(t.def, false)
	auditLogRef(r, t.startedByID, t.startedBy, "tunnel.start", shown.Name, t.auditDetails(), ref)
	go t.supervise()
	return t, nil
}

func mergeMap(a, b map[string]interface{}) map[string]interface{} {
	for k, v := range b {
		a[k] = v
	}
	return a
}

func (m *tunnelManager) remove(t *tunnelRun) {
	m.mu.Lock()
	if m.runs[t.key] == t {
		delete(m.runs, t.key)
	}
	m.mu.Unlock()
	t.notify()
}

// adopt takes over what was just opened. A tunnel that was stopped while it connected keeps
// nothing of it.
func (t *tunnelRun) adopt(client *ssh.Client, rt *targetRoute, ln net.Listener) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		if ln != nil {
			ln.Close()
		}
		if client != nil {
			client.Close()
		}
		return fmt.Errorf("the tunnel was stopped while it connected: %s", t.endReason)
	}
	t.client, t.rt, t.adopted = client, rt, time.Now()
	if ln != nil {
		t.ln = ln
	}
	if client != nil {
		go func() { // supervise hears at once that the SSH connection ended
			client.Wait()
			select {
			case t.lost <- client:
			case <-t.stopCh:
			}
		}()
	}
	return nil
}

// open connects SSH and starts listening.
func (t *tunnelRun) open() error {
	var ln net.Listener
	if t.def.Kind != "remote" {
		// Listen first, so a busy port is reported at once.
		// From here on others can connect to the port, long before the SSH login is done. The lock
		// makes localListenerOwner wait until the address is noted.
		t.mu.Lock()
		l, err := net.Listen("tcp", net.JoinHostPort(t.def.BindHost, strconv.Itoa(t.def.BindPort)))
		if err == nil {
			t.boundAddr = l.Addr().String()
		}
		t.mu.Unlock()
		if err != nil {
			if strings.Contains(err.Error(), "address already in use") || strings.Contains(err.Error(), "Only one usage") {
				return fmt.Errorf("port %d on %s is already in use", t.def.BindPort, t.def.BindHost)
			}
			return err
		}
		ln = l
	}
	client, rt, err := t.connect()
	if err != nil {
		if ln != nil {
			ln.Close()
			t.unbound()
		}
		return err
	}
	if t.def.Kind == "remote" {
		l, err := client.Listen("tcp", net.JoinHostPort(t.def.BindHost, strconv.Itoa(t.def.BindPort)))
		if err != nil {
			client.Close()
			return fmt.Errorf("the server refused remote port forwarding on %s (AllowTcpForwarding / GatewayPorts in sshd_config?): %v",
				net.JoinHostPort(t.def.BindHost, strconv.Itoa(t.def.BindPort)), err)
		}
		ln = l
	}
	if err := t.adopt(client, rt, ln); err != nil {
		t.unbound()
		return err
	}
	if t.def.Kind == "remote" {
		t.mu.Lock()
		t.boundAddr = ln.Addr().String()
		// The server reports the address it listens on; keep the configured host.
		if _, p, err := net.SplitHostPort(ln.Addr().String()); err == nil {
			t.boundAddr = net.JoinHostPort(t.def.BindHost, p)
		}
		t.mu.Unlock()
	}
	go t.acceptLoop(ln)
	return nil
}

// unbound: the listener was closed again, the port is free for others.
func (t *tunnelRun) unbound() {
	t.mu.Lock()
	t.boundAddr = ""
	t.mu.Unlock()
}

func (t *tunnelRun) acceptLoop(ln net.Listener) {
	wait := time.Duration(0)
	for {
		c, err := ln.Accept()
		switch {
		case err == nil:
			wait = 0
			t.touch()
			go t.handle(c)
		case t.def.Kind == "remote" || errors.Is(err, net.ErrClosed) || t.isStopped():
			return // stopped, or the SSH connection ended (supervise)
		case errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ECONNABORTED):
			// Too many open files, or a client that left: it can work again in a moment.
			t.mu.Lock()
			t.lastErr = truncateStr(err.Error(), 300)
			t.mu.Unlock()
			wait = min(max(2*wait, 20*time.Millisecond), 5*time.Second)
			select {
			case <-t.stopCh:
				return
			case <-time.After(wait):
			}
		default:
			// Nobody can connect any more: a tunnel that says it runs would be wrong.
			tunnelMgr.stopRun(t, 0, "WRM cannot accept connections: "+truncateStr(err.Error(), 200))
			tunnelMgr.comeBack(t, 0)
			return
		}
	}
}

func (t *tunnelRun) currentClient() *ssh.Client {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.client
}

// handle forwards one accepted connection.
func (t *tunnelRun) handle(in net.Conn) {
	t.active.Add(1)
	t.total.Add(1)
	defer t.active.Add(-1)
	var out net.Conn
	var err error
	switch t.def.Kind {
	case "local":
		out, err = t.dialRemote(net.JoinHostPort(t.def.TargetHost, strconv.Itoa(t.def.TargetPort)))
	case "remote":
		out, err = dialLocalForUser(t.ownerID, "tcp", net.JoinHostPort(t.def.TargetHost, strconv.Itoa(t.def.TargetPort)), 15*time.Second)
	case "dynamic":
		out, err = t.socks5(in)
	}
	if err != nil {
		in.Close()
		t.mu.Lock()
		t.lastErr = truncateStr(err.Error(), 300)
		t.mu.Unlock()
		return
	}
	pipeConns(in, out, &t.bytesUp, &t.bytesDwn, t.touch)
}

// dialRemote opens a connection from the SSH server to addr.
func (t *tunnelRun) dialRemote(addr string) (net.Conn, error) {
	t.mu.Lock()
	rt := t.rt
	t.mu.Unlock()
	if t.useRoute {
		if rt == nil {
			return nil, fmt.Errorf("the connection is not ready")
		}
		return rt.Dial("tcp", addr)
	}
	cl := t.currentClient()
	if cl == nil {
		return nil, fmt.Errorf("SSH connection is not ready")
	}
	type res struct {
		c   net.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		c, err := cl.Dial("tcp", addr)
		ch <- res{c, err}
	}()
	select {
	case r := <-ch:
		return r.c, r.err
	case <-time.After(20 * time.Second):
		go func() {
			if r := <-ch; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, fmt.Errorf("timeout connecting to %s", addr)
	}
}

// socks5 implements the server side of a SOCKS5 CONNECT (RFC 1928, no authentication;
// the proxy only listens on the address configured for the tunnel).
func (t *tunnelRun) socks5(c net.Conn) (net.Conn, error) {
	c.SetDeadline(time.Now().Add(20 * time.Second))
	defer c.SetDeadline(time.Time{})
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return nil, err
	}
	if hdr[0] != 5 {
		return nil, fmt.Errorf("not a SOCKS5 client (version %d)", hdr[0])
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return nil, err
	}
	noAuth := false
	for _, m := range methods {
		if m == 0 {
			noAuth = true
		}
	}
	if !noAuth {
		c.Write([]byte{5, 0xff})
		return nil, fmt.Errorf("SOCKS client requires authentication")
	}
	c.Write([]byte{5, 0})
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil {
		return nil, err
	}
	reply := func(code byte) { c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}) }
	if req[1] != 1 { // only CONNECT
		reply(7)
		return nil, fmt.Errorf("SOCKS command %d not supported", req[1])
	}
	var host string
	switch req[3] {
	case 1:
		b := make([]byte, 4)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	case 4:
		b := make([]byte, 16)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	case 3:
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			return nil, err
		}
		b := make([]byte, l[0])
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, err
		}
		host = string(b)
	default:
		reply(8)
		return nil, fmt.Errorf("SOCKS address type %d not supported", req[3])
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(c, pb); err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(pb))))
	out, err := t.dialRemote(addr)
	if err != nil {
		reply(5) // connection refused
		return nil, err
	}
	reply(0)
	return out, nil
}

// pipeConns copies in both directions until both sides are done.
func pipeConns(a, b net.Conn, up, down *atomic.Int64, touch func()) {
	relayConns(a, a, b, func(n int, toB bool) {
		if toB {
			up.Add(int64(n))
		} else {
			down.Add(int64(n))
		}
		touch()
	})
}

// halfClosedIdle ends a connection of which one side has finished sending, after this time without
// data from the other one (a variable for tests).
var halfClosedIdle atomic.Int64

func init() { halfClosedIdle.Store(int64(10 * time.Minute)) }

// relayConns copies between a and b until both have finished sending, and closes them. What a sends
// is read from fromA. A side that is done may still wait for its answer, for as long as the other
// one goes on sending; an error on either side ends both.
func relayConns(a net.Conn, fromA io.Reader, b net.Conn, copied func(n int, toB bool)) {
	defer b.Close()
	defer a.Close()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan bool, 2) // whether the side ended its data in order
	cp := func(dst net.Conn, src io.Reader, toB bool) {
		buf := make([]byte, 32*1024)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					done <- false
					return
				}
				last.Store(time.Now().UnixNano())
				copied(n, toB)
			}
			if err != nil {
				if err == io.EOF {
					_ = closeWrite(dst)
				}
				done <- err == io.EOF
				return
			}
		}
	}
	go cp(b, fromA, true)
	go cp(a, b, false)
	if !<-done {
		return
	}
	for {
		left := time.Duration(halfClosedIdle.Load()) - time.Since(time.Unix(0, last.Load()))
		if left <= 0 {
			return
		}
		select {
		case <-done:
			return
		case <-time.After(left):
		}
	}
}

// closeWrite tells the other end of c that nothing more comes, and leaves the way back open.
func closeWrite(c interface{}) error {
	if half, ok := c.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return errors.New("this connection cannot be closed in one direction")
}

// supervise keeps the SSH connection alive, reconnects after failures and enforces the
// idle limit.
func (t *tunnelRun) supervise() {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.stopCh:
			return
		case cl := <-t.lost:
			t.mu.Lock()
			stale, quick := cl != t.client, time.Since(t.adopted) < 30*time.Second
			t.mu.Unlock()
			if stale {
				continue
			}
			if quick { // a server that ends every connection at once is not asked again and again
				t.setState("reconnecting", "SSH connection lost")
				continue
			}
		case <-tick.C:
		}
		if t.idleLimit > 0 && t.active.Load() == 0 && time.Since(time.Unix(t.lastActivity.Load(), 0)) > t.idleLimit {
			tunnelMgr.stop(t.key, 0, "idle")
			return
		}
		cl := t.currentClient()
		if t.useRoute && cl == nil {
			continue // proxy only: nothing to keep alive, every connection dials anew
		}
		if cl != nil && sshAlive(cl, 15*time.Second) {
			continue
		}
		t.reconnect()
	}
}

func (t *tunnelRun) reconnect() {
	t.setState("reconnecting", "SSH connection lost")
	t.mu.Lock()
	if t.client != nil {
		t.client.Close()
		t.client = nil
	}
	t.rt = nil
	if t.def.Kind == "remote" && t.ln != nil {
		t.ln.Close() // a remote listener dies with its SSH connection
		t.ln = nil
	}
	t.mu.Unlock()
	backoff := []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second, 60 * time.Second}
	for i := 0; ; i++ {
		if t.isStopped() {
			return
		}
		client, rt, err := t.connect()
		var ln net.Listener
		if err == nil && t.def.Kind == "remote" {
			if ln, err = client.Listen("tcp", net.JoinHostPort(t.def.BindHost, strconv.Itoa(t.def.BindPort))); err != nil {
				client.Close()
			}
		}
		if err == nil {
			if t.adopt(client, rt, ln) != nil {
				return
			}
			if ln != nil {
				go t.acceptLoop(ln)
			}
			t.setState("up", "")
			auditLogRef(nil, t.startedByID, t.startedBy, "tunnel.reconnected", t.conn.Name, t.auditDetails(), t.auditRef())
			return
		}
		t.setState("reconnecting", truncateStr(err.Error(), 300))
		if i == 2 {
			auditLogRef(nil, t.startedByID, t.startedBy, "tunnel.error", t.conn.Name,
				mergeMap(t.auditDetails(), map[string]interface{}{"error": truncateStr(err.Error(), 300), "reconnecting": true}), t.auditRef())
		}
		wait := backoff[len(backoff)-1]
		if i < len(backoff) {
			wait = backoff[i]
		}
		select {
		case <-t.stopCh:
			return
		case <-time.After(wait):
		}
	}
}

// connect opens the SSH connection of the tunnel, or for useRoute the route to the target
// (whose SSH client, if any, is the last jump host).
func (t *tunnelRun) connect() (*ssh.Client, *targetRoute, error) {
	if t.useRoute {
		rt, err := openTargetRoute(t.shown)
		if err != nil {
			return nil, nil, err
		}
		return rt.via, rt, nil
	}
	cl, err := dialSSH(t.conn, nil)
	return cl, nil, err
}

func (t *tunnelRun) close(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.stopped {
		t.stopped, t.endReason = true, reason
		close(t.stopCh)
	}
	if t.ln != nil {
		t.ln.Close()
	}
	if t.client != nil {
		t.client.Close()
	}
}

// stop ends a running tunnel. byUserID 0 = system (idle, policy, connection deleted…).
func (m *tunnelManager) stop(key string, byUserID int, reason string) bool {
	t := m.get(key)
	if t == nil {
		return false
	}
	m.stopRun(t, byUserID, reason)
	return true
}

func (m *tunnelManager) stopRun(t *tunnelRun, byUserID int, reason string) {
	t.close(reason)
	m.remove(t)
	by, byName := byUserID, ""
	if by > 0 {
		byName = usernameOf(by)
	} else {
		by, byName = t.startedByID, t.startedBy
	}
	auditLogRef(nil, by, byName, "tunnel.stop", t.conn.Name, mergeMap(t.auditDetails(), map[string]interface{}{
		"reason": reason, "connections": t.total.Load(), "bytes_up": t.bytesUp.Load(), "bytes_down": t.bytesDwn.Load(),
		"minutes": int(time.Since(t.startedAt).Minutes())}), t.auditRef())
}

// by is the access the tunnel runs under.
func (t *tunnelRun) by() liveAccess {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.access
}

// join notes that somebody else connects through a tunnel that runs for a proxy, so that it does
// not end with the access of the first one.
func (t *tunnelRun) join(by liveAccess) {
	if t.reason != "proxy" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	same := func(o liveAccess) bool {
		return o.UserID == by.UserID && o.SessionID == by.SessionID && o.ConnID == by.ConnID && o.ShareID == by.ShareID && o.background == by.background
	}
	if same(t.access) {
		return
	}
	t.others = append(slices.DeleteFunc(t.others, same), by)
	if n := len(t.others); n > 100 {
		t.others = slices.Delete(t.others, 0, n-100)
	}
}

// handOver gives a proxy tunnel whose access ended to the last one who used it and still has access.
func (t *tunnelRun) handOver() bool {
	t.mu.Lock()
	others := t.others
	t.others = nil
	t.mu.Unlock()
	for i := len(others) - 1; i >= 0; i-- {
		by := others[i]
		if by.refusedNow() != "" {
			continue
		}
		by.GrantID = jitActiveGrantID(by.UserID, by.ConnID)
		t.mu.Lock()
		t.access, t.others = by, append(others[:i:i], t.others...)
		t.mu.Unlock()
		return true
	}
	return false
}

// live lists the tunnels for live_access.go.
func (m *tunnelManager) live() []liveThing {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []liveThing
	for _, t := range m.runs {
		out = append(out, liveThing{liveTunnels, t.by(), func(by int, reason string) {
			if t.handOver() {
				return
			}
			m.stopRun(t, by, reason)
			m.comeBack(t, by)
		}})
	}
	return out
}

// comeBack is for a tunnel with start mode "always" that ended although nobody stopped it: it
// starts again for its owner, or waits until the owner has access. What an administrator (by)
// ended only waits when the owner has no access.
func (m *tunnelManager) comeBack(t *tunnelRun, by int) {
	if t.def.StartMode != "always" || t.ephemeral || !settingBool("tunnels_enabled") {
		return
	}
	d, err := loadTunnelDef(t.def.ID)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		m.wait(t.def, databaseDownMessage)
	case err != nil || d.StartMode != "always":
	case by > 0:
		m.waitIfRefused(d)
	default:
		m.startOneAlways(d)
	}
}

func (m *tunnelManager) waitIfRefused(d tunnelDef) bool {
	by := ownLive(d.UserID, d.ConnID)
	by.forward = &d
	why, _ := by.refused()
	if why == "" {
		why, _ = surely(d.refusedByPolicy)
	}
	if why != "" {
		m.wait(d, why)
	}
	return why != ""
}

func (m *tunnelManager) wait(d tunnelDef, why string) {
	m.mu.Lock()
	changed := m.waiting[d.ID] != why
	m.waiting[d.ID] = why
	m.mu.Unlock()
	if changed {
		m.notify(d.UserID)
	}
}

func (m *tunnelManager) stopWaiting(defID int) {
	m.mu.Lock()
	delete(m.waiting, defID)
	m.mu.Unlock()
}

// stoppedView describes a tunnel that does not run.
func (m *tunnelManager) stoppedView(d tunnelDef, connName, connHost, route string) tunnelView {
	v := tunnelView{Key: "t" + strconv.Itoa(d.ID), tunnelDef: d, ConnName: connName, ConnHost: connHost, Route: route, State: "stopped"}
	m.mu.Lock()
	defer m.mu.Unlock()
	if why, ok := m.waiting[d.ID]; ok {
		v.State, v.Error = "waiting", why
	}
	return v
}

func (m *tunnelManager) keys(match func(*tunnelRun) bool) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k, t := range m.runs {
		if match(t) {
			out = append(out, k)
		}
	}
	return out
}

func (m *tunnelManager) stopWhere(match func(*tunnelRun) bool, reason string) int {
	keys := m.keys(match)
	for _, k := range keys {
		m.stop(k, 0, reason)
	}
	return len(keys)
}

func (m *tunnelManager) stopConn(connID int, reason string) {
	m.stopWhere(func(t *tunnelRun) bool { return t.conn.ID == connID || t.forConn == connID }, reason)
}

func (m *tunnelManager) stopAll(reason string) {
	m.stopWhere(func(*tunnelRun) bool { return true }, reason)
}

// restartConn restarts the running tunnels of a connection (its settings changed).
func (m *tunnelManager) restartConn(connID int) {
	m.mu.Lock()
	var list []*tunnelRun
	for _, t := range m.runs {
		if t.conn.ID == connID || t.forConn == connID {
			list = append(list, t)
		}
	}
	m.mu.Unlock()
	for _, t := range list {
		m.stop(t.key, 0, "connection settings changed")
		if t.ephemeral {
			continue // opened again on the next "Open"
		}
		def, err := loadTunnelDef(t.def.ID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		var c Connection
		if err == nil {
			c, err = loadConnection(def.ConnID)
		}
		go func() {
			if err == nil {
				_, err = m.startAs(t.key, def, c, t.by(), t.reason, nil)
			}
			if err != nil {
				m.comeBack(t, 0)
			}
		}()
	}
}

// applyPolicy stops tunnels that the current policies no longer allow. Always-on ones wait
// until they do.
func (m *tunnelManager) applyPolicy() {
	m.mu.Lock()
	runs := slices.Collect(maps.Values(m.runs))
	m.mu.Unlock()
	for _, t := range runs {
		if why, _ := surely(t.refusedByPolicy); why != "" {
			m.stopRun(t, 0, "not allowed by the policies any more: "+why)
			m.comeBack(t, 0)
		}
	}
}

// holdConn is called when a terminal of the connection opens: tunnels with start mode
// "connect" start with the first terminal and stop shortly after the last one closes. They
// outlive a single terminal, so they do not belong to its sign-in session.
func (m *tunnelManager) holdConn(by liveAccess, r *http.Request) {
	connID, userID := by.ConnID, by.UserID
	by.SessionID = 0
	m.mu.Lock()
	m.holds[connID]++
	first := m.holds[connID] == 1
	m.mu.Unlock()
	if !first || tunnelsAllowedFor(userID) != nil {
		return
	}
	for _, d := range loadTunnelDefs("conn_id=? AND start_mode='connect'", connID) {
		if c, err := loadConnection(connID); err == nil && c.UserID == userID {
			go m.startAs("t"+strconv.Itoa(d.ID), d, c, by, "connect", r)
		}
	}
}

func (m *tunnelManager) releaseConn(connID int) {
	m.mu.Lock()
	if m.holds[connID] > 0 {
		m.holds[connID]--
	}
	m.mu.Unlock()
	// A short grace period keeps the tunnels across a terminal reconnect.
	time.AfterFunc(tunnelConnectGrace, func() {
		m.mu.Lock()
		n := m.holds[connID]
		if n == 0 {
			delete(m.holds, connID)
		}
		m.mu.Unlock()
		if n == 0 {
			m.stopWhere(func(t *tunnelRun) bool { return t.conn.ID == connID && t.reason == "connect" }, "the last terminal closed")
		}
	})
}

// startAlways starts the tunnels with start mode "always" (at server start).
func (m *tunnelManager) startAlways() {
	if !settingBool("tunnels_enabled") {
		return
	}
	n := 0
	for _, d := range loadTunnelDefs("start_mode='always'") {
		if runsHere(d.UserID) {
			m.startOneAlways(d)
			n++
		}
	}
	if n > 0 {
		log.Printf("Starting %d always-on SSH tunnel(s)", n)
	}
}

// startOneAlways starts a tunnel with start mode "always", or lets it wait until its owner may
// use it again (just-in-time access, a disabled account, a lockdown, the tunnel policies).
func (m *tunnelManager) startOneAlways(d tunnelDef) {
	if !runsHere(d.UserID) { // the owner has another home now
		m.stopWaiting(d.ID)
		return
	}
	c, err := loadConnection(d.ConnID)
	if errors.As(err, &errDatabaseDown{}) {
		m.wait(d, databaseDownMessage)
		return
	}
	if err != nil || c.UserID != d.UserID {
		m.stopWaiting(d.ID)
		return
	}
	if m.waitIfRefused(d) {
		return
	}
	m.stopWaiting(d.ID)
	go func() {
		defer recoverGo("start of an always-on tunnel")
		if _, err := m.start("t"+strconv.Itoa(d.ID), d, c, d.UserID, "always", nil); err != nil {
			m.failed(d, time.Now())
			log.Printf("Tunnel %q of %q did not start: %s", d.Name, c.Name, logSafe(err.Error()))
		}
	}()
}

// startWaiting starts the tunnels whose owner got the access back.
func (m *tunnelManager) startWaiting() {
	m.mu.Lock()
	ids := make([]int, 0, len(m.waiting))
	for id := range m.waiting {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		switch d, err := loadTunnelDef(id); {
		case err != nil && !errors.Is(err, sql.ErrNoRows): // the next round reads it again
		case err == nil && d.StartMode == "always" && settingBool("tunnels_enabled"):
			m.startOneAlways(d)
		default:
			m.stopWaiting(id)
		}
	}
}

// ── snapshot for the UI ──

type tunnelView struct {
	Key        string `json:"key"`
	tunnelDef         // configuration (ID 0 for temporary web tunnels)
	ConnName   string `json:"connection"`
	ConnHost   string `json:"connection_host"`
	Route      string `json:"route,omitempty"`
	Owner      string `json:"owner,omitempty"`
	Running    bool   `json:"running"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	Listen     string `json:"listen,omitempty"`
	StartedBy  string `json:"started_by,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Active     int64  `json:"active"`
	Total      int64  `json:"total"`
	BytesUp    int64  `json:"bytes_up"`
	BytesDown  int64  `json:"bytes_down"`
	Ephemeral  bool   `json:"ephemeral,omitempty"`
	LastActive string `json:"last_active,omitempty"`
	Node       string `json:"node,omitempty"`      // where it runs, with several nodes
	NodeHost   string `json:"node_host,omitempty"` // the address of that node
}

func (t *tunnelRun) view() tunnelView {
	t.mu.Lock()
	defer t.mu.Unlock()
	shown := t.conn
	if t.shown.ID > 0 {
		shown = t.shown
	}
	return tunnelView{Key: t.key, tunnelDef: t.def, ConnName: shown.Name, ConnHost: shown.Host, Route: t.route, Owner: usernameOf(t.ownerID),
		Running: true, State: t.state, Error: t.lastErr, Listen: t.boundAddr, StartedBy: t.startedBy,
		StartedAt: t.startedAt.UTC().Format(time.RFC3339), Reason: t.reason, Active: t.active.Load(), Total: t.total.Load(),
		BytesUp: t.bytesUp.Load(), BytesDown: t.bytesDwn.Load(), Ephemeral: t.ephemeral, Node: clusterNodeName(), NodeHost: clusterNodeHost(),
		LastActive: time.Unix(t.lastActivity.Load(), 0).UTC().Format(time.RFC3339)}
}

func (m *tunnelManager) runsWhere(match func(*tunnelRun) bool) []tunnelView {
	m.mu.Lock()
	list := []*tunnelRun{}
	for _, t := range m.runs {
		if match(t) {
			list = append(list, t)
		}
	}
	m.mu.Unlock()
	out := []tunnelView{}
	for _, t := range list {
		out = append(out, t.view())
	}
	sortTunnelViews(out)
	return out
}

func sortTunnelViews(out []tunnelView) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConnName != out[j].ConnName {
			return out[i].ConnName < out[j].ConnName
		}
		return out[i].Key < out[j].Key
	})
}

// tunnelsForUser lists every configured tunnel of the user's connections with its state,
// followed by temporary tunnels (web interfaces).
func tunnelsForUser(userID int) []tunnelView {
	names := map[int]Connection{}
	conns, err := readUserConnections(userID)
	if err != nil {
		logLine("tunnels: %v", err)
	}
	for _, c := range conns {
		names[c.ID] = c
	}
	out := []tunnelView{}
	for _, d := range loadTunnelDefs("user_id=?", userID) {
		c, ok := names[d.ConnID]
		if !ok {
			continue
		}
		key := "t" + strconv.Itoa(d.ID)
		if t := tunnelMgr.get(key); t != nil {
			out = append(out, t.view())
			continue
		}
		out = append(out, tunnelMgr.stoppedView(d, c.Name, c.Host, jumpPath(c)))
	}
	out = append(out, tunnelMgr.runsWhere(func(t *tunnelRun) bool { return t.ownerID == userID && t.ephemeral })...)
	return out
}

// ─── API ─────────────────────────────────────────────

// GET  /api/tunnels[?all=1]            my tunnels (configured + running); admins: all=1 → every running tunnel
// POST /api/tunnels/{key}/start|stop
func apiTunnelsHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/tunnels"), "/")
	if rest == "" {
		if r.Method != http.MethodGet {
			jsonError(w, "Method not allowed", 405)
			return
		}
		if r.URL.Query().Get("all") == "1" && isAdminUser(userID) {
			jsonOK(w, allTunnels())
			return
		}
		pol := map[string]interface{}{"enabled": settingBool("tunnels_enabled"), "allowed": tunnelsAllowedFor(userID) == nil,
			"node": clusterNodeName(), "bind_any": isAdminUser(userID) || settingBool("tunnel_bind_any"), "remote": policyWhoAllows(userID, "tunnel_remote_forward")}
		if pol["bind_any"] == true {
			// A tunnel on 0.0.0.0 can also be opened through an address of the WRM host: HSTS
			// of WRM's host name does not apply to an IP address (#190).
			pol["host_ips"] = wrmHostIPs()
		}
		jsonOK(w, map[string]interface{}{"tunnels": tunnelsForUser(userID), "policy": pol})
		return
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || r.Method != http.MethodPost {
		jsonError(w, "Not found", 404)
		return
	}
	key, action := parts[0], parts[1]
	switch action {
	case "stop":
		n := everyNode(nodeOrder{Do: orderTunnelStop, Key: key, By: userID})
		if n[countRefused] > 0 {
			jsonError(w, "Not found", 404)
			return
		}
		if n[endedCount] == 0 {
			if id, err := strconv.Atoi(strings.TrimPrefix(key, "t")); err == nil {
				if def, err := loadTunnelDef(id); err == nil && def.UserID == userID {
					tunnelMgr.stopWaiting(id)
					tunnelMgr.halt(def, true)
				}
			}
		}
		jsonOK(w, withNotReached(n, map[string]interface{}{"ok": true}))
	case "start":
		id, err := strconv.Atoi(strings.TrimPrefix(key, "t"))
		if err != nil || !strings.HasPrefix(key, "t") {
			jsonError(w, "Not found", 404)
			return
		}
		def, err := loadTunnelDef(id)
		if err != nil || def.UserID != userID {
			jsonError(w, "Not found", 404)
			return
		}
		if err := validateTunnelDef(&def, userID); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		c, err := loadConnection(def.ConnID)
		if err != nil || c.UserID != userID {
			jsonError(w, "Not found", 404)
			return
		}
		grantID, ok := requireTunnel(w, r, userID, c, def)
		if !ok {
			return
		}
		by := liveAccess{UserID: userID, ConnID: c.ID, GrantID: grantID}.withBreakGlass()
		// A tunnel that is meant to stay up does not end with the sign-in session.
		if def.StartMode != "always" {
			by.SessionID = signInID(r)
		}
		t, err := tunnelMgr.startAs(key, def, c, by, "manual", r)
		if err != nil {
			jsonError(w, err.Error(), 502)
			return
		}
		jsonOK(w, t.view())
	default:
		jsonError(w, "Not found", 404)
	}
}

// GET /api/connections/{id}/tunnels   → the connection's tunnels
// PUT /api/connections/{id}/tunnels   → replace them: [{id?, name, kind, …}, …]
func connectionTunnelsHandler(w http.ResponseWriter, r *http.Request, userID int, c Connection) {
	switch r.Method {
	case http.MethodGet:
		jsonOK(w, loadTunnelDefs("conn_id=?", c.ID))
	case http.MethodPut:
		putConnectionTunnels(w, r, c, ownLive(userID, c.ID), nil)
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// putConnectionTunnels replaces the tunnels of connection c. by is who makes the change: the
// owner, or a share member with the "add and edit tunnels" permission (#192). The tunnel
// policies of both must allow every tunnel, the tunnels stay the owner's. extra is added to
// the audit entry.
func putConnectionTunnels(w http.ResponseWriter, r *http.Request, c Connection, by liveAccess, extra map[string]interface{}) {
	ownerID, actorID := c.UserID, by.UserID
	userID := ownerID
	policyUsers := []int{ownerID}
	if actorID != ownerID {
		policyUsers = append(policyUsers, actorID)
	}
	{
		var in []tunnelDef
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		if len(in) > 50 {
			jsonError(w, "Too many tunnels (max. 50 per connection)", 400)
			return
		}
		// A share member needs the tunnel policy even to remove tunnels; the owner only to add.
		if len(in) > 0 || actorID != ownerID {
			for _, uid := range policyUsers {
				if err := tunnelsAllowedFor(uid); err != nil {
					jsonError(w, err.Error(), 403)
					return
				}
			}
			if !isSSHProtocol(c) {
				jsonError(w, "Tunnels need an SSH connection", 400)
				return
			}
		}
		existing := map[int]tunnelDef{}
		defs, err := readTunnelDefs("conn_id=?", c.ID)
		if err != nil {
			databaseDown(w, "read the tunnels of a connection", err)
			return
		}
		for _, d := range defs {
			existing[d.ID] = d
		}
		seenPort := map[string]bool{}
		for i := range in {
			for _, uid := range policyUsers {
				if err := validateTunnelDef(&in[i], uid); err != nil {
					jsonError(w, fmt.Sprintf("Tunnel %d: %v", i+1, err), 400)
					return
				}
			}
			if in[i].BindPort > 0 && in[i].Kind != "remote" {
				k := in[i].BindHost + ":" + strconv.Itoa(in[i].BindPort)
				if seenPort[k] {
					jsonError(w, fmt.Sprintf("Tunnel %d: port %d is used twice", i+1, in[i].BindPort), 400)
					return
				}
				seenPort[k] = true
			}
			if in[i].ID > 0 {
				if _, ok := existing[in[i].ID]; !ok {
					in[i].ID = 0
				}
			}
		}
		keep := map[int]bool{}
		now := time.Now().UTC().Format(time.RFC3339)
		changedKeys := []string{}
		if err := inTx(func(tx *allOrNothing) {
			for i, d := range in {
				if d.ID > 0 {
					keep[d.ID] = true
					old := existing[d.ID]
					d.UserID, d.ConnID, old.Sort, d.Sort = userID, c.ID, i, i
					if old != d {
						changedKeys = append(changedKeys, "t"+strconv.Itoa(d.ID))
					}
					tx.Exec(`UPDATE connection_tunnels SET name=?, kind=?, bind_host=?, bind_port=?, target_host=?, target_port=?, open_scheme=?, open_path=?, start_mode=?, sort=? WHERE id=? AND conn_id=?`,
						d.Name, d.Kind, d.BindHost, d.BindPort, d.TargetHost, d.TargetPort, d.OpenScheme, d.OpenPath, d.StartMode, i, d.ID, c.ID)
					continue
				}
				tx.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort, created_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, c.ID, userID, d.Name, d.Kind, d.BindHost, d.BindPort, d.TargetHost, d.TargetPort, d.OpenScheme, d.OpenPath, d.StartMode, i, now)
			}
			for id := range existing {
				if !keep[id] {
					tx.Exec(`DELETE FROM connection_tunnels WHERE id=?`, id)
					changedKeys = append(changedKeys, "t"+strconv.Itoa(id))
				}
			}
		}); err != nil {
			unchanged(w, "store the tunnels of a connection", err)
			return
		}
		// Running tunnels that were changed or removed are restarted / stopped.
		for _, k := range changedKeys {
			t := tunnelMgr.get(k)
			if t == nil {
				continue
			}
			// It keeps the access it runs under. Only a tunnel started by hand that a share member
			// changed ends with the member's access from now on.
			access := t.by()
			if actorID != ownerID && t.reason == "manual" {
				access = by
			}
			tunnelMgr.stop(k, actorID, "tunnel settings changed")
			id, _ := strconv.Atoi(strings.TrimPrefix(k, "t"))
			if def, err := loadTunnelDef(id); err == nil {
				go tunnelMgr.startAs(k, def, c, access, t.reason, nil)
			}
		}
		detail := map[string]interface{}{"tunnels": len(in)}
		for k, v := range extra {
			detail[k] = v
		}
		auditLogRef(r, actorID, usernameOf(actorID), "tunnel.configured", c.Name, detail, auditRef{ConnID: c.ID})
		tunnelMgr.notify(ownerID)
		if actorID != ownerID {
			tunnelMgr.notify(actorID)
		}
		jsonOK(w, loadTunnelDefs("conn_id=?", c.ID))
	}
}

// openWebHandler implements POST /api/connections/{id}/open-web for HTTP/HTTPS connections.
// Without jump hosts the browser opens the address directly. With jump hosts WRM starts
// (or reuses) a temporary local tunnel on 127.0.0.1 and returns its address; it closes
// after 30 minutes without traffic.
func openWebHandler(w http.ResponseWriter, r *http.Request, userID int, c Connection) {
	if !isWeb(c) {
		jsonError(w, "Not a web interface connection", 400)
		return
	}
	grantID, ok := jitRequire(w, r, userID, c.ID, "web")
	if !ok {
		return
	}
	scheme := strings.ToLower(c.Protocol)
	host, port, err := net.SplitHostPort(ensurePort(c.Host, c.Protocol))
	if err != nil {
		jsonError(w, "Invalid host", 400)
		return
	}
	if !needsRoute(c) {
		auditLogRef(r, userID, usernameOf(userID), "web.open", c.Name, map[string]string{"url": withoutQuery(scheme + "://" + net.JoinHostPort(host, port) + c.WebPath)}, auditRef{ConnID: c.ID})
		jsonOK(w, map[string]interface{}{"url": scheme + "://" + net.JoinHostPort(host, port) + c.WebPath, "direct": true})
		return
	}
	if err := tunnelsAllowedFor(userID); err != nil {
		jsonError(w, err.Error(), 403)
		return
	}
	pn, _ := strconv.Atoi(port)
	key := "w" + strconv.Itoa(c.ID) + "u" + strconv.Itoa(userID)
	t := tunnelMgr.get(key)
	if t == nil {
		def := tunnelDef{ConnID: c.ID, UserID: userID, Name: c.Name, Kind: "local", BindHost: "127.0.0.1", BindPort: 0,
			TargetHost: host, TargetPort: pn, OpenScheme: scheme, OpenPath: c.WebPath, StartMode: "manual"}
		by := liveAccess{UserID: userID, SessionID: signInID(r), ConnID: c.ID, GrantID: grantID}.withBreakGlass()
		t, err = tunnelMgr.startEphemeral(key, def, c, by, "web", r)
		if err != nil {
			jsonError(w, err.Error(), 502)
			return
		}
	}
	_, lport, _ := net.SplitHostPort(t.view().Listen)
	url := scheme + "://127.0.0.1:" + lport + c.WebPath
	auditLogRef(r, userID, usernameOf(userID), "web.open", c.Name, map[string]string{"url": withoutQuery(url), "via": jumpPath(c), "target": net.JoinHostPort(host, port)}, auditRef{ConnID: c.ID})
	jsonOK(w, map[string]interface{}{"url": url, "direct": false, "listen": t.view().Listen, "route": jumpPath(c), "local_only": true})
}

// startEphemeral starts a temporary local tunnel to c's host:port over c's route (jump
// hosts and / or proxy), for web interfaces and remote desktops.
func (m *tunnelManager) startEphemeral(key string, def tunnelDef, c Connection, by liveAccess, reason string, r *http.Request) (*tunnelRun, error) {
	c.by = &by
	via := c // shown as the connection it runs over: the last jump host, or c itself
	if chain, err := jumpChain(c); err != nil {
		return nil, err
	} else if len(chain) > 0 {
		via = chain[len(chain)-1]
	}
	t := &tunnelRun{key: key, def: def, conn: via, route: jumpPath(c), ownerID: c.UserID, access: by, startedByID: by.UserID, startedBy: by.name(),
		reason: reason, ephemeral: true, useRoute: true, forConn: c.ID, shown: c, idleLimit: 30 * time.Minute, startedAt: time.Now(), state: "starting", stopCh: make(chan struct{}), lost: make(chan *ssh.Client), ip: clientIP(r)}
	t.def.Name = c.Name
	return m.launch(t, r)
}

// testWebReachable checks that the port of a web connection accepts TCP connections
// (through the jump hosts when configured).
func testWebReachable(c Connection) error {
	conn, err := dialConnectionTarget(c)
	if err != nil {
		return err
	}
	return conn.Close()
}

// dialConnectionTarget opens a TCP connection to the server of c, over its jump hosts and proxy.
func dialConnectionTarget(c Connection) (net.Conn, error) {
	addr := ensurePort(c.Host, c.Protocol)
	if !needsRoute(c) {
		return dialLocalForUser(c.UserID, "tcp", addr, 10*time.Second)
	}
	rt, err := openTargetRoute(c)
	if err != nil {
		return nil, err
	}
	conn, err := rt.Dial("tcp", addr)
	if err != nil {
		rt.Close()
		if _, ok := err.(*proxyError); ok {
			return nil, err
		}
		return nil, fmt.Errorf("%s cannot reach %s: %v", jumpPath(c), addr, err)
	}
	return &routedConn{conn, rt}, nil
}

// routedConn closes its route together with the connection.
type routedConn struct {
	net.Conn
	route *targetRoute
}

func (c *routedConn) CloseWrite() error { return closeWrite(c.Conn) }

func (c *routedConn) Close() error {
	defer c.route.Close()
	return c.Conn.Close()
}

var hostIPsCache struct {
	sync.Mutex
	at  time.Time
	ips []string
}

// wrmHostIPs lists the unicast addresses of this host's interfaces that are up (no loopback,
// no link-local), IPv4 first, for opening a tunnel on 0.0.0.0 by address. Cached for a minute.
func wrmHostIPs() []string {
	hostIPsCache.Lock()
	defer hostIPsCache.Unlock()
	if time.Since(hostIPsCache.at) < time.Minute && hostIPsCache.ips != nil {
		return hostIPsCache.ips
	}
	v4, v6 := []string{}, []string{}
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLoopback() || ipn.IP.IsLinkLocalUnicast() || !ipn.IP.IsGlobalUnicast() {
				continue
			}
			if ipn.IP.To4() != nil {
				v4 = append(v4, ipn.IP.String())
			} else {
				v6 = append(v6, ipn.IP.String())
			}
		}
	}
	ips := append(v4, v6...)
	if len(ips) > 8 {
		ips = ips[:8]
	}
	hostIPsCache.at, hostIPsCache.ips = time.Now(), ips
	return ips
}
