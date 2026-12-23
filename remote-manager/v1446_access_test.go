package main

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// keepAccessSettings restores the access model settings (and removes rows that
// did not exist) after a test.
func keepAccessSettings(t *testing.T) {
	t.Helper()
	keys := []string{"install_profile", "share_listen_addr", "access_mode", "access_allow_cidrs", "cf_access_team_domain", "cf_access_aud", "cf_access_email_login"}
	vals := map[string]string{}
	had := map[string]bool{}
	for _, k := range keys {
		vals[k] = getSetting(k)
		settingsStore.RLock()
		_, had[k] = settingsStore.values[k]
		settingsStore.RUnlock()
	}
	t.Cleanup(func() {
		for _, k := range keys {
			if had[k] {
				setSetting(k, vals[k])
				continue
			}
			settingsStore.Lock()
			delete(settingsStore.values, k)
			settingsStore.Unlock()
			db.Exec(`DELETE FROM app_settings WHERE key=?`, k)
		}
		db.Exec(`DELETE FROM security_deviations WHERE key='access_mode'`)
	})
}

func TestV1446InstallProfileInferenceAndAddrValidation(t *testing.T) {
	keepAccessSettings(t)
	settingsStore.Lock()
	delete(settingsStore.values, "install_profile")
	settingsStore.Unlock()
	db.Exec(`DELETE FROM app_settings WHERE key='install_profile'`)

	t.Setenv("LISTEN_ADDR", "127.0.0.1:8780")
	if inferredInstallProfile() != installProfilePersonal || installProfile() != installProfilePersonal {
		t.Fatalf("loopback listener must infer personal: %s", installProfile())
	}
	if effectiveMainListenAddr() != "127.0.0.1:8780" {
		t.Fatalf("personal loopback listen addr: %s", effectiveMainListenAddr())
	}
	t.Setenv("LISTEN_ADDR", "0.0.0.0:8780")
	if inferredInstallProfile() != installProfileServer || installProfile() != installProfileServer {
		t.Fatalf("non-loopback listener must infer server: %s", installProfile())
	}
	if effectiveMainListenAddr() != "0.0.0.0:8780" {
		t.Fatalf("inferred server listen addr: %s", effectiveMainListenAddr())
	}
	// Personal profile enforces loopback on the main listener (same port).
	if _, err := setSetting("install_profile", "personal"); err != nil {
		t.Fatal(err)
	}
	if got := effectiveMainListenAddr(); got != "127.0.0.1:8780" {
		t.Fatalf("personal profile must force loopback, got %s", got)
	}
	t.Setenv("LISTEN_ADDR", "")
	if _, err := setSetting("install_profile", "server"); err != nil {
		t.Fatal(err)
	}
	if got := effectiveMainListenAddr(); got != "127.0.0.1:8080" {
		t.Fatalf("server profile default listen addr: %s", got)
	}
	if accessMode() != accessModeAny || getSetting("share_listen_addr") != "" || getSetting("access_allow_cidrs") != "" {
		t.Fatalf("unsafe defaults: mode=%s share=%q list=%q", accessMode(), getSetting("share_listen_addr"), getSetting("access_allow_cidrs"))
	}

	for _, bad := range []string{"bad", "0.0.0.0:0", "0.0.0.0:70000", "host name:8443", "http://x:8443"} {
		if _, err := setSetting("share_listen_addr", bad); err == nil {
			t.Errorf("invalid share listener address accepted: %q", bad)
		}
	}
	for _, good := range []string{"0.0.0.0:8443", "127.0.0.1:8443", "[::]:8443", "share.example.test:9443"} {
		if _, err := setSetting("share_listen_addr", good); err != nil {
			t.Errorf("valid share listener address refused: %q (%v)", good, err)
		}
	}
	for _, bad := range []string{"nope", "192.0.2.0/33", "192.0.2.1, bad"} {
		if _, err := setSetting("access_allow_cidrs", bad); err == nil {
			t.Errorf("invalid allowlist accepted: %q", bad)
		}
	}
	if _, err := setSetting("cf_access_team_domain", "https://team.example.test/path"); err == nil {
		t.Error("team domain with a path accepted")
	}
	if _, err := setSetting("cf_access_team_domain", "TEAM.example.test"); err != nil {
		t.Errorf("team domain refused: %v", err)
	}
	if host, err := normalizeCfAccessTeamDomain(getSetting("cf_access_team_domain")); err != nil || host != "team.example.test" {
		t.Fatalf("team host: %q %v", host, err)
	}
}

