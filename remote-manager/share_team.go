package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// ─── TEAM-MANAGED SHARES (#192) ──────────────────────
//
// A share owner can let the team manage the shared connections with two switches:
//   allow_edit    – operators and above may add and edit connections and folders
//   allow_tunnels – operators and above may start and stop the connections' tunnels
//   allow_tunnel_edit – operators and above may add, edit and remove those tunnels
// Both are off by default and never apply to guests (people without an account).
//
// The connections and folders stay the owner's: new ones are created in the owner's
// account inside a shared folder, so they appear in the share automatically. A member
// can never pick or change the owner's stored secrets (key store keys, vault
// credentials, Bitwarden items, key files on the server); when a member changes the
// host or protocol of a connection, or leads it over another jump host to a server whose
// host key WRM does not know, its saved login is cleared, so the owner's secret is never
// sent to a server the member chose. Members enter their own password or key instead, and
// a jump host can only be another connection of the same share.
//
// /api/share-team/{share}/connections          POST  add a connection to a shared folder
// /api/share-team/{share}/connections/{id}     GET · PUT
// /api/share-team/{share}/folders              POST  add a folder under a shared folder
// /api/share-team/{share}/folders/{id}         PUT   rename
// /api/share-team/{share}/connections/{id}/tunnels GET · PUT  the connection's tunnels (allow_tunnel_edit)
// /api/share-team/{share}/tunnels              GET   tunnels of the shared connections
// /api/share-team/{share}/tunnels/{key}/start|stop
// {share} is the share's token or id (as /api/connections/… ?share_id= uses it).

type shareTeamConn struct {
	Name     *string   `json:"name"`
	Protocol *string   `json:"protocol"`
	Host     *string   `json:"host"`
	Username *string   `json:"username"`
	Password *string   `json:"password"`
	FolderID *int      `json:"folder_id"`
	WebPath  *string   `json:"web_path"`
	Tags     *[]string `json:"tags"`
	Notes    *string   `json:"notes"`
	// v14.61.0 (#209): the rest of the connection dialog that a member may use.
	Label      *visualLabel    `json:"label"`
	AuthMethod *string         `json:"auth_method"` // PASSWORD or KEY; not sent = the saved login stays
	PrivateKey *string         `json:"private_key"`
	JumpID     json.RawMessage `json:"jump_id"` // not sent = stays; null = as the folder, -1 = none, or a shared SSH connection
}

// memberAuth is the login method a member asks for: only their own password or pasted key.
func (in shareTeamConn) memberAuth() (string, error) {
	if in.AuthMethod == nil {
		return "", nil
	}
	m := strings.ToUpper(strings.TrimSpace(*in.AuthMethod))
	if m != "PASSWORD" && m != "KEY" {
		return "", fmt.Errorf("Members of a share can only enter a password or paste a private key")
	}
	return m, nil
}

// memberJump reads the jump host a member asks for. Only connections of the same share can be
// chosen, so the owner's other servers can neither be used nor guessed.
func (in shareTeamConn) memberJump(share ShareLink) (jump *int, set bool, err error) {
	if len(in.JumpID) == 0 {
		return nil, false, nil
	}
	if json.Unmarshal(in.JumpID, &jump) != nil {
		return nil, false, fmt.Errorf("Bad jump host")
	}
	if jump != nil && *jump == 0 {
		jump = nil
	}
	if jump != nil && *jump < 0 {
		none := -1
		jump = &none
	}
	if jump != nil && *jump > 0 && !shareHasConnection(share, *jump) {
		return nil, false, fmt.Errorf("The jump host must be a connection of this share")
	}
	return jump, true, nil
}

func shareTeamAccess(w http.ResponseWriter, r *http.Request, ident, perm string) (*ShareAccess, bool) {
	share, err := shareFromRequest(r, ident)
	if err != nil {
		answerNotFound(w, "Share not found", err)
		return nil, false
	}
	sa, d := resolveShareAccess(r, share)
	if d != nil {
		jsonError(w, d.Message, d.Code)
		return nil, false
	}
	if sa.Guest || sa.UserID <= 0 || isAuditorUser(sa.UserID) || !sharePerms(sa.Share, sa.Role, sa.Guest)[perm] {
		jsonError(w, "This share does not allow you to do this", 403)
		return nil, false
	}
	return sa, true
}

