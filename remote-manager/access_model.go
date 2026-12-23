package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ─── ACCESS MODEL (v14.46.0, security plan P5) ───────
//
// A personal installation keeps the main listener on loopback and can open an
// HTTPS-only share listener that serves nothing but share routes. A server
// installation chooses how it is reached: from any address, only addresses in
// access_allow_cidrs (checked before TLS/HTTP), or only through trusted proxies
// (optionally with a verified Cloudflare Access assertion).

const (
	installProfilePersonal = "personal"
	installProfileServer   = "server"

	accessModeAny       = "any"
	accessModeAllowlist = "allowlist"
	accessModeProxy     = "proxy"
)

func validInstallProfile(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == installProfilePersonal || v == installProfileServer {
		return v, true
	}
	return "", false
}

func validAccessMode(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == accessModeAny || v == accessModeAllowlist || v == accessModeProxy {
		return v, true
	}
	return "", false
}

// configuredListenAddr is the address from the environment (LISTEN_ADDR, else PORT).
func configuredListenAddr() string {
	if a := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); a != "" {
		return a
	}
	p := strings.TrimSpace(os.Getenv("PORT"))
	if p == "" {
		p = "8080"
	}
	return "127.0.0.1:" + p
}

// listenAddrIsLoopback reports whether a listen address binds loopback only.
func listenAddrIsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || host == "*" || host == "0.0.0.0" || host == "::" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// storedInstallProfile returns the chosen profile, or "" when none was stored.
func storedInstallProfile() string {
	v, _ := validInstallProfile(getSetting("install_profile"))
	return v
}

// inferredInstallProfile: existing installations are server when LISTEN_ADDR is
// not loopback, otherwise personal.
func inferredInstallProfile() string {
	if listenerIsLoopback() {
		return installProfilePersonal
	}
	return installProfileServer
}

// installProfile returns the effective profile (chosen, or inferred on upgrade).
func installProfile() string {
	if v := storedInstallProfile(); v != "" {
		return v
	}
	return inferredInstallProfile()
}

// accessMode returns the effective server access mode.
func accessMode() string {
	if v, ok := validAccessMode(getSetting("access_mode")); ok {
		return v
	}
	return accessModeAny
}

// effectiveMainListenAddr keeps the main listener on loopback for personal
// installations. A non-loopback LISTEN_ADDR in personal profile is overridden
// (and reported in the log and posture), never opened on the network.
func effectiveMainListenAddr() string {
	addr := configuredListenAddr()
	if installProfile() == installProfilePersonal && !listenAddrIsLoopback(addr) {
		if _, port, err := net.SplitHostPort(addr); err == nil && port != "" {
			return net.JoinHostPort("127.0.0.1", port)
		}
		return "127.0.0.1:8080"
	}
	return addr
}

// ─── address allowlist ───────────────────────────────

func parseAccessAllowlist(v string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\t' }) {
		if !strings.Contains(f, "/") {
			ip := net.ParseIP(f)
			if ip == nil {
				return nil, fmt.Errorf("access_allow_cidrs: %q is not an address or CIDR", f)
			}
			bits := 128
			if ip.To4() != nil {
				ip, bits = ip.To4(), 32
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(f)
		if err != nil {
			return nil, fmt.Errorf("access_allow_cidrs: %q is not an address or CIDR", f)
		}
		out = append(out, n)
	}
	return out, nil
}

func accessAllowlistNets() ([]*net.IPNet, error) {
	v := strings.TrimSpace(getSetting("access_allow_cidrs"))
	if v == "" {
		return nil, nil
	}
	return parseAccessAllowlist(v)
}

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func isLoopbackPeer(addr string) bool {
	ip := net.ParseIP(hostOnly(strings.TrimSpace(addr)))
	return ip != nil && ip.IsLoopback()
}

// accessAllowsRemoteAddr decides whether a connection from addr may stay open in
// allowlist mode. Loopback is always allowed for local recovery; an invalid list
// fails closed for every other address.
func accessAllowsRemoteAddr(addr string) bool {
	if accessMode() != accessModeAllowlist {
		return true
	}
	ip := net.ParseIP(hostOnly(strings.TrimSpace(addr)))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	nets, err := accessAllowlistNets()
	if err != nil {
		return false
	}
	return ipInNets(ip, nets)
}

// accessAllowlistCoversPeer refuses a list that would lock the current
// administrator out after saving it.
func accessAllowlistCoversPeer(list string, remoteAddr string) error {
	nets, err := parseAccessAllowlist(list)
	if err != nil {
		return err
	}
	ip := net.ParseIP(hostOnly(strings.TrimSpace(remoteAddr)))
	if ip == nil {
		return errors.New("cannot determine your current address; keep a loopback entry for recovery")
	}
	if ip.IsLoopback() || ipInNets(ip, nets) {
		return nil
	}
	return fmt.Errorf("this list would lock out your current address (%s); add it or connect from the WRM host (localhost)", ip.String())
}

// allowlistListener closes connections from non-allowed addresses before they
// reach TLS or HTTP. It is installed on the main listener when allowlist mode is
// active and reads the current settings on every Accept.
type allowlistListener struct {
	net.Listener
}

func (l *allowlistListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if !accessAllowsRemoteAddr(c.RemoteAddr().String()) {
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
			_ = c.Close()
			continue
		}
		return c, nil
	}
}