func TestV1446AccessAllowlistAndListenerWrapper(t *testing.T) {
	keepAccessSettings(t)
	if _, err := setSetting("access_allow_cidrs", "192.0.2.0/24, 198.51.100.7"); err != nil {
		t.Fatal(err)
	}
	if _, err := setSetting("access_mode", "allowlist"); err != nil {
		t.Fatal(err)
	}
	if !accessAllowsRemoteAddr("192.0.2.10:5555") || !accessAllowsRemoteAddr("198.51.100.7:1234") {
		t.Fatal("allowlisted address refused")
	}
	if accessAllowsRemoteAddr("203.0.113.9:5555") || accessAllowsRemoteAddr("not-an-address") {
		t.Fatal("address outside the allowlist accepted")
	}
	if !accessAllowsRemoteAddr("127.0.0.1:1") || !accessAllowsRemoteAddr("[::1]:1") {
		t.Fatal("loopback must always be allowed for recovery")
	}
	if err := accessAllowlistCoversPeer("192.0.2.0/24", "192.0.2.5:4444"); err != nil {
		t.Fatalf("covered peer refused: %v", err)
	}
	if err := accessAllowlistCoversPeer("192.0.2.0/24", "203.0.113.5:4444"); err == nil || !strings.Contains(err.Error(), "lock out") {
		t.Fatalf("list locking out the admin accepted: %v", err)
	}
	if err := accessAllowlistCoversPeer("", "127.0.0.1:4444"); err != nil {
		t.Fatalf("loopback recovery peer refused: %v", err)
	}

	// The Accept wrapper closes a denied connection before any TLS/HTTP work and
	// hands the allowed connection to the HTTP server.
	denied := &closingConn{remote: testAddr("203.0.113.9:1111")}
	allowed := &closingConn{remote: testAddr("192.0.2.20:2222")}
	ln := &allowlistListener{Listener: &scriptListener{conns: []net.Conn{denied, allowed}}}
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if !denied.closed {
		t.Fatal("connection outside the allowlist was not closed in Accept")
	}
	if c != allowed || allowed.closed {
		t.Fatal("allowed connection was not passed through")
	}
	if _, err := ln.Accept(); err == nil {
		t.Fatal("expected the scripted listener to finish")
	}
}

type testAddr string

func (a testAddr) Network() string { return "tcp" }
func (a testAddr) String() string  { return string(a) }

type closingConn struct {
	net.Conn
	remote testAddr
	closed bool
}

func (c *closingConn) RemoteAddr() net.Addr { return c.remote }
func (c *closingConn) Close() error {
	c.closed = true
	return nil
}

type scriptListener struct {
	conns []net.Conn
	i     int
}

func (l *scriptListener) Accept() (net.Conn, error) {
	if l.i >= len(l.conns) {
		return nil, io.EOF
	}
	c := l.conns[l.i]
	l.i++
	return c, nil
}
func (l *scriptListener) Close() error   { return nil }
func (l *scriptListener) Addr() net.Addr { return testAddr("127.0.0.1:0") }