// shareHasFolder reports whether the folder is a shared folder or below one.
func shareHasFolder(share ShareLink, folderID int) bool {
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM folders WHERE id=? AND user_id=? AND id IN (`+shareFolderSubtreeSQL+`)`,
		folderID, share.OwnerID, share.ID, share.OwnerID, share.OwnerID).Scan(&n)
	return n > 0
}

func shareTeamConnView(c Connection, share ShareLink) map[string]interface{} {
	v := c.view()
	// The owner's jump host is named only when it is in the share too.
	jump, hidden := c.jumpRaw, false
	if jump != nil && *jump > 0 && !shareHasConnection(share, *jump) {
		jump, hidden = nil, true
	}
	return map[string]interface{}{"label": v.Label, "jump_choice": jump, "jump_hidden": hidden,
		"id": c.ID, "name": c.Name, "protocol": c.Protocol, "host": c.Host, "username": c.Username,
		"auth_method": c.AuthMethod, "folder_id": c.FolderID, "web_path": c.WebPath, "has_password": c.Password != "",
		"has_private_key": c.PrivateKey != "", "tags": v.Tags, "notes": loadNotes(c.ID), "tunnels": v.Tunnels}
}

func apiShareTeamHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAuth(w, r); !ok {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/share-team/"), "/"), "/")
	if len(parts) < 2 || parts[0] == "" {
		jsonError(w, "Not found", 404)
		return
	}
	switch parts[1] {
	case "connections":
		if len(parts) == 4 && parts[3] == "tunnels" {
			shareTeamConnTunnels(w, r, parts[0], parts[2])
			return
		}
		sa, ok := shareTeamAccess(w, r, parts[0], PermManageConnections)
		if !ok {
			return
		}
		if len(parts) == 2 && r.Method == http.MethodPost {
			shareTeamCreateConn(w, r, sa)
			return
		}
		if len(parts) != 3 {
			jsonError(w, "Not found", 404)
			return
		}
		id, _ := strconv.Atoi(parts[2])
		if id <= 0 || !shareHasConnection(sa.Share, id) {
			jsonError(w, "Connection not found", 404)
			return
		}
		cur, err := loadConnectionRaw(id)
		if err != nil {
			jsonError(w, "Connection not found", 404)
			return
		}
		switch r.Method {
		case http.MethodGet:
			jsonOK(w, shareTeamConnView(cur, sa.Share))
		case http.MethodPut:
			shareTeamUpdateConn(w, r, sa, cur)
		default:
			jsonError(w, "Method not allowed", 405)
		}
	case "folders":
		sa, ok := shareTeamAccess(w, r, parts[0], PermManageConnections)
		if !ok {
			return
		}
		shareTeamFolders(w, r, sa, parts[2:])
	case "tunnels":
		sa, ok := shareTeamAccess(w, r, parts[0], PermManageTunnels)
		if !ok {
			return
		}
		shareTeamTunnels(w, r, sa, parts[2:])
	default:
		jsonError(w, "Not found", 404)
	}
}

func decodeShareTeam(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		jsonError(w, "Bad JSON", 400)
		return false
	}
	return true
}

// applyShareTeamInput copies the fields a member may set; everything else stays as it is.
func applyShareTeamInput(c *Connection, in shareTeamConn) {
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.Protocol != nil {
		c.Protocol = *in.Protocol
	}
	if in.Host != nil {
		c.Host = *in.Host
	}
	if in.Username != nil {
		c.Username = *in.Username
	}
	if in.WebPath != nil {
		c.WebPath = *in.WebPath
	}
	if in.Tags != nil {
		c.Tags = *in.Tags
	}
	if in.Label != nil {
		c.Label = in.Label
	}
}

// shareTeamRouteOK checks a route that a member makes: c holds the stored choices, route the
// effective ones. The answers name nothing, because proxies and hops can be outside the share.
func shareTeamRouteOK(w http.ResponseWriter, connID int, c, route Connection) bool {
	if proxyPasswordBehindJump(route) {
		// The member could have chosen a jump host of their own to read the proxy's password.
		jsonError(w, "This way leads through a proxy with a saved password, so only the owner can set it", 403)
		return false
	}
	if err := validateRoute(route.UserID, connID, &c); err != nil {
		if errors.As(err, &errDatabaseDown{}) {
			databaseDown(w, "check the route of a shared connection", err)
			return false
		}
		jsonError(w, "This jump host does not work with the proxy or folder of the connection. Choose another one or ask the owner", 400)
		return false
	}
	return true
}

func shareTeamCreateConn(w http.ResponseWriter, r *http.Request, sa *ShareAccess) {
	var in shareTeamConn
	if !decodeShareTeam(w, r, &in) {
		return
	}
	if in.FolderID == nil || !shareHasFolder(sa.Share, *in.FolderID) {
		jsonError(w, "Choose a shared folder for the new connection", 400)
		return
	}
	auth, err := in.memberAuth()
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	jump, _, err := in.memberJump(sa.Share)
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	c := Connection{AuthMethod: firstNonEmpty(auth, "PASSWORD"), FolderID: in.FolderID, JumpID: jump}
	applyShareTeamInput(&c, in)
	if in.Password != nil {
		c.Password = *in.Password
	}
	if in.PrivateKey != nil && c.AuthMethod == "KEY" {
		c.PrivateKey = *in.PrivateKey
	}
	if err := normalizeConnection(&c); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if c.Protocol == "SERIAL" {
		jsonError(w, "Serial ports cannot be added through a share", 403)
		return
	}
	c.KeyID, c.CredentialID, c.KeyPath, c.ProxyID = nil, nil, "", nil
	owner := sa.Share.OwnerID
	if err := validateJump(owner, 0, c.JumpID); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	route := c
	route.UserID = owner
	if err := applyFolderDefaults(&route); err != nil {
		databaseDown(w, "read the folder defaults", err)
		return
	}
	if !shareTeamRouteOK(w, 0, c, route) {
		return
	}
	if in.Notes != nil {
		if err := validNotes(*in.Notes); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
	}
	plain := c
	plain.UserID = owner
	encryptConnectionSecrets(&c)
	newConnectionCertCheck(&c)
	res, err := db.Exec(`INSERT INTO connections (name,protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,web_path,tags,jump_conn_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.Name, c.Protocol, c.Host, c.Username, c.AuthMethod, c.Password, c.PrivateKey, "", c.FolderID, owner, c.WebPath, tagsString(c.Tags), c.JumpID)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	id64, _ := res.LastInsertId()
	id := int(id64)
	saveVisualLabel(db, "connection", id, owner, c.Label)
	if len(c.Options) > 0 {
		db.Exec(`UPDATE connections SET options=? WHERE id=?`, string(jsonMarshal(c.Options)), id)
	}
	if in.Notes != nil {
		db.Exec(`UPDATE connections SET notes=? WHERE id=?`, *in.Notes, id)
	}
	statusMon.poke()
	auditLogRef(r, sa.UserID, sa.Username, "connection.created", c.Name, map[string]interface{}{"host": c.Host, "protocol": c.Protocol,
		"share_id": sa.Share.ID, "owner": usernameOf(owner)}, auditRef{ConnID: id})
	saved, err := loadConnectionRaw(id)
	if err != nil {
		saved = plain
	}
	w.WriteHeader(http.StatusCreated)
	jsonOK(w, shareTeamConnView(saved, sa.Share))
}