func wrapAccessListener(ln net.Listener) net.Listener {
	// The wrapper checks the current access mode on every Accept, so switching
	// to allowlist at runtime also closes connections before TLS/HTTP.
	return &allowlistListener{Listener: ln}
}

// ─── proxy mode ──────────────────────────────────────

// proxiedTrustReady reports whether WRM_TRUSTED_PROXIES is a usable non-empty
// list. The old trust-any mode (WRM_TRUST_PROXY=1 without a list) is refused.
func proxiedTrustReady() bool {
	return trustedProxyErr == nil && len(trustedProxyNets) > 0 && !trustAnyProxy()
}

func accessHealthPath(p string) bool {
	return p == "/healthz" || p == "/api/health"
}

// accessProxySourceAllowed accepts requests only from listed proxies. Local
// health checks stay reachable from loopback so a misconfigured proxy mode can
// still be diagnosed on the WRM host.
func accessProxySourceAllowed(r *http.Request) bool {
	if accessHealthPath(r.URL.Path) && isLoopbackPeer(r.RemoteAddr) {
		return true
	}
	if !proxiedTrustReady() {
		return false
	}
	return isTrustedProxyAddr(r.RemoteAddr)
}

func normalizeCfAccessTeamDomain(v string) (string, error) {
	s := strings.TrimSpace(v)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(strings.ToLower(s), "https://") {
		s = s[len("https://"):]
	}
	s = strings.TrimRight(s, "/")
	if s == "" || strings.ContainsAny(s, " \t\r\n/?#@") || strings.Contains(s, "://") {
		return "", errors.New("cf_access_team_domain must be a team domain such as team.example.test")
	}
	u, err := url.Parse("https://" + s)
	if err != nil || u.Host != s || u.Hostname() == "" {
		return "", errors.New("cf_access_team_domain must be a team domain such as team.example.test")
	}
	return strings.ToLower(s), nil
}

func cfAccessCertsURL(host string) string {
	return "https://" + host + "/cdn-cgi/access/certs"
}

func cfAccessIssuer(host string) string {
	return "https://" + host
}

// cfAccessSettings reports whether Cloudflare Access verification is on. When
// only one of team domain and audience is set, verification is not enabled and
// the posture page reports the pair as incomplete.
type cfAccessSettings struct {
	enabled    bool
	incomplete bool
	host       string
	audience   string
}

func cfAccessConfiguration() (cfAccessSettings, error) {
	rawTeam := strings.TrimSpace(getSetting("cf_access_team_domain"))
	aud := strings.TrimSpace(getSetting("cf_access_aud"))
	if rawTeam == "" && aud == "" {
		return cfAccessSettings{}, nil
	}
	if rawTeam == "" || aud == "" {
		return cfAccessSettings{incomplete: true}, errors.New("Cloudflare Access verification needs both cf_access_team_domain and cf_access_aud")
	}
	host, err := normalizeCfAccessTeamDomain(rawTeam)
	if err != nil {
		return cfAccessSettings{}, err
	}
	return cfAccessSettings{enabled: true, host: host, audience: aud}, nil
}

