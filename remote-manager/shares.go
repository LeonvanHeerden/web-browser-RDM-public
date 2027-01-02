package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ─── SHARING MODEL ───────────────────────────────────
//
// A share gives other people access to some of your connections through a link
// (/share/<token>) and opens a live collaboration room (chat, voice, terminal sharing).
//
// Access mode
//   members – only the users added as members (sign-in required)
//   users   – every signed-in user of this WRM server who has the link
//   link    – anyone with the link, also people without an account (guests)
// An optional password protects the users/link modes (members never need it).
//
// Roles (what someone can do in a share)
//   observer  – chat, voice, watch shared terminals; no access to the connections
//   viewer    – + browse and download files (read-only)
//   operator  – + terminals, upload/edit/delete files, share own terminal, receive control
//   moderator – + manage people in the room: roles, mute, kick, ban
//   owner     – the creator of the share: everything, incl. settings and members

const (
	RoleObserver  = "observer"
	RoleViewer    = "viewer"
	RoleOperator  = "operator"
	RoleModerator = "moderator"
	RoleOwner     = "owner"

	PermFilesRead   = "files_read"
	PermTerminal    = "terminal"
	PermFilesWrite  = "files_write"
	PermShareScreen = "share_screen"
	PermControl     = "control"
	PermModerate    = "moderate"
	PermManage      = "manage"
)

var roleRank = map[string]int{RoleObserver: 1, RoleViewer: 2, RoleOperator: 3, RoleModerator: 4, RoleOwner: 5}

var permMinRank = map[string]int{
	PermFilesRead: 2, PermTerminal: 3, PermFilesWrite: 3, PermShareScreen: 3, PermControl: 3, PermModerate: 4, PermManage: 5,
}

func roleCan(role, perm string) bool {
	need, ok := permMinRank[perm]
	return ok && roleRank[role] >= need
}

func rolePerms(role string) map[string]bool {
	out := map[string]bool{}
	for p := range permMinRank {
		out[p] = roleCan(role, p)
	}
	return out
}

// Extra share permissions that depend on the share's team-management switches (#192).
const (
	PermManageTunnels     = "manage_tunnels" // start and stop (enable / disable) tunnels
	PermEditTunnels       = "edit_tunnels"   // add, edit and remove tunnels
	PermManageConnections = "manage_connections"
)

// sharePerms is rolePerms plus the team-management permissions the share allows for
// this participant: operators and above who are signed in (guests never get them).
func sharePerms(s ShareLink, role string, guest bool) map[string]bool {
	out := rolePerms(role)
	team := !guest && roleRank[role] >= roleRank[RoleOperator]
	out[PermManageTunnels] = team && s.AllowTunnels
	out[PermEditTunnels] = team && s.AllowTunnelEdit
	out[PermManageConnections] = team && s.AllowEdit
	return out
}

// validAssignableRole: roles that can be given to members / participants.
func validAssignableRole(role string, maxRank int) bool {
	r, ok := roleRank[role]
	return ok && role != RoleOwner && r <= maxRank
}

