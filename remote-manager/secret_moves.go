package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ─── SAVED PASSWORDS AND CHANGED ADDRESSES (v14.54.0) ─
//
// A saved password goes wherever its connection points. Somebody with only a stolen session
// or an unlocked browser could therefore read it by giving the connection the address of a
// server of their own. So a change that sends a saved password to another address needs either
// the password again or a fresh confirmation (the step-up dialog, also when the step-up policy
// is off). What stays free: names, tags, logins and everything else that keeps the address,
// a new address together with the password, private keys (they never leave WRM), vault
// credentials whose host list names the new address and every hop to it (the list decides),
// and another route to a server whose SSH host key WRM knows for certain (nobody else can answer
// there, see hostKeyKnown).

// confirmSavedSecretMove asks for the confirmation. The browser UI shows it as the step-up
// dialog and repeats the request.
func confirmSavedSecretMove(w http.ResponseWriter, r *http.Request) bool {
	return requireStepUpAlways(w, r, "saved_secret_address")
}

// confirmSavedSecretShare asks for it when more people may use a saved login: somebody with only a
// stolen session could give it to an account of their own.
func confirmSavedSecretShare(w http.ResponseWriter, r *http.Request) bool {
	return requireStepUpAlways(w, r, "saved_secret_share")
}

// errSavedSecretMove is how code without a request (importers) asks for it.
var errSavedSecretMove = errors.New("this sends a saved password to another address: confirm with your password first")

// vaultPassword returns the vault credential whose password the connection logs in with.
func vaultPassword(c Connection) (credential, bool) {
	if c.AuthMethod != "CREDENTIAL" || c.CredentialID == nil {
		return credential{}, false
	}
	cr, err := loadCredential(*c.CredentialID)
	if errors.As(err, &errDatabaseDown{}) {
		return credential{ID: *c.CredentialID, HasPassword: true}, true // not known: like one that no host list protects
	}
	return cr, err == nil && cr.HasPassword
}

// looseVaultPassword: no host list decides where that password goes, because the credential
// has none, or because a hop of the route is not on it. A proxy an administrator set up is
// fine; one of the user's own could have been added a minute ago. was is the connection while
// it used the same credential (empty when it did not).
func looseVaultPassword(was, c Connection) bool {
	cr, ok := vaultPassword(c)
	return ok && (strings.TrimSpace(cr.Hosts) == "" || !hostKeyKnown(was, c) &&
		foreignHop(cr, c, func(owner int) bool { return owner != c.UserID && isAdminUser(owner) }) != "")
}

// bmcVaultLogin is the login WRM makes at the BMC of c when it uses a vault credential.
func bmcVaultLogin(c Connection, b bmcConfig) Connection {
	return Connection{UserID: c.UserID, Host: b.Host, Protocol: "HTTPS", AuthMethod: "CREDENTIAL", CredentialID: b.CredentialID,
		JumpID: bmcJump(c, b), ProxyID: bmcProxy(c, b)}
}

func sameVaultLogin(was, is Connection) bool {
	return was.AuthMethod == "CREDENTIAL" && is.AuthMethod == "CREDENTIAL" && intPtrEq(was.CredentialID, is.CredentialID)
}

// confirmVaultUse is for a login that starts to use such a loose vault password (was is the
// connection before, empty for a new one; is has its effective route). The step-up policy
// decides, because adding servers is daily work and the host list is the better answer.
func confirmVaultUse(w http.ResponseWriter, r *http.Request, was, is Connection) bool {
	logins := []Connection{}
	if !sameVaultLogin(was, is) {
		logins = append(logins, is)
	}
	if b := is.BMC; b != nil && b.CredentialID != nil && b.Type != "" && b.Type != "none" {
		if cur, ok := loadBMC(was.ID); !ok || !intPtrEq(cur.CredentialID, b.CredentialID) {
			logins = append(logins, bmcVaultLogin(is, *b))
		}
	}
	for _, c := range logins {
		if looseVaultPassword(Connection{}, c) && !confirmLooseVault(w, r, c.UserID, *c.CredentialID) {
			return false
		}
	}
	return true
}

// confirmSecretFile is for a vault password that is written into a file on a server: whoever
// reads the file sees it, so it needs the confirmation of showing it.
func confirmSecretFile(w http.ResponseWriter, r *http.Request, userID, credID int) bool {
	return jitRequireForCredential(w, r, userID, "secret", credID) && requireStepUp(w, r, "saved_secret_file")
}

func confirmLooseVault(w http.ResponseWriter, r *http.Request, userID, credID int) bool {
	return jitRequireForCredential(w, r, userID, "secret", credID) && requireStepUp(w, r, "saved_secret_address")
}

// confirmVaultMove is the same question for a login that keeps its vault password and changes
// its address: whoever needs access to see the password needs it here too.
func confirmVaultMove(w http.ResponseWriter, r *http.Request, was, is Connection) bool {
	return !looseVaultPassword(was, is) || jitRequireForCredential(w, r, is.UserID, "secret", *is.CredentialID)
}