// verifyCfAccessJWT validates a Cf-Access-Jwt-Assertion token. Signature
// verification reuses the OIDC JWKS cache and crypto primitives (oidcKeys,
// oidcVerifySig). Error messages never contain the token.
func verifyCfAccessJWT(raw string, cfg cfAccessSettings) (oidcClaims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, errors.New("the assertion is not a signed JWT")
	}
	hdrB, err := b64url(parts[0])
	if err != nil {
		return nil, errors.New("the assertion header is not valid")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if json.Unmarshal(hdrB, &hdr) != nil {
		return nil, errors.New("the assertion header is not valid")
	}
	if hdr.Alg == "" || hdr.Alg == "none" || strings.HasPrefix(hdr.Alg, "HS") {
		return nil, fmt.Errorf("assertions signed with %q are refused", hdr.Alg)
	}
	sig, err := b64url(parts[2])
	if err != nil {
		return nil, errors.New("the assertion signature is not valid")
	}
	signed := []byte(parts[0] + "." + parts[1])
	verifyKeys := func(keys []oidcKey) (bool, error) {
		found := false
		var lastErr error
		for _, k := range keys {
			if hdr.Kid != "" && k.kid != hdr.Kid {
				continue
			}
			if k.alg != "" && k.alg != hdr.Alg {
				continue
			}
			found = true
			if lastErr = oidcVerifySig(hdr.Alg, k.pub, signed, sig); lastErr == nil {
				return true, nil
			}
		}
		return found, lastErr
	}
	jwksURI := cfAccessCertsURL(cfg.host)
	keys, err := oidcKeys(jwksURI, false)
	if err != nil {
		return nil, fmt.Errorf("cannot read the team signing keys: %v", err)
	}
	found, verr := verifyKeys(keys)
	if !found {
		if keys, err = oidcKeys(jwksURI, true); err != nil {
			return nil, fmt.Errorf("cannot read the team signing keys: %v", err)
		}
		found, verr = verifyKeys(keys)
	}
	if !found {
		return nil, errors.New("the assertion is signed with a key the team does not publish")
	}
	if verr != nil {
		return nil, errors.New("the assertion signature does not match the team key")
	}
	payload, err := b64url(parts[1])
	if err != nil {
		return nil, errors.New("the assertion payload is not valid")
	}
	var claims oidcClaims
	if json.Unmarshal(payload, &claims) != nil {
		return nil, errors.New("the assertion payload is not valid")
	}
	if !strings.EqualFold(strings.TrimRight(claims.str("iss"), "/"), cfAccessIssuer(cfg.host)) {
		return nil, errors.New("the assertion issuer does not match the team domain")
	}
	audOK := false
	for _, a := range claims.list("aud") {
		if a == cfg.audience {
			audOK = true
		}
	}
	if !audOK {
		return nil, errors.New("the assertion audience does not match cf_access_aud")
	}
	now := time.Now().Unix()
	const skew = 120
	if exp := claims.num("exp"); exp == 0 || now > exp+skew {
		return nil, errors.New("the assertion has expired")
	}
	if iat := claims.num("iat"); iat > now+skew {
		return nil, errors.New("the assertion was issued in the future")
	}
	if nbf := claims.num("nbf"); nbf > now+skew {
		return nil, errors.New("the assertion is not valid yet")
	}
	return claims, nil
}

// cfAccessLinkedUser maps a verified proxy e-mail to a WRM account only through
// a non-revoked, explicitly verified linked OIDC identity of an enabled
// provider. It never falls back to an unverified users.email row.
func cfAccessLinkedUser(email string) int {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return 0
	}
	rows, err := db.Query(`SELECT DISTINCT i.user_id FROM user_identities i
		JOIN oidc_providers p ON p.id=i.provider_id
		JOIN users u ON u.id=i.user_id
		WHERE i.revoked=0 AND i.email_verified=1 AND p.enabled=1 AND u.disabled=0 AND u.break_glass=0
		AND lower(i.email)=?`, email)
	if err != nil {
		return 0
	}
	defer rows.Close()
	uid := 0
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			if uid != 0 && uid != id {
				return 0 // ambiguous: do not guess between accounts
			}
			uid = id
		}
	}
	if rows.Err() != nil {
		return 0 // the next one could be another account
	}
	return uid
}