func TestV1446AllowlistHTTPGate(t *testing.T) {
	keepAccessSettings(t)
	setSetting("access_allow_cidrs", "192.0.2.0/24")
	setSetting("access_mode", "allowlist")
	h := newRouter()
	do := func(remote string) int {
		req := httptest.NewRequest("GET", "https://wrm.example.test/api/version", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := do("203.0.113.9:5555"); code != http.StatusForbidden {
		t.Fatalf("non-allowlisted address: %d", code)
	}
	if code := do("192.0.2.10:5555"); code != http.StatusOK {
		t.Fatalf("allowlisted address: %d", code)
	}
	if code := do("127.0.0.1:5555"); code != http.StatusOK {
		t.Fatalf("loopback recovery address: %d", code)
	}
}

func TestV1446SettingsAPIAllowlistSafetyAndProxyMode(t *testing.T) {
	keepAccessSettings(t)
	withTrustedProxies(t, "198.51.100.10", false)
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	admin := newTestUser(t, srv, "access-admin", true)
	// A signed-in session that has not stepped up recently must confirm again.
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)

	remoteReq := func(method, path string, body interface{}) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://wrm.example.test"+path, bytes.NewReader(b))
		req.RemoteAddr = "203.0.113.50:5555"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-WRM-Request", "1")
		req.Header.Set("Origin", "https://wrm.example.test")
		req.AddCookie(admin.cookie)
		rec := httptest.NewRecorder()
		newRouter().ServeHTTP(rec, req)
		return rec
	}
	// Changing the allowlist requires step-up even when the policy is off.
	rec := remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_allow_cidrs": "192.0.2.0/24"})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"step_up":true`) {
		t.Fatalf("allowlist change without step-up: %d %s", rec.Code, rec.Body.String())
	}
	if getSetting("access_allow_cidrs") != "" {
		t.Fatal("setting changed without step-up")
	}
	// Fresh confirmation now, but the list would lock this administrator out.
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), admin.userID)
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_allow_cidrs": "192.0.2.0/24"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "lock out") {
		t.Fatalf("lockout list accepted: %d %s", rec.Code, rec.Body.String())
	}
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_allow_cidrs": "192.0.2.0/24, 203.0.113.50"})
	if rec.Code != http.StatusOK || getSetting("access_allow_cidrs") != "192.0.2.0/24, 203.0.113.50" {
		t.Fatalf("valid allowlist refused: %d %s", rec.Code, rec.Body.String())
	}
	// Proxy mode is refused while no trusted proxy list is configured.
	withTrustedProxies(t, "", false)
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_mode": "proxy"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "WRM_TRUSTED_PROXIES") {
		t.Fatalf("proxy mode without trusted proxies: %d %s", rec.Code, rec.Body.String())
	}
	withTrustedProxies(t, "198.51.100.10", false)
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_mode": "proxy"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "WRM_TRUSTED_PROXIES") {
		t.Fatalf("proxy mode from an address outside WRM_TRUSTED_PROXIES: %d %s", rec.Code, rec.Body.String())
	}
	withTrustedProxies(t, "203.0.113.50", false)
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"access_mode": "proxy"})
	if rec.Code != http.StatusOK || accessMode() != accessModeProxy {
		t.Fatalf("proxy mode with trusted proxies: %d %s", rec.Code, rec.Body.String())
	}
	// A half-filled Cloudflare Access pair is reported by the posture page but
	// does not turn verification on (and cannot lock the administrator out).
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"cf_access_team_domain": "team.example.test"})
	if rec.Code != http.StatusOK || getSetting("cf_access_team_domain") != "team.example.test" || getSetting("cf_access_aud") != "" {
		t.Fatalf("saving one Cloudflare Access field: %d %s (%q/%q)", rec.Code, rec.Body.String(), getSetting("cf_access_team_domain"), getSetting("cf_access_aud"))
	}
	rec = remoteReq("PUT", "/api/admin/settings", map[string]interface{}{"cf_access_team_domain": ""})
	if rec.Code != http.StatusOK || getSetting("cf_access_team_domain") != "" || getSetting("cf_access_aud") != "" {
		t.Fatalf("clearing the Cloudflare Access pair: %d %s", rec.Code, rec.Body.String())
	}
	// Audit entries use neutral keys and never contain a token/password field.
	var details string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='admin.settings' AND details LIKE '%access_mode%' ORDER BY id DESC LIMIT 1`).Scan(&details)
	if !strings.Contains(details, "access_mode") {
		t.Fatalf("settings change not audited: %q", details)
	}
}

// ─── fake Cloudflare Access team (JWKS over HTTPS) ──

type fakeCfTeam struct {
	srv *httptest.Server
	rsa *rsa.PrivateKey
	ec  *ecdsa.PrivateKey
	kid string
}

func newFakeCfTeam(t *testing.T) *fakeCfTeam {
	t.Helper()
	f := &fakeCfTeam{kid: "cf-1"}
	f.rsa, _ = rsa.GenerateKey(rand.Reader, 2048)
	f.ec, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	mux := http.NewServeMux()
	mux.HandleFunc("/cdn-cgi/access/certs", func(w http.ResponseWriter, r *http.Request) {
		b64 := func(x []byte) string { return base64.RawURLEncoding.EncodeToString(x) }
		pad := func(x *big.Int) []byte {
			out := make([]byte, 32)
			xb := x.Bytes()
			copy(out[32-len(xb):], xb)
			return out
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"keys": []map[string]string{
			{"kty": "RSA", "kid": f.kid, "use": "sig", "alg": "RS256", "n": b64(f.rsa.N.Bytes()), "e": b64(big.NewInt(int64(f.rsa.E)).Bytes())},
			{"kty": "EC", "kid": "cf-ec", "use": "sig", "alg": "ES256", "crv": "P-256", "x": b64(pad(f.ec.X)), "y": b64(pad(f.ec.Y))},
		}})
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCfTeam) host() string { return strings.TrimPrefix(f.srv.URL, "https://") }

func (f *fakeCfTeam) use(t *testing.T) {
	t.Helper()
	old := oidcHTTP
	oidcHTTP = f.srv.Client()
	oidcHTTP.Timeout = 10 * time.Second
	clear := func() {
		oidcCache.Lock()
		oidcCache.disc = map[string]oidcCachedDisc{}
		oidcCache.keys = map[string]oidcCachedKeys{}
		oidcCache.lastPull = map[string]time.Time{}
		oidcCache.Unlock()
	}
	clear()
	t.Cleanup(func() {
		oidcHTTP = old
		clear()
	})
}

func (f *fakeCfTeam) sign(claims map[string]interface{}, alg string) string {
	kid := f.kid
	if alg == "ES256" {
		kid = "cf-ec"
	}
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	p, _ := json.Marshal(claims)
	signed := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	sum := sha256.Sum256([]byte(signed))
	var sig []byte
	if alg == "ES256" {
		r, s, _ := ecdsa.Sign(rand.Reader, f.ec, sum[:])
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	} else {
		sig, _ = rsa.SignPKCS1v15(rand.Reader, f.rsa, crypto.SHA256, sum[:])
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestV1446ProxyModeAndCfAccessJWT(t *testing.T) {
	keepAccessSettings(t)
	cf := newFakeCfTeam(t)
	cf.use(t)
	withTrustedProxies(t, "192.0.2.0/24", false)
	setSetting("access_mode", "proxy")
	setSetting("cf_access_team_domain", cf.host())
	setSetting("cf_access_aud", "wrm-demo-aud")
	h := newRouter()
	do := func(remote, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "https://wrm.example.test"+path, nil)
		req.RemoteAddr = remote
		if token != "" {
			req.Header.Set("Cf-Access-Jwt-Assertion", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	claims := func() map[string]interface{} {
		return map[string]interface{}{
			"iss": "https://" + cf.host(), "aud": []string{"wrm-demo-aud"},
			"sub": "cf-user-1", "email": "alice@example.test",
			"iat": time.Now().Unix(), "nbf": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix(),
		}
	}
	for _, alg := range []string{"RS256", "ES256"} {
		tok := cf.sign(claims(), alg)
		rec := do("192.0.2.10:5555", "/api/version", tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s valid assertion refused: %d %s", alg, rec.Code, rec.Body.String())
		}
	}
	if rec := do("192.0.2.10:5555", "/api/version", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("missing assertion accepted: %d", rec.Code)
	}
	// Bad audience, issuer, expiry, nbf and signature are refused and the token
	// is never echoed in the response.
	cases := map[string]map[string]interface{}{
		"aud": func() map[string]interface{} { c := claims(); c["aud"] = "other-aud"; return c }(),
		"iss": func() map[string]interface{} { c := claims(); c["iss"] = "https://other.example.test"; return c }(),
		"exp": func() map[string]interface{} {
			c := claims()
			c["exp"] = time.Now().Add(-time.Hour).Unix()
			return c
		}(),
		"nbf": func() map[string]interface{} {
			c := claims()
			c["nbf"] = time.Now().Add(time.Hour).Unix()
			return c
		}(),
	}
	for name, c := range cases {
		tok := cf.sign(c, "RS256")
		rec := do("192.0.2.10:5555", "/api/version", tok)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("invalid %s accepted: %d %s", name, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), tok) {
			t.Fatalf("response leaked the assertion for %s", name)
		}
	}
	valid := cf.sign(claims(), "RS256")
	tampered := valid[:len(valid)-2] + "AA"
	if rec := do("192.0.2.10:5555", "/api/version", tampered); rec.Code != http.StatusForbidden {
		t.Fatalf("tampered signature accepted: %d", rec.Code)
	}
	// A request from outside WRM_TRUSTED_PROXIES is refused even with a valid token.
	if rec := do("198.51.100.9:5555", "/api/version", valid); rec.Code != http.StatusForbidden {
		t.Fatalf("untrusted proxy source accepted: %d", rec.Code)
	}
	// Local loopback health checks stay reachable for diagnostics.
	if rec := do("127.0.0.1:5555", "/healthz", ""); rec.Code == http.StatusForbidden {
		t.Fatalf("loopback health check refused: %s", rec.Body.String())
	}

	// Generic proxy mode without Cloudflare Access settings accepts listed proxies only.
	setSetting("cf_access_team_domain", "")
	setSetting("cf_access_aud", "")
	if rec := do("192.0.2.10:5555", "/api/version", ""); rec.Code != http.StatusOK {
		t.Fatalf("generic proxy mode refused trusted proxy: %d", rec.Code)
	}
	if rec := do("198.51.100.9:5555", "/api/version", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("generic proxy mode accepted untrusted source: %d", rec.Code)
	}
	// Empty list and trust-any are refused.
	withTrustedProxies(t, "", true)
	if rec := do("192.0.2.10:5555", "/api/version", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("trust-any proxy mode accepted request: %d", rec.Code)
	}
	withTrustedProxies(t, "", false)
	if rec := do("127.0.0.1:5555", "/api/version", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("proxy mode with empty list accepted request: %d", rec.Code)
	}
	// Incomplete Cloudflare Access settings keep the generic proxy mode (posture
	// reports the pair as incomplete) instead of locking the administrator out.
	withTrustedProxies(t, "192.0.2.0/24", false)
	setSetting("cf_access_team_domain", cf.host())
	if rec := do("192.0.2.10:5555", "/api/version", ""); rec.Code != http.StatusOK {
		t.Fatalf("incomplete Cloudflare Access config must not lock out the trusted proxy: %d", rec.Code)
	}
}

func TestV1446CfAccessEmailMapping(t *testing.T) {
	keepAccessSettings(t)
	cf := newFakeCfTeam(t)
	cf.use(t)
	withTrustedProxies(t, "192.0.2.0/24", false)
	setSetting("access_mode", "proxy")
	setSetting("cf_access_team_domain", cf.host())
	setSetting("cf_access_aud", "wrm-demo-aud")
	setSetting("cf_access_email_login", "1")

	now := nowRFC()
	res, err := db.Exec(`INSERT INTO oidc_providers (name, issuer, client_id, enabled, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		"cf-demo-idp", "https://idp.example.test", "wrm-demo", 1, now, now)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	mkUser := func(name string) int {
		res, err := db.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES (?,?,?,?)`, name, "x", 0, now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	verified := mkUser("cf-alice")
	unverified := mkUser("cf-bob")
	if _, err := db.Exec(`INSERT INTO user_identities (user_id, provider_id, subject, email, email_verified, created_at) VALUES (?,?,?,?,?,?)`,
		verified, pid, "sub-alice", "alice@example.test", 1, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO user_identities (user_id, provider_id, subject, email, email_verified, created_at) VALUES (?,?,?,?,?,?)`,
		unverified, pid, "sub-bob", "bob@example.test", 0, now); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM user_identities WHERE provider_id=?`, pid)
		db.Exec(`DELETE FROM oidc_providers WHERE id=?`, pid)
		db.Exec(`DELETE FROM users WHERE id IN (?,?)`, verified, unverified)
	})

	h := newRouter()
	reqWith := func(path, email, cookieHeader string) *httptest.ResponseRecorder {
		c := map[string]interface{}{
			"iss": "https://" + cf.host(), "aud": "wrm-demo-aud", "sub": "cf-sub",
			"email": email, "iat": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix(),
		}
		req := httptest.NewRequest("GET", "https://wrm.example.test"+path, nil)
		req.RemoteAddr = "192.0.2.10:5555"
		req.Header.Set("Cf-Access-Jwt-Assertion", cf.sign(c, "RS256"))
		if cookieHeader != "" {
			req.Header.Set("Cookie", cookieHeader)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := reqWith("/", "alice@example.test", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("document request: %d", rec.Code)
	}
	var sess *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName || c.Name == hostSessionCookieName {
			sess = c
		}
	}
	if sess == nil {
		t.Fatalf("verified linked identity did not get a session cookie: %v", rec.Header())
	}
	// Cloudflare Access may have asked for nothing: the session is no fresh confirmation (v14.54.0).
	var confirmed string
	if err := db.QueryRow(`SELECT step_up_at FROM auth_sessions WHERE user_id=?`, verified).Scan(&confirmed); err != nil || confirmed != "" {
		t.Fatalf("automatic sign-in counts as confirmed at %q (%v)", confirmed, err)
	}
	if w := reqWith("/api/auth/me", "alice@example.test", sess.Name+"="+sess.Value); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"cf-alice"`) {
		t.Fatalf("mapped session not accepted: %d %s", w.Code, w.Body.String())
	}
	// An identity e-mail that was not explicitly verified is never used.
	rec = reqWith("/api/auth/me", "bob@example.test", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unverified identity e-mail signed in: %d %s", rec.Code, rec.Body.String())
	}
	rec = reqWith("/", "bob@example.test", "")
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName || c.Name == hostSessionCookieName {
			t.Fatal("unverified identity e-mail got a session cookie")
		}
	}
	// Without the opt-in setting no session is created either.
	setSetting("cf_access_email_login", "0")
	rec = reqWith("/", "alice@example.test", "")
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName || c.Name == hostSessionCookieName {
			t.Fatal("email mapping created a session while turned off")
		}
	}
}