type ShareLink struct {
	ID           int    `json:"id"`
	OwnerID      int    `json:"owner_id"`
	Token        string `json:"token"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
	Public       bool   `json:"public"` // listed under "Shared with me" for every user
	Active       bool   `json:"active"`
	CreatedAt    string `json:"created_at"`
	AccessMode   string `json:"access_mode"`
	GuestRole    string `json:"guest_role"`
	ExpiresAt    string `json:"expires_at"`
	// Team management switches (#192): operators and above may manage the shared
	// connections' tunnels / add and edit connections and folders. Off by default.
	AllowTunnels bool `json:"allow_tunnels"` // start and stop (enable / disable) tunnels
	AllowEdit    bool `json:"allow_edit"`
	// AllowTunnelEdit: operators and above may add, edit and remove the tunnels of the
	// shared SSH connections (v14.11.5). Separate from AllowTunnels, off by default.
	AllowTunnelEdit bool `json:"allow_tunnel_edit"`
}

const shareCols = `id, owner_id, token, name, COALESCE(password_hash,''), public, active, created_at, access_mode, guest_role, expires_at, allow_tunnels, allow_edit, allow_tunnel_edit`

func scanShare(sc interface{ Scan(...interface{}) error }) (ShareLink, error) {
	var s ShareLink
	err := sc.Scan(&s.ID, &s.OwnerID, &s.Token, &s.Name, &s.PasswordHash, &s.Public, &s.Active, &s.CreatedAt, &s.AccessMode, &s.GuestRole, &s.ExpiresAt, &s.AllowTunnels, &s.AllowEdit, &s.AllowTunnelEdit)
	return s, err
}

func getShareByToken(token string) (ShareLink, error) {
	return scanShare(db.QueryRow(`SELECT `+shareCols+` FROM share_links WHERE token=?`, token))
}

func getShareByID(id int) (ShareLink, error) {
	return scanShare(db.QueryRow(`SELECT `+shareCols+` FROM share_links WHERE id=?`, id))
}

const shareAccessCookieTTL = 24 * time.Hour

func shareAccessCookieName(shareID int) string { return "wrm_share_access_" + strconv.Itoa(shareID) }

func shareAccessCookieValue(share ShareLink, expires int64) string {
	e := strconv.FormatInt(expires, 10)
	return e + "." + signValue("share-access-v1", strconv.Itoa(share.ID), share.Token, e)
}

func validShareAccessCookie(r *http.Request, share ShareLink) bool {
	c, err := r.Cookie(shareAccessCookieName(share.ID))
	if err != nil {
		return false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return false
	}
	expires, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || expires <= time.Now().Unix() {
		return false
	}
	return verifySigned(parts[1], "share-access-v1", strconv.Itoa(share.ID), share.Token, parts[0])
}

func setShareAccessCookie(w http.ResponseWriter, r *http.Request, share ShareLink) {
	expires := time.Now().Add(shareAccessCookieTTL).Unix()
	http.SetCookie(w, &http.Cookie{Name: shareAccessCookieName(share.ID), Value: shareAccessCookieValue(share, expires), Path: "/", MaxAge: int(shareAccessCookieTTL.Seconds()), HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode})
}

// apiShareAccessHandler exchanges the bearer link once for an HttpOnly, per-share
// cookie. The cookie is bound to the current token, so rotating the link invalidates it.
func apiShareAccessHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || strings.TrimSpace(in.Token) == "" {
		jsonError(w, "Share not found", 404)
		return
	}
	share, err := getShareByToken(strings.TrimSpace(in.Token))
	if err != nil {
		answerNotFound(w, "Share not found or deleted", err)
		return
	}
	ensureGuestCookie(w, r)
	setShareAccessCookie(w, r, share)
	jsonOK(w, map[string]int{"share_id": share.ID})
}

// shareFromRequest finds the share a request names by its link or, with the share's cookie, by its
// number; sql.ErrNoRows means that there is none for this request.
func shareFromRequest(r *http.Request, identifier string) (ShareLink, error) {
	if id, err := strconv.Atoi(identifier); err == nil && id > 0 {
		share, err := getShareByID(id)
		if err == nil && !validShareAccessCookie(r, share) {
			return ShareLink{}, sql.ErrNoRows
		}
		return share, err
	}
	return getShareByToken(identifier)
}

// shareNotFound refuses a share that could not be read.
func shareNotFound(msg string, err error) *shareDenied {
	if errors.Is(err, sql.ErrNoRows) {
		return denied(404, "not_found", msg)
	}
	return shareUnknown(err)
}

const shareUnknownReason = "database"

// shareUnknown refuses because WRM cannot check the access now: somebody who was removed must not
// come in, and nobody who is in is thrown out for it (revalidateRoom).
func shareUnknown(err error) *shareDenied {
	logLine("check the access to a share: %v", err)
	return denied(http.StatusServiceUnavailable, shareUnknownReason, databaseDownMessage)
}

func (s ShareLink) expired() bool {
	t, ok := parseTS(s.ExpiresAt)
	return ok && time.Now().After(t)
}

// ─── ACCESS RESOLUTION ───────────────────────────────

// accessCtx is what identifies someone towards a share. It is kept by open room
// connections and terminals so access can be re-checked when the share changes.
type accessCtx struct {
	UserID    int
	GuestPKey string // "g:<hash>" for people without an account
	PwCookie  string // value of the share password cookie
	IP        string
}

type ShareAccess struct {
	Share    ShareLink
	Role     string
	PKey     string
	UserID   int
	Username string
	Name     string
	Guest    bool
	Member   bool
	IsOwner  bool
	Ctx      accessCtx
}

type shareDenied struct {
	Code    int    `json:"-"`
	Reason  string `json:"reason"`
	Message string `json:"error"`
}

func denied(code int, reason, msg string) *shareDenied {
	return &shareDenied{Code: code, Reason: reason, Message: msg}
}

const guestCookieName = "wrm_guest"

func sharePwCookieName(shareID int) string { return fmt.Sprintf("wrm_sp_%d", shareID) }

func sharePwCookieValue(s ShareLink) string {
	exp := strconv.FormatInt(time.Now().Add(7*24*time.Hour).Unix(), 10)
	return exp + "." + signValue("sharepw", strconv.Itoa(s.ID), s.PasswordHash, exp)
}

func sharePwCookieValid(s ShareLink, v string) bool {
	i := strings.IndexByte(v, '.')
	if i < 0 {
		return false
	}
	exp, sig := v[:i], v[i+1:]
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > n {
		return false
	}
	return verifySigned(sig, "sharepw", strconv.Itoa(s.ID), s.PasswordHash, exp)
}

func guestPKeyFromRaw(raw string) string {
	if len(raw) < 16 || len(raw) > 100 {
		return ""
	}
	return "g:" + sha256Hex("wrm-guest:" + raw)[:32]
}

// ensureGuestCookie gives a browser without an account a stable anonymous identity.
func ensureGuestCookie(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(guestCookieName); err == nil && guestPKeyFromRaw(c.Value) != "" {
		return guestPKeyFromRaw(c.Value)
	}
	raw := randomToken(24)
	setCookie(w, r, guestCookieName, raw, 90*86400)
	r.AddCookie(&http.Cookie{Name: guestCookieName, Value: raw})
	return guestPKeyFromRaw(raw)
}

func accessCtxFromRequest(r *http.Request, share ShareLink) accessCtx {
	ctx := accessCtx{IP: clientIP(r)}
	if uid, err := currentUserID(r); err == nil {
		ctx.UserID = uid
	}
	if c, err := r.Cookie(guestCookieName); err == nil {
		ctx.GuestPKey = guestPKeyFromRaw(c.Value)
	}
	if c, err := r.Cookie(sharePwCookieName(share.ID)); err == nil {
		ctx.PwCookie = c.Value
	}
	return ctx
}

func resolveShareAccess(r *http.Request, share ShareLink) (*ShareAccess, *shareDenied) {
	// Somebody who is signed in must not pass as a guest: the share may have removed the account.
	if _, err := lookupSession(r); errors.Is(err, errSessionUnknown) {
		return nil, shareUnknown(err)
	}
	return resolveShareAccessCtx(share, accessCtxFromRequest(r, share))
}

func resolveShareAccessCtx(share ShareLink, ctx accessCtx) (*ShareAccess, *shareDenied) {
	if share.ID == 0 {
		return nil, denied(404, "not_found", "Share not found")
	}
	lock, err := effectiveLockdown()
	if err != nil {
		return nil, shareUnknown(err)
	}
	a := &ShareAccess{Share: share, Ctx: ctx}
	breakGlass := false
	if ctx.UserID > 0 {
		u, err := loadUser("id=?", ctx.UserID)
		if noRow(err) != nil {
			return nil, shareUnknown(err)
		}
		if err != nil || u.Disabled {
			ctx.UserID = 0
			a.Ctx.UserID = 0
		} else {
			a.UserID, a.Username, a.PKey = ctx.UserID, u.Username, "u:"+strconv.Itoa(ctx.UserID)
			a.Name = nonEmpty(u.DisplayName, u.Username)
			breakGlass = u.BreakGlass
		}
	}
	if lock.On && !breakGlass {
		return nil, denied(403, "lockdown", "WRM is in lockdown: shares are paused")
	}
	if a.UserID > 0 && a.UserID == share.OwnerID {
		a.Role, a.IsOwner = RoleOwner, true
		return a, nil
	}
	if !share.Active {
		return nil, denied(403, "inactive", "This share is paused by its owner")
	}
	if share.expired() {
		return nil, denied(410, "expired", "This share has expired")
	}
	direct, team := "", "" // the role given by name, and the best one of the person's teams
	if a.UserID > 0 {
		var role string
		err := db.QueryRow(`SELECT role FROM share_members WHERE share_id=? AND user_id=?`, share.ID, a.UserID).Scan(&role)
		if noRow(err) != nil {
			return nil, shareUnknown(err)
		}
		if err == nil {
			if _, ok := roleRank[role]; !ok || role == RoleOwner {
				role = RoleOperator
			}
			direct = role
		}
		if team, err = teamShareRole(share.ID, a.UserID); err != nil {
			return nil, shareUnknown(err)
		}
		a.Role = personShareRole(direct, team, "")
		a.Member = a.Role != ""
	}
	if !a.Member {
		mode := share.AccessMode
		if mode == "link" && !settingBool("allow_link_shares") {
			byAdmin, err := readIsAdmin(share.OwnerID)
			if err != nil {
				return nil, shareUnknown(err)
			}
			if !byAdmin {
				// Disabling guest links must not turn the link into "any signed-in account".
				return nil, denied(403, "link_shares_disabled", "The administrator has disabled links for people without an account.")
			}
		}
		switch mode {
		case "members":
			if a.UserID == 0 {
				return nil, denied(401, "login_required", "Sign in to open this share")
			}
			return nil, denied(403, "not_member", "You are not a member of this share. Ask its owner to add you.")
		case "users":
			if a.UserID == 0 {
				return nil, denied(401, "login_required", "Sign in to open this share")
			}
		default: // link
			if a.UserID == 0 {
				if ctx.GuestPKey == "" {
					return nil, denied(401, "guest_cookie", "Reload the page")
				}
				a.Guest, a.PKey = true, ctx.GuestPKey
			}
		}
		if share.PasswordHash != "" && !sharePwCookieValid(share, ctx.PwCookie) {
			return nil, denied(401, "password_required", "This share is password protected")
		}
		a.Role = share.GuestRole
		if !validAssignableRole(a.Role, roleRank[RoleOperator]) {
			a.Role = RoleViewer
		}
	}
	// A share opens its owner's servers with the owner's stored logins: it pauses with the account.
	if stopped, err := readAccountStopped(share.OwnerID); err != nil {
		return nil, shareUnknown(err)
	} else if stopped {
		return nil, denied(403, "owner_disabled", "This share is paused: the account of its owner is not active")
	}
	// Per-person override set by the owner or a moderator (role change, ban).
	var override string
	var banned int
	var pname string
	err = db.QueryRow(`SELECT role, banned, name FROM share_participants WHERE share_id=? AND pkey=?`, share.ID, a.PKey).Scan(&override, &banned, &pname)
	if noRow(err) != nil {
		return nil, shareUnknown(err)
	}
	if err == nil {
		if banned == 1 {
			return nil, denied(403, "banned", "You were removed from this share")
		}
		if role := personShareRole(direct, team, override); role != "" {
			a.Role = role
		}
		if a.Guest && pname != "" {
			a.Name = pname
		}
	}
	if a.Guest && a.Name == "" {
		a.Name = "Guest-" + strings.ToUpper(a.PKey[2:6])
	}
	return a, nil
}

func resolveShareToken(r *http.Request, token string) (*ShareAccess, *shareDenied) {
	share, err := getShareByToken(strings.TrimSpace(token))
	if err != nil {
		return nil, shareNotFound("Share not found or deleted", err)
	}
	return resolveShareAccess(r, share)
}

// ─── CONNECTION AUTHORIZATION ────────────────────────

type SharedConn struct {
	FolderPath string `json:"folder_path,omitempty"`
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	Host       string `json:"host"`
	Username   string `json:"username"`
	FolderID   *int   `json:"folder_id"`
	// v14.60.0: the owner's colour and icon, and how many tunnels the connection has. The
	// number is only sent to members who may manage tunnels (hideSharedTunnels).
	Label   *visualLabel `json:"label,omitempty"`
	Tunnels int          `json:"tunnels,omitempty"`
}

// hideSharedTunnels removes the tunnel counts for people who may not use the tunnels of a share.
func hideSharedTunnels(conns []SharedConn, perms map[string]bool) {
	if perms[PermManageTunnels] || perms[PermEditTunnels] {
		return
	}
	for i := range conns {
		conns[i].Tunnels = 0
	}
}

func sharedConnectionsFor(share ShareLink) []SharedConn {
	out, _ := readSharedConnections(share)
	return out
}

// readSharedConnections also says when the list could not be read or is not complete.
func readSharedConnections(share ShareLink) ([]SharedConn, error) {
	folders := foldersByID(loadFolders(share.OwnerID))
	labels := visualLabelsFor("connection")
	rows, err := db.Query(`SELECT id, name, protocol, host, username, folder_id,
		(SELECT COUNT(*) FROM connection_tunnels t WHERE t.conn_id=connections.id) FROM connections
		WHERE user_id=? AND (id IN (SELECT connection_id FROM share_items WHERE share_id=? AND connection_id IS NOT NULL)
		OR folder_id IN (`+shareFolderSubtreeSQL+`)) ORDER BY name COLLATE NOCASE, name, id`,
		share.OwnerID, share.ID, share.ID, share.OwnerID, share.OwnerID)
	out := []SharedConn{}
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var c SharedConn
		if err := rows.Scan(&c.ID, &c.Name, &c.Protocol, &c.Host, &c.Username, &c.FolderID, &c.Tunnels); err != nil {
			return out, err
		}
		c.Label = labels[c.ID]
		if c.FolderID != nil {
			c.FolderPath = folders.path(*c.FolderID)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type SharedFolder struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ParentID  *int   `json:"parent_id"`
	Path      string `json:"path"`
	SortOrder int    `json:"sort_order"`

	Label *visualLabel `json:"label,omitempty"`
}

// sharedFoldersFor returns the folder skeleton of a share. A shared folder brings its
// whole subtree; a separately shared connection also brings the folders above it so the
// shared tree keeps the same hierarchy as the owner's tree.
func sharedFoldersFor(share ShareLink, conns []SharedConn) []SharedFolder {
	folders := loadFolders(share.OwnerID)
	byID := map[int]Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	allowed := map[int]bool{}
	if rows, err := db.Query(`SELECT folder_id FROM share_items WHERE share_id=? AND folder_id IS NOT NULL`, share.ID); err == nil {
		for rows.Next() {
			var id int
			if rows.Scan(&id) == nil {
				for _, sub := range folderSubtreeIDs(folders, id) {
					allowed[sub] = true
				}
			}
		}
		rows.Close()
	}
	for _, c := range conns {
		id := 0
		if c.FolderID != nil {
			id = *c.FolderID
		}
		for n := 0; id > 0 && n < folderMaxDepth; n++ {
			if allowed[id] {
				break
			}
			allowed[id] = true
			f, ok := byID[id]
			if !ok || f.ParentID == nil {
				break
			}
			id = *f.ParentID
		}
	}
	labels := visualLabelsFor("folder")
	out := []SharedFolder{}
	for _, f := range folders {
		if !allowed[f.ID] {
			continue
		}
		parent := f.ParentID
		if parent != nil && !allowed[*parent] {
			parent = nil // the shared root starts here
		}
		out = append(out, SharedFolder{ID: f.ID, Name: f.Name, ParentID: parent, Path: f.Path, SortOrder: f.SortOrder, Label: labels[f.ID]})
	}
	return out
}

func shareHasConnection(share ShareLink, connID int) bool {
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM connections WHERE id=? AND user_id=? AND (id IN (SELECT connection_id FROM share_items WHERE share_id=? AND connection_id IS NOT NULL)
		OR folder_id IN (`+shareFolderSubtreeSQL+`))`, connID, share.OwnerID, share.ID, share.ID, share.OwnerID, share.OwnerID).Scan(&n)
	return n > 0
}