// cfAccessShouldSignIn limits automatic sessions to browser document requests,
// so API/MCP clients without a cookie jar do not create a session per request.
func cfAccessShouldSignIn(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	if p == "/" || p == "/share" || strings.HasPrefix(p, "/share/") {
		return true
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}

// cfAccessEmailSession signs a user in when the verified Cloudflare Access
// assertion carries an e-mail that maps to a linked identity. Off by default.
func cfAccessEmailSession(w http.ResponseWriter, r *http.Request, claims oidcClaims) {
	if !settingBool("cf_access_email_login") || claims == nil || !cfAccessShouldSignIn(r) {
		return
	}
	if _, err := lookupSession(r); err == nil {
		return // already signed in
	}
	if v, ok := claims["email_verified"]; ok {
		if b, ok := v.(bool); ok && !b {
			return
		}
	}
	uid := cfAccessLinkedUser(claims.str("email"))
	if uid <= 0 || lockdownRefuses(uid) {
		return
	}
	u, err := loadUser("id=?", uid)
	if err != nil || u.Disabled {
		return
	}
	restricted := restrictionFor(u)
	raw, err := createAuthSessionToken(w, r, uid, restricted, signInProof{}) // Cloudflare Access may not have asked anything
	if err != nil {
		return
	}
	r.AddCookie(&http.Cookie{ // #nosec G124 -- the same Secure (isHTTPS), HttpOnly and SameSite=Lax attributes as setCookie set the response cookie
		Name: sessionCookieFor(r), Value: raw, Path: "/", HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
	db.Exec(`UPDATE users SET last_login_at=?, last_login_ip=? WHERE id=?`, nowRFC(), clientIP(r), uid)
	auditLogAs(r, uid, u.Username, "auth.login", "", map[string]string{"method": "cf_access", "provider": "cloudflare_access", "user_agent": truncateStr(r.UserAgent(), 160)})
}

// personalProfileGate keeps an explicitly chosen personal profile on loopback
// even before the listener is restarted after a profile change. The share
// listener has its own router and is not wrapped by this gate.
func personalProfileGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if storedInstallProfile() == installProfilePersonal && !isLoopbackPeer(r.RemoteAddr) {
			jsonError(w, "This personal installation accepts the main interface only on localhost; use the share listener for share links.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// accessControlMiddleware enforces the access mode for WRM itself; a person the access proxy
// named may be signed in with it.
func accessControlMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := accessControl(w, r)
		if !ok {
			return
		}
		if claims != nil {
			cfAccessEmailSession(w, r, claims)
		}
		next.ServeHTTP(w, r)
	})
}

// accessControl enforces allowlist mode at the HTTP layer (defense in depth for tests and
// non-wrapped handlers) and proxy mode with the optional Cloudflare Access assertion on every
// request. It answers a refused request; claims are those of a verified assertion.
func accessControl(w http.ResponseWriter, r *http.Request) (claims oidcClaims, ok bool) {
	refuse := func(msg string) (oidcClaims, bool) {
		jsonError(w, msg, http.StatusForbidden)
		return nil, false
	}
	const unverified = "Access through the access proxy could not be verified"
	switch accessMode() {
	case accessModeAllowlist:
		if !accessAllowsRemoteAddr(r.RemoteAddr) {
			return refuse("Access from this address is not allowed on this server")
		}
	case accessModeProxy:
		if !accessProxySourceAllowed(r) {
			return refuse("Access is allowed only through the configured access proxy")
		}
		if accessHealthPath(r.URL.Path) && isLoopbackPeer(r.RemoteAddr) {
			return nil, true
		}
		cfg, err := cfAccessConfiguration()
		if err != nil {
			// Both fields are required for verification; posture reports an
			// incomplete pair as a problem, while the trusted proxy source
			// check above still applies (no lockout from saving one field).
			if !cfg.incomplete {
				log.Printf("Cloudflare Access configuration: %v", err)
				return refuse(unverified)
			}
		} else if cfg.enabled {
			raw := strings.TrimSpace(r.Header.Get("Cf-Access-Jwt-Assertion"))
			if raw == "" || len(raw) > 16<<10 {
				return refuse(unverified)
			}
			claims, err := verifyCfAccessJWT(raw, cfg)
			if err != nil {
				log.Printf("Cloudflare Access verification failed: %v", err)
				return refuse(unverified)
			}
			return claims, true
		}
	}
	return nil, true
}

// ─── share listener ──────────────────────────────────

func shareListenAddr() string {
	return strings.TrimSpace(getSetting("share_listen_addr"))
}

func validateListenAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("use host:port, for example 0.0.0.0:8443")
	}
	if strings.ContainsAny(host, " \t\r\n/?#@") {
		return errors.New("the host part is not valid")
	}
	if h := strings.Trim(host, "[]"); h != "" {
		if ip := net.ParseIP(h); ip == nil {
			for _, ch := range h {
				if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-') {
					return errors.New("the host part must be an IP address or a host name")
				}
			}
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("the port must be between 1 and 65535")
	}
	return nil
}

// shareBaseHost picks the host shown in share links. A wildcard listener uses
// the request host, or the machine name when the administrator is on localhost
// (a 127.0.0.1 link would only work on the WRM host itself).
func shareBaseHost(r *http.Request) string {
	h := hostOnly(r.Host)
	if h == "" {
		h = "localhost"
	}
	ip := net.ParseIP(h)
	if h == "localhost" || (ip != nil && ip.IsLoopback()) {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			return strings.TrimSpace(hn)
		}
	}
	return h
}

