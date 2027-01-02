package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/gorilla/websocket"
)

// ─── ADDON APPS (capability app.proxy) ───────────────
//
// An addon with app.proxy embeds an internal web application that runs on a server WRM
// already manages and listens on 127.0.0.1:<app.port> there. One instance is one
// (addon, connection) pair: an administrator picks the SSH connection, and WRM reaches
// 127.0.0.1:<app.port> through that connection (jump hosts and proxies included). The
// manifest cannot name any other host or port.
//
// The app is served on its own origin, never on WRM's: either one port per instance
// (setting addon_app_ports) or one host name per instance under addon_app_domain
// (app-<instance>.<domain>, wildcard DNS and certificate). The origin only answers with a
// short-lived signed cookie that WRM sets when the user opens the window; it is bound to
// the user, the instance and the WRM sign-in session, so signing out of WRM ends access.
// Every request carries WRM's identity headers (when app.identity is set) and the
// instance key; the proxy strips any such header the browser sent.

const (
	addonAppTicketTTL   = 60 * time.Second
	addonAppCookieTTL   = 12 * time.Hour
	addonAppBodyMax     = 16 << 20
	addonAppCookieName  = "wrma_"
	addonAppSlotName    = "wrm.app"
	addonAppDefaultRate = 3000
	addonAppDefaultConc = 64
)

// addonApp is the app block of addon.json.
type addonApp struct {
	Port        int      `json:"port"`
	Path        string   `json:"path,omitempty"`
	WebSocket   bool     `json:"websocket,omitempty"`
	Streaming   bool     `json:"streaming,omitempty"`
	Identity    bool     `json:"identity,omitempty"`
	HealthPath  string   `json:"healthPath,omitempty"`
	StepUpPaths []string `json:"stepUpPaths,omitempty"`
	// ReadPaths: GET paths panels of the addon may read from any instance they can see
	// (wrm:app.http); exact, or a prefix ending in *.
	ReadPaths []string `json:"readPaths,omitempty"`
}

// addonAppConf is the per-instance configuration an administrator sets.
type addonAppConf struct {
	ConnID      int      `json:"conn_id"`
	Admins      []string `json:"admins"`
	Operators   []string `json:"operators"`
	StepUpHours int      `json:"step_up_hours"`
	RatePerMin  int      `json:"rate_per_min"`
	Concurrent  int      `json:"concurrent"`
	Port        int      `json:"port,omitempty"` // listener port in port mode, kept across restarts
	// ServersOwner: whose tagged connections servers.push sends (the user who configured it).
	ServersOwner int `json:"servers_owner,omitempty"`
	// PausedJobs: checks paused after repeated failures, until someone resumes them.
	PausedJobs []string `json:"paused_jobs,omitempty"`
	// Notify: where addon notifications go (addons_notify.go).
	Notify *addonNotifyConf `json:"notify,omitempty"`
	// Local: the app runs on the WRM host itself (addons_local.go). Exe is the program the
	// accepted offer named, Offer its addon id, LocalPort the app.port an administrator
	// approved, Owner the OS user (SID or uid) recorded at the first checked connection.
	Local     bool   `json:"local,omitempty"`
	Exe       string `json:"exe,omitempty"`
	Offer     string `json:"offer,omitempty"`
	LocalPort int    `json:"local_port,omitempty"`
	Owner     string `json:"owner,omitempty"`
	OwnerName string `json:"owner_name,omitempty"`
	Node      string `json:"node,omitempty"` // with several nodes: the one with the program (addons_nodes.go)
}