func TestV1446ShareListenerRoutes(t *testing.T) {
	owner := mustUser(t, "v1446-share-owner", false)
	share := mustShare(t, owner, "link", RoleViewer, "")
	admin := mustUser(t, "v1446-share-admin", true)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "https://wrm.example.test/", nil)
	if err := createAuthSession(rec, req, admin, ""); err != nil {
		t.Fatal(err)
	}
	var adminCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		adminCookie = c
	}
	if adminCookie == nil {
		t.Fatal("no admin session cookie")
	}
	h := shareListenerRouter()
	call := func(method, path, body string, cookie *http.Cookie, extra map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://share.example.test"+path, strings.NewReader(body))
		r.RemoteAddr = "192.0.2.10:5555"
		if cookie != nil {
			r.AddCookie(cookie)
		}
		for k, v := range extra {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// Every non-share route answers 404 on the share listener, even with an
	// administrator session cookie.
	nonShare := []string{"/", "/healthz", "/api/version", "/api/auth/login", "/api/auth/me",
		"/api/admin/settings", "/api/admin/security", "/api/connections", "/api/shares",
		"/api/config/export", "/ws/events", "/ws/ssh", "/ws/desktop", "/mcp",
		"/oauth/authorize", "/.well-known/oauth-authorization-server", "/scim/v2/Users",
		"/manifest.webmanifest", "/sw.js"}
	for _, p := range nonShare {
		w := call("GET", p, "", adminCookie, nil)
		if w.Code != http.StatusNotFound {
			t.Errorf("non-share route %s on share listener: %d %s", p, w.Code, w.Body.String())
		}
	}
	// The share page, its APIs and static assets work.
	if w := call("GET", "/share/"+share.Token, "", adminCookie, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "WRM") {
		t.Fatalf("share page: %d", w.Code)
	}
	if w := call("GET", "/static/appearance.js", "", nil, nil); w.Code != http.StatusOK {
		t.Fatalf("share static asset: %d", w.Code)
	}
	if w := call("GET", "/api/share/"+share.Token, "", nil, nil); w.Code != http.StatusOK {
		t.Fatalf("share data: %d %s", w.Code, w.Body.String())
	}
	// Guest sign-in exchanges the link for a per-share cookie; that cookie
	// unlocks share-context connection routes and nothing else.
	accessBody := fmt.Sprintf(`{"token":%q}`, share.Token)
	w := call("POST", "/api/share/access", accessBody, nil, map[string]string{
		"Content-Type": "application/json", "X-WRM-Request": "1", "Origin": "https://share.example.test",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("share access exchange: %d %s", w.Code, w.Body.String())
	}
	var shareCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == shareAccessCookieName(share.ID) {
			shareCookie = c
		}
	}
	if shareCookie == nil {
		t.Fatalf("no share access cookie: %v", w.Header())
	}
	shareCtxReq := httptest.NewRequest("GET", fmt.Sprintf("https://share.example.test/api/remote/list?share_id=%d", share.ID), nil)
	shareCtxReq.AddCookie(shareCookie)
	if !shareListenerPathAllowed(shareCtxReq) {
		t.Fatal("share-context route refused with a valid share cookie")
	}
	wsCtxReq := httptest.NewRequest("GET", fmt.Sprintf("https://share.example.test/ws/ssh?share_id=%d", share.ID), nil)
	wsCtxReq.AddCookie(shareCookie)
	if !shareListenerPathAllowed(wsCtxReq) {
		t.Fatal("share WebSocket route refused with a valid share cookie")
	}
	// An administrator session alone does not unlock share-context routes or
	// any other API.
	for _, p := range []string{fmt.Sprintf("/api/remote/list?share_id=%d", share.ID), "/ws/ssh?share_id=1", "/api/admin/settings"} {
		if w := call("GET", p, "", adminCookie, nil); w.Code != http.StatusNotFound {
			t.Errorf("admin cookie on share listener for %s: %d", p, w.Code)
		}
	}
	// Share-context route on the main listener is not affected.
	req2 := httptest.NewRequest("GET", "https://share.example.test/api/remote/list?share_id=1", nil)
	if shareListenerPathAllowed(req2) {
		t.Fatal("share path allowed without share cookie")
	}
}

func TestV1446AccessPostureAndMeInfo(t *testing.T) {
	keepAccessSettings(t)
	keepSecuritySettings(t)
	withTrustedProxies(t, "", false)
	t.Setenv("LISTEN_ADDR", "127.0.0.1:8780")
	setSetting("install_profile", "personal")
	setSetting("share_listen_addr", "0.0.0.0:8443")
	setSetting("access_mode", "any")
	setSetting("access_allow_cidrs", "")
	srv := httptest.NewServer(newRouter())
	defer srv.Close()
	admin := newTestUser(t, srv, "access-posture-admin", true)

	var me struct {
		Access map[string]interface{} `json:"access"`
	}
	if code := admin.jsonDo("GET", "/api/auth/me", nil, &me); code != 200 {
		t.Fatalf("me: %d", code)
	}
	if me.Access["install_profile"] != "personal" || me.Access["share_listener_on"] != true ||
		!strings.Contains(fmt.Sprint(me.Access["share_base_url"]), "https://") ||
		!strings.HasSuffix(fmt.Sprint(me.Access["share_base_url"]), ":8443") {
		t.Fatalf("access info: %+v", me.Access)
	}
	var post struct {
		Checks []postureCheck `json:"checks"`
	}
	if code := admin.jsonDo("GET", "/api/admin/security", nil, &post); code != 200 {
		t.Fatalf("posture: %d", code)
	}
	byID := map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if byID["install_profile"].Value != "personal" || byID["share_listener"].Value != "0.0.0.0:8443" || byID["share_listener"].Status != "ok" {
		t.Fatalf("profile/share posture: %+v %+v", byID["install_profile"], byID["share_listener"])
	}
	if c := byID["access_mode"]; c.Status != "info" {
		t.Fatalf("access_mode rule at Home: %+v", c)
	}

	// Business requires allowlist or proxy on server installations; an admin
	// without a configured path gets an automatic deviation, not a lockout.
	setSetting("install_profile", "server")
	setSetting("security_level", "business")
	setSetting("access_mode", "any")
	setSetting("access_allow_cidrs", "")
	post.Checks = nil
	admin.jsonDo("GET", "/api/admin/security", nil, &post)
	byID = map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if c := byID["access_mode"]; c.Status != "bad" || c.Required != "allowlist" {
		t.Fatalf("Business access_mode without allowlist/proxy: %+v", c)
	}
	applySecurityLevelAtStart("")
	post.Checks = nil
	admin.jsonDo("GET", "/api/admin/security", nil, &post)
	byID = map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if c := byID["access_mode"]; c.Status != "warn" || c.Deviation == nil {
		t.Fatalf("automatic access_mode deviation: %+v", c)
	}

	// Allowlist posture.
	setSetting("security_level", "home")
	db.Exec(`DELETE FROM security_deviations WHERE key='access_mode'`)
	setSetting("access_mode", "allowlist")
	setSetting("access_allow_cidrs", "192.0.2.0/24")
	post.Checks = nil
	admin.jsonDo("GET", "/api/admin/security", nil, &post)
	byID = map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if c := byID["access_allowlist"]; c.Status != "ok" || c.Count != 1 {
		t.Fatalf("allowlist posture: %+v", c)
	}
	setSetting("access_allow_cidrs", "")
	post.Checks = nil
	admin.jsonDo("GET", "/api/admin/security", nil, &post)
	for _, c := range post.Checks {
		if c.ID == "access_allowlist" && c.Status != "warn" {
			t.Fatalf("empty allowlist posture at Home: %+v", c)
		}
	}

	// Proxy posture: trusted proxies, Cloudflare Access configured or incomplete.
	withTrustedProxies(t, "127.0.0.1, 192.0.2.0/24", false)
	setSetting("access_mode", "proxy")
	setSetting("cf_access_team_domain", "team.example.test")
	setSetting("cf_access_aud", "")
	post.Checks = nil
	admin.jsonDo("GET", "/api/admin/security", nil, &post)
	byID = map[string]postureCheck{}
	for _, c := range post.Checks {
		byID[c.ID] = c
	}
	if c := byID["proxy_access"]; c.Status != "ok" || c.Count != 2 {
		t.Fatalf("proxy source posture: %+v", c)
	}
	if c := byID["cf_access"]; c.Status != "bad" || c.Value != "incomplete" {
		t.Fatalf("incomplete Cloudflare Access posture: %+v", c)
	}
	setSetting("cf_access_aud", "wrm-demo-aud")
	// With both Cloudflare Access fields set, requests need a valid assertion;
	// call the posture builder directly to check its configured state.
	preq := httptest.NewRequest("GET", "https://wrm.example.test/api/admin/security", nil)
	preq.RemoteAddr = "127.0.0.1:5555"
	rawPosture, _ := json.Marshal(securityPosture(preq))
	var post2 struct {
		Checks []postureCheck `json:"checks"`
	}
	if err := json.Unmarshal(rawPosture, &post2); err != nil {
		t.Fatal(err)
	}
	for _, c := range post2.Checks {
		if c.ID == "cf_access" && (c.Status != "ok" || c.Value != "on") {
			t.Fatalf("Cloudflare Access posture: %+v", c)
		}
	}
}

func TestV1446LevelPlanAccessMode(t *testing.T) {
	keepAccessSettings(t)
	keepSecuritySettings(t)
	withTrustedProxies(t, "", false)
	setSetting("security_level", "home")
	setSetting("install_profile", "server")
	setSetting("access_mode", "any")
	setSetting("access_allow_cidrs", "")
	plan := planLevelChange("business", httptest.NewRequest("GET", "/", nil), 0)
	sawKept := false
	for _, k := range plan.Kept {
		if k.Key == "access_mode" {
			sawKept = true
		}
	}
	for _, c := range plan.Changes {
		if c.Key == "access_mode" {
			t.Fatalf("access_mode changed without a configured path: %+v", c)
		}
	}
	if !sawKept {
		t.Fatalf("access_mode blocker/kept not shown: %+v", plan)
	}
	setSetting("access_allow_cidrs", "192.0.2.0/24")
	plan = planLevelChange("business", httptest.NewRequest("GET", "/", nil), 0)
	found := false
	for _, c := range plan.Changes {
		if c.Key == "access_mode" && c.New == "allowlist" {
			found = true
		}
	}
	if !found {
		t.Fatalf("access_mode change not planned with an allowlist: %+v", plan.Changes)
	}
}
