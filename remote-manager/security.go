package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── SERVER SECRET & SIGNING ─────────────────────────
//
// A random per-installation secret (stored in the database) signs short-lived tokens:
// share password cookies, the two-factor login step and TURN credentials. It is never
// sent to a browser.

var serverSecret []byte

// How often and how long a start tries to read what it cannot go on without.
var (
	startReadTries = 30
	startReadWait  = time.Second
)

// initServerSecret reads the secret, and creates it only when there is none. While it cannot be
// read the stored one must stay: a new one would end every share and sign-in step that is open.
func initServerSecret() {
	stored, err := readInternalSetting(context.Background(), db, "server_secret")
	for try := 1; err != nil; try++ {
		if try >= startReadTries {
			log.Fatalf("cannot read the server secret from the database: %v", err)
		}
		logLine("cannot read the server secret from the database, trying again: %v", err)
		time.Sleep(startReadWait)
		stored, err = readInternalSetting(context.Background(), db, "server_secret")
	}
	if b, err := hex.DecodeString(stored); err == nil && len(b) >= 32 {
		serverSecret = b
		return
	}
	serverSecret = make([]byte, 32)
	if _, err := rand.Read(serverSecret); err != nil {
		log.Fatalf("cannot generate server secret: %v", err)
	}
	if err := setInternal("server_secret", hex.EncodeToString(serverSecret)); err != nil {
		log.Fatalf("cannot store server secret: %v", err)
	}
}

// signValue returns a URL-safe HMAC-SHA256 over the given parts.
func signValue(parts ...string) string {
	mac := hmac.New(sha256.New, serverSecret)
	for _, p := range parts {
		mac.Write([]byte(p))
		mac.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func verifySigned(sig string, parts ...string) bool {
	return hmac.Equal([]byte(sig), []byte(signValue(parts...)))
}

// randomToken returns n random bytes, URL-safe base64 encoded.
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// ─── ENCRYPTION KEY FOR STORED SECRETS ───────────────
//
// Connection passwords, private keys and 2FA secrets are encrypted with AES-256-GCM.
// Key sources, in order: ENCRYPTION_KEY (same derivation as before, so existing
// databases keep working), ENCRYPTION_KEY_FILE, or an automatically generated random key
// stored next to the database (<db>.key, mode 0600). Older versions used a public default
// key when ENCRYPTION_KEY was not set; such secrets are re-encrypted with the new key on
// the first start. With WRM_KEYSTORE the key is wrapped by an external key store instead
// (keystore.go); wrm -rotate-encryption-key replaces it (keyrotation.go).

const legacyDefaultEncryptionKey = "change-this-to-a-secure-32-char!"

var encryptionKeySource string

func legacyDeriveKey(key string) []byte {
	if len(key) < 32 {
		key = key + strings.Repeat("0", 32-len(key))
	}
	return []byte(key)[:32]
}

// weakEnvironmentKey: the key comes from an ENCRYPTION_KEY that can be guessed. It is used as it
// is (no key stretching), a short one is filled up with zeros, and the default of old versions is
// public. Changing how the key is derived would make existing databases unreadable, so WRM only
// warns; wrm -rotate-encryption-key replaces the key with a random one.
func weakEnvironmentKey(k *dataKey) bool {
	v := os.Getenv("ENCRYPTION_KEY")
	return k != nil && k.Kind == keyKindEnvironment && v != "" && (len(v) < 32 || v == legacyDefaultEncryptionKey)
}

const weakKeyFix = "Run wrm -rotate-encryption-key while WRM is stopped: it creates a random key file and re-encrypts the stored secrets. Then remove ENCRYPTION_KEY from the environment"

func keyFromFileContent(b []byte) []byte {
	s := strings.TrimSpace(string(b))
	if k, err := hex.DecodeString(s); err == nil && len(k) == 32 {
		return k
	}
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// initEncryptionKey loads the key (keystore.go) or stops: with a key that is missing, wrong or
// refused by the key store WRM must not start.
func initEncryptionKey() {
	if err := startEncryptionKey(); err != nil {
		log.Fatalf("Refusing to start without the encryption key for stored secrets: %v", err)
	}
	if weakEnvironmentKey(currentDataKey) {
		log.Printf("WARNING: ENCRYPTION_KEY is shorter than 32 characters or publicly known: whoever copies the database can guess it and read every stored secret. %s.", weakKeyFix)
	}
	finishEncryptedFiles()
	migrateStoredSecrets()
	protectBitwardenProfilesAtStartup()
}

func getEncryptionKey() []byte { return encryptionKey }

func encryptWith(key []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "ENC:" + base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plaintext), nil)), nil
}