// connAddress is where the password goes: protocol (SSH and SFTP are one), host and port.
func connAddress(c Connection) string {
	kind := strings.ToUpper(c.Protocol)
	if isSSHProtocol(c) {
		kind = "SSH"
	}
	return kind + "://" + strings.ToLower(ensurePort(strings.TrimSpace(c.Host), c.Protocol))
}

// passwordMoves reports whether changing a connection from was to is sends a password WRM
// already has somewhere else. Both carry the effective route; the password of is is the one
// that will be stored, typed tells that the request brought it.
func passwordMoves(was, is Connection, typed bool) bool {
	own := !typed && was.Password != "" && is.Password == was.Password
	if !own && !(sameVaultLogin(was, is) && looseVaultPassword(was, is)) {
		return false
	}
	if connAddress(was) != connAddress(is) {
		return true
	}
	if is.Options != nil { // nil = unchanged
		for _, k := range []string{"gateway_host", "gateway_port", "winrm_port"} {
			if was.Options[k] != is.Options[k] {
				return true
			}
		}
	}
	return routeChanged(was, is) && !hostKeyKnown(was, is)
}

// savedSecretsMove is passwordMoves for everything a changed connection carries: its own login,
// the login of its BMC, and those of connections that go through it.
func savedSecretsMove(was, is Connection, typed bool) bool {
	return passwordMoves(was, is, typed) || bmcPasswordMoves(was, is) ||
		(connAddress(was) != connAddress(is) || routeChanged(was, is)) && passwordsBehind(was.UserID, was.ID)
}

// folderReroutes reports whether new defaults of a folder (a configuration import fills empty
// ones) lead saved passwords of the connections in it another way.
func folderReroutes(userID, folderID int, jump, proxy bool) bool {
	var j, p *int
	err := db.QueryRow(`SELECT jump_conn_id, proxy_id FROM folders WHERE id=? AND user_id=?`, folderID, userID).Scan(&j, &p)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !(jump && j == nil || proxy && p == nil) {
		return false
	}
	conns, cerr := readUserConnections(userID)
	if err != nil || cerr != nil {
		return true // not known: then it needs the confirmation
	}
	for _, c := range conns {
		if derefInt(c.FolderID) == folderID && (sendsPassword(c) && !hostKeyKnown(c, c) || passwordsBehind(userID, c.ID)) {
			return true
		}
	}
	return false
}

// foldersRerouted reports whether an import sets a route for a folder that is already there and
// whose connections it would lead another way. order: parents first (folderImportOrder).
func foldersRerouted(userID int, folders []Folder, order []int) (bool, error) {
	there := map[string]*int{} // folders of the import → the one of the same name and place, nil = new
	for _, i := range order {
		f := folders[i]
		name := truncateStr(strings.TrimSpace(f.Name), 120)
		if name == "" {
			continue
		}
		key := folderImportKey(f)
		there[key] = nil
		var parent *int
		if f.ParentID != nil {
			p, listed := there[fmt.Sprintf("id:%d", *f.ParentID)]
			if listed && p == nil {
				continue
			}
			parent = p
		}
		var id int
		err := db.QueryRow(`SELECT id FROM folders WHERE name=? AND user_id=? AND parent_id IS ? ORDER BY id LIMIT 1`, name, userID, parent).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return false, err
		}
		if folderReroutes(userID, id, f.JumpID != nil, f.ProxyRef != "") {
			return true, nil
		}
		there[key] = &id
	}
	return false, nil
}

func bmcPasswordMoves(was, is Connection) bool {
	cur, ok, err := readBMC(was.ID)
	if err != nil {
		return true // not known: then it needs the confirmation
	}
	if !ok {
		return false
	}
	next := cur
	if in := is.BMC; in != nil {
		next = *in
		if next.Type == "" || next.Type == "none" || next.Password != "" || next.ClearPass {
			return false
		}
		next.ViaJump = next.ViaJump && needsRoute(is) // as saveBMC stores it
	}
	if next.CredentialID == nil && cur.Password == "" || next.CredentialID != nil && !(intPtrEq(next.CredentialID, cur.CredentialID) && looseVaultPassword(Connection{}, bmcVaultLogin(is, next))) {
		return false
	}
	return !strings.EqualFold(trimBMCHost(next.Host), cur.Host) || !strings.EqualFold(next.Type, cur.Type) || next.SSHPort != cur.SSHPort ||
		next.ViaJump != cur.ViaJump || next.ViaJump && routeChanged(was, is)
}

func routeChanged(was, is Connection) bool {
	return !intPtrEq(was.JumpID, is.JumpID) || !intPtrEq(was.ProxyID, is.ProxyID)
}

// hostKeyKnown: whatever answers at the address of is must prove that it is the server that was,
// the connection before the change, reached there. Only keys that WRM saw at the server itself or
// on the route of was count: whoever changes the connection could have shown WRM the key of
// another server on a route of their own just before (keyRoute).
func hostKeyKnown(was, is Connection) bool {
	if !isSSHProtocol(is) || getSetting("host_key_policy") == "off" {
		return false
	}
	host := normalizeHostKeyHost(ensurePort(is.Host, is.Protocol))
	var accepted, proven []string
	for _, name := range []string{host, userHostKey(is.UserID, host)} {
		if k, ok := lookupHostKey(name); ok {
			accepted = append(accepted, k.Key)
			if k.Route == "" || slices.Contains(strings.Fields(k.Route), keyRoute(was)) {
				proven = append(proven, k.Key)
			}
		}
	}
	return len(accepted) > 0 && !slices.ContainsFunc(accepted, func(key string) bool { return !slices.Contains(proven, key) })
}