func shareTeamUpdateConn(w http.ResponseWriter, r *http.Request, sa *ShareAccess, cur Connection) {
	var in shareTeamConn
	if !decodeShareTeam(w, r, &in) {
		return
	}
	auth, err := in.memberAuth()
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	jump, jumpSet, err := in.memberJump(sa.Share)
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	owner := sa.Share.OwnerID
	c := cur
	applyShareTeamInput(&c, in)
	// The stored choices; the effective route is worked out below.
	c.JumpID, c.ProxyID = cur.jumpRaw, cur.proxyRaw
	if jumpSet {
		c.JumpID = jump
	}
	if in.FolderID != nil && *in.FolderID != intOr(cur.FolderID) {
		if !shareHasFolder(sa.Share, *in.FolderID) {
			jsonError(w, "The connection can only be moved to a shared folder", 400)
			return
		}
		c.FolderID = in.FolderID
	}
	// The member cannot choose the owner's stored secrets. Picking another method, or giving a
	// login of their own, replaces the saved login; otherwise it stays as it is.
	dropLogin := func(method string) {
		c.AuthMethod, c.Password, c.PrivateKey, c.KeyPath, c.KeyID, c.CredentialID = method, "", "", "", nil, nil
	}
	own := func(m string) bool { return m == "PASSWORD" || m == "KEY" }
	protoChanged := !strings.EqualFold(strings.TrimSpace(c.Protocol), cur.Protocol)
	if auth != "" && auth != cur.AuthMethod {
		dropLogin(auth)
	} else if protoChanged || in.Password != nil && *in.Password != "" && !own(cur.AuthMethod) {
		dropLogin(firstNonEmpty(auth, "PASSWORD"))
	}
	if err := normalizeConnection(&c); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if c.Protocol == "SERIAL" && (cur.Protocol != "SERIAL" || c.Host != cur.Host) {
		jsonError(w, "Serial ports cannot be added or changed through a share", 403)
		return
	}
	if jumpSet {
		if err := validateJump(owner, cur.ID, c.JumpID); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
	}
	next := c
	next.ID, next.UserID = cur.ID, owner
	if err := applyFolderDefaults(&next); err != nil {
		databaseDown(w, "read the folder defaults", err)
		return
	}
	if (routeChanged(cur, next) || protoChanged) && !shareTeamRouteOK(w, cur.ID, c, next) {
		return
	}
	// A new address never receives the owner's saved login, and neither does a new way there,
	// unless WRM knows the server's host key for certain (as for the owner, secret_moves.go).
	addressChanged := connAddress(cur) != connAddress(c)
	newWay := routeChanged(cur, next) && !hostKeyKnown(cur, next)
	if (addressChanged || routeChanged(cur, next)) && passwordsBehind(owner, cur.ID) {
		jsonError(w, "Connections with saved passwords go through this server, so only its owner can change the address or the way there", 403)
		return
	}
	if bmcPasswordMoves(cur, next) {
		jsonError(w, "The management controller of this server is reached through its jump host, so only its owner can change the jump host", 403)
		return
	}
	if !strings.EqualFold(c.Host, cur.Host) || newWay || cur.AuthMethod == "WRM_CA" && c.Username != cur.Username {
		if own(c.AuthMethod) {
			dropLogin(c.AuthMethod)
		} else {
			dropLogin("PASSWORD")
		}
	}
	changed := []string{}
	if cur.Password != "" && c.Password == "" || cur.PrivateKey != "" && c.PrivateKey == "" || !own(cur.AuthMethod) && c.AuthMethod != cur.AuthMethod {
		changed = append(changed, "secrets_cleared")
	}
	if in.PrivateKey != nil && *in.PrivateKey != "" && c.AuthMethod == "KEY" {
		c.PrivateKey, c.Password = *in.PrivateKey, "" // a saved password was the passphrase of the old key
		changed = append(changed, "private_key")
	}
	if in.Password != nil && *in.Password != "" {
		c.Password = *in.Password
		changed = append(changed, "password")
	}
	for f, same := range map[string]bool{"name": c.Name == cur.Name, "host": c.Host == cur.Host, "username": c.Username == cur.Username,
		"protocol": c.Protocol == cur.Protocol, "auth_method": c.AuthMethod == cur.AuthMethod, "jump_host": intPtrEq(c.JumpID, cur.jumpRaw), "web_path": c.WebPath == cur.WebPath, "folder": intPtrEq(c.FolderID, cur.FolderID)} {
		if !same {
			changed = append(changed, f)
		}
	}
	if in.Notes != nil {
		if err := validNotes(*in.Notes); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
	}
	edited := next
	if in.Tags == nil {
		edited.Tags = nil
	}
	if !jitGuarded(w, r, sa.UserID, func(ix *jitIndex) { ix.setConn(edited) }) {
		return
	}
	encryptConnectionSecrets(&c)
	if _, err := db.Exec(`UPDATE connections SET name=?,protocol=?,host=?,username=?,auth_method=?,password=?,private_key=?,key_path=?,key_id=?,credential_id=?,folder_id=?,web_path=?,jump_conn_id=? WHERE id=? AND user_id=?`,
		c.Name, c.Protocol, c.Host, c.Username, c.AuthMethod, c.Password, c.PrivateKey, c.KeyPath, c.KeyID, c.CredentialID, c.FolderID, c.WebPath, c.JumpID, cur.ID, owner); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	saveVisualLabel(db, "connection", cur.ID, owner, in.Label)
	if c.Protocol != cur.Protocol {
		changedConnectionCertCheck(&c, cur.Protocol, nil)
		if c.Options != nil {
			if _, err := db.Exec(`UPDATE connections SET options=? WHERE id=?`, string(jsonMarshal(c.Options)), cur.ID); err != nil {
				jsonError(w, err.Error(), 500)
				return
			}
		}
	}
	if in.Tags != nil {
		db.Exec(`UPDATE connections SET tags=? WHERE id=?`, tagsString(c.Tags), cur.ID)
	}
	if in.Notes != nil && *in.Notes != loadNotes(cur.ID) {
		db.Exec(`UPDATE connections SET notes=? WHERE id=?`, *in.Notes, cur.ID)
		changed = append(changed, "notes")
	}
	statusMon.poke()
	if slices.Contains(changed, "password") {
		sudoUnblock(cur.ID)
	}
	sudoRecheck(r, sa.UserID, owner) // a changed destination drops the owner's sudo password
	if len(changed) > 0 {
		restartTunnels(cur.ID) // as after the owner's own change: they use the new settings
	}
	auditLogRef(r, sa.UserID, sa.Username, "connection.updated", c.Name, map[string]interface{}{"id": cur.ID, "changed": changed,
		"share_id": sa.Share.ID, "owner": usernameOf(owner)}, auditRef{ConnID: cur.ID})
	saved, _ := loadConnectionRaw(cur.ID)
	v := shareTeamConnView(saved, sa.Share)
	v["login_removed"] = slices.Contains(changed, "secrets_cleared") && saved.Password == "" && saved.PrivateKey == ""
	jsonOK(w, v)
}

