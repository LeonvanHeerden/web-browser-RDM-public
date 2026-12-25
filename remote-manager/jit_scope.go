package main

import (
	"database/sql"
	"errors"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ─── WHAT AN ACCESS RULE COVERS (v14.54.0) ───────────
//
// A rule protects a server, not one row of the connection list. Opening a connection needs
// a grant for every rule that covers
//   - the connection itself,
//   - a hop of its route: a jump host, the connection behind a WRM tunnel proxy, or its BMC
//     (console over SSH, Redfish, IPMI),
//   - another saved connection to the same server as any of those (a copy, a quick
//     connection, the same machine under another name). Same server means the same address
//     and port, the same trusted SSH host key, or a BMC at the same address.
//
// Each rule is checked on its own, so a grant under a weak rule never answers a stricter
// one. The database is read once per check into a jitIndex; when it cannot be read, access
// is refused (errJITUnreadable).

var errJITUnreadable = &jitError{code: http.StatusServiceUnavailable, msg: "The access rules cannot be read right now. Try again in a moment."}

type jitFolder struct{ owner, parent int }

type jitIndex struct {
	rules   []accessRule
	conns   map[int]jitConnMeta
	folders map[int]jitFolder
	hostKey map[string]string // server → trusted SSH host key
	servers map[string][]int  // server, or "key <host key>" → connections; built on first use
	grants  map[int][]accessRequest
	err     error // a read that failed while meta described a connection: every check refuses
}

// loadJITIndex reads the rules and, when there are any, what they are matched against.
// extra are rules to match that are not saved (preview).
func loadJITIndex(extra ...accessRule) (*jitIndex, error) {
	ix := &jitIndex{conns: map[int]jitConnMeta{}, folders: map[int]jitFolder{}, hostKey: map[string]string{}, grants: map[int][]accessRequest{}}
	var err error
	if ix.rules, err = loadAccessRules(); err != nil || len(ix.rules)+len(extra) == 0 {
		return ix, jitReadError(err)
	}
	metas, err := allJitConnMeta()
	if err != nil {
		return nil, jitReadError(err)
	}
	for _, m := range metas {
		ix.conns[m.ID] = m
	}
	if err := ix.loadFolders(); err != nil {
		return nil, jitReadError(err)
	}
	err = eachRow(`SELECT host, public_key FROM known_hosts WHERE key_type NOT LIKE 'tls%'`, func(sc rowScanner) error {
		var host, key string
		if err := sc.Scan(&host, &key); err != nil {
			return err
		}
		ix.hostKey[host] = key
		return nil
	})
	return ix, jitReadError(err)
}

func (ix *jitIndex) loadFolders() error {
	return eachRow(`SELECT id, COALESCE(user_id,0), COALESCE(parent_id,0) FROM folders`, func(sc rowScanner) error {
		var id int
		var f jitFolder
		if err := sc.Scan(&id, &f.owner, &f.parent); err != nil {
			return err
		}
		ix.folders[id] = f
		return nil
	})
}

func jitReadError(err error) error {
	if err == nil {
		return nil
	}
	logJIT("read access rules: " + err.Error())
	return errJITUnreadable
}

type rowScanner interface{ Scan(...interface{}) error }

// eachRow runs f for every row and reports every error, also one in the middle of the rows.
func eachRow(query string, f func(rowScanner) error, args ...interface{}) error {
	rows, err := db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// clone returns a copy whose connections and folders can be changed (jitGuardChange).
func (ix *jitIndex) clone() *jitIndex {
	out := &jitIndex{rules: ix.rules, hostKey: ix.hostKey, conns: make(map[int]jitConnMeta, len(ix.conns)),
		folders: make(map[int]jitFolder, len(ix.folders)), grants: ix.grants}
	for id, m := range ix.conns {
		out.conns[id] = m
	}
	for id, f := range ix.folders {
		out.folders[id] = f
	}
	return out
}

// inFolder: the connection is in the folder or in one of its subfolders.
func (ix *jitIndex) inFolder(m jitConnMeta, folderID int) bool {
	if folderID <= 0 || m.FolderID == nil {
		return false
	}
	cur := *m.FolderID
	for n := 0; n < 64 && cur > 0; n++ {
		f, ok := ix.folders[cur]
		if !ok || f.owner != m.UserID {
			return false
		}
		if cur == folderID {
			return true
		}
		cur = f.parent
	}
	return false
}

// inScope: the connection is the one, in the folder, or carries the tag the scope names.
func (ix *jitIndex) inScope(kind, value string, m jitConnMeta) bool {
	id, _ := strconv.Atoi(strings.TrimSpace(value))
	switch kind {
	case jitScopeConnection:
		return id > 0 && id == m.ID
	case jitScopeFolder:
		return ix.inFolder(m, id)
	case jitScopeTag:
		return jitTagMatch(m.Tags, value)
	}
	return false
}

// sorted returns the connections in a fixed order.
func (ix *jitIndex) sorted() []jitConnMeta {
	return slices.SortedFunc(maps.Values(ix.conns), func(a, b jitConnMeta) int { return a.ID - b.ID })
}

// scopeRules returns the rules a scope-wide request (a tag, a folder) is for.
func (ix *jitIndex) scopeRules(kind, value string) []accessRule {
	out := []accessRule{}
	for _, r := range ix.rules {
		if r.OwnerID == 0 && r.ScopeKind == kind && strings.EqualFold(r.ScopeValue, value) {
			out = append(out, r)
		}
	}
	return out
}

func (ix *jitIndex) covers(rule accessRule, m jitConnMeta) bool {
	return (rule.OwnerID <= 0 || m.UserID == rule.OwnerID) && ix.inScope(rule.ScopeKind, rule.ScopeValue, m)
}

// server names what the connection reaches, the way the trusted host keys do: host:port in the
// normal form of normalizeHostKeyHost. The route does not matter, except for an address like
// localhost behind a jump host, which is a port of that jump host.
func (ix *jitIndex) server(m jitConnMeta) string {
	proto := strings.ToUpper(m.Protocol)
	if proto == "SERIAL" {
		return "serial:" + strings.TrimSpace(m.Host)
	}
	full := normalizeHostKeyHost(ensurePort(strings.TrimSpace(m.Host), proto))
	host, port, err := net.SplitHostPort(full)
	if err == nil && m.JumpID > 0 && isLoopbackHost(host) {
		if j, ok := ix.conns[m.JumpID]; ok {
			return net.JoinHostPort(normalizeHost(hostOnly(j.Host)), port)
		}
	}
	return full
}

// bmcHops are the addresses of the connection's BMC, each as a connection of its own: the
// console over SSH, and Redfish or IPMI.
func (m jitConnMeta) bmcHops() []jitConnMeta {
	b := m.BMC
	if b.Host == "" || b.Type == "" || b.Type == "none" {
		return nil
	}
	hop := jitConnMeta{Name: m.Name + " (BMC)", UserID: m.UserID, Protocol: "SSH", Host: bmcSSHAddr(b)}
	if b.ViaJump {
		hop.JumpID = m.JumpID
	}
	api := hop
	api.Protocol, api.Host = "HTTPS", redfishAddr(b)
	if b.Type == "ipmi" {
		host, port := ipmiHostPort(b)
		api.Protocol, api.Host = "IPMI", net.JoinHostPort(host, port)
	}
	return []jitConnMeta{hop, api}
}

// serverKeys returns the names under which the connection's server is known: its address and
// the SSH host key WRM trusts for it.
func (ix *jitIndex) serverKeys(m jitConnMeta) []string {
	keys := []string{ix.server(m)}
	if isSSHProtocol(Connection{Protocol: m.Protocol}) && len(ix.hostKey) > 0 {
		host := normalizeHostKeyHost(ensurePort(m.Host, m.Protocol))
		for _, h := range []string{host, userHostKey(m.UserID, host)} {
			if k := ix.hostKey[h]; k != "" {
				keys = append(keys, "key "+k)
			}
		}
	}
	return keys
}

// sameServer returns m and every other saved connection to the same server.
func (ix *jitIndex) sameServer(m jitConnMeta) []jitConnMeta {
	if ix.servers == nil {
		ix.servers = map[string][]int{}
		for id, c := range ix.conns {
			for _, hop := range append(c.bmcHops(), c) {
				for _, k := range ix.serverKeys(hop) {
					ix.servers[k] = append(ix.servers[k], id)
				}
			}
		}
	}
	out, seen := []jitConnMeta{m}, map[int]bool{m.ID: true}
	for _, k := range ix.serverKeys(m) {
		for _, id := range ix.servers[k] {
			if !seen[id] {
				seen[id] = true
				out = append(out, ix.conns[id])
			}
		}
	}
	return out
}

// route returns the connection, the connections it is reached through, and its BMC.
func (ix *jitIndex) route(m jitConnMeta) []jitConnMeta {
	out, seen := []jitConnMeta{m}, map[int]bool{m.ID: true}
	for i := 0; i < len(out); i++ {
		for _, id := range []int{out[i].JumpID, out[i].ProxyConn} {
			if hop, ok := ix.conns[id]; ok && !seen[id] {
				seen[id] = true
				out = append(out, hop)
			}
		}
	}
	return append(out, m.bmcHops()...)
}

// routeServers is the text a request keeps, so that its grant ends with the address it was
// given for.
func (ix *jitIndex) routeServers(m jitConnMeta) string {
	out := []string{}
	for _, hop := range ix.route(m) {
		out = append(out, ix.server(hop))
	}
	return strings.Join(out, " ")
}

// jitNeed is one rule a person needs a grant for: conn is the connection the rule covers,
// server the server of the route it was found for.
type jitNeed struct {
	rule   accessRule
	conn   jitConnMeta
	server string
}

// needs lists the rules that hold when userID opens m, those of m itself first.
func (ix *jitIndex) needs(userID int, m jitConnMeta) []jitNeed {
	out := []jitNeed{}
	if len(ix.rules) == 0 {
		return out
	}
	type pair struct{ rule, conn int }
	seen := map[pair]bool{}
	for _, hop := range ix.route(m) {
		for _, c := range ix.sameServer(hop) {
			for _, r := range ix.rules {
				if seen[pair{r.ID, c.ID}] || !ix.appliesTo(userID, r, c) || c.ID != hop.ID && !ix.bindsOthers(userID, r, c, m) {
					continue
				}
				seen[pair{r.ID, c.ID}] = true
				out = append(out, jitNeed{rule: r, conn: c, server: ix.server(hop)})
			}
		}
	}
	return out
}

func jitNeedRules(needs []jitNeed) []accessRule {
	out := []accessRule{}
	for _, n := range needs {
		out = append(out, n.rule)
	}
	return out
}

// appliesTo: the rule covers the connection, and the person is not its owner with standing
// access (applies_to_owner=0).
func (ix *jitIndex) appliesTo(userID int, r accessRule, m jitConnMeta) bool {
	return (r.AppliesToOwner || m.UserID != userID) && ix.covers(r, m)
}

// bindsOthers: the rule on connection c also holds for the other connection m to the same
// server. Users choose the tags, folders and addresses of their own connections, so what they
// protect that way must not lock other people out of a server: it holds for connections of
// the same person or with the same person's vault credential. A connection of an administrator,
// or one an administrator named in the rule, protects its server for everybody.
func (ix *jitIndex) bindsOthers(userID int, r accessRule, c, m jitConnMeta) bool {
	return r.ScopeKind == jitScopeConnection || c.OwnerAdmin || c.UserID == userID || c.UserID == m.UserID || c.UserID == m.CredOwner || c.UserID == m.BMCOwner
}

// grantsOf reads the person's active grants, the one that lasts longest first.
func (ix *jitIndex) grantsOf(userID int) ([]accessRequest, error) {
	if g, ok := ix.grants[userID]; ok || userID <= 0 {
		return g, nil
	}
	now := time.Now().UTC()
	list := []accessRequest{}
	err := eachRow(`SELECT `+accessRequestCols+` FROM access_requests WHERE user_id=? AND status='approved' AND expires_at > ? ORDER BY expires_at DESC, id DESC`,
		func(sc rowScanner) error {
			req, err := scanAccessRequest(sc)
			if err != nil {
				return err
			}
			if st, ok := parseTS(req.StartsAt); ok && st.After(now) {
				return nil
			}
			if ex, ok := parseTS(req.ExpiresAt); !ok || !ex.After(now) {
				return nil
			}
			list = append(list, req)
			return nil
		}, userID, now.Format(time.RFC3339))
	if err != nil {
		return nil, jitReadError(err)
	}
	ix.grants[userID] = list
	return list, nil
}

// answers: the grant is for this connection (or for the one the rule covers), and it was
// given under terms at least as strict as the rule's.
func (ix *jitIndex) answers(g accessRequest, n jitNeed, m jitConnMeta) bool {
	switch {
	case g.ConnID > 0 && g.ConnID == m.ID && m.ID > 0:
		if g.Target != "" && !slices.Contains(strings.Fields(g.Target), n.server) {
			return false // the connection got another address or route after the approval
		}
	case g.ConnID > 0:
		if g.ConnID != n.conn.ID || g.Target != "" && !slices.Contains(strings.Fields(g.Target), ix.server(n.conn)) {
			return false
		}
	default:
		// A grant for a tag or folder was asked for and approved under the rules of that tag or
		// folder. Its owner can give a connection of another rule the same tag later.
		if g.ScopeKind != n.rule.ScopeKind || !strings.EqualFold(g.ScopeValue, n.rule.ScopeValue) || !ix.inScope(g.ScopeKind, g.ScopeValue, n.conn) {
			return false
		}
	}
	return (n.rule.MaxMinutes <= 0 || g.Minutes <= n.rule.MaxMinutes) && (!n.rule.RequireReason || g.Reason != "") &&
		(slices.Contains(jitWhoParts(g.Approvers), jitRuleApprovers(n.rule)) || policyAllows(g.DecidedBy, jitRuleApprovers(n.rule)))
}

// check returns the rules that hold for userID on m and the grants that answer them.
// missing = at least one rule has no grant.
func (ix *jitIndex) check(userID int, m jitConnMeta) (needs []jitNeed, grant accessRequest, missing bool, err error) {
	if ix.err != nil {
		return nil, grant, true, jitReadError(ix.err)
	}
	needs = ix.needs(userID, m)
	if len(needs) == 0 {
		return needs, grant, false, nil
	}
	grants, err := ix.grantsOf(userID)
	if err != nil {
		return needs, grant, true, err
	}
	for _, n := range needs {
		found := false
		for _, g := range grants {
			if ix.answers(g, n, m) {
				found = true
				if grant.ID == 0 || g.ExpiresAt < grant.ExpiresAt {
					grant = g // sessions end with the grant that ends first
				}
				break
			}
		}
		if !found {
			return needs, accessRequest{}, true, nil
		}
	}
	return needs, grant, false, nil
}

// meta describes a connection that may not be saved, or not saved like this yet.
func (ix *jitIndex) meta(c Connection) jitConnMeta {
	m, ok := ix.conns[c.ID]
	if !ok {
		m = jitConnMeta{ID: c.ID, Name: c.Name, UserID: c.UserID, FolderID: c.FolderID, Tags: c.Tags}
	}
	m.Host, m.Protocol, m.JumpID, m.ProxyConn = c.Host, c.Protocol, 0, 0
	if c.JumpID != nil && *c.JumpID > 0 {
		m.JumpID = *c.JumpID
	}
	if c.ProxyID != nil && *c.ProxyID > 0 {
		p, err := loadProxy(*c.ProxyID)
		ix.failed(err)
		if err == nil && p.TunnelID != nil {
			d, err := loadTunnelDef(*p.TunnelID)
			if err == nil {
				m.ProxyConn = d.ConnID
			} else if !errors.Is(err, sql.ErrNoRows) {
				ix.err = err
			}
		}
	}
	cred := c.usedCredID
	if c.AuthMethod == "CREDENTIAL" {
		cred = derefInt(c.CredentialID)
	}
	m.CredOwner = ix.credentialOwner(cred, m.CredOwner)
	if c.BMC != nil { // nil = unchanged
		m.BMC = *c.BMC
		m.BMC.Host = trimBMCHost(m.BMC.Host)
		m.BMCOwner = ix.credentialOwner(derefInt(m.BMC.CredentialID), 0)
	}
	return m
}

func (ix *jitIndex) credentialOwner(id, none int) int {
	if id > 0 {
		cr, err := loadCredential(id)
		if err == nil {
			return cr.OwnerID
		}
		ix.failed(err)
	}
	return none
}

func (ix *jitIndex) failed(err error) {
	if errors.As(err, &errDatabaseDown{}) {
		ix.err = err
	}
}

// setConn puts the connection as it is about to be saved into the index. Tags nil = unchanged.
func (ix *jitIndex) setConn(c Connection) {
	m := ix.meta(c)
	m.FolderID = c.FolderID
	if c.Tags != nil {
		m.Tags = parseTags(tagsString(c.Tags))
	}
	ix.conns[c.ID] = m
}

func (ix *jitIndex) moveFolder(id int, parent *int) {
	if f, ok := ix.folders[id]; ok {
		f.parent = derefInt(parent)
		ix.folders[id] = f
	}
}

func jitMissingError(m jitConnMeta, needs []jitNeed) error {
	msg := "Just-in-time access is required for " + m.Name
	if len(needs) > 0 && needs[0].conn.ID != m.ID {
		msg += ", because it reaches a protected server"
	}
	return &jitError{code: http.StatusForbidden, msg: msg + ". Request access and wait for approval."}
}

// jitAllowsConn is jitAllows for a connection as it is about to be used: also one that is not
// saved, or whose address the caller changed.
func jitAllowsConn(userID int, c Connection) (int, error) {
	if err := auditorMayOpen(userID); err != nil {
		return 0, err
	}
	if !settingBool("jit_enabled") {
		return 0, nil
	}
	ix, err := loadJITIndex()
	if err != nil {
		return 0, err
	}
	m := ix.meta(c)
	needs, grant, missing, err := ix.check(userID, m)
	if err != nil {
		return 0, err
	}
	if missing {
		return 0, jitMissingError(m, needs)
	}
	return grant.ID, nil
}

// jitCheckNewHostKey runs the gate again when a login on c just showed a host key that was not
// known before (host is its name in known_hosts): only now WRM can tell that a new name or
// address is a protected server. It is called before the login is sent.
func jitCheckNewHostKey(c Connection, host string) error {
	by := c.acting()
	if by.background || !settingBool("jit_enabled") {
		return nil
	}
	ix, err := loadJITIndex()
	if err != nil {
		return err
	}
	m := ix.meta(c)
	if by.ConnID > 0 && by.ConnID != c.ID {
		if opened, ok := ix.conns[by.ConnID]; ok {
			m = opened // c is only a hop on the way to it
		}
	}
	needs, _, missing, err := ix.check(by.UserID, m)
	if err != nil || !missing {
		return err
	}
	if by.breakGlass {
		// The reason was already given when the server was protected without this key, too.
		before := ix.clone()
		before.hostKey = maps.Clone(ix.hostKey)
		delete(before.hostKey, host)
		delete(before.hostKey, userHostKey(c.UserID, host))
		if _, _, was, err := before.check(by.UserID, m); err == nil && was {
			return nil
		}
	}
	return jitMissingError(m, needs)
}

// jitProtects reports which of the user's own connections they may not use right now.
func jitProtects(userID int) (map[int]bool, error) {
	out := map[int]bool{}
	if !settingBool("jit_enabled") {
		return out, nil
	}
	ix, err := loadJITIndex()
	if err != nil {
		return nil, err
	}
	for id, m := range ix.conns {
		if m.UserID != userID {
			continue
		}
		_, _, missing, err := ix.check(userID, m)
		if err != nil {
			return nil, err
		}
		if missing {
			out[id] = true
		}
	}
	return out, nil
}

// Which connections open with a stored secret (conditions for jitLockedBy).
const (
	jitWhereCredential = `auth_method='CREDENTIAL' AND credential_id=?1 OR CASE WHEN json_valid(bmc) THEN CAST(json_extract(bmc, '$.credential_id') AS INTEGER) END = ?1` // #nosec G101 -- a condition, no credential
	jitWhereKey        = `auth_method='KEY_REF' AND key_id=?1 OR auth_method='CREDENTIAL' AND credential_id IN (SELECT id FROM credentials WHERE key_id=?1)`
)

// jitLockedBy returns the user's connections that open with a stored secret (where, id) and
// that they may not use right now.
func jitLockedBy(userID int, where string, id int) ([]int, error) {
	out := []int{}
	locked, err := jitProtects(userID)
	if err != nil || len(locked) == 0 {
		return out, err
	}
	err = eachRow(`SELECT id FROM connections WHERE user_id=?2 AND (`+where+`) ORDER BY id`, func(sc rowScanner) error {
		var conn int
		err := sc.Scan(&conn)
		if locked[conn] {
			out = append(out, conn)
		}
		return err
	}, id, userID)
	return out, jitReadError(err)
}

// jitRequireForSecret is the gate for a stored secret itself (showing, exporting or changing
// a vault credential or an SSH key, or sending it to a server of one's own): it opens every
// connection that uses it, so the person needs access to each of their protected ones.
func jitRequireForSecret(w http.ResponseWriter, r *http.Request, userID int, purpose, where string, id int) bool {
	conns, err := jitLockedBy(userID, where, id)
	if err != nil {
		jitWriteError(w, err)
		return false
	}
	for _, conn := range conns {
		if _, ok := jitRequire(w, r, userID, conn, purpose); !ok {
			return false
		}
	}
	return true
}

func jitRequireForCredential(w http.ResponseWriter, r *http.Request, userID int, purpose string, id int) bool {
	return jitRequireForSecret(w, r, userID, purpose, jitWhereCredential, id)
}

// jitRequireForLogin is that gate for what connection c logs in with.
func jitRequireForLogin(w http.ResponseWriter, r *http.Request, userID int, c Connection) bool {
	switch c.AuthMethod {
	case "KEY_REF":
		return jitRequireForSecret(w, r, userID, "secret", jitWhereKey, derefInt(c.KeyID))
	case "CREDENTIAL":
		cr, err := loadCredential(derefInt(c.CredentialID))
		if errors.As(err, &errDatabaseDown{}) {
			jitWriteError(w, jitReadError(err))
			return false
		}
		return err != nil || jitRequireForCredential(w, r, userID, "secret", cr.ID) &&
			(cr.KeyID == nil || jitRequireForSecret(w, r, userID, "secret", jitWhereKey, *cr.KeyID))
	}
	return true
}

// ─── CHANGES THAT TAKE A CONNECTION OUT OF A RULE ────

// jitGuardChange refuses a change of connections or folders that would take a connection out
// of an access rule, or give a protected one another address, unless the person has access to
// it right now. change makes the same change to the index the request makes in the database.
// Administrators set the rules, so they are not stopped (their changes are in the audit log).
func jitGuardChange(r *http.Request, userID int, change func(ix *jitIndex)) error {
	if !settingBool("jit_enabled") || isAdminUser(userID) {
		return nil
	}
	ix, err := loadJITIndex()
	if err != nil {
		return err
	}
	if len(ix.rules) == 0 {
		return nil
	}
	after := ix.clone()
	change(after)
	if after.err != nil {
		return jitReadError(after.err)
	}
	for _, was := range ix.sorted() {
		if ix.losesRule(userID, was, after) {
			if _, err := jitCheckReq(r, userID, was.ID, "edit"); err != nil {
				return jitChangeError(err)
			}
		}
	}
	return nil
}

// losesRule: a rule that covers the connection was does not cover it any more in the index
// after, or the connection got another address.
func (ix *jitIndex) losesRule(userID int, was jitConnMeta, after *jitIndex) bool {
	is, exists := after.conns[was.ID]
	covered := false
	for _, rule := range ix.rules {
		if ix.appliesTo(userID, rule, was) {
			covered = true
			if !exists || !after.covers(rule, is) {
				return true
			}
		}
	}
	return covered && (ix.server(was) != after.server(is) || !after.keepsBMC(is, ix, was))
}

func jitChangeError(err error) error {
	var je *jitError
	if errors.As(err, &je) && je.code == http.StatusForbidden {
		return &jitError{code: je.code, msg: je.msg + " An access rule covers this connection: its address, tags and folder can only be changed, and it can only be deleted, while you have access."}
	}
	return err
}

// jitBulkGuard is jitGuardChange for an import that changes many connections one after the
// other: it reads the rules and connections once.
type jitBulkGuard struct {
	userID     int
	now, after *jitIndex  // now = with the changes allowed so far
	newFolders []folderAt // of the import, not stored yet; number i is the id -(i+1)
}

func (g *jitBulkGuard) change(id int, change func(m *jitConnMeta)) error {
	if g.now == nil {
		if !settingBool("jit_enabled") || isAdminUser(g.userID) {
			return nil
		}
		ix, err := loadJITIndex()
		if err != nil {
			return err
		}
		g.now, g.after = ix, ix.clone()
	}
	m, ok := g.now.conns[id]
	if !ok || len(g.now.rules) == 0 {
		return nil
	}
	change(&m)
	for i := len(g.newFolders) - 1; i >= 0; i-- {
		if _, ok := g.now.folders[-i-1]; ok {
			break // and all before it
		}
		f := jitFolder{owner: g.userID, parent: g.newFolders[i].parent}
		g.now.folders[-i-1], g.after.folders[-i-1] = f, f
	}
	if _, ok := g.now.folders[derefInt(m.FolderID)]; m.FolderID != nil && !ok { // created meanwhile
		if err := errors.Join(g.now.loadFolders(), g.after.loadFolders()); err != nil {
			return jitReadError(err)
		}
	}
	g.after.conns[id] = m
	for _, was := range g.now.conns {
		// Connections behind it can change with it: localhost there is a port of this one.
		if (was.ID == id || was.JumpID == id) && g.now.losesRule(g.userID, was, g.after) {
			needs, grant, missing, err := g.now.check(g.userID, was)
			if err == nil && missing {
				err = jitMissingError(was, needs)
			}
			if err != nil {
				g.after.conns[id] = g.now.conns[id]
				return jitChangeError(err)
			}
			jitRecordUse(nil, g.userID, grant.ID, was.ID, "edit")
		}
	}
	g.now.conns[id], g.now.servers = m, nil
	return nil
}

// keepsBMC: the BMC of was (in the index before) is still the one of is.
func (ix *jitIndex) keepsBMC(is jitConnMeta, before *jitIndex, was jitConnMeta) bool {
	now := map[string]bool{}
	for _, hop := range is.bmcHops() {
		now[ix.server(hop)] = true
	}
	return !slices.ContainsFunc(was.bmcHops(), func(hop jitConnMeta) bool { return !now[before.server(hop)] })
}

// jitGuarded is jitGuardChange for a handler: it writes the refusal and returns false.
func jitGuarded(w http.ResponseWriter, r *http.Request, userID int, change func(ix *jitIndex)) bool {
	if err := jitGuardChange(r, userID, change); err != nil {
		jitWriteError(w, err)
		return false
	}
	return true
}

func jitWriteError(w http.ResponseWriter, err error) {
	jsonError(w, err.Error(), jitErrorCode(err))
}

func jitErrorCode(err error) int {
	var je *jitError
	if errors.As(err, &je) && je.code > 0 {
		return je.code
	}
	return http.StatusForbidden
}

// ─── WHO MAY DECIDE ──────────────────────────────────

// jitDecisionTerms returns the terms of the rules that hold for a request right now, and the
// servers its grant is for.
func jitDecisionTerms(req accessRequest) (jitEffective, string, error) {
	ix, err := loadJITIndex()
	if err != nil {
		return jitEffective{}, "", err
	}
	rules, target := ix.scopeRules(req.ScopeKind, req.ScopeValue), req.Target
	if req.ConnID > 0 {
		m, ok := ix.conns[req.ConnID]
		if !ok && len(ix.rules) > 0 {
			return jitEffective{}, "", &jitError{code: http.StatusConflict, msg: "The connection of this request no longer exists"}
		}
		rules = jitNeedRules(ix.needs(req.UserID, m))
		if target == "" { // asked for before v14.54.0
			target = ix.routeServers(m)
		}
	}
	eff := jitEffectiveFor(rules)
	if len(rules) == 0 && req.Approvers != "" {
		eff.Approvers = req.Approvers
	}
	return eff, target, nil
}

func jitRuleApprovers(r accessRule) string {
	if r.Approvers == "" {
		return "operators"
	}
	return r.Approvers
}

const jitWhoAnd = " + "

// jitWhoParts splits the approvers of a request. A request under several rules names the
// approvers of each ("operators + teams:db"), and an approver must be allowed by all of them.
func jitWhoParts(who string) []string {
	out := []string{}
	for _, p := range strings.Split(who, jitWhoAnd) {
		if p == "all" || p == "admins" || p == "operators" || strings.HasPrefix(p, "teams:") || len(out) == 0 {
			out = append(out, p)
		} else {
			out[len(out)-1] += jitWhoAnd + p // a team name with a plus sign
		}
	}
	return out
}

func jitWhoAllows(userID int, who string) bool {
	for _, p := range jitWhoParts(who) {
		if !policyAllows(userID, p) {
			return false
		}
	}
	return true
}