func sendsPassword(c Connection) bool {
	_, vault := vaultPassword(c)
	return vault || c.Password != ""
}

// passwordsBehind reports whether a saved password of the user reaches its server through one
// of the given connections (as a jump host or through its WRM tunnel) without a known host key.
// The connections are about to lead somewhere else.
func passwordsBehind(userID int, ids ...int) bool {
	moved := map[int]bool{}
	for _, id := range ids {
		moved[id] = true
	}
	tunnel := map[int]int{} // WRM tunnel proxy → connection
	err := eachRow(`SELECT p.id, t.conn_id FROM proxies p JOIN connection_tunnels t ON t.id=p.tunnel_id WHERE p.kind='wrm_tunnel' AND p.owner_id=?`,
		func(sc rowScanner) error {
			var proxy, conn int
			err := sc.Scan(&proxy, &conn)
			tunnel[proxy] = conn
			return err
		}, userID)
	all, cerr := readUserConnections(userID)
	if err != nil || cerr != nil {
		return true // not known: then it needs the confirmation
	}
	for again := true; again; {
		again = false
		for _, c := range all {
			if moved[c.ID] || !(moved[derefInt(c.JumpID)] || moved[tunnel[derefInt(c.ProxyID)]]) {
				continue
			}
			moved[c.ID], again = true, true
			if sendsPassword(c) && !hostKeyKnown(c, c) || proxyPasswordBehindJump(c) || bmcSecretBehindJump(c) {
				return true
			}
		}
	}
	return false
}

// proxyPasswordBehindJump: c logs in at a proxy with a saved password, and reaches that proxy
// through a jump host. No host key protects that login, so the jump host decides who gets it.
func proxyPasswordBehindJump(c Connection) bool {
	if derefInt(c.JumpID) <= 0 || derefInt(c.ProxyID) <= 0 {
		return false
	}
	p, err := loadProxy(*c.ProxyID)
	if errors.As(err, &errDatabaseDown{}) {
		return true // not known: like one with a password
	}
	return err == nil && (p.HasPassword || p.CredentialID != nil)
}

// bmcSecretBehindJump is the same for the login at the management controller of c.
func bmcSecretBehindJump(c Connection) bool {
	b, ok, err := readBMC(c.ID)
	return err != nil || ok && b.ViaJump && derefInt(c.JumpID) > 0 && (b.Password != "" || b.CredentialID != nil)
}

// movedPasswords is passwordMoves for connections that stay as they are while their folder, or
// the defaults of their folder, change: route gives a connection its new route.
func movedPasswords(userID int, ids []int, route func(c *Connection) error) bool {
	var rerouted []int
	for _, id := range ids {
		was, err := loadConnectionRaw(id)
		if errors.As(err, &errDatabaseDown{}) {
			return true // not known: then it needs the confirmation
		}
		if err != nil || was.UserID != userID {
			continue
		}
		is := was
		is.JumpID, is.ProxyID = was.jumpRaw, was.proxyRaw
		if route(&is) != nil {
			return true
		}
		if passwordMoves(was, is, false) {
			return true
		}
		if routeChanged(was, is) {
			rerouted = append(rerouted, id)
		}
	}
	return len(rerouted) > 0 && passwordsBehind(userID, rerouted...)
}

func proxyVaultLogin(userID int, in proxyInput) Connection {
	return Connection{UserID: userID, Host: net.JoinHostPort(in.Host, strconv.Itoa(in.Port)), AuthMethod: "CREDENTIAL", CredentialID: in.CredentialID}
}

// proxyPasswordMoves: the saved login of the proxy, or the unproven traffic of the
// connections behind it, would go to another address.
func proxyPasswordMoves(cur proxyDef, in proxyInput) bool {
	if in.Kind == cur.Kind && strings.EqualFold(in.Host, cur.Host) && in.Port == cur.Port && intPtrEq(in.TunnelID, cur.TunnelID) {
		return false
	}
	if cur.password != "" && in.Password == "" && !in.ClearPassword && in.CredentialID == nil && in.Kind != "socks4" && in.Kind != "wrm_tunnel" {
		return true
	}
	if intPtrEq(in.CredentialID, cur.CredentialID) && looseVaultPassword(Connection{}, proxyVaultLogin(cur.OwnerID, in)) {
		return true
	}
	conns, err := readUserConnections(cur.OwnerID)
	if err != nil {
		return true // not known: then it needs the confirmation
	}
	for _, c := range conns {
		if derefInt(c.ProxyID) == cur.ID && (sendsPassword(c) && !hostKeyKnown(c, c) || passwordsBehind(c.UserID, c.ID)) {
			return true
		}
	}
	return false
}

// sameOrigin: both URLs name the same server (scheme, host and port).
func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}
