package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

// databaseDown answers a request that WRM can neither decide nor carry out now.
func databaseDown(w http.ResponseWriter, what string, err error) {
	log.Printf("%s: %v", what, err)
	jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
}

// errDatabaseDown is the text of a failed read for people; the cause stays in the chain.
type errDatabaseDown struct{ cause error }

func (e errDatabaseDown) Error() string { return databaseDownMessage }
func (e errDatabaseDown) Unwrap() error { return e.cause }

// ─── LISTS ───────────────────────────────────────────
//
// rows.Next also ends when the connection breaks: only rows.Err tells a short list from a
// complete one. eachRow, readRows and readIDs return that error. What decides about access, what
// is exported and what is deleted "because it is not in the list" is read with them.

func readRows[T any](query string, scan func(interface{ Scan(...interface{}) error }) (T, error), args ...interface{}) ([]T, error) {
	out := []T{}
	err := eachRow(query, func(sc rowScanner) error {
		v, err := scan(sc)
		if err == nil {
			out = append(out, v)
		}
		return err
	}, args...)
	return out, err
}

func readIDs(d dbHandle, query string, args ...interface{}) ([]int, error) {
	rows, err := d.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		list = append(list, id)
	}
	return list, rows.Err()
}

// replaceGrants stores who may use a credential or a proxy, and says who was added and removed.
func replaceGrants(table, column string, id int, users []int) (added, removed []int, err error) {
	begun, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer begun.Rollback()
	old, err := readIDs(begun, `DELETE FROM `+table+` WHERE `+column+`=? RETURNING user_id`, id)
	if err != nil {
		return nil, nil, err
	}
	for _, u := range users {
		if _, err := begun.Exec(`INSERT INTO `+table+` (`+column+`, user_id) VALUES (?,?)`, id, u); err != nil {
			return nil, nil, err
		}
		if !slices.Contains(old, u) {
			added = append(added, u)
		}
	}
	removed = slices.DeleteFunc(old, func(u int) bool { return slices.Contains(users, u) })
	return added, removed, begun.Commit()
}

// notFound is the error of a read of one row: msg when there is no such row, errDatabaseDown when
// WRM does not know.
func notFound(err error, msg string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New(msg)
	}
	return errDatabaseDown{err}
}

// loadConnectionRaw reads a connection by ID and decrypts its secrets. It never returns a
// connection without its route or its options: WRM would connect directly, or without a
// certificate check.
func loadConnectionRaw(connID int) (Connection, error) {
	var c Connection
	var uid *int
	err := db.QueryRow(`SELECT id,name,protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,jump_conn_id,web_path,key_id,credential_id,proxy_id FROM connections WHERE id=?`, connID).
		Scan(&c.ID, &c.Name, &c.Protocol, &c.Host, &c.Username, &c.AuthMethod, &c.Password, &c.PrivateKey, &c.KeyPath, &c.FolderID, &uid, &c.JumpID, &c.WebPath, &c.KeyID, &c.CredentialID, &c.ProxyID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("connection #%d: %v", connID, err)
		return Connection{}, errDatabaseDown{err}
	}
	if err != nil {
		return c, fmt.Errorf("connection not found")
	}
	if uid != nil {
		c.UserID = *uid
	}
	if c.Options, err = loadConnectionOptions(connID); err != nil {
		return Connection{}, err
	}
	if len(c.Options) == 0 {
		c.Options = nil
	}
	decryptConnectionSecrets(&c)
	if err := applyFolderDefaults(&c); err != nil {
		return Connection{}, err
	}
	return c, nil
}

// loadConnectionOptions reads the stored options of a connection. They include limits (a clipboard
// that is off, a certificate that is checked), so a failed read is an error and not "no options".
func loadConnectionOptions(connID int) (map[string]string, error) {
	var raw string
	err := db.QueryRow(`SELECT COALESCE(options,'') FROM connections WHERE id=?`, connID).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("options of connection #%d: %v", connID, err)
		return nil, errDatabaseDown{err}
	}
	out := map[string]string{}
	if raw != "" {
		json.Unmarshal([]byte(raw), &out)
	}
	return out, nil
}