type connAccess struct {
	UserID    int          // signed-in user (0 for guests)
	Share     *ShareAccess // nil when the user owns the connection
	GrantID   int          // approved just-in-time grant used for this access (0 = none/not protected)
	SessionID int          // sign-in session id, when known (for the SSH certificate key id)
}

func (a *connAccess) actor() (int, string) {
	if a.Share != nil {
		if a.Share.Guest {
			return 0, a.Share.Name + " (guest)"
		}
		return a.Share.UserID, a.Share.Username
	}
	return a.UserID, usernameOf(a.UserID)
}

// caActor returns the WRM user and session the SSH certificate (WRM_CA) is issued for.
func (a *connAccess) caActor(sessionID string) *sshCAActor {
	uid, name := a.actor()
	if sessionID == "" {
		if a.SessionID > 0 {
			sessionID = "s" + strconv.Itoa(a.SessionID)
		} else {
			sessionID = "session"
		}
	}
	// Shared sessions never get port forwarding in the certificate: tunnels stay with the owner.
	act := &sshCAActor{UserID: uid, Username: name, SessionID: sessionID}
	if a.Share != nil {
		act.Tunnels, act.TunnelsSet = false, true
	}
	return act
}

// withConnection attaches the acting user to a connection loaded after authorizeConnection.
func (a *connAccess) withConnection(c Connection, sessionID string) Connection {
	c.caActor = a.caActor(sessionID)
	if c.by == nil {
		by := a.live(c.ID, "")
		c.by = &by
	}
	return c
}

// authorizeConnection checks that the request may use the connection for perm. Owners of
// the connection may do everything; others need a share_token whose role allows perm.
func authorizeConnection(r *http.Request, connID int, perm string) (*connAccess, int, string) {
	if connID <= 0 {
		return nil, 404, "Connection not found"
	}
	sessionID := 0
	if session, err := lookupSession(r); err == nil {
		sessionID = session.ID
		if session.Restricted != "" {
			return nil, 403, restrictedMessage(session.Restricted)
		}
		if screenLockRefuses(session, r) {
			return nil, http.StatusLocked, "WRM is locked; unlock it first"
		}
		userID := session.UserID
		if isAuditorUser(userID) {
			return nil, 403, "Security auditors cannot open connections"
		}
		if userOwnsConnection(connID, userID) {
			grantID, jerr := jitCheckReq(r, userID, connID, perm)
			if jerr != nil {
				code := 403
				if je, ok := jerr.(*jitError); ok && je.code > 0 {
					code = je.code
				}
				return nil, code, jerr.Error()
			}
			return &connAccess{UserID: userID, GrantID: grantID, SessionID: sessionID}, 0, ""
		}
	} else if errors.Is(err, errSessionUnknown) {
		return nil, http.StatusServiceUnavailable, databaseDownMessage
	}
	shareID := strings.TrimSpace(r.URL.Query().Get("share_id"))
	if shareID != "" {
		share, err := shareFromRequest(r, shareID)
		if err != nil {
			d := shareNotFound("Connection not found", err)
			return nil, d.Code, d.Message
		}
		sa, d := resolveShareAccess(r, share)
		if d != nil {
			return nil, d.Code, d.Message
		}
		if !shareHasConnection(sa.Share, connID) {
			return nil, 404, "Connection not found"
		}
		if !roleCan(sa.Role, perm) {
			return nil, 403, fmt.Sprintf("Your role in this share (%s) does not allow this action", sa.Role)
		}
		grantID, jerr := jitCheckReq(r, sa.UserID, connID, perm)
		if jerr != nil {
			code := 403
			if je, ok := jerr.(*jitError); ok && je.code > 0 {
				code = je.code
			}
			return nil, code, jerr.Error()
		}
		return &connAccess{UserID: sa.UserID, Share: sa, GrantID: grantID, SessionID: sessionID}, 0, ""
	}
	token := strings.TrimSpace(r.URL.Query().Get("share_token"))
	if token == "" {
		return nil, 404, "Connection not found"
	}
	sa, d := resolveShareToken(r, token)
	if d != nil {
		return nil, d.Code, d.Message
	}
	if !shareHasConnection(sa.Share, connID) {
		return nil, 404, "Connection not found"
	}
	if !roleCan(sa.Role, perm) {
		return nil, 403, fmt.Sprintf("Your role in this share (%s) does not allow this action", sa.Role)
	}
	grantID, jerr := jitCheckReq(r, sa.UserID, connID, perm)
	if jerr != nil {
		code := 403
		if je, ok := jerr.(*jitError); ok && je.code > 0 {
			code = je.code
		}
		return nil, code, jerr.Error()
	}
	return &connAccess{UserID: sa.UserID, Share: sa, GrantID: grantID, SessionID: sessionID}, 0, ""
}

