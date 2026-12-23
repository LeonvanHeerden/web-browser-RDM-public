package main

import (
	"net"
	"net/http"
	"testing"
	"time"
)

// GitHub signs only the body of a webhook: the same body with another delivery ID, or without
// one, is no new delivery.
func TestV1458GitHubHookReplay(t *testing.T) {
	const srcID = 14580001 // no source: only the memory of deliveries is asked
	secret, now := "a58-hook-secret", time.Now()
	send := func(body, event, id string, at time.Time) (accepted bool) {
		h := http.Header{}
		h.Set("X-Hub-Signature-256", "sha256="+hmacHex(secret, []byte(body)))
		h.Set("X-GitHub-Event", event)
		if id != "" {
			h.Set("X-GitHub-Delivery", id)
		}
		ev, err := verifyGitHook(h, []byte(body), secret, at)
		return err == nil && !hookSeen(srcID, ev, at)
	}
	first := `{"ref":"refs/heads/main","after":"a1","repository":{"full_name":"demo/demo-api"}}`
	for _, tc := range []struct {
		what, body, id string
		at             time.Time
		want           bool
	}{
		{"first delivery", first, "a58-1", now, true},
		{"same delivery", first, "a58-1", now, false},
		{"same body, another ID", first, "a58-2", now, false},
		{"no ID", `{"ref":"refs/heads/other"}`, "", now, false},
		{"another push", `{"ref":"refs/heads/main","after":"b2"}`, "a58-3", now, true},
		{"the ID of a refused replay", `{"ref":"refs/heads/main","after":"c3"}`, "a58-2", now, true},
		{"same body within a day", first, "a58-4", now.Add(gitHookReplayTTL - time.Minute), false},
	} {
		if got := send(tc.body, "push", tc.id, tc.at); got != tc.want {
			t.Errorf("%s: accepted=%v, want %v", tc.what, got, tc.want)
		}
	}
}

func TestV1458MetadataAddresses(t *testing.T) {
	liveSet(t, "egress_policy", "allow_private")
	for _, a := range []string{
		"169.254.169.254", "169.254.170.23", "100.100.100.200", "192.0.0.192", "168.63.129.16", "::ffff:168.63.129.16",
		"fd00:ec2::254", "fd00:ec2::23", "fd20:ce::254", "64:ff9b::a83f:8110",
		"64:ff9b:1::a9fe:a9fe",       // prefix of 96 bits
		"64:ff9b:1:0:a9:fea9:fe00:0", // 64 bits
		"64:ff9b:1:a9:fe:a9fe::",     // 56 bits
		"64:ff9b:1:a9fe:a9:fe00::",   // 48 bits
		"64:ff9b:1::a9fe:aa02",       // another link-local address
	} {
		if guardEgressIP("demo.example.com", net.ParseIP(a)) == nil {
			t.Errorf("%s is allowed", a)
		}
	}
	for _, a := range []string{"10.0.0.1", "192.0.0.171", "168.63.129.17", "fd20:ce::1", "64:ff9b:1::a00:1", "fd00:ec2::1", "1.1.1.1"} {
		if err := guardEgressIP("demo.example.com", net.ParseIP(a)); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
}

// Only what has a handler without a sign-in of its own is public, not every path that begins
// like it or was meant for later.
func TestV1458PublicPathsAreExact(t *testing.T) {
	srv := newTestServer(t)
	get := func(path string) int {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, p := range []string{"/api/auth/saml/start", "/api/auth/webauthn/login/begin", "/api/auth/configuration", "/api/auth/config/x", "/api/versions", "/api/auth/login-as", backupReportPath + "s"} {
		if code := get(p); code != http.StatusUnauthorized {
			t.Errorf("%s without a sign-in: %d, want 401", p, code)
		}
	}
	for _, p := range []string{"/api/auth/config", "/api/version", "/api/health", "/api/hooks/git/x", "/api/share/x"} {
		if code := get(p); code == http.StatusUnauthorized {
			t.Errorf("%s: 401 although it is public", p)
		}
	}
}
