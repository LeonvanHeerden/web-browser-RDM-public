package main

import (
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// HTTPS posture and enforcement (P4): plain HTTP on a non-loopback listener is a
// critical finding. The browser page redirects to https://, API calls are refused
// (except health checks), and an administrator can write HTTPS_SELF_SIGNED=1 into the
// service environment file with one click (the process has to restart to use it).

// runtimeEnvFile is the -env-file path given at start (Windows service or -env-file).
var runtimeEnvFile string

// tlsConfigured reports whether this process was configured to serve HTTPS.
func tlsConfigured() bool {
	if os.Getenv("HTTPS_SELF_SIGNED") == "1" {
		return true
	}
	return strings.TrimSpace(os.Getenv("HTTPS_CERT_FILE")) != "" && strings.TrimSpace(os.Getenv("HTTPS_KEY_FILE")) != ""
}

func listenerAddr() string {
	if a := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); a != "" {
		return a
	}
	p := strings.TrimSpace(os.Getenv("PORT"))
	if p == "" {
		p = "8080"
	}
	return "127.0.0.1:" + p
}

// listenerIsLoopback reports whether WRM's own listener binds loopback only.
func listenerIsLoopback() bool {
	host, _, err := net.SplitHostPort(listenerAddr())
	if err != nil {
		// An invalid address is not treated as loopback: fail closed for posture.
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

// listenerNeedsHTTPS is true for a non-loopback listener without TLS.
func listenerNeedsHTTPS() bool { return !tlsConfigured() && !listenerIsLoopback() }

// httpsSelfSignedOffer is shown in the first-run screen when the first administrator
// arrives over plain HTTP on a non-loopback listener.
func httpsSelfSignedOffer(r *http.Request, firstRun bool) bool {
	return firstRun && !isHTTPS(r) && !tlsConfigured() && !listenerIsLoopback()
}

// serviceEnvFilePath is the environment file of the installed WRM service. Windows
// services pass -env-file; systemd/launchd/rc.d keep <data dir>/<name>.env in the service
// data directory (matching -install-service). An interactive run on a machine with a
// system service installed writes the system service data directory; a portable run
// without a service keeps <database folder>/<name>.env.
func serviceEnvFilePath() string {
	if runtimeEnvFile != "" {
		return runtimeEnvFile
	}
	if p := strings.TrimSpace(os.Getenv("WRM_SERVICE_ENV_FILE")); p != "" {
		return p
	}
	name := currentServiceName
	if name == "" {
		name = "wrm"
	}
	if !systemServiceActive() && systemServiceInstalled(name) {
		return filepath.Join(systemServiceDataDir(), name+".env")
	}
	return filepath.Join(filepath.Dir(resolveDBPath()), name+".env")
}

// selfSignedEnvChange is the service environment file as the HTTPS choice leaves it: the planned
// content, the hosts it names, and what was there before, so that restore can put it back when
// the database change that goes with it fails.
type selfSignedEnvChange struct {
	path    string
	data    []byte
	hosts   []string
	old     []byte
	existed bool
}

// planSelfSignedEnv works out the service environment file with HTTPS_SELF_SIGNED=1 and the
// current request host. Nothing is written.
func planSelfSignedEnv(r *http.Request) (*selfSignedEnvChange, error) {
	path := serviceEnvFilePath()
	env := map[string]string{}
	if data, err := os.ReadFile(path); err == nil { // #nosec G304 -- operator/service env file path from -env-file or the service data directory
		env = parseEnvFile(string(data))
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read the service environment file: %v", err)
	}
	if _, ok := env["DB_PATH"]; !ok {
		env["DB_PATH"] = resolveDBPath()
	}
	for _, k := range append([]string{"PORT", "LISTEN_ADDR", "DB_URL", "DB_PASSWORD_FILE", "ENCRYPTION_KEY_FILE"}, keystoreServiceEnvNames()...) {
		if _, ok := env[k]; !ok {
			if v := os.Getenv(k); v != "" {
				env[k] = v
			}
		}
	}
	delete(env, "HTTPS_CERT_FILE")
	delete(env, "HTTPS_KEY_FILE")
	env["HTTPS_SELF_SIGNED"] = "1"
	h := strings.Trim(strings.TrimSpace(hostOnly(r.Host)), "[]")
	hosts := []string{}
	addHost := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 253 || strings.ContainsAny(v, " \t\r\n,;") {
			return
		}
		for _, x := range hosts {
			if strings.EqualFold(x, v) {
				return
			}
		}
		hosts = append(hosts, v)
	}
	if hn, err := os.Hostname(); err == nil {
		addHost(hn)
	}
	addHost(h)
	env["HTTPS_SELF_SIGNED_HOSTS"] = strings.Join(hosts, ",")
	name := currentServiceName
	if name == "" {
		name = "wrm"
	}
	return &selfSignedEnvChange{path: path, data: []byte(formatEnvFile(name, env)), hosts: hosts}, nil
}

// apply writes the planned file atomically, after remembering what it replaces.
func (c *selfSignedEnvChange) apply() error {
	old, err := os.ReadFile(c.path) // #nosec G304 -- the service env file path, as in planSelfSignedEnv
	switch {
	case err == nil:
		c.old, c.existed = old, true
	case !os.IsNotExist(err):
		return fmt.Errorf("read the service environment file: %v", err)
	}
	if dir := filepath.Dir(c.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create the data directory: %v", err)
		}
	}
	if err := writeFileAtomic(c.path, c.data, 0o600); err != nil {
		return fmt.Errorf("write the service environment file: %v", err)
	}
	return nil
}