var (
	addonAppPathPattern   = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@%/{}-]{0,199}$`)
	addonAppMemberPattern = regexp.MustCompile(`^(role|team|user):[^\x00-\x1f]{1,64}$`)
	addonAppDomainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	addonAppHostPattern   = regexp.MustCompile(`^app-([0-9]{1,9})\.`)
	addonAppOtherCookie   = regexp.MustCompile(`^a[0-9]{1,9}_`)
)

// appTLS is the certificate of WRM, also for the per-instance listeners of port mode; nil
// without HTTPS.
var appTLS *tls.Config

func addonAppSafePath(p string) bool {
	if _, err := url.PathUnescape(p); err != nil { // %zz: no request can be made of it
		return false
	}
	return addonAppPathPattern.MatchString(p) && !strings.Contains(p, "//") && !strings.Contains(p, "/../") && !strings.HasSuffix(p, "/..")
}

// addonAppDecodeRequestPath decodes one request path and refuses encoded dot
// segments, backslashes, control characters and double encoding. The returned path
// is what the allowlist checks; normal percent-escaped values such as %20 are kept.
func addonAppDecodeRequestPath(raw string) (string, bool) {
	if raw == "" || strings.ContainsAny(raw, "\\\x00\r\n") {
		return "", false
	}
	p, err := url.PathUnescape(raw)
	if err != nil || strings.ContainsAny(p, "\\\x00\r\n") {
		return "", false
	}
	if p2, err := url.PathUnescape(p); err == nil && p2 != p {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if addonDotSegment(seg) {
			return "", false
		}
	}
	if strings.Contains(p, "//") || strings.HasSuffix(p, "/..") {
		return "", false
	}
	return p, true
}

// addonValidateApp checks the app block (apiVersion 2 is checked by the caller).
func addonValidateApp(m *addonManifest, seen map[string]bool) error {
	if m.App != nil && !seen["app.proxy"] {
		return addonErrf("E_APP_PORT", "an app block requires the app.proxy capability")
	}
	if !seen["app.proxy"] {
		return nil
	}
	a := m.App
	if a == nil || a.Port < 1 || a.Port > 65535 {
		return addonErrf("E_APP_PORT", "app.port must be the port (1-65535) the app listens on at 127.0.0.1 of its server")
	}
	for name, p := range map[string]string{"app.path": a.Path, "app.healthPath": a.HealthPath} {
		if p != "" && !addonAppSafePath(p) {
			return addonErrf("E_APP_PORT", "%s must be an absolute path such as /api/v1/health", name)
		}
	}
	if len(a.ReadPaths) > addonReadPathsMax {
		return addonErrf("E_APP_PORT", "app.readPaths lists at most %d paths", addonReadPathsMax)
	}
	for _, p := range a.ReadPaths {
		if !addonAppSafePath(p) {
			return addonErrf("E_APP_PORT", "app.readPaths entry %q must be an absolute path (a prefix may end in *)", p)
		}
	}
	if len(a.StepUpPaths) > 32 {
		return addonErrf("E_APP_IDENTITY", "app.stepUpPaths lists at most 32 paths")
	}
	for _, p := range a.StepUpPaths {
		if !addonAppSafePath(p) {
			return addonErrf("E_APP_IDENTITY", "app.stepUpPaths entry %q must be an absolute path", p)
		}
	}
	return nil
}

func addonAppPermissions(a *addonApp) []string {
	if a == nil {
		return nil
	}
	out := []string{}
	if a.Path != "" {
		out = append(out, "app.path:"+a.Path)
	}
	if a.HealthPath != "" {
		out = append(out, "app.health:"+a.HealthPath)
	}
	for _, p := range a.ReadPaths {
		out = append(out, "app.read:"+p)
	}
	for _, p := range a.StepUpPaths {
		out = append(out, "app.stepup:"+p)
	}
	atom := "app:" + strconv.Itoa(a.Port)
	if a.Identity {
		atom += ":identity"
	}
	return append(out, atom)
}

// ── per-instance configuration and key ───────────────

func initAddonAppSchema() {
	db.Exec(`ALTER TABLE addon_instances ADD COLUMN app_conf TEXT NOT NULL DEFAULT ''`)
}

func addonAppLoadConf(iid int) addonAppConf {
	var raw string
	if err := db.QueryRow(`SELECT COALESCE(app_conf,'') FROM addon_instances WHERE id=?`, iid).Scan(&raw); noRow(err) != nil {
		logLine("Addon app instance %d: read its configuration: %v", iid, err)
	}
	return addonAppParseConf(raw)
}

func addonAppParseConf(raw string) addonAppConf {
	c := addonAppConf{}
	if raw != "" {
		json.Unmarshal([]byte(raw), &c)
	}
	if c.RatePerMin <= 0 {
		c.RatePerMin = addonAppDefaultRate
	}
	if c.Concurrent <= 0 {
		c.Concurrent = addonAppDefaultConc
	}
	if c.Admins == nil {
		c.Admins = []string{"role:admin"}
	}
	if c.Operators == nil {
		c.Operators = []string{"role:operator"}
	}
	return c
}

func addonAppSaveConf(iid int, c addonAppConf) error {
	b, _ := json.Marshal(c)
	_, err := db.Exec(`UPDATE addon_instances SET app_conf=? WHERE id=?`, string(b), iid)
	return err
}

// addonAppChangeConf changes the stored configuration in one step: what somebody else changed
// meanwhile stays, and one that cannot be read is not replaced by the defaults.
func addonAppChangeConf(iid int, change func(*addonAppConf)) (c addonAppConf, err error) {
	err = inTx(func(tx *allOrNothing) {
		tx.claim(sql.ErrNoRows, `UPDATE addon_instances SET app_conf=app_conf WHERE id=?`, iid) // holds it until the end
		var raw string
		if !tx.scan(`SELECT COALESCE(app_conf,'') FROM addon_instances WHERE id=?`, []interface{}{iid}, &raw) {
			return
		}
		c = addonAppParseConf(raw)
		change(&c)
		b, _ := json.Marshal(c)
		tx.Exec(`UPDATE addon_instances SET app_conf=? WHERE id=?`, string(b), iid)
	})
	return c, err
}

func addonAppKey(iid int) string {
	var v string
	if db.QueryRow(`SELECT value FROM addon_secrets WHERE instance_id=? AND user_id=0 AND name=?`, iid, addonAppSlotName).Scan(&v) == nil && v != "" {
		return decryptValue(v)
	}
	return ""
}

// addonAppEnsureKey makes the key of an instance that has none. One that only cannot be read now
// stays: the app knows it.
func addonAppEnsureKey(iid int, by string) error {
	var v string
	if err := db.QueryRow(`SELECT value FROM addon_secrets WHERE instance_id=? AND user_id=0 AND name=?`, iid, addonAppSlotName).Scan(&v); noRow(err) != nil {
		return err
	}
	if v != "" && decryptValue(v) != "" {
		return nil
	}
	return addonAppNewKey(iid, by)
}

func addonAppNewKey(iid int, by string) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	enc := encryptValue(hex.EncodeToString(b))
	_, err := db.Exec(`INSERT INTO addon_secrets (instance_id, user_id, name, value, updated_at, updated_by) VALUES (?,0,?,?,?,?)
		ON CONFLICT(instance_id, user_id, name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at, updated_by=excluded.updated_by`,
		iid, addonAppSlotName, enc, nowRFC(), by)
	return err
}

// addonAppRole maps a WRM user to the app role of one instance: admin, operator or viewer.
func addonAppRole(c addonAppConf, userID int) string {
	match := func(list []string) bool {
		for _, m := range list {
			kind, name, _ := strings.Cut(m, ":")
			switch kind {
			case "role":
				if strings.EqualFold(userRole(userID), name) {
					return true
				}
			case "team":
				if userInTeamNamed(userID, name) {
					return true
				}
			case "user":
				if strings.EqualFold(usernameOf(userID), name) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case match(c.Admins):
		return "admin"
	case match(c.Operators):
		return "operator"
	}
	return "viewer"
}

// ── origins ──────────────────────────────────────────

func addonAppDomain() string {
	return strings.ToLower(strings.TrimSpace(getSetting("addon_app_domain")))
}

// addonAppFrameSources is what WRM's own CSP adds to frame-src so its page may show apps.
func addonAppFrameSources(r *http.Request) string {
	if d := addonAppDomain(); d != "" {
		return " https://*." + d + ":* http://*." + d + ":*"
	}
	if strings.TrimSpace(getSetting("addon_app_ports")) == "" {
		return ""
	}
	h := hostOnly(r.Host)
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	return " https://" + h + ":* http://" + h + ":*"
}

// addonAppOrigin is the origin of one instance as the browser that opened WRM sees it.
func addonAppOrigin(r *http.Request, iid int, conf *addonAppConf) (string, error) {
	if d := addonAppDomain(); d != "" {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		host := "app-" + strconv.Itoa(iid) + "." + d
		if _, p, err := net.SplitHostPort(r.Host); err == nil && p != "" {
			host += ":" + p
		}
		return scheme + "://" + host, nil
	}
	port, err := addonAppEnsureListener(iid, conf)
	if err != nil {
		return "", err
	}
	scheme := "http"
	if appTLS != nil {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(hostOnly(r.Host), strconv.Itoa(port)), nil
}

// ── runtime: SSH transport, listener, limits ─────────

type addonAppRuntime struct {
	iid    int
	mu     sync.Mutex
	client *ssh.Client
	connID int
	target string // transport target the cached proxy dials (addonAppTargetKey)

	failLogged   string // the last cause in the log (unreachable)
	failLoggedAt time.Time

	ownerMu   sync.Mutex
	proxy     *httputil.ReverseProxy
	listener  *http.Server
	port      atomic.Int64
	lastUse   atomic.Int64
	active    atomic.Int32 // requests in flight, WebSockets included
	inflight  atomic.Int32 // HTTP requests in flight, WebSockets not counted
	winStart  int64
	winCount  int
	health    bool
	healthAt  time.Time
	stepUpAsk map[int]time.Time // user id -> last refusal that needs a step-up
	portErr   string            // why the port is not open at this node (addonAppOpenPort)
	stopped   bool              // no longer in addonApps: nothing would close what it opens
}

var addonApps = struct {
	sync.Mutex
	m       map[int]*addonAppRuntime
	tickets map[string]addonAppTicket
}{m: map[int]*addonAppRuntime{}, tickets: map[string]addonAppTicket{}}

type addonAppTicket struct {
	uid, iid, sid int
	origin        string
	next          string // the app path to open, fixed by WRM when the ticket is made
	exp           time.Time
}

func addonAppRT(iid int) *addonAppRuntime {
	addonApps.Lock()
	defer addonApps.Unlock()
	rt := addonApps.m[iid]
	if rt == nil {
		rt = &addonAppRuntime{iid: iid, stepUpAsk: map[int]time.Time{}}
		rt.lastUse.Store(time.Now().Unix())
		addonApps.m[iid] = rt
	}
	return rt
}

var errAddonAppStopped = addonErrf("E_APP_TUNNEL", "The app of this instance was just stopped; try again")

// addonAppStopHere closes the transport and listener of an instance (removed, disabled, idle).
func addonAppStopHere(iid int, why string) {
	addonApps.Lock()
	rt := addonApps.m[iid]
	delete(addonApps.m, iid)
	addonApps.Unlock()
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.stopped = true
	if rt.client != nil {
		rt.client.Close()
		rt.client = nil
	}
	if rt.listener != nil {
		rt.listener.Close()
		rt.listener = nil
	}
	if why != "" {
		log.Printf("Addon app instance %d: transport closed (%s)", iid, logSafe(why)) // #nosec G706 -- logSafe removes line breaks
	}
}

// sshClient returns the SSH client to the instance's server, connecting when needed.
func (rt *addonAppRuntime) sshClient(connID int, fresh bool) (*ssh.Client, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.stopped {
		return nil, errAddonAppStopped
	}
	if rt.client != nil && (fresh || rt.connID != connID) {
		rt.client.Close()
		rt.client = nil
	}
	if rt.client == nil {
		c, err := loadConnection(connID)
		if err != nil {
			return nil, addonErrf("E_APP_TUNNEL", "The connection of this instance no longer exists")
		}
		if !isSSHProtocol(c) {
			return nil, addonErrf("E_APP_TUNNEL", "The connection of this instance is not an SSH connection")
		}
		cl, err := dialSSH(c.background(), nil) // people of the app need no right to the connection
		if err != nil {
			return nil, addonErrf("E_APP_TUNNEL", "Cannot reach %s over SSH: %v", c.Name, err)
		}
		rt.client, rt.connID = cl, connID
	}
	return rt.client, nil
}

// unreachable is the answer when the app cannot be reached. The cause names servers, addresses and
// ports inside, so it goes to the log (the same one once a minute) and only administrators and the
// person whose connection it is read it in the answer.
func (rt *addonAppRuntime) unreachable(uid int, conf addonAppConf, err error) error {
	cause := truncateStr(err.Error(), 300)
	rt.mu.Lock()
	if rt.failLogged != cause || time.Since(rt.failLoggedAt) > time.Minute {
		rt.failLogged, rt.failLoggedAt = cause, time.Now()
		logLine("Addon app instance %d cannot be reached: %s", rt.iid, cause)
	}
	rt.mu.Unlock()
	if isAdminUser(uid) || conf.ConnID > 0 && userOwnsConnection(conf.ConnID, uid) {
		return addonErrf("E_APP_TUNNEL", "The app cannot be reached: %s", cause)
	}
	return addonErrf("E_APP_TUNNEL", "The app cannot be reached. An administrator finds the cause in the log of WRM.")
}

// dial reaches 127.0.0.1:port of the instance's target: through the SSH connection, or on
// this computer with the owner check of a local instance.
func (rt *addonAppRuntime) dial(ctx context.Context, conf addonAppConf, port int) (net.Conn, error) {
	if node := addonLocalAway(conf); node != "" {
		return addonLocalDialAway(ctx, rt.iid, node, port)
	}
	if conf.Local {
		return rt.addonLocalDial(ctx, conf, port)
	}
	connID := conf.ConnID
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for attempt := 0; attempt < 2; attempt++ {
		cl, err := rt.sshClient(connID, attempt > 0)
		if err != nil {
			return nil, err
		}
		conn, err := cl.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn, nil
		}
		if attempt > 0 || ctx.Err() != nil {
			return nil, fmt.Errorf("the app does not answer on %s of its server: %v", addr, err)
		}
	}
	return nil, fmt.Errorf("unreachable")
}

// allow applies the per-instance rate limit (requests per minute; WebSocket frames are
// never counted, only the upgrade request).
func (rt *addonAppRuntime) allow(perMin int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	now := time.Now().Unix() / 60
	if rt.winStart != now {
		rt.winStart, rt.winCount = now, 0
	}
	rt.winCount++
	return rt.winCount <= perMin
}

// addonAppEnsureListener starts the listener of an instance in port mode and returns its port. With
// several nodes the port is opened at all of them.
func addonAppEnsureListener(iid int, conf *addonAppConf) (int, error) {
	was := addonAppRT(iid).listening()
	port, err := addonAppListen(iid, conf, false)
	if err == nil && !was && clusterOn() {
		everyNode(nodeOrder{Do: orderAppListen, IDs: []int{iid, port}})
	}
	return port, err
}

// addonAppListen starts the listener at this node; with only, on the port of conf or not at all.
func addonAppListen(iid int, conf *addonAppConf, only bool) (int, error) {
	v := strings.TrimSpace(getSetting("addon_app_ports"))
	lo, hi, err := parseAddonAppPorts(v)
	if v == "" || err != nil {
		return 0, addonErrf("E_APP_TUNNEL", "Apps need a separate origin: set Settings → Addons → App ports or App domain")
	}
	if own := wrmOwnPort(); own > 0 && own >= int(lo) && own <= int(hi) {
		return 0, addonErrf("E_APP_TUNNEL", "App ports (%s) include WRM's own listener port %d; choose ports without it", v, own)
	}
	rt := addonAppRT(iid)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.stopped {
		return 0, errAddonAppStopped
	}
	if rt.listener != nil {
		return int(rt.port.Load()), nil
	}
	used := map[int]bool{}
	addonApps.Lock()
	for id, o := range addonApps.m {
		if p := int(o.port.Load()); id != iid && p > 0 {
			used[p] = true
		}
	}
	addonApps.Unlock()
	try := []int{}
	if conf.Port >= int(lo) && conf.Port <= int(hi) {
		try = append(try, conf.Port)
	}
	for p := int(lo); p <= int(hi) && !only; p++ {
		if p != conf.Port {
			try = append(try, p)
		}
	}
	if len(try) == 0 {
		return 0, addonErrf("E_APP_TUNNEL", "Port %d is not one of App ports (%s)", conf.Port, v)
	}
	failures := map[int]error{}
	bind := addonAppBindHost()
	for _, p := range try {
		if used[p] {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(p)))
		if err != nil {
			failures[p] = err
			continue
		}
		ln = wrapAccessListener(ln)
		srv := &http.Server{
			Handler: addonAppPortHandler(iid), TLSConfig: appTLS.Clone(),
			ReadHeaderTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 64 << 10,
		}
		rt.listener = srv
		rt.port.Store(int64(p))
		go func() {
			var err error
			if srv.TLSConfig != nil {
				err = srv.ServeTLS(ln, "", "")
			} else {
				err = srv.Serve(ln)
			}
			if err != nil && err != http.ErrServerClosed {
				log.Printf("Addon app instance %d: listener on port %d stopped: %v", iid, p, err)
			}
		}()
		if conf.Port != p {
			conf.Port = p
			if _, err := addonAppChangeConf(iid, func(c *addonAppConf) { c.Port = p }); err != nil {
				logLine("Addon app instance %d: keep its port %d: %v", iid, p, err)
			}
		}
		return p, nil
	}
	// Name the port and the reason: a single port reports that port; a range reports
	// its preferred (or first) port so the instance window can say what failed.
	port := try[0]
	reason := addonAppBindReason(failures[port], port, used[port])
	if lo == hi || only {
		return 0, addonErrf("E_APP_TUNNEL", "Port %d is not available: %s", port, reason)
	}
	return 0, addonErrf("E_APP_TUNNEL", "No free port in App ports (%s): port %d is not available: %s", v, port, reason)
}

// addonAppBindReason turns a listener bind failure into a short explanation shown
// on the instance. It never changes privileges: a low port without CAP_NET_BIND_SERVICE
// fails with a permission error, and WRM keeps running.
func addonAppBindReason(err error, port int, used bool) string {
	if used {
		return "already in use by another app instance"
	}
	if err == nil {
		return "already in use"
	}
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || os.IsPermission(err) {
		if port < 1024 {
			return "WRM does not have permission to use ports below 1024 (CAP_NET_BIND_SERVICE)"
		}
		return "permission denied"
	}
	ls := strings.ToLower(err.Error())
	if errors.Is(err, syscall.EADDRINUSE) || strings.Contains(ls, "address already in use") || strings.Contains(ls, "only one usage of each socket address") {
		return "already in use"
	}
	return truncateStr(err.Error(), 160)
}

// addonAppBindHost is the address an addon app listener binds to. It is loopback by
// default; when WRM itself listens on one specific non-wildcard interface, that interface
// is used, never every interface. Exposing addon apps on another address is an explicit
// administrator decision (LISTEN_ADDR with a specific address).
func addonAppBindHost() string {
	bind := "127.0.0.1"
	if a := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); a != "" {
		if h, _, err := net.SplitHostPort(a); err == nil {
			h = strings.Trim(h, "[]")
			if h != "" && h != "0.0.0.0" && h != "::" && h != "*" {
				bind = h
			}
		}
	}
	return bind
}

// addonAppJanitor closes transports that nobody used for addon_app_idle_minutes. An open
// WebSocket keeps its instance active, so a window with a live view never loses its tunnel.
func addonAppJanitor() {
	for {
		time.Sleep(time.Minute)
		addonAppFollowPorts()
		addonAppsTidy()
	}
}

func addonAppsTidy() {
	idle := time.Duration(settingInt("addon_app_idle_minutes")) * time.Minute
	addonApps.Lock()
	var stale []int
	for id, rt := range addonApps.m {
		if rt.active.Load() == 0 && time.Since(time.Unix(rt.lastUse.Load(), 0)) > idle {
			stale = append(stale, id)
		}
	}
	now := time.Now()
	for k, t := range addonApps.tickets {
		if now.After(t.exp) {
			delete(addonApps.tickets, k)
		}
	}
	addonApps.Unlock()
	for _, id := range stale {
		if clusterOn() && addonAppRT(id).listening() {
			addonAppRT(id).rest()
		} else {
			addonAppStopHere(id, "idle")
		}
	}
}

// ── signed cookie on the app origin ──────────────────

func addonAppCookieValue(uid, iid, sid int, origin string, exp time.Time) string {
	p := fmt.Sprintf("%d.%d.%d.%d.%s", uid, iid, sid, exp.Unix(), base64.RawURLEncoding.EncodeToString([]byte(origin)))
	return p + "." + signValue("addon-app-v1", p)
}

func addonAppParseCookie(v string, iid int) (uid, sid int, origin string, ok bool) {
	i := strings.LastIndex(v, ".")
	if i < 0 || !verifySigned(v[i+1:], "addon-app-v1", v[:i]) {
		return 0, 0, "", false
	}
	f := strings.Split(v[:i], ".")
	if len(f) != 5 {
		return 0, 0, "", false
	}
	u, e1 := strconv.Atoi(f[0])
	id, e2 := strconv.Atoi(f[1])
	s, e3 := strconv.Atoi(f[2])
	exp, e4 := strconv.ParseInt(f[3], 10, 64)
	o, e5 := base64.RawURLEncoding.DecodeString(f[4])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || id != iid || time.Now().Unix() > exp {
		return 0, 0, "", false
	}
	return u, s, string(o), true
}

// addonAppAccess is what one request on the app origin may do; checked against the
// database at most every 15 seconds per (user, instance, session).
type addonAppAccess struct {
	rec      addonRecord
	conf     addonAppConf
	role     string
	username string
	at       time.Time
}

var addonAppAccessCache = struct {
	sync.Mutex
	m map[string]addonAppAccess
}{m: map[string]addonAppAccess{}}

// signInSessionLive reports whether the sign-in session sid of user uid may be used now, for
// requests that carry something bound to it instead of its cookie.
func signInSessionLive(uid, sid int) (lastActive string, ok bool) {
	var restricted, expiresAt, lockedAt string
	var disabled int
	err := db.QueryRow(`SELECT COALESCE(a.restricted,''), a.expires_at, COALESCE(a.last_active_at,''), COALESCE(a.locked_at,''), u.disabled
		FROM auth_sessions a JOIN users u ON u.id=a.user_id WHERE a.id=? AND a.user_id=?`, sid, uid).
		Scan(&restricted, &expiresAt, &lastActive, &lockedAt, &disabled)
	if err != nil || restricted != "" || disabled == 1 || lockdownRefuses(uid) {
		return "", false
	}
	now := time.Now()
	exp, hasExp := parseTS(expiresAt)
	la, hasLA := parseTS(lastActive)
	if hasExp && now.After(exp) || hasLA && now.Sub(la) > time.Duration(settingInt("session_idle_hours"))*time.Hour {
		db.Exec(`DELETE FROM auth_sessions WHERE id=?`, sid)
		return "", false
	}
	if lockedAt != "" && screenLockMode() == "server" {
		return "", false
	}
	return lastActive, true
}

func addonAppCheck(uid, iid, sid int) (addonAppAccess, bool) {
	key := fmt.Sprintf("%d.%d.%d", uid, iid, sid)
	addonAppAccessCache.Lock()
	a, ok := addonAppAccessCache.m[key]
	addonAppAccessCache.Unlock()
	if ok && time.Since(a.at) < 15*time.Second {
		return a, true
	}
	lastActive, ok := signInSessionLive(uid, sid)
	if !ok {
		return a, false
	}
	if la, ok := parseTS(lastActive); !ok || time.Since(la) > time.Minute {
		db.Exec(`UPDATE auth_sessions SET last_active_at=? WHERE id=?`, time.Now().UTC().Format(time.RFC3339), sid)
	}
	if a, ok = addonAppAccessOf(uid, iid); !ok {
		return a, false
	}
	addonAppAccessCache.Lock()
	if len(addonAppAccessCache.m) > 2000 {
		addonAppAccessCache.m = map[string]addonAppAccess{}
	}
	addonAppAccessCache.m[key] = a
	addonAppAccessCache.Unlock()
	return a, true
}

// addonAppAccessOf is what the user may do in the app now, whatever the sign-in session.
func addonAppAccessOf(uid, iid int) (addonAppAccess, bool) {
	var a addonAppAccess
	var addonOwner, owner int
	var addonID string
	if r := userRole(uid); r == "" || r == userRoleAuditor || db.QueryRow(`SELECT addon_owner, addon_id, owner_id FROM addon_instances WHERE id=?`, iid).Scan(&addonOwner, &addonID, &owner) != nil {
		return a, false
	}
	rec, found := addonGetRef(addonRef{Owner: addonOwner, ID: addonID})
	if !found || !rec.Enabled || rec.Personal || rec.App == nil || !addonHasCap(rec, "app.proxy") || (owner != 0 && owner != uid) {
		return a, false
	}
	conf := addonAppLoadConf(iid)
	if !conf.Configured() {
		return a, false
	}
	return addonAppAccess{rec: rec, conf: conf, role: addonAppRole(conf, uid), username: usernameOf(uid), at: time.Now()}, true
}

func addonAppForgetAccess() {
	addonAppAccessCache.Lock()
	addonAppAccessCache.m = map[string]addonAppAccess{}
	addonAppAccessCache.Unlock()
}

// addonAppMayReach is the just-in-time gate of the server behind the app. Every way to the app asks
// it: the window, the reads of panels and the tools of AI clients. r may be nil, then the
// break-glass way (which needs a reason) is closed.
func addonAppMayReach(r *http.Request, uid int, conf addonAppConf) (grantID int, err error) {
	if conf.Local || conf.ConnID <= 0 {
		return 0, nil
	}
	if r == nil {
		return jitAllows(uid, conf.ConnID, "addon_app")
	}
	return jitCheckReq(r, uid, conf.ConnID, "addon_app")
}

// addonAppWindowMayReach is that gate for the window of an app. It has no break-glass way: the
// requests of the app come from its own page, which cannot bring the reason and must not make
// one up.
func addonAppWindowMayReach(r *http.Request, uid int, conf addonAppConf) (int, error) {
	grantID, err := addonAppMayReach(nil, uid, conf)
	switch {
	case err == nil && grantID > 0:
		jitRecordUse(r, uid, grantID, conf.ConnID, "addon_app")
	case jitMayBreakGlass(uid, err):
		err = &jitError{code: http.StatusForbidden, msg: err.Error() + " Break-glass does not open addon apps; open the server itself with it."}
	}
	return grantID, err
}

// addonAppHostRouter sends requests for app-<instance>.<addon_app_domain> to app and everything
// else to WRM.
func addonAppHostRouter(next http.Handler, app func(http.ResponseWriter, *http.Request, int)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if iid, ok := addonAppHostInstance(r); ok {
			app(w, r, iid)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// addonAppFromNetwork answers a request that a browser sent to the origin of an app: the access
// mode holds there as it does for WRM itself. Requests of other nodes went through it there.
func addonAppFromNetwork(w http.ResponseWriter, r *http.Request, iid int) {
	if _, ok := accessControl(w, r); ok {
		addonAppEntry(w, r, iid)
	}
}

// addonAppPortHandler answers on the port of an instance, behind the same gates as the listener
// of WRM.
func addonAppPortHandler(iid int) http.Handler {
	return personalProfileGate(httpsRequiredMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addonAppFromNetwork(w, r, iid)
	})))
}

// addonAppHostInstance is the instance whose origin (app domain) the request is for.
func addonAppHostInstance(r *http.Request) (iid int, ok bool) {
	d := addonAppDomain()
	if d == "" {
		return 0, false
	}
	h := strings.ToLower(hostOnly(r.Host))
	m := addonAppHostPattern.FindStringSubmatch(h)
	if m == nil || h != "app-"+m[1]+"."+d {
		return 0, false
	}
	iid, _ = strconv.Atoi(m[1])
	return iid, true
}

type addonAppCtxKey struct{}

type addonAppReq struct {
	acc    addonAppAccess
	uid    int
	iid    int
	origin string
	key    string
	wsHost string
}

func addonAppDeny(w http.ResponseWriter, origin string, code int, msg string, extra map[string]interface{}) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors "+addonAppAncestors(origin))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	out := map[string]interface{}{"error": msg}
	for k, v := range extra {
		out[k] = v
	}
	h.Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(out)
}

func addonAppAncestors(origin string) string {
	if u, err := url.Parse(origin); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !strings.ContainsAny(origin, " ;,'\"") {
		return u.Scheme + "://" + u.Host
	}
	return "'none'"
}

// addonAppServe answers every request on the origin of instance iid.
func addonAppServe(w http.ResponseWriter, r *http.Request, iid int) {
	if r.URL.Path == "/__wrm/enter" {
		addonAppEnter(w, r, iid)
		return
	}
	ck, err := r.Cookie(addonAppCookieName + strconv.Itoa(iid))
	if err != nil {
		addonAppDeny(w, "", 401, "Open this app from WRM", nil)
		return
	}
	uid, sid, origin, ok := addonAppParseCookie(ck.Value, iid)
	if !ok {
		addonAppDeny(w, "", 401, "Open this app from WRM", nil)
		return
	}
	acc, ok := addonAppCheck(uid, iid, sid)
	if !ok {
		addonAppDeny(w, origin, 401, "Your WRM sign-in or access to this app has ended; open it from WRM again", nil)
		return
	}
	live := liveAccess{UserID: uid, SessionID: sid, app: iid, perm: acc.role}
	if !acc.conf.Local && acc.conf.ConnID > 0 {
		live.ConnID = acc.conf.ConnID
	}
	var jerr error
	if live.GrantID, jerr = addonAppWindowMayReach(r, uid, acc.conf); jerr != nil {
		addonAppDeny(w, origin, jitErrorCode(jerr), jerr.Error(), map[string]interface{}{"jit": true})
		return
	}
	app := acc.rec.App
	rt := addonAppRT(iid)
	rt.lastUse.Store(time.Now().Unix())
	isWS := r.Method == http.MethodGet && websocket.IsWebSocketUpgrade(r)
	if isWS && !app.WebSocket {
		addonAppDeny(w, origin, 403, "This app does not declare WebSocket", nil)
		return
	}
	if !isWS { // any other upgrade would be a raw connection past the role, the step-up and the headers
		r.Header.Del("Upgrade")
	}
	if !rt.allow(acc.conf.RatePerMin) {
		w.Header().Set("Retry-After", "5")
		addonAppDeny(w, origin, 429, "Too many requests for this app instance", nil)
		return
	}
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	// Requests from another origin (a page that forged a form or opened a WebSocket) never
	// reach the app; the browser names the page in Origin.
	if o := r.Header.Get("Origin"); o != "" && (!safe || isWS) && !strings.EqualFold(o, addonAppSelfOrigin(r)) {
		addonAppDeny(w, origin, 403, "Cross-origin request refused", nil)
		return
	}
	// WRM reads the method, not the messages: over a WebSocket only the app can hold a viewer to
	// reading, and it learns the role from the identity headers.
	if isWS && acc.role == "viewer" && !app.Identity {
		addonAppDeny(w, origin, 403, "Your role in this app is viewer (read only), and this app does not learn roles from WRM, so WRM opens no WebSocket for it. Ask an administrator to make you an operator of the app", map[string]interface{}{"role": "viewer"})
		return
	}
	if !safe && acc.role == "viewer" {
		addonAppDeny(w, origin, 403, "Your role in this app is viewer (read only)", map[string]interface{}{"role": "viewer"})
		return
	}
	if acc.conf.StepUpHours > 0 && acc.role != "viewer" && addonAppNeedsStepUp(app, r.URL.Path, safe) && !addonAppStepUpFresh(sid, acc.conf.StepUpHours) {
		rt.mu.Lock()
		rt.stepUpAsk[uid] = time.Now()
		rt.mu.Unlock()
		addonAppDeny(w, origin, 403, "Confirm in WRM (password and 2FA code) to continue", map[string]interface{}{"step_up": true})
		return
	}
	if !isWS {
		if int(rt.inflight.Add(1)) > acc.conf.Concurrent {
			rt.inflight.Add(-1)
			w.Header().Set("Retry-After", "2")
			addonAppDeny(w, origin, 429, "Too many parallel requests for this app instance", nil)
			return
		}
		defer rt.inflight.Add(-1)
	}
	r.Body = http.MaxBytesReader(w, r.Body, addonAppBodyMax)
	rt.active.Add(1)
	defer func() {
		rt.active.Add(-1)
		rt.lastUse.Store(time.Now().Unix())
	}()
	// A WebSocket or a stream outlives this check: it ends with the access (live_access.go).
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer trackLive(liveApps, live, func(string) { cancel() })()
	if isWS {
		if why := live.refusedNow(); why != "" {
			addonAppDeny(w, origin, 401, why, nil)
			return
		}
	}
	proxy := addonAppProxy(rt, acc.conf, app.Port)
	req := &addonAppReq{acc: acc, uid: uid, iid: iid, origin: origin, key: addonAppKey(iid), wsHost: r.Host}
	sw := &addonAppStatusWriter{ResponseWriter: w, code: 200}
	start := time.Now()
	proxy.ServeHTTP(sw, r.WithContext(context.WithValue(ctx, addonAppCtxKey{}, req)))
	if !safe {
		auditLogAs(r, uid, acc.username, "addon.app_request", acc.rec.ID, map[string]interface{}{
			"instance": iid, "method": r.Method, "path": truncateStr(r.URL.Path, 200), "status": sw.code,
			"duration_ms": time.Since(start).Milliseconds(), "role": acc.role})
	}
}

func addonAppSelfOrigin(r *http.Request) string {
	if r.TLS != nil || isHTTPS(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// addonAppNeedsStepUp: p is the decoded path. The app decides itself what a path such as //admin,
// /x/./admin or /Admin means to it, so one that could be read in another way counts as listed.
func addonAppNeedsStepUp(app *addonApp, p string, safe bool) bool {
	if len(app.StepUpPaths) == 0 {
		return !safe
	}
	if strings.ContainsAny(p, "%\\;") || path.Clean("/"+p) != strings.TrimSuffix(p, "/") && p != "/" {
		return true
	}
	p = strings.ToLower(p)
	for _, sp := range app.StepUpPaths {
		sp = strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(sp, "*"), "/"))
		if p == sp || strings.HasPrefix(p, sp+"/") {
			return true
		}
	}
	return false
}

func addonAppStepUpFresh(sid, hours int) bool {
	var at string
	db.QueryRow(`SELECT COALESCE(step_up_at,'') FROM auth_sessions WHERE id=?`, sid).Scan(&at)
	t, ok := parseTS(at)
	return ok && time.Since(t) < time.Duration(hours)*time.Hour
}

// addonAppStatusWriter remembers the status for the audit and keeps Flush and Hijack
// reachable (streaming bodies, WebSocket) through Unwrap.
type addonAppStatusWriter struct {
	http.ResponseWriter
	code int
}

func (s *addonAppStatusWriter) WriteHeader(c int) {
	s.code = c
	s.ResponseWriter.WriteHeader(c)
}

func (s *addonAppStatusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *addonAppStatusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func addonAppProxy(rt *addonAppRuntime, conf addonAppConf, port int) *httputil.ReverseProxy {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	key := fmt.Sprintf("%s port %d", addonAppTargetKey(conf), port)
	if rt.proxy != nil && rt.target == key {
		return rt.proxy
	}
	rt.target = key
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	tr := &http.Transport{
		DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return rt.dial(ctx, conf, port) },
		MaxIdleConnsPerHost: 16, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
		DisableCompression: true,
	}
	rt.proxy = &httputil.ReverseProxy{
		FlushInterval: -1, // stream: chunked, multipart/x-mixed-replace and long polls pass through
		Transport:     tr,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.SetXForwarded()
			req, _ := pr.In.Context().Value(addonAppCtxKey{}).(*addonAppReq)
			addonAppRewriteHeaders(pr.Out.Header, req)
		},
		ModifyResponse: func(resp *http.Response) error {
			req, _ := resp.Request.Context().Value(addonAppCtxKey{}).(*addonAppReq)
			addonAppResponseHeaders(resp.Header, req)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			req, _ := r.Context().Value(addonAppCtxKey{}).(*addonAppReq)
			origin, uid := "", 0
			if req != nil {
				origin, uid = req.origin, req.uid
			}
			addonAppDeny(w, origin, 502, rt.unreachable(uid, conf, err).Error(), map[string]interface{}{"code": "E_APP_TUNNEL"})
		},
	}
	return rt.proxy
}

// addonAppWRMCookie is a cookie of WRM itself (sign-in, shares, guests, app access).
func addonAppWRMCookie(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"__host-", "__secure-"} {
		n = strings.TrimPrefix(n, p)
	}
	return strings.HasPrefix(n, "wrm")
}

var addonAppHeaderSeparators = strings.NewReplacer("_", "-", ".", "-")

// addonAppRewriteHeaders strips what the browser must not decide (identity headers, WRM's
// cookies, other instances' cookies) and adds WRM's identity.
func addonAppRewriteHeaders(h http.Header, req *addonAppReq) {
	for k := range h {
		// Many app servers read X_WRM_Role and X.WRM.Role as X-WRM-Role (CGI, WSGI, PHP).
		n := addonAppHeaderSeparators.Replace(strings.ToLower(k))
		if strings.HasPrefix(n, "x-wrm-") || n != strings.ToLower(k) && strings.HasPrefix(n, "x-forwarded-") {
			delete(h, k)
		}
	}
	if req == nil {
		h.Del("Cookie")
		return
	}
	own := "a" + strconv.Itoa(req.iid) + "_"
	var keep []string
	for _, c := range (&http.Request{Header: http.Header{"Cookie": h.Values("Cookie")}}).Cookies() {
		// Only this instance's prefixed cookies reach the app (stripped to the name the
		// app set). WRM cookies, other instances and bare cookies are dropped.
		if strings.HasPrefix(c.Name, own) {
			keep = append(keep, strings.TrimPrefix(c.Name, own)+"="+c.Value)
		}
	}
	h.Del("Cookie")
	if len(keep) > 0 {
		h.Set("Cookie", strings.Join(keep, "; "))
	}
	if req.acc.rec.App != nil && req.acc.rec.App.Identity {
		h.Del("Authorization")
		if req.key != "" {
			h.Set("Authorization", "Bearer "+req.key)
		}
		h.Set("X-WRM-User", req.acc.username)
		h.Set("X-WRM-User-Id", strconv.Itoa(req.uid))
		h.Set("X-WRM-Role", req.acc.role)
		h.Set("X-WRM-Instance", strconv.Itoa(req.iid))
	}
}

// addonAppResponseHeaders frames the app inside WRM only, keeps its connections on its
// own origin, and keeps its cookies away from WRM and from other instances: every app
// cookie gets the instance prefix a<iid>_ (HttpOnly or not), a cookie that would shadow
// one of WRM's is dropped, and no cookie may name a Domain.
func addonAppResponseHeaders(h http.Header, req *addonAppReq) {
	origin := ""
	if req != nil {
		origin = req.origin
	}
	h.Del("X-Frame-Options")
	self := "'self'"
	if req != nil && req.wsHost != "" && !strings.ContainsAny(req.wsHost, " ;,'\"") {
		self += " ws://" + req.wsHost + " wss://" + req.wsHost
	}
	h.Add("Content-Security-Policy", "connect-src "+self+"; frame-ancestors "+addonAppAncestors(origin))
	sc := h.Values("Set-Cookie")
	if len(sc) == 0 {
		return
	}
	h.Del("Set-Cookie")
	own := "a0_"
	if req != nil {
		own = "a" + strconv.Itoa(req.iid) + "_"
	}
	for _, c := range (&http.Response{Header: http.Header{"Set-Cookie": sc}}).Cookies() {
		if addonAppWRMCookie(c.Name) || addonAppOtherCookie.MatchString(c.Name) {
			continue
		}
		c.Domain = ""
		c.Name = own + c.Name
		if v := c.String(); v != "" {
			h.Add("Set-Cookie", v)
		}
	}
}

// addonAppEnter turns a one-time ticket from WRM into the access cookie of the origin.
func addonAppEnter(w http.ResponseWriter, r *http.Request, iid int) {
	tk := r.URL.Query().Get("t")
	addonApps.Lock()
	t, ok := addonApps.tickets[tk]
	delete(addonApps.tickets, tk)
	addonApps.Unlock()
	if tk == "" || !ok || t.iid != iid || time.Now().After(t.exp) {
		addonAppDeny(w, "", 401, "This link has expired; open the app from WRM again", nil)
		return
	}
	secure := r.TLS != nil || isHTTPS(r)
	// Lax: the app origin is the same site as WRM (another port of its host, or a sub-domain
	// of the same domain), so the cookie reaches the iframe but not requests from other sites.
	same := http.SameSiteLaxMode
	exp := time.Now().Add(addonAppCookieTTL)
	http.SetCookie(w, &http.Cookie{Name: addonAppCookieName + strconv.Itoa(iid), Value: addonAppCookieValue(t.uid, iid, t.sid, t.origin, exp),
		Path: "/", MaxAge: int(addonAppCookieTTL.Seconds()), HttpOnly: true, Secure: secure, SameSite: same})
	// The target comes from the ticket (the manifest's app.path), never from the request.
	next := t.next
	if !addonAppSafePath(next) {
		next = "/"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// ── WRM-side API: /api/addons/{key}/instances/{id}/app[/open|/close|/status|/rotate] ──

func addonAppHandler(w http.ResponseWriter, r *http.Request, userID int, admin, manage bool, rec addonRecord, in addonInstance, rest []string) {
	if !addonHasCap(rec, "app.proxy") || rec.App == nil {
		addonFail(w, addonErrf("E_CAPABILITY", "The addon does not declare the app.proxy capability"), 403)
		return
	}
	if rec.Personal {
		addonFail(w, addonErrf("E_APP_TUNNEL", "Apps run only as organisation addons, installed by an administrator"), 403)
		return
	}
	conf := addonAppLoadConf(in.ID)
	action := ""
	if len(rest) > 0 {
		action = rest[0]
	}
	switch {
	case action == "" && r.Method == http.MethodGet:
		out := map[string]interface{}{"configured": conf.Configured(), "local": conf.Local, "role": addonAppRole(conf, userID), "step_up_hours": conf.StepUpHours,
			"websocket": rec.App.WebSocket, "identity": rec.App.Identity, "port": rec.App.Port, "manage": manage,
			"port_plain_http": addonAppDomain() == "" && appTLS == nil}
		if conf.ConnID > 0 {
			if c, err := loadConnectionRaw(conf.ConnID); err == nil {
				out["conn_name"] = c.Name
			}
		}
		if manage {
			out["conn_id"], out["admins"], out["operators"] = conf.ConnID, conf.Admins, conf.Operators
			out["rate_per_min"], out["concurrent"], out["key_set"] = conf.RatePerMin, conf.Concurrent, addonAppKey(in.ID) != ""
			out["local_allowed"] = addonLocalAllowed(rec, in, admin) || admin && addonLocalAway(conf) != ""
			if conf.Local {
				out["local_port"], out["owner_name"], out["node"] = conf.LocalPort, conf.OwnerName, conf.Node
			}
			if ps, ok := addonPushStateOf(in.ID); ok {
				out["push"] = map[string]interface{}{"at": ps.At.UTC().Format(time.RFC3339), "status": ps.Status, "servers": ps.Count, "more": ps.Count >= addonServersMax}
			}
			if rec.Servers != nil && rec.Servers.Push != "" && conf.ServersOwner > 0 {
				out["servers_owner"] = usernameOf(conf.ServersOwner)
			}
		}
		jsonOK(w, out)
	case action == "" && r.Method == http.MethodPut:
		if !manage {
			jsonError(w, "Only the owner or an administrator configures this instance", 403)
			return
		}
		var body struct {
			addonAppConf
			ResetOwner bool `json:"reset_owner"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil {
			jsonError(w, "Invalid request", 400)
			return
		}
		req := body.addonAppConf
		var c Connection
		target := "ssh"
		if req.Local && admin && addonLocalAway(conf) != "" {
			// The computer with the program checked the offer; here only the rest can change.
			req.ConnID, req.Exe, req.Offer, req.LocalPort, req.Node = 0, conf.Exe, conf.Offer, rec.App.Port, conf.Node
			req.Owner, req.OwnerName = conf.Owner, conf.OwnerName
			if body.ResetOwner {
				req.Owner, req.OwnerName = "", ""
			}
			target = "local"
		} else if req.Local {
			// Never from the request: the program and port come from the checked offer.
			if !addonLocalAllowed(rec, in, admin) {
				addonFail(w, addonErrf("E_APP_TUNNEL", "Only an administrator picks this computer, for a shared instance of an addon installed from a local offer, while addon_app_local allows it"), 403)
				return
			}
			o, ok := addonOfferValid(rec.ID)
			if !ok {
				addonFail(w, addonErrf("E_APP_TUNNEL", "The offer of this addon is missing or refused on this computer"), 409)
				return
			}
			if err := addonLocalPortRefused(rec.App.Port); err != nil {
				addonFail(w, err, 400)
				return
			}
			req.ConnID, req.Exe, req.Offer, req.LocalPort, req.Node = 0, o.Exe, o.ID, rec.App.Port, clusterNodeName()
			req.Owner, req.OwnerName = conf.Owner, conf.OwnerName
			if body.ResetOwner || !conf.Local || conf.Exe != o.Exe {
				req.Owner, req.OwnerName = "", ""
			}
			target = "local"
		} else {
			var err error
			c, err = loadConnectionRaw(req.ConnID)
			if err != nil || !userOwnsConnection(req.ConnID, userID) {
				jsonError(w, "Pick one of your SSH connections", 400)
				return
			}
			if !isSSHProtocol(c) {
				addonFail(w, addonErrf("E_APP_TUNNEL", "The app is reached over SSH: pick an SSH connection"), 400)
				return
			}
			req.Exe, req.Offer, req.LocalPort, req.Owner, req.OwnerName, req.Node = "", "", 0, "", "", ""
		}
		for _, list := range [][]string{req.Admins, req.Operators} {
			if len(list) > 50 {
				jsonError(w, "At most 50 entries per role", 400)
				return
			}
			for _, m := range list {
				if !addonAppMemberPattern.MatchString(m) {
					jsonError(w, fmt.Sprintf("Use role:<name>, team:<name> or user:<name>, not %q", truncateStr(m, 70)), 400)
					return
				}
			}
		}
		if req.StepUpHours < 0 || req.StepUpHours > 24 {
			jsonError(w, "Step-up must be 0-24 hours", 400)
			return
		}
		if req.RatePerMin == 0 {
			req.RatePerMin = addonAppDefaultRate
		}
		if req.Concurrent == 0 {
			req.Concurrent = addonAppDefaultConc
		}
		if req.RatePerMin < 10 || req.RatePerMin > 100000 || req.Concurrent < 1 || req.Concurrent > 1024 {
			jsonError(w, "Limits: 10-100000 requests per minute, 1-1024 parallel requests", 400)
			return
		}
		if req.Admins == nil {
			req.Admins = []string{}
		}
		if req.Operators == nil {
			req.Operators = []string{}
		}
		req.ServersOwner = userID
		if _, err := addonAppChangeConf(in.ID, func(cur *addonAppConf) {
			req.Port, req.PausedJobs, req.Notify = cur.Port, cur.PausedJobs, cur.Notify
			*cur = req
		}); err != nil {
			unchanged(w, "save the configuration of an addon app", err)
			return
		}
		if err := addonAppEnsureKey(in.ID, usernameOf(userID)); err != nil { // the next opening makes it
			logLine("Addon app instance %d: make its key: %v", in.ID, err)
		}
		if addonAppTargetKey(conf) != addonAppTargetKey(req) || conf.Exe != req.Exe || conf.Owner != req.Owner {
			addonAppStop(in.ID, "target changed")
		}
		addonAppForgetAccess()
		det := map[string]interface{}{"instance": in.ID, "target": target,
			"admins": strings.Join(req.Admins, ","), "operators": strings.Join(req.Operators, ","), "step_up_hours": req.StepUpHours}
		if req.Local {
			det["port"] = req.LocalPort
			if body.ResetOwner {
				det["owner_reset"] = true
			}
		} else {
			det["conn"] = c.Name
		}
		auditLogRef(r, userID, usernameOf(userID), "addon.app_configured", rec.ID, det, auditRef{ConnID: c.ID})
		jsonOK(w, map[string]bool{"ok": true})
	case action == "open" && r.Method == http.MethodPost:
		if !conf.Configured() {
			addonFail(w, addonErrf("E_APP_TUNNEL", "An administrator has not picked the server of this instance yet"), 409)
			return
		}
		s, err := lookupSession(r)
		if err != nil {
			notSignedIn(w, err)
			return
		}
		if _, err := addonAppWindowMayReach(r, userID, conf); err != nil {
			jitWriteError(w, err)
			return
		}
		if err := addonAppEnsureKey(in.ID, "wrm"); err != nil {
			databaseDown(w, "the key of an addon app", err)
			return
		}
		rt := addonAppRT(in.ID)
		if conf.Local {
			if !rt.transportUp(conf) {
				addonFail(w, addonErrf("E_APP_TUNNEL", "The program of this instance is no longer installed on this computer, or the local target is off"), 502)
				return
			}
		} else if _, err := rt.sshClient(conf.ConnID, false); err != nil {
			addonFail(w, rt.unreachable(userID, conf, err), 502)
			return
		}
		origin, err := addonAppOrigin(r, in.ID, &conf)
		if err != nil {
			addonFail(w, err, 409)
			return
		}
		tk := addonAppNewTicket(userID)
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		p := rec.App.Path
		if p == "" {
			p = "/"
		}
		addonApps.Lock()
		addonApps.tickets[tk] = addonAppTicket{uid: userID, iid: in.ID, sid: s.ID, origin: scheme + "://" + r.Host, next: p, exp: time.Now().Add(addonAppTicketTTL)}
		addonApps.Unlock()
		role := addonAppRole(conf, userID)
		go addonServersPush(in.ID, true)
		auditLog(r, userID, "addon.app_open", rec.ID, map[string]interface{}{"instance": in.ID, "role": role})
		jsonOK(w, map[string]interface{}{"url": origin + "/__wrm/enter?t=" + tk, "origin": origin, "role": role})
	case action == "http":
		addonAppHTTPHandler(w, r, userID, rec, in)
	case action == "close" && r.Method == http.MethodPost:
		auditLog(r, userID, "addon.app_close", rec.ID, map[string]interface{}{"instance": in.ID})
		jsonOK(w, map[string]bool{"ok": true})
	case action == "status" && r.Method == http.MethodGet:
		rt := addonAppRT(in.ID)
		rt.mu.Lock()
		ask := rt.stepUpAsk[userID]
		delete(rt.stepUpAsk, userID)
		rt.mu.Unlock()
		up := rt.transportUp(conf)
		out := map[string]interface{}{"tunnel": up, "step_up_wanted": !ask.IsZero() && time.Since(ask) < 2*time.Minute}
		if conf.Configured() && rec.App.HealthPath != "" && up {
			out["online"] = addonAppHealth(rt, conf, rec.App, in.ID)
		}
		jsonOK(w, out)
	case action == "rotate" && r.Method == http.MethodPost:
		if !manage {
			jsonError(w, "Only the owner or an administrator rotates the instance key", 403)
			return
		}
		if err := addonAppNewKey(in.ID, usernameOf(userID)); err != nil {
			jsonError(w, "Cannot save", 500)
			return
		}
		auditLog(r, userID, "addon.app_key_rotated", rec.ID, map[string]interface{}{"instance": in.ID})
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}

// addonAppHealth asks the app's healthPath (cached for 10 seconds).
func addonAppHealth(rt *addonAppRuntime, conf addonAppConf, app *addonApp, iid int) bool {
	rt.mu.Lock()
	if time.Since(rt.healthAt) < 10*time.Second {
		h := rt.health
		rt.mu.Unlock()
		return h
	}
	rt.mu.Unlock()
	ok := false
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return rt.dial(ctx, conf, app.Port) }, DisableKeepAlives: true}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort("127.0.0.1", strconv.Itoa(app.Port))+app.HealthPath, nil)
	if err != nil {
		return false
	}
	if k := addonAppKey(iid); k != "" && app.Identity {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	if resp, err := tr.RoundTrip(req); err == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		ok = resp.StatusCode < 400
	}
	rt.mu.Lock()
	rt.health, rt.healthAt = ok, time.Now()
	rt.mu.Unlock()
	return ok
}