// ─── FOLDER DEFAULTS ─────────────────────────────────
//
// A folder can carry a default jump host and a default proxy. Its connections (also new
// ones) use them unless they choose their own: connections.jump_conn_id / proxy_id are
// NULL for "as the folder", -1 for "none" and an id otherwise. Older binaries treat NULL
// and -1 as "none", so the database stays readable by them.

// applyFolderDefaults turns the stored choice of c (in JumpID / ProxyID) into the
// effective route, with the defaults of c's folder. On an error c has no valid route and must not
// be used.
func applyFolderDefaults(c *Connection) error {
	var fj, fp *int
	if c.FolderID != nil && c.UserID > 0 {
		err := db.QueryRow(`SELECT jump_conn_id, proxy_id FROM folders WHERE id=? AND user_id=?`, *c.FolderID, c.UserID).Scan(&fj, &fp)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("route of folder #%d: %v", *c.FolderID, err)
			return errDatabaseDown{err}
		}
	}
	resolveRouteDefaults(c, fj, fp)
	return nil
}

func resolveRouteDefaults(c *Connection, folderJump, folderProxy *int) {
	c.jumpRaw, c.proxyRaw = c.JumpID, c.ProxyID
	eff := func(raw, def *int, self int) (*int, bool) {
		if raw == nil {
			if def != nil && *def > 0 && *def != self {
				v := *def
				return &v, true
			}
			return nil, false
		}
		if *raw <= 0 {
			return nil, false
		}
		return raw, false
	}
	c.JumpID, c.jumpInherited = eff(c.jumpRaw, folderJump, c.ID)
	if c.proxyRaw == nil && folderProxy != nil && *folderProxy > 0 && isOwnTunnelProxy(*folderProxy, c.ID) {
		folderProxy = nil // the connection of a WRM tunnel proxy does not go through its own tunnel
	}
	c.ProxyID, c.proxyInherit = eff(c.proxyRaw, folderProxy, 0)
	if c.Protocol == "SERIAL" {
		c.JumpID, c.ProxyID, c.jumpInherited, c.proxyInherit = nil, nil, false, false
	}
}

