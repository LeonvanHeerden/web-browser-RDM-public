package main

import (
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// ─── SSH HOST KEY VERIFICATION ───────────────────────
//
// Like OpenSSH's known_hosts: the first key a server presents is remembered (trust on
// first use) and every later connection must present the same key. A different key is
// refused as a possible man-in-the-middle attack until the owner of the connection or an
// administrator accepts the new key. Policies (Admin → Policies → host_key_policy):
//   tofu   – remember new hosts automatically (default)
//   strict – unknown hosts must be approved first
//   off    – no verification (not recommended)

type hostKeyError struct {
	Kind     string `json:"kind"` // "mismatch" | "unknown"
	Host     string `json:"host"`
	KeyType  string `json:"key_type"`
	Expected string `json:"expected,omitempty"`
	Got      string `json:"fingerprint"`
}

func (e *hostKeyError) Error() string {
	if e.Kind == "mismatch" {
		return fmt.Sprintf("HOST KEY VERIFICATION FAILED for %s: the server presented %s %s but %s was expected. "+
			"This can be a man-in-the-middle attack. If the server was reinstalled, accept the new key.", e.Host, e.KeyType, e.Got, e.Expected)
	}
	return fmt.Sprintf("Unknown host %s (%s %s). The host key must be approved before connecting.", e.Host, e.KeyType, e.Got)
}

type pendingHostKey struct {
	key    []byte // wire format for SSH, DER leaf certificate for TLS
	kind   string
	userID int  // requesting user (0 = internal/shared probe, e.g. pinned TLS)
	own    bool // seen on a route of that user: accepted for their connections only
	route  string
	seen   time.Time
}

var pendingHostKeys = struct {
	sync.Mutex
	m map[string]pendingHostKey // host|fingerprint → key
}{m: map[string]pendingHostKey{}}

func rememberPendingKey(host, fp string, key []byte, kind string, userID int, own bool, route string) {
	pendingHostKeys.Lock()
	defer pendingHostKeys.Unlock()
	for k, v := range pendingHostKeys.m {
		if time.Since(v.seen) > time.Hour {
			delete(pendingHostKeys.m, k)
		}
	}
	pendingHostKeys.m[host+"|"+fp] = pendingHostKey{key: key, kind: kind, userID: userID, own: own, route: route, seen: time.Now()}
}

const viewHostKey = "host_key" // []pendingKeyThere: the pending key Key (host|fingerprint)

// pendingKeyThere is a pendingHostKey on its way between nodes.
type pendingKeyThere struct {
	Key   []byte `json:"key"`
	Kind  string `json:"kind"`
	User  int    `json:"user"`
	Own   bool   `json:"own"`
	Route string `json:"route"`
}

func init() {
	nodeViews[viewHostKey] = func(o nodeOrder) interface{} {
		pendingHostKeys.Lock()
		defer pendingHostKeys.Unlock()
		if k, ok := pendingHostKeys.m[o.Key]; ok {
			return []pendingKeyThere{{k.key, k.kind, k.userID, k.own, k.route}}
		}
		return []pendingKeyThere{}
	}
}

// pendingKeyOf finds a key that waits to be accepted. With several nodes the connection was tried
// where the owner of a share is at home; the member's or administrator's page can be elsewhere.
func pendingKeyOf(name string) (pendingHostKey, bool) {
	pendingHostKeys.Lock()
	pk, found := pendingHostKeys.m[name]
	pendingHostKeys.Unlock()
	if !found && clusterOn() {
		for _, k := range fromEveryNode[pendingKeyThere](nodeOrder{Do: viewHostKey, Key: name}) {
			return pendingHostKey{key: k.Key, kind: k.Kind, userID: k.User, own: k.Own, route: k.Route}, true
		}
	}
	return pk, found
}

// normalizeHostKeyHost is the normal form of host:port, the same for every spelling that reaches
// the same address: lower case, no dot at the end, an IP in its shortest form (an IPv4 address
// written as IPv6 is the IPv4 address), the port as a number.
func normalizeHostKeyHost(hostport string) string {
	h, p, err := net.SplitHostPort(hostport)
	if err != nil {
		return strings.ToLower(hostport)
	}
	if n, err := net.LookupPort("tcp", p); err == nil { // "022", "+22" and "ssh" are 22
		p = strconv.Itoa(n)
	}
	return net.JoinHostPort(normalizeHost(h), p)
}

func normalizeHost(h string) string {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Unmap().String()
	}
	// The spellings of an IPv4 address that the C library accepts: 10.1, 0x0a000001, 012.0.0.1
	parts, addr := strings.Split(h, "."), uint64(0)
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 0, 32)
		last := i == len(parts)-1
		if err != nil || strings.HasPrefix(part, "0b") || strings.HasPrefix(part, "0o") || strings.Contains(part, "_") || len(parts) > 4 || !last && n > 255 || last && n >= 1<<(8*(5-len(parts))) {
			return h
		}
		if last {
			addr |= n
		} else {
			addr |= n << (8 * (3 - i))
		}
	}
	return netip.AddrFrom4([4]byte{byte(addr >> 24), byte(addr >> 16), byte(addr >> 8), byte(addr)}).String()
}