// shareListenerBaseURL is the HTTPS origin the share dialog shows, or "" when
// the share listener is off.
func shareListenerBaseURL(r *http.Request) string {
	addr := shareListenAddr()
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" {
		h = shareBaseHost(r)
	} else if ip := net.ParseIP(h); ip != nil && ip.IsUnspecified() {
		h = shareBaseHost(r)
	}
	if h == "" {
		h = "localhost"
	}
	return "https://" + net.JoinHostPort(h, port)
}

func accessInfo(r *http.Request) map[string]interface{} {
	addr := shareListenAddr()
	return map[string]interface{}{
		"install_profile":   installProfile(),
		"access_mode":       accessMode(),
		"share_listen_addr": addr,
		"share_listener_on": addr != "",
		"share_base_url":    shareListenerBaseURL(r),
		"main_loopback":     listenAddrIsLoopback(effectiveMainListenAddr()),
		"proxy_ready":       proxiedTrustReady(),
	}
}

func shareListenerPathAllowed(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/share" || strings.HasPrefix(p, "/share/"):
		return true
	case p == "/favicon.ico":
		return true
	case strings.HasPrefix(p, "/static/"):
		return true
	case strings.HasPrefix(p, "/api/share/"):
		return true
	case strings.HasPrefix(p, "/ws/share/"):
		return true
	case shareCookieGatePath(p):
		// Share-context connection routes (files and WebSockets) need a valid
		// per-share access cookie; account sessions grant nothing here.
		return validShareCookieRequest(r)
	}
	return false
}

// shareListenerRouter serves only share routes. Every other path (all other
// APIs, settings, the full UI, MCP, OAuth, .well-known) answers 404 before any
// middleware or handler runs, even with an administrator session cookie.
func shareListenerRouter() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/static/", staticHandler())
	mux.HandleFunc("/favicon.ico", faviconHandler)
	mux.HandleFunc("/share", sharePageHandler)
	mux.HandleFunc("/share/", sharePageHandler)
	mux.HandleFunc("/api/share/access", apiShareAccessHandler)
	mux.HandleFunc("/api/share/", apiShareByTokenHandler)
	mux.HandleFunc("/ws/share/", shareWSHandler)
	// Share workers open these connection routes with a share_id and the
	// per-share access cookie; shareListenerPathAllowed refuses everything else.
	for path, h := range map[string]http.HandlerFunc{
		"/api/remote/list":           listRemoteFilesHandler,
		"/api/remote/list-recursive": listRemoteRecursiveHandler,
		"/api/remote/download":       downloadRemoteFileHandler,
		"/api/remote/preview":        previewRemoteFileHandler,
		"/api/remote/download-dir":   downloadRemoteDirHandler,
		"/api/remote/upload":         uploadRemoteFileHandler,
		"/api/remote/mkdir":          mkdirRemoteHandler,
		"/api/remote/chmod":          chmodRemoteHandler,
		"/api/remote/delete":         deleteRemoteHandler,
		"/api/remote/rename":         renameRemoteHandler,
		"/api/remote/transfer":       transferRemoteHandler,
		"/api/remote/search":         searchRemoteHandler,
		"/ws/ssh":                    sshHandler,
		"/ws/desktop":                desktopWSHandler,
	} {
		mux.HandleFunc(path, h)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	inner := httpsRequiredMiddleware(accessControlMiddleware(clusterRoute(securityMiddleware(authGate(mux)))))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !shareListenerPathAllowed(r) {
			http.NotFound(w, r)
			return
		}
		// The home of the share's owner answers a request that is handed on with all its handlers,
		// and those know the origins of addon apps by their host name.
		if _, app := addonAppHostInstance(r); app && clusterOn() {
			http.NotFound(w, r)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

// ─── security level help ─────────────────────────────────

// accessModeRuleApplies: allowlist/proxy is a requirement for server
// installations; personal installations keep the main interface on loopback
// and use the share listener for sharing.
func accessModeRuleApplies() bool { return installProfile() != installProfilePersonal }

// accessModeConfigured reports whether an allowlist or a trusted proxy list is
// configured, so switching access_mode on a level change cannot lock out remote
// administrators silently.
func accessModeConfigured() bool {
	if nets, err := accessAllowlistNets(); err == nil && len(nets) > 0 {
		return true
	}
	return proxiedTrustReady()
}

func preferredAccessMode() string {
	if nets, err := accessAllowlistNets(); err == nil && len(nets) > 0 {
		return accessModeAllowlist
	}
	if proxiedTrustReady() {
		return accessModeProxy
	}
	return accessModeAny
}
