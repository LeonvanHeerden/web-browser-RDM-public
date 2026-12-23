package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// ─── SECURITY AUDITORS READ ONLY (v14.58.0) ──────────
//
// The rule is checked in one place, for every request with a sign-in session (authGate and
// requireAuth), so an endpoint that is added later is covered by itself: an auditor may read
// (GET, HEAD), and may change only the own account (auditorOwnAccount). Reading does not include
// a login to a server, or to a service with a saved token: the just-in-time gate refuses those
// for auditors (auditorMayOpen), and auditorNoRead lists the ones that do not ask that gate.

const auditorMessage = "Security auditors have read-only access: they cannot change anything, open connections or use tools"

// auditorOwnAccount are the paths an auditor may also write to: signing in and out, the password,
// the second factor, the own sessions, step-up and the screen lock (/api/auth/), the ways to sign
// in, the settings of the page (appearance, language, layout) and reading notifications. Taking
// back what they asked for or allowed before they became auditors only takes access away.
var auditorOwnAccount = []string{
	"/api/auth/",
	"/api/me/email", "/api/me/identities/", "/api/me/ldap/",
	"/api/me/ui/",
	"/api/me/events/",
	"/api/access/requests/*/cancel",
	// incoming calls that bring a secret of their own; no browser sends them
	"/api/hooks/", backupReportPath,
}

// auditorNoRead are reading requests that open something with a stored login.
var auditorNoRead = []string{
	"/ws/ssh", "/ws/desktop", "/ws/share/",
	"/api/remote/",
	"/api/workboard/metrics",
	"/api/storages/*/objects", "/api/storages/*/object", "/api/storages/*/text",
	"/api/git/refs", "/api/git/where/", "/api/git/gitignore/", "/api/git/activity/",
	"/api/ai/providers/*/models",
}

// pathIsOneOf: * in a pattern stands for one part of the path, and a slash at its end means "this
// path and everything below".
func pathIsOneOf(path string, patterns []string) bool {
	have := strings.Split(strings.TrimSuffix(path, "/"), "/")
	for _, p := range patterns {
		below := strings.HasSuffix(p, "/")
		want := strings.Split(strings.TrimSuffix(p, "/"), "/")
		if len(have) < len(want) || !below && len(have) > len(want) {
			continue
		}
		same := true
		for i, w := range want {
			same = same && (w == "*" || w == have[i])
		}
		if same {
			return true
		}
	}
	return false
}

// auditorRefuses: the request comes from an auditor and is more than reading.
func auditorRefuses(s *authSession, r *http.Request) bool {
	if s == nil || s.Role != userRoleAuditor {
		return false
	}
	if safeMethod(r.Method) {
		return pathIsOneOf(r.URL.Path, auditorNoRead)
	}
	if r.Method == http.MethodDelete && pathIsOneOf(r.URL.Path, []string{"/api/mcp/grants/*"}) {
		return false // the own assistants
	}
	return !pathIsOneOf(r.URL.Path, auditorOwnAccount)
}

func writeAuditorRefused(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]interface{}{"error": auditorMessage, "read_only": true})
}

// auditorMayOpen is the same rule for code that opens a connection for a person.
func auditorMayOpen(userID int) error {
	role, err := readUserRole(userID)
	if err != nil {
		logJIT("read the role of an account: " + err.Error())
		return &jitError{code: http.StatusServiceUnavailable, msg: databaseDownMessage}
	}
	if role == userRoleAuditor {
		return &jitError{code: http.StatusForbidden, msg: auditorMessage}
	}
	return nil
}