// normalizeKnownHost is normalizeHostKeyHost for a name in known_hosts, which can have a kind
// or a user in front ("rdp://…", "user-5://…").
func normalizeKnownHost(name string) string {
	i := strings.LastIndex(name, "://") + 1
	if i > 0 {
		i += len("//")
	}
	return strings.ToLower(name[:i]) + normalizeHostKeyHost(name[i:])
}

// initHostKeySchema (called from initDB) adds the column route and gives names stored before
// v14.54.0 the normal form, so that they are still found. Where both spellings exist, the
// normal one counts.
func initHostKeySchema() {
	db.Exec(`ALTER TABLE known_hosts ADD COLUMN route TEXT NOT NULL DEFAULT ''`) // fails when it exists
	names := map[int]string{}
	if err := eachRow(`SELECT id, host FROM known_hosts`, func(sc rowScanner) error {
		var id int
		var host string
		err := sc.Scan(&id, &host)
		if n := normalizeKnownHost(host); n != host {
			names[id] = n
		}
		return err
	}); err != nil {
		log.Printf("read known hosts: %v", err)
	}
	for id, name := range names {
		if _, err := db.Exec(`UPDATE known_hosts SET host=? WHERE id=? AND NOT EXISTS (SELECT 1 FROM known_hosts WHERE host=?)`, name, id, name); err != nil {
			log.Printf("rename known host: %v", err)
		}
	}
}

type storedHostKey struct {
	ID          int
	KeyType     string
	Fingerprint string
	Key         string
	Route       string // "" = the server itself showed it; else the routes it was seen on (keyRoute)
}

// readHostKey returns nil only when WRM knows no key for host. A key that could not be read is an
// error: "unknown" would trust whatever the server shows now.
func readHostKey(host string) (*storedHostKey, error) {
	var k storedHostKey
	err := db.QueryRow(`SELECT id, key_type, fingerprint, public_key, route FROM known_hosts WHERE host=?`, host).Scan(&k.ID, &k.KeyType, &k.Fingerprint, &k.Key, &k.Route)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &k, nil
}

// lookupHostKey is readHostKey for callers to whom an unreadable key is as good as none.
func lookupHostKey(host string) (*storedHostKey, bool) {
	k, err := readHostKey(host)
	return k, err == nil && k != nil
}

const insertHostKeySQL = `INTO known_hosts (host, key_type, fingerprint, public_key, first_seen, last_seen, added_by, route) VALUES (?,?,?,?,?,?,?,?)`

func hostKeyValues(host, keyType, fp string, key []byte, by, route string) []interface{} {
	now := nowRFC()
	return []interface{}{host, keyType, fp, base64.StdEncoding.EncodeToString(key), now, now, by, route}
}

// storeHostKey stores an accepted key, also instead of the one WRM trusted.
func storeHostKey(host, keyType, fp string, key []byte, by, route string) error {
	_, err := db.Exec(`INSERT `+insertHostKeySQL+`
		ON CONFLICT(host) DO UPDATE SET key_type=excluded.key_type, fingerprint=excluded.fingerprint, public_key=excluded.public_key,
		first_seen=excluded.first_seen, last_seen=excluded.last_seen, added_by=excluded.added_by, route=excluded.route`,
		hostKeyValues(host, keyType, fp, key, by, route)...)
	return err
}