func intOr(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func shareTeamFolders(w http.ResponseWriter, r *http.Request, sa *ShareAccess, rest []string) {
	var in struct {
		Name     string `json:"name"`
		ParentID int    `json:"parent_id"`
	}
	if !decodeShareTeam(w, r, &in) {
		return
	}
	in.Name = truncateStr(strings.TrimSpace(in.Name), 120)
	if in.Name == "" {
		jsonError(w, "Name is required", 400)
		return
	}
	owner := sa.Share.OwnerID
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		folderHierarchyMu.Lock()
		defer folderHierarchyMu.Unlock()
		if !shareHasFolder(sa.Share, in.ParentID) {
			jsonError(w, "Choose a shared folder as the parent", 400)
			return
		}
		if err := validateFolderParent(owner, &Folder{Name: in.Name, ParentID: &in.ParentID}); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		var sort int
		db.QueryRow(`SELECT COALESCE(MAX(sort_order),0)+1 FROM folders WHERE user_id=? AND parent_id=?`, owner, in.ParentID).Scan(&sort)
		res, err := db.Exec(`INSERT INTO folders (name,user_id,parent_id,sort_order) VALUES (?,?,?,?)`, in.Name, owner, in.ParentID, sort)
		if err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		id, _ := res.LastInsertId()
		auditLog(r, sa.UserID, "folder.created", in.Name, map[string]interface{}{"id": id, "share_id": sa.Share.ID, "owner": usernameOf(owner)})
		w.WriteHeader(http.StatusCreated)
		jsonOK(w, map[string]interface{}{"id": id, "name": in.Name, "parent_id": in.ParentID})
	case len(rest) == 1 && r.Method == http.MethodPut:
		id, _ := strconv.Atoi(rest[0])
		if id <= 0 || !shareHasFolder(sa.Share, id) {
			jsonError(w, "Folder not found", 404)
			return
		}
		var old string
		db.QueryRow(`SELECT name FROM folders WHERE id=?`, id).Scan(&old)
		db.Exec(`UPDATE folders SET name=? WHERE id=? AND user_id=?`, in.Name, id, owner)
		auditLog(r, sa.UserID, "folder.updated", in.Name, map[string]interface{}{"id": id, "old_name": old, "share_id": sa.Share.ID, "owner": usernameOf(owner)})
		jsonOK(w, map[string]interface{}{"id": id, "name": in.Name})
	default:
		jsonError(w, "Not found", 404)
	}
}