// ─── PARTICIPANT RECORDS ─────────────────────────────

func touchParticipant(sa *ShareAccess, ip string) {
	now := time.Now().UTC().Format(time.RFC3339)
	var uid interface{}
	if sa.UserID > 0 {
		uid = sa.UserID
	}
	db.Exec(`INSERT INTO share_participants (share_id, pkey, user_id, name, first_seen, last_seen, last_ip) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(share_id, pkey) DO UPDATE SET last_seen=excluded.last_seen, last_ip=excluded.last_ip,
		name=CASE WHEN share_participants.user_id IS NOT NULL OR share_participants.name='' THEN excluded.name ELSE share_participants.name END`,
		sa.Share.ID, sa.PKey, uid, sa.Name, now, now, ip)
}

// personShareRole is the role of a person in a share, "" when neither a role nor a team lets them
// in: the better of the role given by name and the best team role. A role set for the person in the
// room takes its place. For somebody with a role by name it only counts when it is lower: what was
// set before the owner gave them that role must not stay above it.
func personShareRole(direct, team, set string) string {
	role := direct
	if roleRank[team] > roleRank[role] {
		role = team
	}
	if validAssignableRole(set, roleRank[RoleModerator]) && (direct == "" || roleRank[set] < roleRank[role]) {
		role = set
	}
	return role
}

// setParticipantRole stores a role for a person in a share. Members keep their role in
// share_members, with an override when a team would give them more; everyone else gets a per-share
// override ("" = none).
func setParticipantRole(shareID int, pkey, role string) error {
	return inTx(func(tx *allOrNothing) { storeParticipantRole(tx, shareID, pkey, role) })
}

func storeParticipantRole(tx *allOrNothing, shareID int, pkey, role string) {
	if uid, ok := strings.CutPrefix(pkey, "u:"); ok && role != "" {
		if tx.count(`UPDATE share_members SET role=? WHERE share_id=? AND user_id=?`, role, shareID, atoiOr(uid, 0)) > 0 {
			defer clearShareOverrides(tx, shareID)
		}
	}
	tx.Exec(`INSERT INTO share_participants (share_id, pkey, name, role, first_seen, last_seen) VALUES (?,?,?,?,?,?)
		ON CONFLICT(share_id, pkey) DO UPDATE SET role=excluded.role`, shareID, pkey, "", role, "", "")
}

// storeShareMember gives somebody a role by name. A lower role set in the room stays in force, and
// moves up only when the owner raises the person here.
func storeShareMember(tx *allOrNothing, shareID, userID int, role string) {
	was := ""
	tx.scan(`SELECT role FROM share_members WHERE share_id=? AND user_id=?`, []interface{}{shareID, userID}, &was)
	tx.Exec(`INSERT INTO share_members (share_id, user_id, role, added_at) SELECT ?, id, ?, ? FROM users WHERE id=?
		ON CONFLICT(share_id, user_id) DO UPDATE SET role=excluded.role`, shareID, role, time.Now().UTC().Format(time.RFC3339), userID)
	if roleRank[role] > roleRank[was] {
		tx.Exec(`UPDATE share_participants SET role=? WHERE share_id=? AND pkey=? AND role<>'' AND `+roleRankSQL("role")+`<?`,
			role, shareID, "u:"+strconv.Itoa(userID), roleRank[role])
	}
}

// roleRankSQL is roleRank of a column; a role WRM does not know counts as operator.
func roleRankSQL(column string) string {
	q := `CASE ` + column
	for _, role := range []string{RoleObserver, RoleViewer, RoleOperator, RoleModerator, RoleOwner} {
		q += ` WHEN '` + role + `' THEN ` + strconv.Itoa(roleRank[role])
	}
	return q + ` ELSE ` + strconv.Itoa(roleRank[RoleOperator]) + ` END`
}

// clearMemberRoleOverrides drops the overrides of people with a role by name that are not lower
// than the role they have without (personShareRole). Versions before v14.63.7 kept them.
var clearMemberRoleOverrides = `UPDATE share_participants SET role='' WHERE role<>'' AND EXISTS
	(SELECT 1 FROM share_members m WHERE m.share_id=share_participants.share_id AND 'u:' || m.user_id = share_participants.pkey
		AND ` + roleRankSQL("m.role") + ` <= ` + roleRankSQL("share_participants.role") + `)
	AND NOT EXISTS (SELECT 1 FROM share_teams st JOIN team_members tm ON tm.team_id=st.team_id
		WHERE st.share_id=share_participants.share_id AND 'u:' || tm.user_id = share_participants.pkey
		AND ` + roleRankSQL("st.role") + ` > ` + roleRankSQL("share_participants.role") + `)`

func clearShareOverrides(tx *allOrNothing, shareID int) {
	tx.Exec(clearMemberRoleOverrides+` AND share_id=?`, shareID)
}

func setParticipantBanned(shareID int, pkey string, banned bool) error {
	return inTx(func(tx *allOrNothing) { storeParticipantBanned(tx, shareID, pkey, banned) })
}

func storeParticipantBanned(tx *allOrNothing, shareID int, pkey string, banned bool) {
	tx.Exec(`INSERT INTO share_participants (share_id, pkey, name, banned, first_seen, last_seen) VALUES (?,?,?,?,?,?)
		ON CONFLICT(share_id, pkey) DO UPDATE SET banned=excluded.banned`, shareID, pkey, "", boolToInt(banned), "", "")
	if uid, ok := strings.CutPrefix(pkey, "u:"); ok && banned {
		tx.Exec(`DELETE FROM share_members WHERE share_id=? AND user_id=?`, shareID, atoiOr(uid, 0))
	}
}

// endShareAccess ends what one person has open through a share, when WRM could not store that
// the person was removed.
func endShareAccess(shareID int, pkey, reason string) {
	everyNode(nodeOrder{Do: orderShareLeave, IDs: []int{shareID}, Key: pkey, Reason: reason})
}

func endShareAccessHere(shareID int, pkey, reason string) {
	endHere(0, func(l liveAccess) string {
		who := l.shareCtx.GuestPKey
		if l.UserID > 0 {
			who = "u:" + strconv.Itoa(l.UserID)
		}
		if l.ShareID == shareID && who == pkey {
			return reason
		}
		return ""
	})
}

// ─── SHARE API (owner side) ──────────────────────────

func canManageShare(userID int, s ShareLink) (bool, error) {
	if s.OwnerID == userID {
		return true, nil
	}
	return readIsAdmin(userID)
}

type memberInput struct {
	Username string `json:"username"`
	UserID   int    `json:"user_id"`
	Role     string `json:"role"`
}

type shareInput struct {
	Name          *string            `json:"name"`
	ConnectionIDs *[]int             `json:"connection_ids"`
	FolderIDs     *[]int             `json:"folder_ids"`
	AccessMode    *string            `json:"access_mode"`
	GuestRole     *string            `json:"guest_role"`
	Password      *string            `json:"password"`
	ClearPassword bool               `json:"clear_password"`
	Public        *bool              `json:"public"`
	ExpiresAt     *string            `json:"expires_at"`
	AllowTunnels  *bool              `json:"allow_tunnels"`
	AllowEdit     *bool              `json:"allow_edit"`
	AllowTunEdit  *bool              `json:"allow_tunnel_edit"`
	Active        *bool              `json:"active"`
	Members       *[]memberInput     `json:"members"`
	Teams         *[]teamMemberInput `json:"teams"`
	// legacy (v9) field
	RecipientUsernames []string `json:"recipient_usernames"`
}