// isOwnTunnelProxy: proxy proxyID is the WRM SOCKS tunnel of connection connID.
func isOwnTunnelProxy(proxyID, connID int) bool {
	if connID <= 0 {
		return false
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM proxies p JOIN connection_tunnels t ON t.id=p.tunnel_id WHERE p.id=? AND p.kind='wrm_tunnel' AND t.conn_id=?`, proxyID, connID).Scan(&n)
	return n > 0
}

// validateRoutesOf checks the effective routes of connections (after a folder default or
// a folder changed): jump host chains without loops, and a usable proxy.
func validateRoutesOf(userID int, ids []int) error {
	for _, id := range ids {
		c, err := loadConnectionRaw(id)
		if errors.As(err, &errDatabaseDown{}) {
			return err
		}
		if err != nil {
			continue
		}
		if _, err := jumpChain(c); err != nil {
			return fmt.Errorf("%s: %v", c.Name, err)
		}
		if err := validateProxyChoice(userID, id, &c); err != nil {
			return fmt.Errorf("%s: %v", c.Name, err)
		}
	}
	return nil
}

// folderDefaultsOf returns the folders of a user with their defaults.
func folderDefaultsOf(userID int) (map[int]Folder, error) {
	out := map[int]Folder{}
	err := eachRow(`SELECT id, name, jump_conn_id, proxy_id FROM folders WHERE user_id=?`, func(sc rowScanner) error {
		var f Folder
		err := sc.Scan(&f.ID, &f.Name, &f.JumpID, &f.ProxyID)
		out[f.ID] = f
		return err
	}, userID)
	return out, err
}

// Effective jump host / proxy of a row of connections c joined with folders f (SQL).
const (
	effJumpSQL  = `CASE WHEN c.protocol='SERIAL' THEN 0 WHEN c.jump_conn_id IS NULL THEN CASE WHEN f.jump_conn_id=c.id THEN 0 ELSE COALESCE(f.jump_conn_id,0) END WHEN c.jump_conn_id<0 THEN 0 ELSE c.jump_conn_id END`
	effProxySQL = `CASE WHEN c.protocol='SERIAL' THEN 0 WHEN c.proxy_id IS NULL THEN CASE WHEN EXISTS (SELECT 1 FROM proxies p JOIN connection_tunnels t ON t.id=p.tunnel_id
		WHERE p.id=f.proxy_id AND p.kind='wrm_tunnel' AND t.conn_id=c.id) THEN 0 ELSE COALESCE(f.proxy_id,0) END WHEN c.proxy_id<0 THEN 0 ELSE c.proxy_id END`
	folderJoin = `LEFT JOIN folders f ON f.id=c.folder_id AND f.user_id=c.user_id`
)

// loadConnection is loadConnectionRaw with the host normalised to host:port for dialing
// and a key of the key store or a vault credential resolved to the secret it points to.
func loadConnection(connID int) (Connection, error) {
	c, err := loadConnectionRaw(connID)
	if err != nil {
		return c, err
	}
	c.Host = ensurePort(c.Host, c.Protocol)
	resolveConnectionAuth(&c)
	return c, nil
}

func isFTP(c Connection) bool {
	p := strings.ToUpper(c.Protocol)
	return p == "FTP" || p == "FTPS"
}

func intPtrEq(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// truncateStr shortens s to at most n bytes without cutting a UTF-8 character.
func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// attachmentHeader builds a Content-Disposition value that is safe for any file name
// (quotes, non-ASCII characters, etc.).
func attachmentHeader(name string) string {
	v := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if v == "" {
		return `attachment; filename="download"`
	}
	return v
}

// joinRemote joins a remote directory and a name using forward slashes.
func joinRemote(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	return strings.TrimSuffix(dir, "/") + "/" + name
}

// ─── WEBSOCKET ORIGIN CHECK ──────────────────────────

// checkWSOrigin blocks cross-site WebSocket hijacking: the Origin host and port must match
// the Host (or X-Forwarded-Host) of the request. WRM_ALLOWED_ORIGINS can list extra origins;
// WRM_ALLOW_ANY_ORIGIN never disables this check for cookie-authenticated sockets.
func checkWSOrigin(r *http.Request) bool {
	return originAllowedMode(r, r.Header.Get("Origin"), false)
}

// defaultPort is the port a browser leaves out of an origin for the scheme.
func defaultPort(scheme string) string {
	switch strings.ToLower(scheme) {
	case "https", "wss":
		return "443"
	case "http", "ws":
		return "80"
	}
	return ""
}

// originHostPort splits an Origin/Referer URL into lower-case host and port, filling in the
// scheme's default port.
func originHostPort(origin string) (scheme, host, port string, ok bool) {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	scheme = strings.ToLower(u.Scheme)
	host = strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	port = u.Port()
	if port == "" {
		port = defaultPort(scheme)
	}
	return scheme, host, port, host != ""
}

// selfHostMatches reports whether one Host/X-Forwarded-Host value names the origin. The port
// counts: browsers send cookies to every port of a host, so another service on the same host
// (for example a web interface published through a WRM tunnel on 0.0.0.0) must not count as
// WRM. A value without a port (a reverse proxy passing `Host $host`) matches an origin on the
// scheme's default port, or on the port in X-Forwarded-Port.
func selfHostMatches(r *http.Request, value, oScheme, oHost, oPort string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	h, p, err := net.SplitHostPort(value)
	if err != nil {
		h, p = value, ""
	}
	if strings.ToLower(strings.Trim(h, "[]")) != oHost {
		return false
	}
	if p != "" {
		return p == oPort
	}
	if oPort == defaultPort(oScheme) {
		return true
	}
	xfp := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Port"), ",")[0])
	return xfp != "" && xfp == oPort
}

// originAllowed reports whether an Origin/Referer URL belongs to this server (API CSRF check;
// WRM_ALLOW_ANY_ORIGIN=1 is an explicit compatibility switch for that check only).
func originAllowed(r *http.Request, origin string) bool {
	return originAllowedMode(r, origin, true)
}

func originAllowedMode(r *http.Request, origin string, allowAny bool) bool {
	if origin == "" || (allowAny && os.Getenv("WRM_ALLOW_ANY_ORIGIN") == "1") {
		return true
	}
	oScheme, oHost, oPort, ok := originHostPort(origin)
	if !ok {
		return false
	}
	if selfHostMatches(r, r.Host, oScheme, oHost, oPort) {
		return true
	}
	for _, part := range strings.Split(r.Header.Get("X-Forwarded-Host"), ",") {
		if selfHostMatches(r, part, oScheme, oHost, oPort) {
			return true
		}
	}
	for _, allowed := range strings.Split(os.Getenv("WRM_ALLOWED_ORIGINS"), ",") {
		a := strings.TrimSpace(allowed)
		if a == "" {
			continue
		}
		if strings.Contains(a, "://") {
			// A full origin: scheme, host and port must all match.
			if s, h, p, ok := originHostPort(a); ok && s == oScheme && h == oHost && p == oPort {
				return true
			}
		} else if strings.ToLower(hostOnly(a)) == oHost {
			// A bare host name keeps its old meaning: any port of that host.
			return true
		}
	}
	// Both values come from request headers: strip line breaks so they cannot forge log lines.
	oneLine := strings.NewReplacer("\n", "", "\r", "")
	log.Printf("Cross-origin request rejected: %q (host %q). Behind a reverse proxy pass the port too (proxy_set_header Host $http_host, or X-Forwarded-Port), or list the origin in WRM_ALLOWED_ORIGINS", oneLine.Replace(origin), oneLine.Replace(r.Host))
	return false
}

func hostOnly(hp string) string {
	if h, _, err := net.SplitHostPort(hp); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(hp, "[]")
}

// browserURL is the address to open in a browser for a listen address such as ":8080".
func browserURL(addr string, tls bool) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/"
}

// ─── LOGIN RATE LIMITING ─────────────────────────────

//
// A password or code is counted before it is checked and taken back when it was right.
// Requests that run at the same time therefore cannot overtake the counter while the slow
// password hash is computed.

// loginAttempt counts the failures of one address, by the account they were for: a right
// password takes back only its own, so an account of the attacker cannot clear the others.
type loginAttempt struct {
	fails       map[string]int
	first       time.Time
	lockedUntil time.Time
}

func (a *loginAttempt) total() (n int) {
	for _, f := range a.fails {
		n += f
	}
	return n
}

var (
	loginAttempts   = map[string]*loginAttempt{}
	loginAttemptsMu sync.Mutex
)

// Per IP address; accounts additionally lock after login_max_failures (policy).
const (
	loginMaxFails   = 20
	loginFailWindow = 10 * time.Minute
	loginLockout    = 5 * time.Minute

	accountLockout = 15 * time.Minute
)

// attemptLimit is the limit of one key: an address, or a name that belongs to no account.
type attemptLimit struct {
	max             int
	window, lockout time.Duration
}

func addressLimit() attemptLimit { return attemptLimit{loginMaxFails, loginFailWindow, loginLockout} }

func nameLimit() attemptLimit {
	return attemptLimit{settingInt("login_max_failures"), accountLockout, accountLockout}
}

// loginBlocked reports whether the IP (or another key) is temporarily locked out and for how long.
func loginBlocked(ip string) (bool, time.Duration) {
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	a := loginAttempts[ip]
	if a == nil {
		return false, 0
	}
	if d := time.Until(a.lockedUntil); d > 0 {
		return true, d
	}
	return false, 0
}

// attemptStart counts one attempt of account under key; a wait above 0 refuses it.
func attemptStart(key, account string, l attemptLimit) (wait time.Duration) {
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	now := time.Now()
	over := func(a *loginAttempt) bool {
		if a.lockedUntil.IsZero() {
			return now.Sub(a.first) > l.window
		}
		return !now.Before(a.lockedUntil)
	}
	if len(loginAttempts) > 20000 { // bound memory under a distributed attack
		for k, a := range loginAttempts {
			if over(a) {
				delete(loginAttempts, k)
			}
		}
	}
	a := loginAttempts[key]
	if a == nil || over(a) {
		a = &loginAttempt{fails: map[string]int{}, first: now}
		loginAttempts[key] = a
	}
	if d := a.lockedUntil.Sub(now); d > 0 {
		return d
	}
	a.fails[account]++
	if a.total() >= l.max {
		a.lockedUntil = now.Add(l.lockout)
	}
	return 0
}

// attemptBack takes attempts of account back: one that was no guess, or all when it was right.
func attemptBack(key, account string, l attemptLimit, all bool) {
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	a := loginAttempts[key]
	if a == nil {
		return
	}
	if a.fails[account]--; all || a.fails[account] <= 0 {
		delete(a.fails, account)
	}
	if n := a.total(); n == 0 {
		delete(loginAttempts, key)
	} else if n < l.max {
		a.lockedUntil = time.Time{}
	}
}

// recordLoginResult counts a failure that belongs to no account, or clears an address.
func recordLoginResult(ip string, success bool) {
	if !success {
		attemptStart(ip, "", addressLimit())
		return
	}
	loginAttemptsMu.Lock()
	delete(loginAttempts, ip)
	loginAttemptsMu.Unlock()
}

// guess is one password or code that somebody enters, counted for the address and for the
// account (for a name without an account: for the name). Use it like this:
//
//	g, refused := startGuess(r, name, u)
//	if refused != "" { 429 }
//	defer g.end()            // without right or wrong it was no guess and is taken back
//	... g.wrong(reason) or g.right()
type guess struct {
	r       *http.Request
	u       *userRow
	ip      string
	account string
	lock    string // the lock this attempt put on the account
	settled bool
	// a confirmation in a sign-in session (startConfirm):
	session int
	counted bool // it is in the count of the account's confirmations
	ended   bool // it was wrong and the last one allowed: the session was ended
}

func startGuess(r *http.Request, name string, u *userRow) (*guess, string) {
	g := &guess{r: r, u: u, ip: clientIP(r), account: strings.ToLower(truncateStr(ldapLoginName(name), 200))}
	if wait := attemptStart(g.ip, g.account, addressLimit()); wait > 0 {
		return nil, fmt.Sprintf("Too many failed attempts. Try again in %d s.", int(wait.Seconds())+1)
	}
	wait := time.Duration(0)
	if u == nil {
		wait = attemptStart(nameKey(g.account), g.account, nameLimit())
	} else {
		var err error
		if wait, g.lock, err = accountAttempt(u.ID); err != nil {
			log.Printf("sign-in limit: %v", err)
			return nil, "The database cannot be read. Try again."
		}
	}
	if wait > 0 {
		return nil, fmt.Sprintf("Account temporarily locked after repeated failed sign-ins. Try again in %d min or ask an administrator.", int(wait.Minutes())+1)
	}
	return g, ""
}

// startConfirm is startGuess for somebody who is signed in and enters the password or a code to
// confirm an action. It counts for this sign-in session and not for the sign-in page: somebody
// who guesses there must not keep an administrator from a lockdown, and a session that guesses
// here ends after login_max_failures wrong tries (wrong). When an account had that many in all of
// its sessions together, sessions that are newer than the lockout time wait: a way to sign in
// without the password (a directory) does not give new tries.
func startConfirm(r *http.Request, u *userRow) (*guess, string) {
	s, err := lookupSession(r)
	if err != nil || s.UserID != u.ID {
		return startGuess(r, u.Username, u)
	}
	g := &guess{r: r, u: u, ip: clientIP(r), session: s.ID}
	refused := func(wait time.Duration) (*guess, string) {
		return nil, fmt.Sprintf("Too many wrong confirmations. Try again in %d min.", int(wait.Minutes())+1)
	}
	if wait := attemptStart(confirmKey(s.ID), "", nameLimit()); wait > 0 {
		return refused(wait)
	}
	wait := attemptStart(confirmUserKey(u.ID), "", nameLimit())
	if g.counted = wait == 0; !g.counted {
		var created string
		db.QueryRow(`SELECT created_at FROM auth_sessions WHERE id=?`, s.ID).Scan(&created)
		if at, ok := parseTS(created); !ok || time.Since(at) < accountLockout {
			attemptBack(confirmKey(s.ID), "", nameLimit(), false)
			return refused(wait)
		}
	}
	return g, ""
}

func confirmKey(sessionID int) string  { return "confirm:" + strconv.Itoa(sessionID) }
func confirmUserKey(userID int) string { return "confirm-user:" + strconv.Itoa(userID) }

// confirmBack takes the attempt back; a right one clears the counts.
func (g *guess) confirmBack(right bool) {
	attemptBack(confirmKey(g.session), "", nameLimit(), right)
	if g.counted {
		attemptBack(confirmUserKey(g.u.ID), "", nameLimit(), right)
	}
}

func nameKey(name string) string { return "name:" + name }

// accountAttempt counts one attempt on an account in a single statement. With the last allowed
// one it locks the account; the caller lifts that lock again when the password was right.
func accountAttempt(userID int) (wait time.Duration, lock string, err error) {
	now := time.Now().UTC()
	lock = now.Add(accountLockout).Format(time.RFC3339)
	limit := settingInt("login_max_failures")
	res, err := db.Exec(`UPDATE users SET locked_until=CASE WHEN failed_logins+1>=? THEN ? ELSE '' END, failed_logins=CASE WHEN failed_logins+1>=? THEN 0 ELSE failed_logins+1 END
		WHERE id=? AND COALESCE(locked_until,'')<=?`, limit, lock, limit, userID, now.Format(time.RFC3339))
	if err != nil {
		return 0, "", err
	}
	var until string
	if err := db.QueryRow(`SELECT COALESCE(locked_until,'') FROM users WHERE id=?`, userID).Scan(&until); err != nil {
		return 0, "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		if until != lock {
			lock = ""
		}
		return 0, lock, err
	}
	t, _ := parseTS(until)
	return max(time.Until(t), time.Second), "", nil
}

func (g *guess) wrong(reason string) {
	g.settled = true
	if g.session > 0 {
		if last, _ := loginBlocked(confirmKey(g.session)); last {
			g.ended = true
			endSignIns("Too many wrong confirmations", `DELETE FROM auth_sessions WHERE id=? RETURNING id`, g.session)
			auditLogAs(g.r, g.u.ID, g.u.Username, "auth.confirm_signed_out", "", map[string]string{"reason": reason})
		}
		return
	}
	if blocked, _ := loginBlocked(g.ip); blocked {
		log.Printf("Login locked for %s for %s after repeated failures", g.ip, loginLockout)
	}
	uid, name, locked := 0, g.account, g.lock != ""
	if g.u != nil {
		uid, name = g.u.ID, g.u.Username
	} else {
		locked, _ = loginBlocked(nameKey(g.account))
	}
	if locked {
		auditLogAs(g.r, uid, name, "auth.account_locked", "", map[string]string{"minutes": "15", "reason": reason})
	}
}

func (g *guess) right() {
	g.settled = true
	if g.session > 0 {
		g.confirmBack(true)
		return
	}
	attemptBack(g.ip, g.account, addressLimit(), true)
	if g.u == nil {
		attemptBack(nameKey(g.account), g.account, nameLimit(), true)
		return
	}
	db.Exec(`UPDATE users SET failed_logins=0, locked_until='' WHERE id=?`, g.u.ID)
}

func (g *guess) end() {
	if g.settled {
		return
	}
	g.settled = true
	if g.session > 0 {
		g.confirmBack(false)
		return
	}
	attemptBack(g.ip, g.account, addressLimit(), false)
	switch {
	case g.u == nil:
		attemptBack(nameKey(g.account), g.account, nameLimit(), false)
	case g.lock != "":
		db.Exec(`UPDATE users SET failed_logins=?, locked_until='' WHERE id=? AND locked_until=?`, settingInt("login_max_failures")-1, g.u.ID, g.lock)
	default:
		db.Exec(`UPDATE users SET failed_logins=failed_logins-1 WHERE id=? AND failed_logins>0`, g.u.ID)
	}
}

// ─── ERROR CLASSIFICATION ────────────────────────────

func isConnLostErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sftp.ErrSSHFxConnectionLost) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	s := err.Error()
	for _, frag := range []string{"connection lost", "broken pipe", "connection reset", "use of closed network connection", "EOF"} {
		if strings.Contains(s, frag) {
			return true
		}
	}
	return false
}

// loadFolders lists a user's folders with their defaults and the names they point to.
func loadFolders(userID int) []Folder {
	out, err := readFolders(userID)
	if err != nil {
		log.Printf("folders: %v", err)
	}
	return out
}

// readFolders is loadFolders for what must know every folder.
func readFolders(userID int) ([]Folder, error) {
	out := []Folder{}
	err := eachRow(`SELECT f.id, f.name, f.parent_id, f.jump_conn_id, f.proxy_id, f.sort_order, f.auto_sort, COALESCE(j.name,''), COALESCE(p.name,'') FROM folders f
		LEFT JOIN connections j ON j.id=f.jump_conn_id LEFT JOIN proxies p ON p.id=f.proxy_id WHERE f.user_id=? ORDER BY f.sort_order, f.name COLLATE NOCASE, f.id`, func(sc rowScanner) error {
		var f Folder
		var auto int
		err := sc.Scan(&f.ID, &f.Name, &f.ParentID, &f.JumpID, &f.ProxyID, &f.SortOrder, &auto, &f.JumpName, &f.ProxyName)
		if err == nil {
			f.AutoSort = auto == 1
			out = append(out, f)
		}
		return err
	}, userID)
	labels := visualLabelsFor("folder")
	for i := range out {
		out[i].Path = folderPath(out, out[i].ID)
		out[i].Label = labels[out[i].ID]
	}
	return out, err
}

// validateFolderDefaults checks the default jump host and proxy of a folder.
func validateFolderDefaults(userID int, f *Folder) error {
	if err := validateVisualLabel(f.Label); err != nil {
		return err
	}
	if err := validateFolderParent(userID, f); err != nil {
		return err
	}
	if f.JumpID != nil && *f.JumpID <= 0 {
		f.JumpID = nil
	}
	if f.ProxyID != nil && *f.ProxyID <= 0 {
		f.ProxyID = nil
	}
	if f.JumpID != nil {
		var temp string
		db.QueryRow(`SELECT COALESCE(temp_until,'') FROM connections WHERE id=?`, *f.JumpID).Scan(&temp)
		if temp != "" {
			return fmt.Errorf("a quick connection cannot be a folder's default jump host: save it first")
		}
	}
	if err := validateJump(userID, 0, f.JumpID); err != nil {
		return err
	}
	if f.ProxyID == nil {
		return nil
	}
	p, err := loadProxy(*f.ProxyID)
	if errors.As(err, &errDatabaseDown{}) {
		return err
	}
	if err != nil || !proxyAccessible(p, userID) {
		return fmt.Errorf("proxy not found")
	}
	if f.JumpID != nil && p.Kind == "wrm_tunnel" {
		return fmt.Errorf("a WRM tunnel proxy runs on the WRM server: it cannot be combined with a jump host")
	}
	if f.JumpID != nil && p.OwnerID != userID && p.HasPassword {
		return fmt.Errorf("proxy %q is shared with a password: it cannot be reached through your own jump hosts", p.Name)
	}
	return nil
}

// updateFolder implements PUT /api/folders/{id}: name and defaults.
func updateFolder(w http.ResponseWriter, r *http.Request, userID, id int) {
	var f Folder
	var raw map[string]json.RawMessage
	if json.NewDecoder(r.Body).Decode(&raw) != nil || json.Unmarshal(jsonMarshal(raw), &f) != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	var cur Folder
	if err := db.QueryRow(`SELECT name, parent_id, jump_conn_id, proxy_id FROM folders WHERE id=? AND user_id=?`, id, userID).Scan(&cur.Name, &cur.ParentID, &cur.JumpID, &cur.ProxyID); err != nil {
		databaseDown(w, "read a folder", err)
		return
	}
	if _, present := raw["parent_id"]; !present {
		f.ParentID = cur.ParentID
	}
	f.ID = id
	f.Name = truncateStr(strings.TrimSpace(f.Name), 120)
	if f.Name == "" {
		jsonError(w, "Name required", 400)
		return
	}
	if err := validateFolderDefaults(userID, &f); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	routeChanged := !intPtrEq(f.JumpID, cur.JumpID) || !intPtrEq(f.ProxyID, cur.ProxyID)
	var inheriting []int
	if routeChanged {
		if err := eachRow(`SELECT id FROM connections WHERE folder_id=? AND user_id=? AND (jump_conn_id IS NULL OR proxy_id IS NULL)`, func(sc rowScanner) error {
			var cid int
			err := sc.Scan(&cid)
			inheriting = append(inheriting, cid)
			return err
		}, id, userID); err != nil {
			databaseDown(w, "read the connections of a folder", err)
			return
		}
	}
	if !jitGuarded(w, r, userID, func(ix *jitIndex) { ix.moveFolder(id, f.ParentID) }) {
		return
	}
	if movedPasswords(userID, inheriting, func(c *Connection) error { resolveRouteDefaults(c, f.JumpID, f.ProxyID); return nil }) && !confirmSavedSecretMove(w, r) {
		return
	}
	if _, err := db.Exec(`UPDATE folders SET name=?, parent_id=?, jump_conn_id=?, proxy_id=? WHERE id=? AND user_id=?`, f.Name, f.ParentID, f.JumpID, f.ProxyID, id, userID); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	saveVisualLabel(db, "folder", id, userID, f.Label)
	autoSortFolders(userID)
	changed := []string{}
	if f.Name != cur.Name {
		changed = append(changed, "name")
	}
	if !intPtrEq(f.ParentID, cur.ParentID) {
		changed = append(changed, "parent")
	}
	if routeChanged {
		// The connections that inherit the new defaults must still have a valid route.
		if err := validateRoutesOf(userID, inheriting); err != nil {
			db.Exec(`UPDATE folders SET name=?, parent_id=?, jump_conn_id=?, proxy_id=? WHERE id=? AND user_id=?`, cur.Name, cur.ParentID, cur.JumpID, cur.ProxyID, id, userID)
			jsonError(w, "Not saved: the folder defaults would break connection "+err.Error(), 400)
			return
		}
	}
	if !intPtrEq(f.JumpID, cur.JumpID) {
		changed = append(changed, "default_jump")
	}
	if !intPtrEq(f.ProxyID, cur.ProxyID) {
		changed = append(changed, "default_proxy")
	}
	if len(changed) > 0 {
		auditLog(r, userID, "folder.updated", f.Name, map[string]interface{}{"folder_id": id, "changed": changed, "default_jump": f.JumpID, "default_proxy": f.ProxyID})
	}
	if routeChanged {
		// Connections that inherit the defaults now take another route.
		for _, cid := range inheriting {
			tunnelMgr.restartConn(cid)
		}
		statusMon.poke()
	}
	revalidateFolderShares(userID) // the folder may have left a shared subtree
	for _, x := range loadFolders(userID) {
		if x.ID == id {
			jsonOK(w, x)
			return
		}
	}
	jsonOK(w, f)
}