func decryptWith(key []byte, value string) (string, error) {
	if !strings.HasPrefix(value, "ENC:") {
		return value, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "ENC:"))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(decoded) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	plain, err := gcm.Open(nil, decoded[:gcm.NonceSize()], decoded[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func encryptValue(plaintext string) string {
	if plaintext == "" {
		return ""
	}
	v, err := encryptWith(getEncryptionKey(), plaintext)
	if err != nil {
		log.Printf("encrypt: %v", err)
		return ""
	}
	return v
}

// decryptValue returns "" when a value cannot be decrypted (wrong key), so a broken secret
// is never used as a password.
func decryptValue(value string) string {
	if value == "" {
		return ""
	}
	v, err := decryptWith(getEncryptionKey(), value)
	if err != nil {
		return ""
	}
	return v
}

// migrateStoredSecrets re-encrypts secrets that were stored with the old public default
// key (or in plain text) with the current key.
func migrateStoredSecrets() {
	legacy := legacyDeriveKey(legacyDefaultEncryptionKey)
	current := getEncryptionKey()
	rows, err := db.Query(`SELECT id, COALESCE(password,''), COALESCE(private_key,'') FROM connections`)
	if err != nil {
		return
	}
	type upd struct {
		id       int
		pw, key  string
		changed  bool
		failures int
	}
	var list []upd
	for rows.Next() {
		var u upd
		rows.Scan(&u.id, &u.pw, &u.key)
		list = append(list, u)
	}
	rows.Close()
	fix := func(v string, u *upd) string {
		if v == "" {
			return v
		}
		if _, err := decryptWith(current, v); err == nil && strings.HasPrefix(v, "ENC:") {
			return v
		}
		plain := v
		if strings.HasPrefix(v, "ENC:") {
			p, err := decryptWith(legacy, v)
			if err != nil {
				u.failures++
				return v
			}
			plain = p
		}
		enc, err := encryptWith(current, plain)
		if err != nil {
			u.failures++
			return v
		}
		u.changed = true
		return enc
	}
	migrated, failed := 0, 0
	for i := range list {
		u := &list[i]
		u.pw = fix(u.pw, u)
		u.key = fix(u.key, u)
		failed += u.failures
		if u.changed {
			if _, err := db.Exec(`UPDATE connections SET password=?, private_key=? WHERE id=?`, u.pw, u.key, u.id); err == nil {
				migrated++
			}
		}
	}
	if migrated > 0 {
		log.Printf("Security: re-encrypted the secrets of %d connection(s) with the current encryption key", migrated)
	}
	if failed > 0 {
		log.Printf("WARNING: %d stored secret(s) cannot be decrypted with the current key — was ENCRYPTION_KEY changed? Re-enter those passwords/keys.", failed)
	}
}

// ─── HTTP HARDENING MIDDLEWARE ───────────────────────

// trustProxy makes WRM use X-Forwarded-For / X-Real-IP / X-Forwarded-Proto /
// X-Forwarded-Host from a reverse proxy. WRM_TRUSTED_PROXIES lists the proxies' addresses
// (comma-separated CIDRs or IPs); the headers are then used only on connections from them.
// WRM_TRUST_PROXY=1 without a list is the old mode that trusts the headers from anyone: it
// logs a warning, shows a posture warning, and is refused on Business and Enterprise level.
var (
	trustedProxyNets, trustedProxyErr = parseTrustedProxies(os.Getenv("WRM_TRUSTED_PROXIES"))
	trustProxy                        = os.Getenv("WRM_TRUST_PROXY") == "1" || len(trustedProxyNets) > 0
)

// parseTrustedProxies reads a comma- or space-separated list of CIDRs or single addresses.
func parseTrustedProxies(v string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if !strings.Contains(f, "/") {
			ip := net.ParseIP(f)
			if ip == nil {
				return nil, fmt.Errorf("WRM_TRUSTED_PROXIES: %q is not an address or CIDR", f)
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
			return nil, fmt.Errorf("WRM_TRUSTED_PROXIES: %q is not an address or CIDR", f)
		}
		out = append(out, n)
	}
	return out, nil
}

// trustAnyProxy reports the old WRM_TRUST_PROXY=1 mode without a proxy list.
func trustAnyProxy() bool { return trustProxy && len(trustedProxyNets) == 0 }

func isTrustedProxyAddr(addr string) bool {
	ip := net.ParseIP(hostOnly(strings.TrimSpace(addr)))
	if ip == nil {
		return false
	}
	for _, n := range trustedProxyNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// proxyTrusted reports whether the forwarding headers of r may be believed: r came from a
// listed proxy, or WRM_TRUST_PROXY=1 without a list on Home level.
func proxyTrusted(r *http.Request) bool {
	if !trustProxy {
		return false
	}
	if len(trustedProxyNets) == 0 {
		return levelIndex(securityLevel()) == 0
	}
	return isTrustedProxyAddr(r.RemoteAddr)
}

// logTrustedProxyMode explains the proxy mode at start.
func logTrustedProxyMode() {
	switch {
	case trustedProxyErr != nil:
		log.Printf("WARNING: %v; forwarding headers are not trusted from anyone", trustedProxyErr)
	case len(trustedProxyNets) > 0:
		log.Printf("Reverse proxy: forwarding headers trusted only from WRM_TRUSTED_PROXIES (%d range(s))", len(trustedProxyNets))
	case trustProxy && levelIndex(securityLevel()) > 0:
		log.Printf("WARNING: WRM_TRUST_PROXY=1 without WRM_TRUSTED_PROXIES is refused at the %s security level; forwarding headers are ignored. Set WRM_TRUSTED_PROXIES to the proxy's address", securityLevels[levelIndex(securityLevel())])
	case trustProxy:
		log.Printf("WARNING: WRM_TRUST_PROXY=1 trusts X-Forwarded-For / X-Real-IP / X-Forwarded-Proto from every client. Set WRM_TRUSTED_PROXIES to the reverse proxy's address (for example 127.0.0.1 or 10.0.0.5/32)")
	}
}

func clientIP(r *http.Request) string {
	if !proxyTrusted(r) {
		return hostOnly(r.RemoteAddr)
	}
	if len(trustedProxyNets) == 0 { // old mode: the proxy's own header wins
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
			return hostOnly(ip)
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return hostOnly(strings.TrimSpace(parts[len(parts)-1]))
		}
		return hostOnly(r.RemoteAddr)
	}
	// With a list: walk X-Forwarded-For from the right and take the first address that is
	// not itself a trusted proxy; a client can only prepend to the header, never append.
	// Only a parsed address leaves this function, never header text.
	// Every X-Forwarded-For line counts: some proxies add a new line instead of appending.
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(hostOnly(strings.TrimSpace(hops[i])))
		if ip == nil {
			break
		}
		if !isTrustedProxyAddr(ip.String()) {
			return ip.String()
		}
	}
	if ip := net.ParseIP(hostOnly(strings.TrimSpace(r.Header.Get("X-Real-IP")))); ip != nil {
		return ip.String()
	}
	return hostOnly(r.RemoteAddr)
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (proxyTrusted(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// isPrivateHost reports whether h is a loopback, private (RFC 1918 / ULA) or link-local
// address. They are legitimate on-premise targets, but not on a server that should only
// reach the public internet, where they turn into a route to internal services.
func isPrivateHost(h string) bool {
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// egressPrivateAllowed reports whether the administrator listed h in egress_allow_hosts
// (host names, addresses or CIDR blocks, comma separated).
func egressPrivateAllowed(h string) bool {
	for _, raw := range strings.Split(getSetting("egress_allow_hosts"), ",") {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		if entry == h {
			return true
		}
		if strings.Contains(entry, "/") {
			if _, block, err := net.ParseCIDR(entry); err == nil {
				if ip := net.ParseIP(h); ip != nil && block.Contains(ip) {
					return true
				}
			}
		}
	}
	return false
}

// guardEgressURL refuses URLs that point at a cloud metadata service or a link-local
// address. They are never a legitimate Git, NetBox or AI provider target and are the
// fastest route from server-side request forgery to credentials. With egress_policy set to
// public_only, private and loopback targets are refused as well unless an administrator
// listed them in egress_allow_hosts.
func guardEgressURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return fmt.Errorf("the address must be an http(s) URL without credentials")
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return guardEgressHost(h)
}

func guardEgressHost(h string) error {
	switch h {
	case "metadata.google.internal", "metadata.goog", "instance-data":
		return fmt.Errorf("%s is a cloud metadata endpoint", h)
	}
	if ip := net.ParseIP(strings.SplitN(h, "%", 2)[0]); ip != nil {
		return guardEgressIP(h, ip)
	}
	if getSetting("egress_policy") == "public_only" && isPrivateHost(h) && !egressPrivateAllowed(h) {
		return fmt.Errorf("%s is a private address; list it in egress_allow_hosts or choose the allow_private egress policy", h)
	}
	return nil
}

// guardEgressIP applies the policy to the address that will actually be dialled.
// The original name may be allowlisted for an on-premise service, while an IP or
// CIDR allowlist entry may allow only some of the name's resolved addresses.
func guardEgressIP(host string, ip net.IP) error {
	if ip.To16() == nil {
		return fmt.Errorf("%s did not resolve to a valid IP address", host)
	}
	if isMetadataIP(ip) {
		return fmt.Errorf("%s resolves to a cloud metadata endpoint", host)
	}
	for _, e := range addressForms(ip) {
		if e.IsLinkLocalUnicast() || e.IsLinkLocalMulticast() {
			return fmt.Errorf("%s resolves to a link-local address", host)
		}
	}
	if getSetting("egress_policy") == "public_only" && nonPublicIP(ip) &&
		!egressPrivateAllowed(host) && !egressPrivateAllowed(ip.String()) {
		return fmt.Errorf("%s resolves to a private address; list it in egress_allow_hosts or choose the allow_private egress policy", host)
	}
	return nil
}

// egressDialContext pins each connection to an address checked after DNS resolution.
// A second hostname lookup by net.Dial would reopen a DNS-rebinding window.
func egressDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return dialEgressContext(ctx, network, address, net.DefaultResolver.LookupIPAddr, dialer.DialContext)
}

func dialEgressContext(ctx context.Context, network, address string,
	lookup func(context.Context, string) ([]net.IPAddr, error),
	dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if err := guardEgressHost(host); err != nil {
		return nil, err
	}
	var addresses []net.IPAddr
	if ip := net.ParseIP(strings.SplitN(host, "%", 2)[0]); ip != nil {
		addresses = []net.IPAddr{{IP: ip}}
	} else {
		addresses, err = lookup(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	var lastErr error
	for _, addr := range addresses {
		if err := guardEgressIP(host, addr.IP); err != nil {
			lastErr = err
			continue
		}
		conn, err := dial(ctx, network, net.JoinHostPort(addr.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s did not resolve to an address", host)
	}
	return nil, lastErr
}

func egressHTTPTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// A proxy resolves the destination itself, beyond this dialer's checks.
	// Protected fetches therefore connect directly to the checked destination.
	tr.Proxy = nil
	tr.DialContext = egressDialContext
	return tr
}

func guardEgressRedirect(req *http.Request, via []*http.Request) error {
	if err := guardEgressURL(req.URL.String()); err != nil {
		return err
	}
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if len(via) > 0 && (!strings.EqualFold(req.URL.Scheme, via[0].URL.Scheme) || !strings.EqualFold(req.URL.Host, via[0].URL.Host)) {
		return fmt.Errorf("redirect to another origin is not allowed")
	}
	return nil
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// sameOriginRequest reports whether the Origin (or Referer) of a request, when present,
// points to this server.
func sameOriginRequest(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "null" {
		return false
	}
	return originAllowed(r, origin)
}

// inlineScriptRE finds <script> elements so their inline bodies can be hashed for the CSP.
var inlineScriptRE = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)

var (
	inlineScriptHashesOnce  sync.Once
	inlineScriptHashesValue []string
)

// inlineScriptHashes lists the CSP hashes of the inline <script> blocks of the UI page. The
// page is embedded and static, so one startup pass is enough: a per-request nonce would make
// every response different and defeat the ETag cache.
func inlineScriptHashes() []string {
	inlineScriptHashesOnce.Do(func() {
		data, err := staticFiles.ReadFile("static/index.html")
		if err != nil {
			return
		}
		for _, m := range inlineScriptRE.FindAllSubmatch(data, -1) {
			if len(m) < 3 || len(m[2]) == 0 || bytes.Contains(bytes.ToLower(m[1]), []byte("src=")) {
				continue
			}
			sum := sha256.Sum256(m[2])
			inlineScriptHashesValue = append(inlineScriptHashesValue, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
	})
	return inlineScriptHashesValue
}

func contentSecurityPolicy(r *http.Request) string {
	host := r.Host
	script := append([]string{"'self'"}, inlineScriptHashes()...)
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + strings.Join(script, " "),
		// The UI still uses on* attributes (onclick and friends). script-src-attr keeps
		// them working while script elements themselves need a hash, so an injected
		// <script> or a data: source is refused. Moving the handlers to addEventListener
		// would let this directive go as well.
		"script-src-attr 'unsafe-inline'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob:",
		"font-src 'self' data:",
		"media-src 'self' blob: data:",
		"connect-src 'self' ws://" + host + " wss://" + host + gitRelayBrowserOrigins(r),
		"frame-src 'self'" + addonAppFrameSources(r),
		"worker-src 'self' blob:",
		"object-src 'none'",
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// Import limits. A file of up to maxImportFile bytes (WRM JSON, mRemoteNG XML, SSH config,
// CSV/XLSX inventory) fits into a request body of maxImportBody bytes even after JSON
// escaping or base64 encoding (4/3). The browser checks maxImportFile before sending.
const (
	maxImportFile = 20 << 20
	maxImportBody = 32 << 20
)

// isImportPath reports whether a request path is an import endpoint with the larger body limit.
func isImportPath(path string) bool {
	return path == "/api/config/import" || strings.HasPrefix(path, "/api/config/import/") ||
		path == "/api/inventory" || strings.HasPrefix(path, "/api/inventory/")
}

// bodyLimitFor is the largest body middleware lets through to path. A handler that accepts
// more than the default 1 MB needs a case here: its own limit never gets to apply otherwise.
func bodyLimitFor(path string) int64 {
	switch {
	case path == "/api/addons/install", path == "/api/addons/dev/lint":
		return addonMaxArchive + (64 << 10)
	case strings.HasPrefix(path, "/api/addons/") && strings.HasSuffix(path, "/import"):
		return 2 * addonStoreMaxKB << 10 // the values of one instance
	case strings.HasPrefix(path, "/api/storages/") && strings.HasSuffix(path, "/object"):
		return -1 // limited by the storage's own maximum object size
	case strings.HasPrefix(path, "/api/storages/") && strings.HasSuffix(path, "/text"):
		return storageTextBody(storageEditBytes())
	case path == "/api/bookmarks/import-winscp":
		return winscpMaxFile
	case path == "/api/git/runs":
		return 8 << 20 // typed files of new installations, up to 1 MB each
	case path == "/api/git/medium/setup":
		return 3*mediumArchiveLimit + (1 << 20)
	case strings.HasPrefix(path, "/api/git/medium/"):
		return mediumArchiveLimit + (1 << 20)
	case path == "/api/remote/upload":
		return -1 // streamed; limited per file by the max_upload_mb policy
	case path == "/api/git/bundles":
		return gitMaxBundle
	case strings.HasPrefix(path, "/api/hooks/"):
		return gitHookMaxBody
	case path == "/api/git/catalog" || path == "/api/git/catalog/import":
		return maxImportBody
	case isImportPath(path):
		return maxImportBody
	case strings.HasPrefix(path, "/api/sessions"):
		return 2 << 20
	}
	return 1 << 20
}

// publicAPIPaths are the /api and /ws routes that do not rely on a session cookie: sign-in
// and its helpers, token-based shares, hook secrets, and the SCIM, OAuth and MCP endpoints
// that present a bearer token. Everything else under /api/ and /ws/ needs a signed-in
// session, so a handler that forgets requireAuth is refused instead of exposed. An entry that
// ends in / covers what is below it, any other one only itself: a path joins the list
// together with its handler.
var publicAPIPaths = []string{
	"/api/health",
	"/api/version",
	backupReportPath, // restore test reports: authenticated by their own token (backup_api.go)
	"/api/auth/config",
	"/api/auth/register",
	"/api/auth/login",
	"/api/auth/logout",
	"/api/auth/mfa",
	"/api/auth/passkey/begin",
	"/api/auth/passkey/finish",
	"/api/auth/oidc/start",
	"/api/auth/oidc/callback",
	"/api/auth/oidc/result",
	"/api/auth/verify-email",
	"/api/auth/forgot",
	"/api/auth/reset",
	"/api/auth/activate",
	"/api/share/",
	"/api/hooks/",
	addonPanelPath, // files of an open addon panel: authorized by the token in their path (addons_panel.go)
	"/api/mcp/",
	"/ws/share/",
	"/scim/v2/",
	"/mcp",
	"/oauth/",
	"/.well-known/",
}

func isPublicAPIPath(p string) bool {
	for _, x := range publicAPIPaths {
		if p == x || strings.HasSuffix(x, "/") && strings.HasPrefix(p, x) {
			return true
		}
	}
	return false
}

// shareCookieGatePath is deliberately an exact list. These handlers perform their own
// per-connection share-role authorization; no other protected API may use a share cookie
// as a replacement for an account session.
func shareCookieGatePath(p string) bool {
	switch p {
	case "/api/remote/list", "/api/remote/list-recursive", "/api/remote/download", "/api/remote/preview",
		"/api/remote/download-dir", "/api/remote/upload", "/api/remote/mkdir", "/api/remote/chmod",
		"/api/remote/delete", "/api/remote/rename", "/api/remote/transfer", "/api/remote/search",
		"/ws/ssh", "/ws/desktop":
		return true
	default:
		return false
	}
}

func validShareCookieRequest(r *http.Request) bool {
	id, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("share_id")))
	if err != nil || id <= 0 {
		return false
	}
	if _, err := r.Cookie(shareAccessCookieName(id)); err != nil {
		return false
	}
	share, err := getShareByID(id)
	return err == nil && validShareAccessCookie(r, share)
}

// authGate is the deny-by-default authorization layer. A request to /api or /ws without a
// valid session is refused before any handler runs, unless its path is listed above or is
// an exact connection route with a valid per-share cookie for its share_id. A session with a
// locked screen reaches only screenLockAllowedPaths, on the public paths too: a share or an MCP
// page knows the signed-in user. A security auditor only reads (auditor.go).
func authGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/ws/") {
			s, err := lookupSession(r)
			if errors.Is(err, errSessionUnknown) && !accessHealthPath(p) {
				// 401 would show the sign-in form in every browser because of a short outage
				jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
				return
			}
			if err != nil && !isPublicAPIPath(p) && !(shareCookieGatePath(p) && validShareCookieRequest(r)) {
				jsonError(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			if err == nil && screenLockRefuses(s, r) {
				writeScreenLocked(w)
				return
			}
			if err == nil && auditorRefuses(s, r) {
				writeAuditorRefused(w)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "microphone=(self), camera=(), geolocation=(), payment=(), usb=(), interest-cohort=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy(r))
		if isHTTPS(r) {
			// HSTS covers every port of the host name, so a self-signed web interface opened
			// through a WRM tunnel on the same name cannot be accepted in the browser (#190).
			// Off sends max-age=0, which makes browsers forget an earlier HSTS entry.
			if settingBool("hsts") {
				h.Set("Strict-Transport-Security", "max-age=15552000")
			} else {
				h.Set("Strict-Transport-Security", "max-age=0")
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			// CSRF protection: state-changing API calls must carry the custom header that
			// only same-origin JavaScript can set, and must not come from another site.
			// Incoming webhooks and restore test reports have no session: their secret authenticates them.
			if !safeMethod(r.Method) && !strings.HasPrefix(r.URL.Path, "/api/hooks/") && r.URL.Path != backupReportPath && (r.Header.Get("X-WRM-Request") != "1" || !sameOriginRequest(r)) {
				jsonError(w, "Request blocked by CSRF protection — reload the page and try again", 403)
				return
			}
			if limit := bodyLimitFor(r.URL.Path); limit > 0 && r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// staticHandler serves the embedded UI assets without directory listings.
func staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/" || r.URL.Path == "/static/index.html" {
			// Up to v9 the app was also reachable at /static/: keep bookmarks working.
			target := "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if _, err := fs.Stat(staticFiles, name); err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/static/vendor/") {
			w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		serveEmbedded(w, r, name)
	})
}

// ─── SELF-SIGNED TLS (HTTPS_SELF_SIGNED=1) ───────────
//
// Browsers only allow the microphone on HTTPS pages (or localhost). For a quick LAN setup
// without a certificate WRM can create a self-signed one; browsers show a warning once.

func ensureSelfSignedCert() (string, string, error) {
	dir := filepath.Dir(resolveDBPath())
	certFile := filepath.Join(dir, "wrm-selfsigned.crt")
	keyFile := filepath.Join(dir, "wrm-selfsigned.key")
	if _, err := os.Stat(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			return certFile, keyFile, nil
		}
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	hostname, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Web Remote Manager (" + hostname + ")", Organization: []string{"Web Remote Manager PRO"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(3, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	if hostname != "" {
		tpl.DNSNames = append(tpl.DNSNames, hostname)
	}
	if extra := os.Getenv("HTTPS_SELF_SIGNED_HOSTS"); extra != "" {
		for _, h := range strings.Split(extra, ",") {
			if h = strings.TrimSpace(h); h == "" {
				continue
			} else if ip := net.ParseIP(h); ip != nil {
				tpl.IPAddresses = append(tpl.IPAddresses, ip)
			} else {
				tpl.DNSNames = append(tpl.DNSNames, h)
			}
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
				tpl.IPAddresses = append(tpl.IPAddresses, ipn.IP)
			}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(der)
	log.Printf("Created self-signed certificate %s (SHA-256 %s)", certFile, strings.ToUpper(hex.EncodeToString(sum[:])))
	return certFile, keyFile, nil
}

// ─── INPUT VALIDATION ────────────────────────────────

func validUsername(u string) error {
	if len(u) < 2 || len(u) > 64 {
		return fmt.Errorf("username must be 2–64 characters")
	}
	for i, ch := range u {
		ok := ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || (i > 0 && strings.ContainsRune("._@-", ch))
		if !ok {
			return fmt.Errorf("username may contain letters, digits and . _ @ - (not at the start)")
		}
	}
	return nil
}

func validatePassword(pw string) error {
	min := settingInt("password_min_length")
	if len([]rune(pw)) < min {
		return fmt.Errorf("password must be at least %d characters", min)
	}
	if len(pw) > 72 {
		return fmt.Errorf("password must be at most 72 bytes")
	}
	return nil
}

// formatMB formats a byte count as megabytes for error messages ("12.4 MB").
func formatMB(n int64) string {
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
}

// importTooLarge answers 413 with the size and the limit.
func importTooLarge(w http.ResponseWriter, size int64) {
	msg := "The file is too large"
	if size > 0 {
		msg += " (" + formatMB(size) + ")"
	}
	jsonError(w, msg+": the import limit is "+formatMB(maxImportFile), http.StatusRequestEntityTooLarge)
}

// decodeImportJSON decodes an import request body. When the body is larger than the
// middleware limit it answers 413 with the size and the limit instead of "Bad JSON".
func decodeImportJSON(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	if r.ContentLength > maxImportBody {
		importTooLarge(w, r.ContentLength)
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			importTooLarge(w, r.ContentLength)
			return false
		}
		jsonError(w, "Bad JSON", 400)
		return false
	}
	return true
}