// addHostKey stores the first key of a host; false: there is one already, and it stays.
func addHostKey(host, keyType, fp string, key []byte, by, route string) (bool, error) {
	res, err := db.Exec(`INSERT OR IGNORE `+insertHostKeySQL, hostKeyValues(host, keyType, fp, key, by, route)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ─── WHOSE HOST KEY ──────────────────────────────────
//
// A trusted key counts for every WRM user, so the first key WRM sees for an address must come
// from that address. That holds when WRM connects itself or through a proxy of an
// administrator. A jump host or a proxy of an ordinary user can present any server under any
// address: what is seen there is remembered as user-<id>://host:port and only counts for that
// user's connections. (A binary before v14.54.0 does not find such rows and learns the key again.)

// userHostKey is the name of a host key that only counts for one user's connections.
func userHostKey(userID int, host string) string {
	return "user-" + strconv.Itoa(userID) + "://" + host
}

// hostKeyRoute says who decided which server answers for c. own: a jump host or proxy that an
// ordinary user chose. route names the route when the user of c chose who answers there: a jump
// host or proxy of their own, for an administrator every one. A key that was only seen on such a
// route does not prove that another route leads to the same server (hostKeyProves). "" = WRM
// reached the server itself or through what an administrator set up.
func hostKeyRoute(c Connection) (own bool, route string, err error) {
	if c.UserID <= 0 || !needsRoute(c) {
		return false, "", nil
	}
	admin, err := readIsAdmin(c.UserID)
	if err != nil {
		return false, "", err
	}
	switch {
	case admin:
	case derefInt(c.JumpID) > 0:
		own = true
	default:
		var byAdmin int
		err := db.QueryRow(`SELECT COALESCE(u.is_admin,0) FROM proxies p LEFT JOIN users u ON u.id=p.owner_id AND u.disabled=0 WHERE p.id=?`, *c.ProxyID).Scan(&byAdmin)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, "", err
		}
		own = byAdmin == 0
	}
	if own || admin {
		route = fmt.Sprintf("j%dp%d", derefInt(c.JumpID), derefInt(c.ProxyID))
	}
	return own, route, nil
}

// keyRoute is the route of hostKeyRoute; one that cannot be read is no route a key was seen on.
func keyRoute(c Connection) string {
	_, route, err := hostKeyRoute(c)
	if err != nil {
		return "unknown"
	}
	return route
}

// seen notes that the key was shown on a route.
func (k storedHostKey) seen(route string) {
	routes := strings.Fields(k.Route)
	switch {
	case len(routes) == 0 || slices.Contains(routes, route):
		route = k.Route
	case route != "":
		route = strings.Join(append(routes, route), " ")
	}
	db.Exec(`UPDATE known_hosts SET last_seen=?, route=? WHERE id=?`, time.Now().UTC().Format(time.RFC3339), route, k.ID)
}

// trustedHostKeys returns the keys that count for connection c at host: the user's own one
// (only on a route of their own) and the one for everybody.
func trustedHostKeys(c Connection, host string, own bool) ([]storedHostKey, error) {
	names := []string{host}
	if own {
		names = []string{userHostKey(c.UserID, host), host}
	}
	out := []storedHostKey{}
	for _, n := range names {
		k, err := readHostKey(n)
		if err != nil {
			return nil, err
		}
		if k != nil {
			out = append(out, *k)
		}
	}
	return out, nil
}

// checkHostKey compares the key (or certificate) a server showed with the trusted ones, and
// trusts a first one when the policy and mayTrust allow it. onNew is called when it did. Without
// the database WRM connects to no server: it could neither compare the key nor remember it.
func checkHostKey(c Connection, host, kind, fp string, key []byte, mayTrust bool, onNew func(string)) error {
	unreadable := func(err error) error {
		logLine("host key of %s: %v", host, err)
		return fmt.Errorf("the trusted host key of %s could not be read or stored, because WRM's database did not answer; WRM did not sign in to the server, try again", host)
	}
	own, route, err := hostKeyRoute(c)
	if err != nil {
		return unreadable(err)
	}
	known, err := trustedHostKeys(c, host, own)
	if err != nil {
		return unreadable(err)
	}
	who := usernameOf(c.UserID)
	if len(known) == 0 {
		if getSetting("host_key_policy") == "strict" || !mayTrust {
			rememberPendingKey(host, fp, key, kind, c.UserID, own, route)
			return &hostKeyError{Kind: "unknown", Host: host, KeyType: kind, Got: fp}
		}
		name, details := host, map[string]string{"fingerprint": fp, "type": kind, "how": "first use"}
		if own {
			name, details["only_for"] = userHostKey(c.UserID, host), who
		}
		added, err := addHostKey(name, kind, fp, key, "tofu", route)
		if err != nil {
			return unreadable(err)
		}
		if added {
			auditLogAs(nil, c.UserID, who, "hostkey.trusted", host, details)
			if onNew != nil {
				onNew(fp)
			}
			return nil
		}
		// Another connection stored its key in the meantime: that one counts now.
		if known, err = trustedHostKeys(c, host, own); err != nil {
			return unreadable(err)
		} else if len(known) == 0 {
			return unreadable(errors.New("the key was removed again"))
		}
	}
	for _, k := range known {
		if k.Fingerprint == fp && k.Key == base64.StdEncoding.EncodeToString(key) {
			k.seen(route)
			return nil
		}
	}
	rememberPendingKey(host, fp, key, kind, c.UserID, own, route)
	auditLogAs(nil, c.UserID, who, "hostkey.mismatch", host, map[string]string{"expected": known[0].Fingerprint, "got": fp})
	return &hostKeyError{Kind: "mismatch", Host: host, KeyType: kind, Expected: known[0].Fingerprint, Got: fp}
}

// hostKeyAlgorithmsFor keeps the server on the key type we already know, so a server with
// several host keys does not trigger a false "key changed" warning.
func hostKeyAlgorithmsFor(keyType string) []string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	case "":
		return nil
	}
	return []string{keyType}
}