func validateShareInput(in *shareInput, userID int) error {
	if in.AccessMode != nil {
		switch *in.AccessMode {
		case "members", "users":
		case "link":
			if !settingBool("allow_link_shares") && !isAdminUser(userID) {
				return fmt.Errorf("the administrator has disabled shares for people without an account")
			}
		default:
			return fmt.Errorf("invalid access mode")
		}
	}
	if in.GuestRole != nil && !validAssignableRole(*in.GuestRole, roleRank[RoleOperator]) {
		return fmt.Errorf("invalid default role")
	}
	if in.ExpiresAt != nil && *in.ExpiresAt != "" {
		t, ok := parseTS(*in.ExpiresAt)
		if !ok {
			return fmt.Errorf("invalid expiry date")
		}
		if t.Before(time.Now()) {
			return fmt.Errorf("the expiry date is in the past")
		}
		*in.ExpiresAt = t.UTC().Format(time.RFC3339)
	}
	if in.Name != nil {
		*in.Name = truncateStr(strings.TrimSpace(*in.Name), 120)
	}
	if in.Members != nil {
		for i, m := range *in.Members {
			if m.Role == "" {
				(*in.Members)[i].Role = RoleOperator
			} else if !validAssignableRole(m.Role, roleRank[RoleModerator]) {
				return fmt.Errorf("invalid role %q", m.Role)
			}
		}
	}
	if in.Teams != nil {
		for i, t := range *in.Teams {
			if t.Role == "" {
				(*in.Teams)[i].Role = RoleOperator
			} else if !validAssignableRole(t.Role, roleRank[RoleModerator]) {
				return fmt.Errorf("invalid role %q", t.Role)
			}
		}
	}
	return nil
}

// applyShareItems replaces the shared connections and folders by these of the owner's (nil: they
// stay as they are) and returns how many the share has.
func applyShareItems(tx *allOrNothing, shareID, ownerID int, connIDs, folderIDs *[]int) int {
	if connIDs != nil {
		tx.Exec(`DELETE FROM share_items WHERE share_id=? AND connection_id IS NOT NULL`, shareID)
		for _, cid := range *connIDs {
			tx.Exec(`INSERT INTO share_items (share_id, connection_id) SELECT ?, id FROM connections WHERE id=? AND user_id=?`, shareID, cid, ownerID)
		}
	}
	if folderIDs != nil {
		tx.Exec(`DELETE FROM share_items WHERE share_id=? AND folder_id IS NOT NULL`, shareID)
		for _, fid := range *folderIDs {
			tx.Exec(`INSERT INTO share_items (share_id, folder_id) SELECT ?, id FROM folders WHERE id=? AND user_id=?`, shareID, fid, ownerID)
		}
	}
	items := 0
	tx.scan(`SELECT COUNT(*) FROM share_items WHERE share_id=?`, []interface{}{shareID}, &items)
	return items
}

func applyShareMembers(tx *allOrNothing, shareID, ownerID int, members []memberInput) []string {
	var unknown []string
	keep := map[int]bool{}
	for _, m := range members {
		uid := m.UserID
		if uid == 0 && !tx.scan(`SELECT id FROM users WHERE username=?`, []interface{}{strings.TrimSpace(m.Username)}, &uid) {
			if strings.TrimSpace(m.Username) != "" {
				unknown = append(unknown, m.Username)
			}
			continue
		}
		if uid == ownerID || keep[uid] {
			continue
		}
		keep[uid] = true
		storeShareMember(tx, shareID, uid, m.Role)
		tx.Exec(`UPDATE share_participants SET banned=0 WHERE share_id=? AND pkey=?`, shareID, "u:"+strconv.Itoa(uid))
	}
	for _, uid := range tx.ids(`SELECT user_id FROM share_members WHERE share_id=?`, shareID) {
		if !keep[uid] {
			tx.Exec(`DELETE FROM share_members WHERE share_id=? AND user_id=?`, shareID, uid)
		}
	}
	return unknown
}

// shareStored answers a stored change of a share with the share and more.
func shareStored(w http.ResponseWriter, id int, more map[string]interface{}) {
	s, err := getShareByID(id)
	var out map[string]interface{}
	if err == nil {
		out, err = shareDetails(s)
	}
	if err != nil {
		logLine("read a stored share: %v", err)
		jsonError(w, "The change was stored, but WRM could not read the share back. Reload the page.", http.StatusServiceUnavailable)
		return
	}
	for k, v := range more {
		out[k] = v
	}
	jsonOK(w, out)
}

// answerShare answers with a share, or with one list of it.
func answerShare(w http.ResponseWriter, s ShareLink, part string) {
	d, err := shareDetails(s)
	if err == nil {
		d["online"] = len(roomPeopleOf(s))
	}
	switch {
	case err != nil:
		databaseDown(w, "read a share", err)
	case part != "":
		jsonOK(w, d[part])
	default:
		jsonOK(w, d)
	}
}

// shareDetails is a share as its owner edits it. Without a complete answer from the database there
// is none: saving a list that lacks people or servers would take them out of the share.
func shareDetails(s ShareLink) (map[string]interface{}, error) {
	items := []map[string]interface{}{}
	connIDs, folderIDs := []int{}, []int{}
	members := []map[string]interface{}{}
	var owner string
	byTeam, err := shareTeamRoles(s.ID)
	if err != nil {
		return nil, err
	}
	err = eachRow(`SELECT si.connection_id, si.folder_id, COALESCE(c.name, f.name, '') FROM share_items si
		LEFT JOIN connections c ON c.id=si.connection_id LEFT JOIN folders f ON f.id=si.folder_id WHERE si.share_id=?`, func(row rowScanner) error {
		var cid, fid sql.NullInt64
		var name string
		err := row.Scan(&cid, &fid, &name)
		if cid.Valid {
			connIDs = append(connIDs, int(cid.Int64))
			items = append(items, map[string]interface{}{"type": "connection", "id": cid.Int64, "name": name})
		} else if fid.Valid {
			folderIDs = append(folderIDs, int(fid.Int64))
			items = append(items, map[string]interface{}{"type": "folder", "id": fid.Int64, "name": name})
		}
		return err
	}, s.ID)
	if err == nil {
		err = eachRow(`SELECT m.user_id, u.username, COALESCE(u.display_name,''), m.role, COALESCE(m.added_at,''), COALESCE(p.role,'') FROM share_members m
		JOIN users u ON u.id=m.user_id LEFT JOIN share_participants p ON p.share_id=m.share_id AND p.pkey='u:' || m.user_id WHERE m.share_id=? ORDER BY u.username`, func(row rowScanner) error {
			var uid int
			var username, dn, role, added, set string
			err := row.Scan(&uid, &username, &dn, &role, &added, &set)
			members = append(members, map[string]interface{}{"user_id": uid, "username": username, "display_name": dn, "role": role, "added_at": added,
				"effective_role": personShareRole(role, byTeam[uid], set)})
			return err
		}, s.ID)
	}
	if err == nil {
		err = noRow(db.QueryRow(`SELECT username FROM users WHERE id=?`, s.OwnerID).Scan(&owner))
	}
	teams, terr := shareTeamsOf(s.ID)
	if err = errors.Join(err, terr); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id": s.ID, "token": s.Token, "name": s.Name, "owner_id": s.OwnerID, "owner_username": owner,
		"access_mode": s.AccessMode, "guest_role": s.GuestRole, "public": s.Public,
		"allow_tunnels": s.AllowTunnels, "allow_edit": s.AllowEdit, "allow_tunnel_edit": s.AllowTunnelEdit,
		"password_protected": s.PasswordHash != "", "expires_at": s.ExpiresAt, "expired": s.expired(),
		"active": s.Active, "created_at": s.CreatedAt, "connection_ids": connIDs, "folder_ids": folderIDs,
		"items": items, "members": members, "teams": teams, "online": roomOnlineCount(s.ID),
		"connections": len(sharedConnectionsFor(s)),
	}, nil
}

// listShares answers with the shares of a query, prepared for the page by edit.
func listShares(w http.ResponseWriter, edit func(map[string]interface{}), query string, args ...interface{}) {
	var list []ShareLink
	err := eachRow(query, func(row rowScanner) error {
		s, err := scanShare(row)
		list = append(list, s)
		return err
	}, args...)
	out := []map[string]interface{}{}
	for _, s := range list {
		if err != nil {
			break
		}
		var d map[string]interface{}
		if d, err = shareDetails(s); err == nil {
			edit(d)
			out = append(out, d)
		}
	}
	if err != nil {
		databaseDown(w, "read the shares", err)
		return
	}
	jsonOK(w, out)
}

