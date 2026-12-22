package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Plan A4: device trust through the identity provider. WRM asks the provider for the
// configured authentication context and the security posture reports whether directory
// sign-in can limit WRM to managed devices.

func deviceTrustProvider(t *testing.T, name string, requireMFA bool, values string, enabled bool) int {
	t.Helper()
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO oidc_providers (name, issuer, client_id, client_secret, scopes, redirect_uri, username_claim, require_mfa, mfa_values, jit, rules, enabled, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, name, "https://idp.example.com/"+name, "wrm-demo", "", "", "", "", b(requireMFA), values, 0, "[]", b(enabled), now, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return int(id)
}

func keepDeviceTrustState(t *testing.T) {
	t.Helper()
	keepSecuritySettings(t)
	oldErr := trustedProxyErr
	withTrustedProxies(t, "", false)
	trustedProxyErr = nil
	db.Exec(`DELETE FROM oidc_providers`)
	t.Cleanup(func() {
		trustedProxyErr = oldErr
		db.Exec(`DELETE FROM oidc_providers`)
	})
}

func TestV1451DeviceTrustPosture(t *testing.T) {
	keepDeviceTrustState(t)

	// No directory sign-in: the check is left out on Home (v14.54.0: not on Business and Enterprise).
	setSetting("security_level", "enterprise")
	setSetting("local_login", "break_glass") // passwords have their own test (v1454_signin_admin_test.go)
	if _, ok := deviceTrustCheck(levelIndex("home")); ok {
		t.Fatal("device_trust reported without an OIDC provider")
	}
	// A disabled provider does not count either.
	deviceTrustProvider(t, "dt-disabled", false, "", false)
	if _, ok := deviceTrustCheck(levelIndex("home")); ok {
		t.Fatal("device_trust reported for a disabled provider")
	}

	// An enabled provider without an authentication context.
	plain := deviceTrustProvider(t, "dt-plain", false, "", true)
	for level, want := range map[string]string{"home": "info", "business": "info", "enterprise": "warn"} {
		c, ok := deviceTrustCheck(levelIndex(level))
		if !ok || c.Status != want || c.Value != "missing" || c.Count != 1 {
			t.Fatalf("%s without context: %+v", level, c)
		}
	}
	// Values without "require MFA" are not requested at sign-in: still missing.
	db.Exec(`UPDATE oidc_providers SET mfa_values='c1' WHERE id=?`, plain)
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "warn" || c.Value != "missing" {
		t.Fatalf("values without require_mfa: %+v", c)
	}

	// Every enabled provider requires an authentication context: ok.
	db.Exec(`UPDATE oidc_providers SET require_mfa=1, mfa_values='c1' WHERE id=?`, plain)
	// Requested, but a second factor alone would still be accepted: not device trust.
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "warn" || c.Value != "missing" {
		t.Fatalf("context requested but not required: %+v", c)
	}
	db.Exec(`UPDATE oidc_providers SET require_context=1 WHERE id=?`, plain)
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "ok" || c.Value != "idp" || c.Count != 0 {
		t.Fatalf("all providers with context: %+v", c)
	}
	// A second enabled provider without one opens the gap again.
	deviceTrustProvider(t, "dt-second", true, " , ", true)
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "warn" || c.Count != 1 {
		t.Fatalf("second provider without context: %+v", c)
	}

	// A trusted zero-trust proxy in front of WRM: ok.
	withTrustedProxies(t, "127.0.0.1", false)
	// A plain reverse proxy that WRM can also be reached without: no device trust.
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "warn" {
		t.Fatalf("trusted proxy without access_mode=proxy: %+v", c)
	}
	setSetting("access_mode", accessModeProxy)
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "ok" || c.Value != "proxy" {
		t.Fatalf("trusted proxy: %+v", c)
	}
	// An invalid proxy list or trust-any mode is no proxy.
	trustedProxyErr = fmt.Errorf("invalid")
	if c, _ := deviceTrustCheck(levelIndex("enterprise")); c.Status != "warn" {
		t.Fatalf("invalid proxy list: %+v", c)
	}
	trustedProxyErr = nil
	withTrustedProxies(t, "", true)
	if c, _ := deviceTrustCheck(levelIndex("business")); c.Status != "info" || c.Value != "missing" {
		t.Fatalf("trust-any proxy: %+v", c)
	}

	// The check is part of the posture report.
	req := httptest.NewRequest("GET", "https://wrm.example.test/api/admin/security", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	raw, _ := json.Marshal(securityPosture(req))
	var post struct {
		Checks []postureCheck `json:"checks"`
	}
	if err := json.Unmarshal(raw, &post); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range post.Checks {
		if c.ID == "device_trust" {
			found = true
			if c.Status != "warn" || c.Value != "missing" {
				t.Fatalf("posture device_trust: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("posture report lacks device_trust")
	}
}

// The authorization request carries the configured authentication context: as an
// essential acrs claims request for Entra, as acr_values for other providers.
func TestV1451DeviceTrustAuthorizationRequest(t *testing.T) {
	keepRoleSettings(t)
	srv := newTestServer(t)
	f := newFakeIdP(t)
	useFakeIdP(t, f)
	admin := newTestUser(t, srv, "dt-v1451-admin", true)
	ssoTeam(t, admin)
	pid := newOIDCProvider(t, admin, f, map[string]interface{}{"require_mfa": true, "mfa_values": "c1, c2"})

	f.next(map[string]interface{}{"sub": "dt-v1451-user", "groups": []string{"g-ops"}, "acr": "c2"})
	b := newBrowser(t, srv, f)
	b.get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", srv.URL, pid))
	if got := f.lastAuth.Get("acr_values"); got != "c1 c2" {
		t.Fatalf("acr_values: %q (%v)", got, f.lastAuth)
	}
	if f.lastAuth.Get("claims") != "" {
		t.Fatalf("claims request sent to a non-Entra provider: %v", f.lastAuth)
	}
	if code := b.jsonDo("GET", "/api/auth/me", nil, nil); code != 200 {
		t.Fatalf("sign-in with the requested acr: %d", code)
	}
	// The context itself required: a sign-in from which the request was taken out ends with a
	// second factor only, and is refused.
	put := func(body map[string]interface{}) int {
		return admin.jsonDo("PUT", fmt.Sprintf("/api/admin/oidc/%d", pid), body, nil)
	}
	if code := put(map[string]interface{}{"require_context": true, "mfa_values": ""}); code != 400 {
		t.Fatalf("require_context without values: %d", code)
	}
	if code := put(map[string]interface{}{"require_context": true}); code != 200 {
		t.Fatalf("require_context: %d", code)
	}
	for _, c := range []struct {
		acr  string
		want int
	}{{"", 401}, {"c1", 200}} {
		f.next(map[string]interface{}{"sub": "dt-v1451-user", "groups": []string{"g-ops"}, "amr": []string{"pwd", "mfa"}, "acr": c.acr})
		b := newBrowser(t, srv, f)
		b.get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", srv.URL, pid))
		if code := b.jsonDo("GET", "/api/auth/me", nil, nil); code != c.want {
			t.Fatalf("second factor with acr %q: %d, want %d", c.acr, code, c.want)
		}
	}
	if code := put(map[string]interface{}{"require_context": false}); code != 200 {
		t.Fatal("turn off require_context")
	}
	// Without MFA nothing is requested.
	if code := admin.jsonDo("PUT", fmt.Sprintf("/api/admin/oidc/%d", pid), map[string]interface{}{"require_mfa": false}, nil); code != 200 {
		t.Fatal("turn off require_mfa")
	}
	f.next(map[string]interface{}{"sub": "dt-v1451-user", "groups": []string{"g-ops"}})
	newBrowser(t, srv, f).get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", srv.URL, pid))
	if f.lastAuth.Get("acr_values") != "" || f.lastAuth.Get("claims") != "" {
		t.Fatalf("context requested without require_mfa: %v", f.lastAuth)
	}

	// Entra: the context goes into the claims request (id_token.acrs, essential).
	issuer := "https://login.microsoftonline.com/00000000-0000-0000-0000-00000000a450/v2.0"
	oidcCache.Lock()
	oidcCache.disc[oidcIssuerTrim(issuer)] = oidcCachedDisc{d: &oidcDiscovery{Issuer: issuer, AuthorizationEndpoint: "https://login.microsoftonline.com/00000000-0000-0000-0000-00000000a450/oauth2/v2.0/authorize", TokenEndpoint: "https://login.microsoftonline.com/00000000-0000-0000-0000-00000000a450/oauth2/v2.0/token", JWKSURI: "https://login.microsoftonline.com/00000000-0000-0000-0000-00000000a450/discovery/v2.0/keys"}, at: time.Now()}
	oidcCache.Unlock()
	p := &oidcProvider{ID: 4501, Issuer: issuer, ClientID: "wrm-demo", RequireMFA: true, MFAValues: "c1,c3"}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "https://wrm.example.test/api/auth/oidc/start", nil)
	raw, _, err := oidcAuthURL(rec, r, p, "login", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, "https://login.microsoftonline.com/") {
		t.Fatalf("authorize URL: %q %v", raw, err)
	}
	q := u.Query()
	if q.Get("acr_values") != "" {
		t.Fatalf("Entra got acr_values: %v", q)
	}
	var claims struct {
		IDToken struct {
			Acrs struct {
				Essential bool     `json:"essential"`
				Values    []string `json:"values"`
			} `json:"acrs"`
		} `json:"id_token"`
	}
	if err := json.Unmarshal([]byte(q.Get("claims")), &claims); err != nil {
		t.Fatalf("claims: %q %v", q.Get("claims"), err)
	}
	if !claims.IDToken.Acrs.Essential || strings.Join(claims.IDToken.Acrs.Values, ",") != "c1,c3" {
		t.Fatalf("claims request: %q", q.Get("claims"))
	}
	// A token without the context is refused, one with it in acrs is accepted.
	if oidcMFAProven(p, oidcClaims{"acrs": []interface{}{"c2"}}) {
		t.Fatal("token with another context accepted")
	}
	if !oidcMFAProven(p, oidcClaims{"acrs": []interface{}{"c3"}}) {
		t.Fatal("token with the context refused")
	}
	// The browser can take the request for the context out of the address. The token then shows
	// a second factor but no context: enough by default, refused when the context is required.
	stripped := oidcClaims{"amr": []interface{}{"pwd", "mfa"}}
	if !oidcMFAProven(p, stripped) {
		t.Fatal("a second factor must be enough without require_context")
	}
	p.RequireContext = true
	if oidcMFAProven(p, stripped) {
		t.Fatal("token without the required context accepted because of its second factor")
	}
	if !oidcMFAProven(p, oidcClaims{"amr": []interface{}{"mfa"}, "acrs": []interface{}{"c1"}}) {
		t.Fatal("token with the required context refused")
	}
}