// canAutoTrustHost says whether a first-use host key may be stored without an explicit
// accept: the owner of a connection to that host, or an administrator. A user must not be
// able to seed trust for a host that belongs to someone else.
func canAutoTrustHost(userID int, host string) bool {
	if userID <= 0 {
		return true // internal probes and command-line helpers
	}
	return isAdminUser(userID) || userOwnsConnectionToHost(userID, host) || userOwnsBMCHost(userID, host)
}

// userOwnsBMCHost reports whether the user has a connection whose BMC SSH address is host.
// The BMC console dials the BMC address (not the server), so it is a separate ownership
// check from the connection's own host.
func userOwnsBMCHost(userID int, host string) bool {
	rows, err := db.Query(`SELECT bmc FROM connections WHERE user_id=? AND COALESCE(bmc,'')<>''`, userID)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		var b bmcConfig
		if json.Unmarshal([]byte(raw), &b) != nil || strings.TrimSpace(b.Host) == "" {
			continue
		}
		if normalizeHostKeyHost(bmcSSHAddr(b)) == host {
			return true
		}
	}
	return false
}

// sshHostKeyCallback verifies the server key. onNew is called when a new key was trusted.
func sshHostKeyCallback(c Connection, onNew func(fp string)) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if getSetting("host_key_policy") == "off" {
			return nil
		}
		host := normalizeHostKeyHost(c.Host)
		return checkHostKey(c, host, key.Type(), ssh.FingerprintSHA256(key), key.Marshal(), canAutoTrustHost(c.UserID, host), onNew)
	}
}

// sshClientConfig builds the client configuration used for every SSH connection.
func sshClientConfig(c Connection, am []ssh.AuthMethod, onNew func(string)) *ssh.ClientConfig {
	cfg := &ssh.ClientConfig{
		User: c.Username, Auth: am,
		HostKeyCallback: sshHostKeyCallback(c, onNew),
		Timeout:         15 * time.Second,
	}
	if getSetting("host_key_policy") != "off" {
		own, _, err := hostKeyRoute(c)
		var known []storedHostKey
		if err == nil {
			known, err = trustedHostKeys(c, normalizeHostKeyHost(c.Host), own)
		}
		if err != nil {
			// Without the key types WRM knows, the server could show another key of its own, and
			// that would look like an attack.
			logLine("host key of %s: %v", c.Host, err)
			cfg.HostKeyCallback = func(string, net.Addr, ssh.PublicKey) error {
				return errors.New("the trusted host key could not be read, because WRM's database did not answer; WRM did not sign in to the server, try again")
			}
		}
		for _, k := range known {
			if !strings.HasPrefix(k.KeyType, "tls") {
				cfg.HostKeyAlgorithms = append(cfg.HostKeyAlgorithms, hostKeyAlgorithmsFor(k.KeyType)...)
			}
		}
	}
	return cfg
}

func asHostKeyError(err error) *hostKeyError {
	for e := err; e != nil; {
		if hk, ok := e.(*hostKeyError); ok {
			return hk
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			break
		}
		e = u.Unwrap()
	}
	return nil
}

// ─── FTPS CERTIFICATES ───────────────────────────────
// A certificate that is valid for the host name (public CA) is accepted. Otherwise
// (self-signed, internal CA) the certificate is pinned on first use like an SSH key.

func ftpsTLSConfig(c Connection) *tls.Config {
	return pinnedTLSConfig("ftps://", c.Host, c)
}

// ─── API ─────────────────────────────────────────────