// restore puts the file back as apply found it: its old content, or no file at all.
func (c *selfSignedEnvChange) restore() {
	if !c.existed {
		os.Remove(c.path)
		return
	}
	if err := writeFileAtomic(c.path, c.old, 0o600); err != nil {
		log.Printf("the service environment file could not be restored: %v", err)
	}
}

// writeFileAtomic replaces path with data in one step: the data goes to a temporary file in the
// same folder, which is then renamed over path. A crash or a full disk leaves either the old file
// or the new one, never a cut-off mix of the two.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // gone after the rename; removes what a failed write left behind
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// configureSelfSignedHTTPS writes HTTPS_SELF_SIGNED=1 and the current request host into
// the service environment file. The running process keeps serving its old scheme until
// an administrator restarts it; no privilege is raised and no other variable is lost.
func configureSelfSignedHTTPS(r *http.Request, userID int) (string, []string, error) {
	c, err := planSelfSignedEnv(r)
	if err != nil {
		return "", nil, err
	}
	if err := c.apply(); err != nil {
		return "", nil, err
	}
	log.Printf("Self-signed HTTPS configured in %s (hosts %q); restart WRM to use it", c.path, strings.Join(c.hosts, ","))
	auditLog(r, userID, "system.https_self_signed_configured", "", map[string]interface{}{"env_file": c.path, "hosts": strings.Join(c.hosts, ",")})
	return c.path, c.hosts, nil
}

// httpsRequiredExempt lists the only paths allowed over plain HTTP non-loopback when
// require_https is on: health checks (plain HTTP monitoring must still work).
func httpsRequiredExempt(p string) bool {
	return p == "/api/health" || p == "/healthz"
}

// httpsRedirectTarget builds the same URL over https for the browser redirect page.
func httpsRedirectTarget(r *http.Request) string {
	host := strings.TrimSuffix(strings.TrimSpace(r.Host), ":80")
	if host == "" {
		host = "localhost"
	}
	return "https://" + host + r.URL.RequestURI()
}

func isAPIRequestPath(p string) bool {
	return strings.HasPrefix(p, "/api/") || p == "/mcp" || strings.HasPrefix(p, "/mcp/") ||
		strings.HasPrefix(p, "/oauth/") || strings.HasPrefix(p, "/ws/") ||
		strings.HasPrefix(p, "/scim/") || p == "/gitlab-relay" || strings.HasPrefix(p, "/.well-known/")
}

// httpsRequiredPage is the browser page (308 redirect with a readable body) explaining
// how to turn on HTTPS; it never echoes untrusted HTML.
func httpsRequiredPage(w http.ResponseWriter, r *http.Request) {
	target := httpsRedirectTarget(r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", target)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusPermanentRedirect)
	esc := html.EscapeString(target)
	fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=%s"><title>HTTPS required</title></head>`+
		`<body style="font-family:system-ui,sans-serif;max-width:38em;margin:4em auto;padding:0 1em;line-height:1.5">`+
		`<h1>HTTPS is required</h1><p>This WRM server accepts requests on plain HTTP only from localhost. `+
		`Open it over HTTPS instead: <a href="%s">%s</a></p>`+
		`<p>An administrator can enable HTTPS in <b>Admin → Security → Security posture</b> with “Use a self-signed certificate” `+
		`(or configure <code>HTTPS_CERT_FILE</code> and <code>HTTPS_KEY_FILE</code>, <code>HTTPS_SELF_SIGNED=1</code>, or an HTTPS reverse proxy).</p></body></html>`,
		esc, esc, esc)
}

// httpsRequiredMiddleware enforces require_https on every non-loopback plain HTTP
// request: API clients get a JSON 403 (health checks excepted), browsers get a redirect
// page to the https URL. Behind a trusted HTTPS reverse proxy isHTTPS is true.
func httpsRequiredMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if settingBool("require_https") && !secureTransport(r) && !httpsRequiredExempt(r.URL.Path) {
			if isAPIRequestPath(r.URL.Path) {
				jsonError(w, "HTTPS is required. This server accepts API requests only over HTTPS or from localhost (Admin → Security → Security posture).", http.StatusForbidden)
				return
			}
			httpsRequiredPage(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
