package main

import (
	"crypto/rand"
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// First-run setup code. On a fresh install the first account becomes the administrator.
// Without a check, whoever reaches the port first (anyone on the network) would own the
// server. serve() therefore creates a one-time code while no account exists: it is printed
// to the console/log and written next to the database. The first registration needs it,
// except from the WRM host itself (a direct loopback connection, not through a proxy, to
// localhost or a loopback address).

const setupCodeFile = "first-admin-setup-code.txt"

var setupCode struct {
	sync.Mutex
	code string
	path string
}

// accountCount is the number of accounts. An unreadable database is an error, never "none yet":
// the first account becomes the administrator.
func accountCount() (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// accountsUnreadable answers a request that needs to know whether an account exists.
func accountsUnreadable(w http.ResponseWriter, err error) {
	log.Printf("The accounts cannot be read or written: %v", err)
	jsonError(w, "The WRM database cannot be read or written at the moment. Try again; if it stays, the server log names the reason.", http.StatusServiceUnavailable)
}

// initSetupCode creates the code when the database has no account yet, and removes a
// stale code file once accounts exist.
func initSetupCode(dbPath string) {
	path := filepath.Join(filepath.Dir(dbPath), setupCodeFile)
	n, err := accountCount()
	if err != nil {
		log.Printf("The accounts cannot be read, a setup code is required to be safe: %v", err)
	}
	setupCode.Lock()
	defer setupCode.Unlock()
	setupCode.path = path
	if n > 0 {
		setupCode.code = ""
		os.Remove(path)
		return
	}
	setupCode.code = sharedSetupCode(newSetupCode())
	msg := "First-run setup code (needed to create the administrator account from another computer): " + setupCode.code
	if err := os.WriteFile(path, []byte(setupCode.code+"\n"), 0o600); err == nil {
		msg += " (also in " + path + ")"
	}
	log.Print(msg)
}

// setupCodeSetting holds the code, encrypted, while several nodes run: the first account is made at
// the leader, whichever node printed the code.
const setupCodeSetting = "setup_code"

func sharedSetupCode(own string) string {
	if !clusterOn() {
		return own
	}
	enc, err := internalOnce(setupCodeSetting, encryptValue(own))
	if err != nil {
		log.Printf("The setup code could not be shared with the other nodes: %v", err)
		return own
	}
	if code := decryptValue(enc); code != "" {
		return code
	}
	return own
}

// followSetupCode retires the code when the first account was created at another node.
func followSetupCode() {
	setupCode.Lock()
	active := setupCode.code != ""
	setupCode.Unlock()
	if !active {
		return
	}
	if n, err := accountCount(); err == nil && n > 0 {
		clearSetupCode()
	}
}

// newSetupCode returns 12 characters in three groups, without look-alike characters.
func newSetupCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	var sb strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(alphabet[int(c)%len(alphabet)])
	}
	return sb.String()
}

// setupCodeRequired reports whether a first registration from r must carry the code. The
// loopback shortcut is allowed only when WRM itself listens on loopback; behind a proxy or
// a forwarder on the same host (LISTEN_ADDR=0.0.0.0:... or :...) the code is still required.
// So it is under any other host name: a web page on the WRM host could have pointed its own name
// at 127.0.0.1 (DNS rebinding), and its requests come from the browser there.
func setupCodeRequired(r *http.Request) bool {
	setupCode.Lock()
	active := setupCode.code != ""
	setupCode.Unlock()
	host := hostOnly(r.Host)
	return active && (!directLoopback(r) || !listenLoopbackOnly() || host == "" || !isLoopbackHost(host))
}

// listenLoopbackOnly reports whether the server listens only on loopback.
func listenLoopbackOnly() bool {
	addr := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if addr == "" {
		port := strings.TrimSpace(os.Getenv("PORT"))
		if port == "" {
			port = "8080"
		}
		addr = "127.0.0.1:" + port
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false // ":8080" listens on every interface
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// directLoopback is true for a connection from the WRM host itself that no proxy forwarded.
func directLoopback(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	ip := net.ParseIP(hostOnly(r.RemoteAddr))
	return ip != nil && ip.IsLoopback()
}

// setupCodeMatches compares a typed code (case, spaces and dashes ignored) in constant time.
func setupCodeMatches(typed string) bool {
	norm := func(s string) string {
		return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	}
	setupCode.Lock()
	want := setupCode.code
	setupCode.Unlock()
	if want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(norm(typed)), []byte(norm(want))) == 1
}

// clearSetupCode retires the code after the first account was created.
func clearSetupCode() {
	setupCode.Lock()
	defer setupCode.Unlock()
	if setupCode.code == "" {
		return
	}
	setupCode.code = ""
	if setupCode.path != "" {
		os.Remove(setupCode.path)
	}
	if clusterOn() {
		db.Exec(`DELETE FROM app_settings WHERE key=?`, "_"+setupCodeSetting)
	}
}