// POST /api/hostkeys/accept {host, fingerprint}
// Accepts a key that a connection attempt just reported as new or changed. Allowed for
// administrators and for users who own a connection to that host.
func apiHostKeyAcceptHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var p struct {
		Host        string `json:"host"`
		Fingerprint string `json:"fingerprint"`
	}
	json.NewDecoder(r.Body).Decode(&p)
	host := normalizeKnownHost(strings.TrimSpace(p.Host))
	if !isAdminUser(userID) && !userOwnsConnectionToHost(userID, strings.TrimPrefix(strings.TrimPrefix(host, "ftps://"), "rdp://")) && !(strings.HasPrefix(host, "bmc://") && userOwnsBMC(userID, strings.TrimPrefix(host, "bmc://"))) {
		jsonError(w, "Only the owner of the connection or an administrator can accept a host key", 403)
		return
	}
	pk, found := pendingKeyOf(host + "|" + p.Fingerprint)
	if !found {
		jsonError(w, "This key is no longer pending — connect again and retry", 404)
		return
	}
	if pk.userID != 0 && pk.userID != userID && !isAdminUser(userID) {
		jsonError(w, "This pending key belongs to another user's connection; only that user or an administrator can accept it", 403)
		return
	}
	name, details := host, map[string]string{"fingerprint": p.Fingerprint, "type": pk.kind}
	old, err := readHostKey(host)
	if err == nil && pk.own { // seen on this user's own jump host or proxy: it says nothing about the address for others
		name, details["only_for"] = userHostKey(pk.userID, host), usernameOf(pk.userID)
		var k *storedHostKey
		if k, err = readHostKey(name); k != nil {
			old = k
		}
	}
	if err != nil {
		databaseDown(w, "read a trusted host key", err)
		return
	}
	if old != nil && !isAdminUser(userID) {
		jsonError(w, "This host already has a trusted key; only an administrator can replace it", 403)
		return
	}
	by := usernameOf(userID)
	if old != nil {
		// Whoever replaces the key decides which server gets the saved passwords for this address.
		if !requireStepUpAlways(w, r, "host_key_replace") {
			return
		}
		details["previous"] = old.Fingerprint
		err = storeHostKey(name, pk.kind, p.Fingerprint, pk.key, by, "")
	} else {
		var added bool
		if added, err = addHostKey(name, pk.kind, p.Fingerprint, pk.key, by, pk.route); err == nil && !added {
			jsonError(w, "WRM has trusted a key of this host in the meantime. Connect again.", 409)
			return
		}
	}
	if err != nil {
		unchanged(w, "store a host key", err)
		return
	}
	auditLog(r, userID, "hostkey.accepted", host, details)
	jsonOK(w, map[string]bool{"ok": true})
}

func userOwnsConnectionToHost(userID int, host string) bool {
	rows, err := db.Query(`SELECT host, protocol FROM connections WHERE user_id=?`, userID)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var h, proto string
		rows.Scan(&h, &proto)
		if normalizeHostKeyHost(ensurePort(h, proto)) == host {
			return true
		}
	}
	return false
}

// GET /api/admin/known-hosts · DELETE /api/admin/known-hosts/{id}
func apiAdminKnownHostsHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	idStr := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/known-hosts"), "/")
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query(`SELECT id, host, key_type, fingerprint, first_seen, last_seen, COALESCE(added_by,'') FROM known_hosts ORDER BY host`)
		if err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		defer rows.Close()
		out := []map[string]interface{}{}
		for rows.Next() {
			var id int
			var host, kt, fp, first, last, by string
			rows.Scan(&id, &host, &kt, &fp, &first, &last, &by)
			out = append(out, map[string]interface{}{"id": id, "host": host, "key_type": kt, "fingerprint": fp, "first_seen": first, "last_seen": last, "added_by": by, "only_for": ""})
		}
		for _, k := range out {
			if rest, ok := strings.CutPrefix(k["host"].(string), "user-"); ok {
				if uid, h, ok := strings.Cut(rest, "://"); ok {
					n, _ := strconv.Atoi(uid)
					k["host"], k["only_for"] = h, firstNonEmpty(usernameOf(n), "#"+uid)
				}
			}
		}
		jsonOK(w, out)
	case http.MethodDelete:
		id, _ := strconv.Atoi(idStr)
		var host string
		if err := db.QueryRow(`DELETE FROM known_hosts WHERE id=? RETURNING host`, id).Scan(&host); err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		auditLog(r, adminID, "hostkey.removed", host, nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}