// GET /api/shares (mine) · POST /api/shares (create)
func apiSharesHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		listShares(w, func(map[string]interface{}) {}, `SELECT `+shareCols+` FROM share_links WHERE owner_id=? ORDER BY created_at DESC`, userID)
	case http.MethodPost:
		var in shareInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		if in.AccessMode == nil {
			mode := "members"
			if in.Public != nil && *in.Public {
				mode = "link"
			}
			in.AccessMode = &mode
		}
		if in.Members == nil && len(in.RecipientUsernames) > 0 {
			ms := []memberInput{}
			for _, u := range in.RecipientUsernames {
				ms = append(ms, memberInput{Username: u, Role: RoleOperator})
			}
			in.Members = &ms
		}
		if err := validateShareInput(&in, userID); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		name := "Shared connections"
		if in.Name != nil && *in.Name != "" {
			name = *in.Name
		}
		guestRole := RoleViewer
		if in.GuestRole != nil {
			guestRole = *in.GuestRole
		}
		var ph interface{}
		if in.Password != nil && *in.Password != "" {
			if len(*in.Password) > 72 {
				jsonError(w, "Password too long", 400)
				return
			}
			h, err := hashPassword(*in.Password)
			if err != nil {
				jsonError(w, "Server error", 500)
				return
			}
			ph = h
		}
		public := in.Public != nil && *in.Public
		expires := ""
		if in.ExpiresAt != nil {
			expires = *in.ExpiresAt
		}
		if err := checkLinkShareExpiry(*in.AccessMode, expires); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		token := randomToken(24)
		allowTunnels := in.AllowTunnels != nil && *in.AllowTunnels
		allowEdit := in.AllowEdit != nil && *in.AllowEdit
		allowTunEdit := in.AllowTunEdit != nil && *in.AllowTunEdit
		var connIDs, folderIDs []int
		if in.ConnectionIDs != nil {
			connIDs = *in.ConnectionIDs
		}
		if in.FolderIDs != nil {
			folderIDs = *in.FolderIDs
		}
		shareID, unknown := 0, []string(nil)
		if err := inTx(func(tx *allOrNothing) {
			shareID = tx.insert(`INSERT INTO share_links (owner_id, token, name, password_hash, public, active, created_at, access_mode, guest_role, expires_at, allow_tunnels, allow_edit, allow_tunnel_edit) VALUES (?,?,?,?,?,1,?,?,?,?,?,?,?)`,
				userID, token, name, ph, boolToInt(public), time.Now().UTC().Format(time.RFC3339), *in.AccessMode, guestRole, expires, boolToInt(allowTunnels), boolToInt(allowEdit), boolToInt(allowTunEdit))
			applyShareItems(tx, shareID, userID, &connIDs, &folderIDs)
			if in.Members != nil {
				unknown = applyShareMembers(tx, shareID, userID, *in.Members)
			}
			if in.Teams != nil {
				applyShareTeams(tx, shareID, *in.Teams)
			}
		}); err != nil {
			unchanged(w, "create a share", err)
			return
		}
		auditLog(r, userID, "share.created", name, map[string]interface{}{"share_id": shareID, "access_mode": *in.AccessMode, "guest_role": guestRole,
			"password": ph != nil, "connections": len(connIDs), "folders": len(folderIDs), "expires_at": expires,
			"allow_tunnels": allowTunnels, "allow_edit": allowEdit, "allow_tunnel_edit": allowTunEdit})
		shareStored(w, shareID, map[string]interface{}{"share_url": "/share#" + token, "unknown_users": unknown})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// /api/shares/{id}                      GET · PUT · DELETE