// shareTeamTunnels lists, starts and stops the tunnels the owner configured on the
// shared connections. The owner's tunnel policy applies (the tunnel runs as the owner's),
// and the member's own account must be allowed to use tunnels too.
func shareTeamTunnels(w http.ResponseWriter, r *http.Request, sa *ShareAccess, rest []string) {
	owner := sa.Share.OwnerID
	shared := map[int]SharedConn{}
	for _, c := range sharedConnectionsFor(sa.Share) {
		shared[c.ID] = c
	}
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			jsonError(w, "Method not allowed", 405)
			return
		}
		out := []tunnelView{}
		for _, d := range loadTunnelDefs("user_id=?", owner) {
			c, ok := shared[d.ConnID]
			if !ok {
				continue
			}
			key := "t" + strconv.Itoa(d.ID)
			if t := tunnelMgr.get(key); t != nil {
				out = append(out, t.view())
				continue
			}
			out = append(out, tunnelMgr.stoppedView(d, c.Name, c.Host, ""))
		}
		allowed := tunnelsAllowedFor(sa.UserID) == nil && tunnelsAllowedFor(owner) == nil
		jsonOK(w, map[string]interface{}{"tunnels": out, "allowed": allowed})
		return
	}
	if len(rest) != 2 || r.Method != http.MethodPost || !strings.HasPrefix(rest[0], "t") {
		jsonError(w, "Not found", 404)
		return
	}
	id, err := strconv.Atoi(strings.TrimPrefix(rest[0], "t"))
	if err != nil {
		jsonError(w, "Not found", 404)
		return
	}
	def, err := loadTunnelDef(id)
	if err != nil || def.UserID != owner {
		jsonError(w, "Not found", 404)
		return
	}
	if _, ok := shared[def.ConnID]; !ok {
		jsonError(w, "Not found", 404)
		return
	}
	key := rest[0]
	switch rest[1] {
	case "stop":
		if tunnelMgr.get(key) != nil {
			tunnelMgr.stop(key, sa.UserID, "stopped by "+sa.Username+" (share)")
		}
		jsonOK(w, map[string]bool{"ok": true})
	case "start":
		for _, uid := range []int{sa.UserID, owner} {
			if err := tunnelsAllowedFor(uid); err != nil {
				jsonError(w, err.Error(), 403)
				return
			}
		}
		if err := validateTunnelDef(&def, owner); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		c, err := loadConnection(def.ConnID)
		if err != nil || c.UserID != owner {
			jsonError(w, "Not found", 404)
			return
		}
		grantID, ok := requireTunnel(w, r, sa.UserID, c, def)
		if !ok {
			return
		}
		t, err := tunnelMgr.startAs(key, def, c, shareLive(r, sa, c.ID, PermManageTunnels, grantID), "manual", r)
		if err != nil {
			jsonError(w, err.Error(), 502)
			return
		}
		jsonOK(w, t.view())
	default:
		jsonError(w, "Not found", 404)
	}
}