// /api/shares/{id}/rotate               POST  (new link, old link stops working)
// /api/shares/{id}/members              GET · POST {username|user_id, role}
// /api/shares/{id}/members/{userID}     PUT {role} · DELETE
// /api/shares/{id}/participants         GET  (everyone who ever joined)
// /api/shares/{id}/participants/{pid}   PUT {role?, banned?}
func apiSharesByIDHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/shares/"), "/"), "/")
	id, err := strconv.Atoi(parts[0])
	if err != nil {
		jsonError(w, "Bad ID", 400)
		return
	}
	s, err := getShareByID(id)
	if err == nil {
		var mine bool
		if mine, err = canManageShare(userID, s); err == nil && !mine {
			err = sql.ErrNoRows
		}
	}
	if err != nil {
		answerNotFound(w, "Not found", err)
		return
	}
	sub := ""
	if len(parts) > 1 {
		sub = parts[1]
	}
	subID := ""
	if len(parts) > 2 {
		subID = parts[2]
	}
	switch {
	case sub == "" && r.Method == http.MethodGet:
		answerShare(w, s, "")
	case sub == "" && r.Method == http.MethodPut:
		var in shareInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		if err := validateShareInput(&in, s.OwnerID); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		if (in.AccessMode != nil && *in.AccessMode != s.AccessMode) || (in.ExpiresAt != nil && *in.ExpiresAt != s.ExpiresAt) {
			mode, exp := s.AccessMode, s.ExpiresAt
			if in.AccessMode != nil {
				mode = *in.AccessMode
			}
			if in.ExpiresAt != nil {
				exp = *in.ExpiresAt
			}
			if err := checkLinkShareExpiry(mode, exp); err != nil {
				jsonError(w, err.Error(), 400)
				return
			}
		}
		hash := ""
		if in.Password != nil && *in.Password != "" {
			if hash, err = hashPassword(*in.Password); err != nil {
				jsonError(w, "Server error", 500)
				return
			}
		}
		changes := map[string]interface{}{}
		var unknown []string
		if err := inTx(func(tx *allOrNothing) {
			tx.Exec(`UPDATE share_links SET active=active WHERE id=?`, id) // a write first (inTx)
			if in.Name != nil && *in.Name != "" && *in.Name != s.Name {
				tx.Exec(`UPDATE share_links SET name=? WHERE id=?`, *in.Name, id)
				changes["name"] = *in.Name
			}
			if in.AccessMode != nil && *in.AccessMode != s.AccessMode {
				tx.Exec(`UPDATE share_links SET access_mode=? WHERE id=?`, *in.AccessMode, id)
				changes["access_mode"] = *in.AccessMode
			}
			if in.GuestRole != nil && *in.GuestRole != s.GuestRole {
				tx.Exec(`UPDATE share_links SET guest_role=? WHERE id=?`, *in.GuestRole, id)
				changes["guest_role"] = *in.GuestRole
			}
			if in.AllowTunnels != nil && *in.AllowTunnels != s.AllowTunnels {
				tx.Exec(`UPDATE share_links SET allow_tunnels=? WHERE id=?`, boolToInt(*in.AllowTunnels), id)
				changes["allow_tunnels"] = *in.AllowTunnels
			}
			if in.AllowEdit != nil && *in.AllowEdit != s.AllowEdit {
				tx.Exec(`UPDATE share_links SET allow_edit=? WHERE id=?`, boolToInt(*in.AllowEdit), id)
				changes["allow_edit"] = *in.AllowEdit
			}
			if in.AllowTunEdit != nil && *in.AllowTunEdit != s.AllowTunnelEdit {
				tx.Exec(`UPDATE share_links SET allow_tunnel_edit=? WHERE id=?`, boolToInt(*in.AllowTunEdit), id)
				changes["allow_tunnel_edit"] = *in.AllowTunEdit
			}
			if in.ClearPassword && s.PasswordHash != "" {
				tx.Exec(`UPDATE share_links SET password_hash=NULL WHERE id=?`, id)
				changes["password"] = "removed"
			} else if in.Password != nil && *in.Password != "" {
				tx.Exec(`UPDATE share_links SET password_hash=? WHERE id=?`, hash, id)
				changes["password"] = "changed"
			}
			if in.Public != nil && *in.Public != s.Public {
				tx.Exec(`UPDATE share_links SET public=? WHERE id=?`, boolToInt(*in.Public), id)
				changes["public"] = *in.Public
			}
			if in.ExpiresAt != nil && *in.ExpiresAt != s.ExpiresAt {
				tx.Exec(`UPDATE share_links SET expires_at=? WHERE id=?`, *in.ExpiresAt, id)
				changes["expires_at"] = *in.ExpiresAt
			}
			if in.Active != nil && *in.Active != s.Active {
				tx.Exec(`UPDATE share_links SET active=? WHERE id=?`, boolToInt(*in.Active), id)
				changes["active"] = *in.Active
			}
			if in.ConnectionIDs != nil || in.FolderIDs != nil {
				changes["items"] = applyShareItems(tx, id, s.OwnerID, in.ConnectionIDs, in.FolderIDs)
			}
			if in.Members != nil {
				unknown = applyShareMembers(tx, id, s.OwnerID, *in.Members)
				changes["members"] = len(*in.Members)
			}
			if in.Teams != nil {
				applyShareTeams(tx, id, *in.Teams)
				changes["teams"] = len(*in.Teams)
			}
			if in.Members != nil || in.Teams != nil {
				clearShareOverrides(tx, id)
			}
		}); err != nil {
			unchanged(w, "change a share", err)
			return
		}
		if len(changes) > 0 {
			auditLog(r, userID, "share.updated", s.Name, map[string]interface{}{"share_id": id, "changes": changes})
		}
		revalidateShare(id)
		shareStored(w, id, map[string]interface{}{"unknown_users": unknown})
	case sub == "" && r.Method == http.MethodDelete:
		// Deleted first: what is still opening finds no share, what is open ends now.
		_, err := db.Exec(`DELETE FROM share_links WHERE id=?`, id)
		closeShareEverywhere(id, "The share was deleted by its owner")
		if err != nil {
			notStored(w, "delete a share", "Everybody was disconnected, but the share is still there.", err)
			return
		}
		auditLog(r, userID, "share.deleted", s.Name, map[string]int{"share_id": id})
		jsonOK(w, map[string]bool{"ok": true})
	case sub == "rotate" && r.Method == http.MethodPost:
		token := randomToken(24)
		_, err := db.Exec(`UPDATE share_links SET token=? WHERE id=?`, token, id)
		closeShareEverywhere(id, "The share link was changed by its owner")
		if err != nil {
			notStored(w, "change the link of a share", "Everybody was disconnected, but the old link still works.", err)
			return
		}
		auditLog(r, userID, "share.link_rotated", s.Name, map[string]int{"share_id": id})
		shareStored(w, id, map[string]interface{}{"share_url": "/share#" + token})
	case sub == "members" && subID == "" && r.Method == http.MethodGet:
		answerShare(w, s, "members")
	case sub == "members" && subID == "" && r.Method == http.MethodPost:
		var m memberInput
		json.NewDecoder(r.Body).Decode(&m)
		if m.Role == "" {
			m.Role = RoleOperator
		}
		if !validAssignableRole(m.Role, roleRank[RoleModerator]) {
			jsonError(w, "Invalid role", 400)
			return
		}
		uid, find, who := 0, `SELECT id FROM users WHERE username=?`, interface{}(strings.TrimSpace(m.Username))
		if m.UserID != 0 {
			find, who = `SELECT id FROM users WHERE id=?`, m.UserID
		}
		if err := db.QueryRow(find, who).Scan(&uid); err != nil {
			answerNotFound(w, "User not found", err)
			return
		}
		if uid == s.OwnerID {
			jsonError(w, "The owner is always a member", 400)
			return
		}
		if err := inTx(func(tx *allOrNothing) {
			storeShareMember(tx, id, uid, m.Role)
			tx.Exec(`UPDATE share_participants SET banned=0 WHERE share_id=? AND pkey=?`, id, "u:"+strconv.Itoa(uid))
			clearShareOverrides(tx, id)
		}); err != nil {
			unchanged(w, "add a member to a share", err)
			return
		}
		auditLog(r, userID, "share.member_added", s.Name, map[string]interface{}{"share_id": id, "user": usernameOf(uid), "role": m.Role})
		revalidateShare(id)
		answerShare(w, s, "members")
	case sub == "members" && subID != "" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		uid, _ := strconv.Atoi(subID)
		if r.Method == http.MethodDelete {
			if _, err := db.Exec(`DELETE FROM share_members WHERE share_id=? AND user_id=?`, id, uid); err != nil {
				endShareAccess(id, "u:"+strconv.Itoa(uid), "You were removed from this share")
				notStored(w, "remove a member from a share", "The person was disconnected, but is still a member.", err)
				return
			}
			auditLog(r, userID, "share.member_removed", s.Name, map[string]interface{}{"share_id": id, "user": usernameOf(uid)})
		} else {
			var m memberInput
			json.NewDecoder(r.Body).Decode(&m)
			if !validAssignableRole(m.Role, roleRank[RoleModerator]) {
				jsonError(w, "Invalid role", 400)
				return
			}
			if err := inTx(func(tx *allOrNothing) {
				if tx.count(`UPDATE share_members SET role=role WHERE share_id=? AND user_id=?`, id, uid) > 0 {
					storeShareMember(tx, id, uid, m.Role)
					clearShareOverrides(tx, id)
				}
			}); err != nil {
				unchanged(w, "change the role of a share member", err)
				return
			}
			auditLog(r, userID, "share.member_role", s.Name, map[string]interface{}{"share_id": id, "user": usernameOf(uid), "role": m.Role})
		}
		revalidateShare(id)
		answerShare(w, s, "members")
	case sub == "participants" && subID == "" && r.Method == http.MethodGet:
		jsonOK(w, shareParticipants(s))
	case sub == "participants" && subID != "" && r.Method == http.MethodPut:
		pid, _ := strconv.Atoi(subID)
		var pkey, name string
		if err := db.QueryRow(`SELECT pkey, name FROM share_participants WHERE id=? AND share_id=?`, pid, id).Scan(&pkey, &name); err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		var p struct {
			Role   *string `json:"role"`
			Banned *bool   `json:"banned"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		if p.Role != nil && *p.Role != "" && !validAssignableRole(*p.Role, roleRank[RoleModerator]) {
			jsonError(w, "Invalid role", 400)
			return
		}
		if err := inTx(func(tx *allOrNothing) {
			if p.Role != nil {
				storeParticipantRole(tx, id, pkey, *p.Role)
			}
			if p.Banned != nil {
				storeParticipantBanned(tx, id, pkey, *p.Banned)
			}
		}); err != nil && p.Banned != nil && *p.Banned {
			endShareAccess(id, pkey, "You were removed from this share")
			notStored(w, "ban somebody from a share", "The person was disconnected, but is not banned.", err)
			return
		} else if err != nil {
			unchanged(w, "change a share participant", err)
			return
		}
		auditLog(r, userID, "share.participant_updated", s.Name, map[string]interface{}{"share_id": id, "participant": name, "role": p.Role, "banned": p.Banned})
		revalidateShare(id)
		jsonOK(w, shareParticipants(s))
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

func shareParticipants(s ShareLink) []map[string]interface{} {
	out := []map[string]interface{}{}
	online := map[string]bool{}
	for _, key := range roomPeopleOf(s) {
		online[key] = true
	}
	byTeam, err := shareTeamRoles(s.ID)
	if err != nil {
		return out
	}
	rows, err := db.Query(`SELECT p.id, p.pkey, COALESCE(p.user_id,0), p.name, p.role, p.banned, COALESCE(p.first_seen,''), COALESCE(p.last_seen,''), COALESCE(p.last_ip,''),
		COALESCE(u.username,''), COALESCE(m.role,'') FROM share_participants p LEFT JOIN users u ON u.id=p.user_id
		LEFT JOIN share_members m ON m.share_id=p.share_id AND m.user_id=p.user_id WHERE p.share_id=? AND p.first_seen != '' ORDER BY p.last_seen DESC`, s.ID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, uid, banned int
		var pkey, name, role, first, last, ip, username, memberRole string
		rows.Scan(&id, &pkey, &uid, &name, &role, &banned, &first, &last, &ip, &username, &memberRole)
		team := byTeam[uid]
		normal := nonEmpty(personShareRole(memberRole, team, ""), s.GuestRole) // without an override
		effective := nonEmpty(personShareRole(memberRole, team, role), s.GuestRole)
		if uid == s.OwnerID {
			effective = RoleOwner
		}
		out = append(out, map[string]interface{}{
			"id": id, "name": name, "username": username, "guest": strings.HasPrefix(pkey, "g:"), "member": memberRole != "",
			"role": effective, "role_override": role, "role_default": normal, "banned": banned == 1, "first_seen": first, "last_seen": last,
			"last_ip": ip, "online": online[pkey],
		})
	}
	return out
}

// ─── SHARE API (recipient side) ──────────────────────
// GET  /api/share/{token}          share info, my role, connections
// POST /api/share/{token}/unlock   {password}
// POST /api/share/{token}/profile  {name}   (guests choose how others see them)
func apiShareByTokenHandler(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/share/"), "/"), "/")
	identifier := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	share, err := shareFromRequest(r, identifier)
	if err != nil {
		answerNotFound(w, "Share not found or deleted", err)
		return
	}
	switch action {
	case "":
		if r.Method != http.MethodGet {
			jsonError(w, "Method not allowed", 405)
			return
		}
		ensureGuestCookie(w, r)
		sa, d := resolveShareAccess(r, share)
		if d != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(d.Code)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": d.Message, "reason": d.Reason, "password_required": d.Reason == "password_required",
				"login_required": d.Reason == "login_required", "share": map[string]string{"name": share.Name},
			})
			return
		}
		var owner string
		db.QueryRow("SELECT username FROM users WHERE id=?", share.OwnerID).Scan(&owner)
		conns := []SharedConn{}
		folders := []SharedFolder{}
		if roleCan(sa.Role, PermFilesRead) {
			conns = sharedConnectionsFor(share)
			hideSharedTunnels(conns, sharePerms(share, sa.Role, sa.Guest))
			folders = sharedFoldersFor(share, conns)
		}
		jsonOK(w, map[string]interface{}{
			"share": map[string]interface{}{
				"id": share.ID, "name": share.Name, "owner_username": owner,
				"access_mode": share.AccessMode, "expires_at": share.ExpiresAt,
			},
			"me":          map[string]interface{}{"name": sa.Name, "role": sa.Role, "guest": sa.Guest, "member": sa.Member, "owner": sa.IsOwner, "perms": sharePerms(share, sa.Role, sa.Guest), "named": !sa.Guest || participantHasName(share.ID, sa.PKey)},
			"connections": conns,
			"folders":     folders,
			"voice":       settingBool("voice_enabled"),
		})
	case "unlock":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		var p struct {
			Password string `json:"password"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		if share.PasswordHash == "" {
			jsonOK(w, map[string]bool{"ok": true})
			return
		}
		key, id := "share:"+clientIP(r), strconv.Itoa(share.ID)
		if wait := attemptStart(key, id, addressLimit()); wait > 0 {
			jsonError(w, fmt.Sprintf("Too many wrong passwords. Try again in %d s.", int(wait.Seconds())+1), 429)
			return
		}
		if !checkPassword(share.PasswordHash, p.Password) {
			auditLogAs(r, 0, "", "share.unlock_failed", share.Name, map[string]int{"share_id": share.ID})
			jsonError(w, "Invalid password", 401)
			return
		}
		attemptBack(key, id, addressLimit(), true)
		setCookie(w, r, sharePwCookieName(share.ID), sharePwCookieValue(share), 7*86400)
		jsonOK(w, map[string]bool{"ok": true})
	case "profile":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		sa, d := resolveShareAccess(r, share)
		if d != nil {
			jsonError(w, d.Message, d.Code)
			return
		}
		if !sa.Guest {
			jsonError(w, "Signed-in users use their account name", 400)
			return
		}
		var p struct {
			Name string `json:"name"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		name := cleanDisplayName(p.Name)
		if name == "" {
			jsonError(w, "Enter a name", 400)
			return
		}
		sa.Name = name
		touchParticipant(sa, clientIP(r))
		db.Exec(`UPDATE share_participants SET name=? WHERE share_id=? AND pkey=?`, name, share.ID, sa.PKey)
		jsonOK(w, map[string]string{"name": name})
	default:
		jsonError(w, "Not found", 404)
	}
}

func participantHasName(shareID int, pkey string) bool {
	var name string
	db.QueryRow(`SELECT name FROM share_participants WHERE share_id=? AND pkey=?`, shareID, pkey).Scan(&name)
	return name != ""
}

// invisibleRune: a character that shows nothing by itself (zero width, text direction, variation
// selectors).
func invisibleRune(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// cleanDisplayName keeps printable characters only and limits the length. Invisible characters go
// as well: with them a name looks like another one. An emoji joined of several falls apart into these.
func cleanDisplayName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if !unicode.IsControl(r) && r != '<' && r != '>' && !invisibleRune(r) {
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len([]rune(out)) > 40 {
		out = string([]rune(out)[:40])
	}
	return out
}

// GET /api/shared — shares I can open from my sidebar ("Shared with me")
func apiSharedHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := db.Query(`SELECT `+shareCols+` FROM share_links WHERE owner_id != ? AND active=1 AND (
			id IN (SELECT share_id FROM share_members WHERE user_id=?) OR (public=1 AND access_mode IN ('users','link'))
			OR id IN (SELECT st.share_id FROM share_teams st JOIN team_members tm ON tm.team_id=st.team_id WHERE tm.user_id=?)
		) ORDER BY created_at DESC`, userID, userID, userID)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	var list []ShareLink
	for rows.Next() {
		if s, err := scanShare(rows); err == nil && !s.expired() {
			list = append(list, s)
		}
	}
	rows.Close()
	results := []map[string]interface{}{}
	for _, s := range list {
		sa, d := resolveShareAccess(r, s)
		role := ""
		locked := false
		if d != nil {
			if d.Reason != "password_required" {
				continue
			}
			locked = true
		} else {
			role = sa.Role
		}
		var owner string
		db.QueryRow("SELECT username FROM users WHERE id=?", s.OwnerID).Scan(&owner)
		conns := []SharedConn{}
		folders := []SharedFolder{}
		if !locked && roleCan(role, PermFilesRead) {
			conns = sharedConnectionsFor(s)
			hideSharedTunnels(conns, sharePerms(s, role, false))
			folders = sharedFoldersFor(s, conns)
		}
		results = append(results, map[string]interface{}{
			"share": map[string]interface{}{
				"id": s.ID, "token": s.Token, "name": s.Name, "owner_username": owner, "role": role,
				"perms": sharePerms(s, role, false), "locked": locked, "password_protected": s.PasswordHash != "",
				"access_mode": s.AccessMode,
			},
			"connections": conns,
			"folders":     folders,
		})
	}
	jsonOK(w, results)
}

// GET /api/admin/shares — every share on the server (admins can pause or delete them)
func apiAdminSharesHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	online := map[int]int{}
	for _, p := range fromEveryNode[roomPeople](nodeOrder{Do: viewRooms}) {
		online[p.Share] += len(p.Keys)
	}
	listShares(w, func(d map[string]interface{}) {
		delete(d, "token")
		d["online"] = online[d["id"].(int)]
	}, `SELECT `+shareCols+` FROM share_links ORDER BY created_at DESC`)
}

// revalidateFolderShares rechecks the owner's folder shares after a folder moved or was
// deleted: a connection that left a shared subtree loses its shared terminals.
func revalidateFolderShares(ownerID int) {
	rows, err := db.Query(`SELECT DISTINCT l.id FROM share_links l JOIN share_items i ON i.share_id=l.id WHERE l.owner_id=? AND i.folder_id IS NOT NULL`, ownerID)
	if err != nil {
		return
	}
	var ids []int
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		go revalidateShare(id)
	}
}

// revalidateShare re-checks everyone who is currently connected through the share after its
// settings, members or roles changed: the room gets the new roles, and everything that is no
// longer allowed ends (terminals, desktops, tunnels, transfers, AI sessions).
func revalidateShare(shareID int) { everyNode(nodeOrder{Do: orderShareCheck, IDs: []int{shareID}}) }

func revalidateShareHere(shareID int) {
	revalidateRoom(shareID)
	endHere(0, func(l liveAccess) string {
		if l.ShareID != shareID {
			return ""
		}
		why, _ := l.refused()
		return why
	})
}

// closeShareEverywhere disconnects everyone using a share (deleted, rotated, owner removed).
func closeShareEverywhere(shareID int, reason string) {
	everyNode(nodeOrder{Do: orderShareClose, IDs: []int{shareID}, Reason: reason})
}

func closeShareHere(shareID int, reason string) {
	closeRoom(shareID, reason)
	endHere(0, func(l liveAccess) string {
		if l.ShareID == shareID {
			return reason
		}
		return ""
	})
}

// Owner-scoped recursion makes a shared folder include its nested folders.
const shareFolderSubtreeSQL = `WITH RECURSIVE shared_folders(id) AS (
 SELECT f.id FROM folders f JOIN share_items si ON si.folder_id=f.id WHERE si.share_id=? AND f.user_id=?
 UNION SELECT f.id FROM folders f JOIN shared_folders sf ON f.parent_id=sf.id WHERE f.user_id=?
) SELECT id FROM shared_folders`