// shareTeamConnTunnels lists and replaces the tunnels of a shared SSH connection for a
// member with the "add and edit tunnels" permission. The tunnels stay the owner's and
// must be allowed by the tunnel policies of both the owner and the member.
func shareTeamConnTunnels(w http.ResponseWriter, r *http.Request, ident, connIdent string) {
	sa, ok := shareTeamAccess(w, r, ident, PermEditTunnels)
	if !ok {
		return
	}
	id, _ := strconv.Atoi(connIdent)
	if id <= 0 || !shareHasConnection(sa.Share, id) {
		jsonError(w, "Connection not found", 404)
		return
	}
	c, err := loadConnection(id) // decrypted: changed running tunnels are restarted
	if err != nil || c.UserID != sa.Share.OwnerID {
		jsonError(w, "Connection not found", 404)
		return
	}
	switch r.Method {
	case http.MethodGet:
		jsonOK(w, loadTunnelDefs("conn_id=?", c.ID))
	case http.MethodPut:
		grantID, ok := jitRequire(w, r, sa.UserID, c.ID, "tunnel")
		if !ok {
			return
		}
		putConnectionTunnels(w, r, c, shareLive(r, sa, c.ID, PermEditTunnels, grantID), map[string]interface{}{
			"share_id": sa.Share.ID, "owner": usernameOf(sa.Share.OwnerID)})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}
