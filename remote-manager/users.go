package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ─── LOGIN SESSIONS ──────────────────────────────────
//
// The browser holds a random 256-bit token in an HttpOnly cookie; the database stores only
// its SHA-256 hash, so a leaked database does not leak usable sessions. Sessions expire
// after session_max_days and after session_idle_hours without activity.
//
// A session can be "restricted": after an administrator reset the password
// (restricted="password") or when 2FA is required but not yet set up (restricted="mfa").
// A restricted session can only call the endpoints needed to fix that.

var (
	errUnauthenticated = errors.New("unauthenticated")
	errSessionUnknown  = errors.New("the database could not be read") // nobody is signed out for this
	errRestricted      = errors.New("restricted session")
)

type authSession struct {
	ID         int
	UserID     int
	Restricted string
	LockedAt   string // screen lock (v13.7): set while this sign-in session is locked
	Role       string // of the account now (roleOf)
}

func tokenHash(raw string) string { return "h:" + sha256Hex(raw) }

// signInProof says what a new session rests on.
type signInProof struct {
	Identity int // the directory identity it belongs to (user_identities), 0 for none
	// At is when the person confirmed who they are: a sign-in that asked for a password or a
	// code counts as a fresh confirmation for the step-up window. A directory or an access proxy
	// may sign a browser in without asking anything; the time is then the one they vouch for,
	// or zero.
	At time.Time
}

func signedInNow() signInProof { return signInProof{At: time.Now()} }

func createAuthSession(w http.ResponseWriter, r *http.Request, userID int, restricted string) error {
	_, err := createAuthSessionToken(w, r, userID, restricted, signedInNow())
	return err
}

// createAuthSessionToken creates the session, sets the cookie and returns the raw token.
func createAuthSessionToken(w http.ResponseWriter, r *http.Request, userID int, restricted string, proof signInProof) (string, error) {
	raw := randomToken(32)
	now := time.Now().UTC()
	exp := now.AddDate(0, 0, settingInt("session_max_days"))
	confirmed := ""
	if !proof.At.IsZero() {
		confirmed = proof.At.UTC().Format(time.RFC3339)
	}
	_, err := db.Exec(`INSERT INTO auth_sessions (user_id, token, expires_at, last_active_at, created_at, ip, user_agent, restricted, step_up_at, identity_id) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		userID, tokenHash(raw), exp.Format(time.RFC3339), now.Format(time.RFC3339), now.Format(time.RFC3339), clientIP(r), truncateStr(r.UserAgent(), 300), restricted, confirmed, proof.Identity)
	if err != nil {
		return "", err
	}
	setCookie(w, r, sessionCookieFor(r), raw, settingInt("session_max_days")*86400)
	return raw, nil
}

func clearAuthCookie(w http.ResponseWriter, r *http.Request) {
	// Clear both forms: the prefixed cookie over HTTPS and the plain one over HTTP.
	setCookie(w, r, hostSessionCookieName, "", -1)
	setCookie(w, r, sessionCookieName, "", -1)
}

func parseTS(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

func lookupSession(r *http.Request) (*authSession, error) {
	cookie, err := r.Cookie(hostSessionCookieName)
	if err != nil || cookie.Value == "" {
		cookie, err = r.Cookie(sessionCookieName)
	}
	if err != nil || cookie.Value == "" || len(cookie.Value) > 200 {
		return nil, errUnauthenticated
	}
	h := tokenHash(cookie.Value)
	var s authSession
	var expiresAt, lastActive, role string
	var disabled, breakGlass, isAdmin int
	err = db.QueryRow(`SELECT a.id, a.user_id, COALESCE(a.restricted,''), a.expires_at, COALESCE(a.last_active_at,''), u.disabled, COALESCE(a.locked_at,''), COALESCE(u.break_glass,0), u.is_admin, COALESCE(u.role,'')
		FROM auth_sessions a JOIN users u ON u.id=a.user_id WHERE a.token=?`, h).
		Scan(&s.ID, &s.UserID, &s.Restricted, &expiresAt, &lastActive, &disabled, &s.LockedAt, &breakGlass, &isAdmin, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errUnauthenticated
	} else if err != nil {
		return nil, errSessionUnknown
	}
	lock, err := effectiveLockdown()
	if err != nil {
		return nil, errSessionUnknown
	}
	now := time.Now()
	expired := false
	if exp, ok := parseTS(expiresAt); ok && now.After(exp) {
		expired = true
	}
	la, laOK := parseTS(lastActive)
	if laOK && now.Sub(la) > time.Duration(settingInt("session_idle_hours"))*time.Hour {
		expired = true
	}
	if expired || disabled == 1 || lock.On && !(breakGlass == 1 && isAdmin == 1) {
		db.Exec(`DELETE FROM auth_sessions WHERE id=?`, s.ID)
		return nil, errUnauthenticated
	}
	if !laOK || now.Sub(la) > time.Minute {
		db.Exec(`UPDATE auth_sessions SET last_active_at=? WHERE id=?`, now.UTC().Format(time.RFC3339), s.ID)
	}
	s.Role = roleOf(isAdmin == 1, role)
	return &s, nil
}

// currentUserID returns the signed-in user; restricted sessions do not count as signed in.
func currentUserID(r *http.Request) (int, error) {
	s, err := lookupSession(r)
	if err != nil {
		return 0, err
	}
	if s.Restricted != "" {
		return 0, errRestricted
	}
	return s.UserID, nil
}

var restrictedAllowedPaths = map[string]bool{
	"/api/auth/me": true, "/api/auth/logout": true, "/api/auth/keepalive": true, "/api/auth/password": true,
	"/api/auth/2fa/setup": true, "/api/auth/2fa/enable": true,
}

func requireAuth(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, err := lookupSession(r)
	if err != nil {
		notSignedIn(w, err)
		return 0, false
	}
	if s.Restricted != "" && !restrictedAllowedPaths[r.URL.Path] {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(403)
		json.NewEncoder(w).Encode(map[string]string{"error": restrictedMessage(s.Restricted), "restricted": s.Restricted})
		return 0, false
	}
	if screenLockRefuses(s, r) {
		writeScreenLocked(w)
		return 0, false
	}
	if auditorRefuses(s, r) {
		writeAuditorRefused(w)
		return 0, false
	}
	return s.UserID, true
}

func restrictedMessage(reason string) string {
	if reason == "password" {
		return "You must change your password first"
	}
	return "Two-factor authentication must be set up first"
}

func isAdminUser(userID int) bool {
	admin, _ := readIsAdmin(userID)
	return admin
}

func readIsAdmin(userID int) (bool, error) {
	var isAdmin int
	err := db.QueryRow("SELECT is_admin FROM users WHERE id=? AND disabled=0", userID).Scan(&isAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return isAdmin == 1, err
}

func requireAdmin(w http.ResponseWriter, r *http.Request) (int, bool) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return 0, false
	}
	if admin, err := readIsAdmin(userID); err != nil {
		databaseDown(w, "read the role of an account", err)
		return 0, false
	} else if !admin {
		jsonError(w, "Admin access required", 403)
		return 0, false
	}
	return userID, true
}

func usernameOf(userID int) string {
	var u string
	db.QueryRow(`SELECT username FROM users WHERE id=?`, userID).Scan(&u)
	return u
}

// revokeUserSessions signs the user out everywhere but in exceptSessionID (0 = everywhere) and
// ends what those sign-in sessions opened.
func revokeUserSessions(userID int, exceptSessionID int) (int64, error) {
	var sessions map[int]bool
	if err := inTx(func(tx *allOrNothing) { sessions = endUserSessions(tx, userID, exceptSessionID) }); err != nil {
		log.Printf("end the sign-in sessions of user %d: %v", userID, err)
		return 0, err
	}
	return endSessions(sessions, signInEnded), nil
}

// endUserSessions deletes the sign-in sessions of an account but exceptSessionID (0 = all), and
// ends the sign-ins that still wait for their second step (newMFAToken). The caller ends what the
// returned sessions have open (endSessions).
func endUserSessions(tx *allOrNothing, userID, exceptSessionID int) map[int]bool {
	tx.Exec(`UPDATE users SET access_epoch=access_epoch+1 WHERE id=?`, userID)
	return idSet(tx.ids(`DELETE FROM auth_sessions WHERE user_id=? AND id != ? RETURNING id`, userID, exceptSessionID))
}

// changeSignIn stores a new password or second factor, signs the user out everywhere but in
// exceptSessionID and revokes the AI connections: all of it or nothing. A new password must
// never leave the old sessions open.
func changeSignIn(r *http.Request, userID, exceptSessionID, byID int, reason string, store func(*allOrNothing)) (int64, error) {
	sessions, grants, err := storeAccessEnd(userID, exceptSessionID, byID, reason, store)
	if err != nil {
		return 0, err
	}
	dropStarted(userID)
	mcpRevoked(r, grants, byID, reason)
	return endSessions(sessions, signInEnded), nil
}

// dropStarted withdraws what userID (0 = everybody) started in a browser and has not finished: the
// approval of an AI connection whose token was not collected yet, and links to a directory account.
// Finished after a new password, they would give back what it took away.
func dropStarted(userID int) { everyNode(nodeOrder{Do: orderStarted, User: userID}) }

// signInExists reports whether the sign-in session was not ended (a locked screen does not end it).
func signInExists(userID, sessionID int) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE id=? AND user_id=?`, sessionID, userID).Scan(&n)
	return n > 0, err
}

// signInUnchanged answers when changeSignIn failed.
func signInUnchanged(w http.ResponseWriter, userID int, err error) {
	unchanged(w, fmt.Sprintf("change the sign-in of user %d", userID), err)
}

func cleanupAuthSessions() {
	idle := time.Duration(settingInt("session_idle_hours")) * time.Hour
	rows, err := db.Query(`SELECT a.id, a.expires_at, COALESCE(a.last_active_at,'') FROM auth_sessions a`)
	if err != nil {
		return
	}
	var dead []int
	now := time.Now()
	for rows.Next() {
		var id int
		var exp, la string
		rows.Scan(&id, &exp, &la)
		if t, ok := parseTS(exp); ok && now.After(t) {
			dead = append(dead, id)
		} else if t, ok := parseTS(la); ok && now.Sub(t) > idle {
			dead = append(dead, id)
		}
	}
	rows.Close()
	for _, id := range dead {
		db.Exec(`DELETE FROM auth_sessions WHERE id=?`, id)
	}
}

// migrateSessionTokens hashes session tokens stored in clear text by older versions.
func migrateSessionTokens() {
	rows, err := db.Query(`SELECT id, token FROM auth_sessions WHERE token NOT LIKE 'h:%'`)
	if err != nil {
		return
	}
	type row struct {
		id    int
		token string
	}
	var list []row
	for rows.Next() {
		var x row
		rows.Scan(&x.id, &x.token)
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		db.Exec(`UPDATE auth_sessions SET token=? WHERE id=?`, tokenHash(x.token), x.id)
	}
}

// ─── PASSWORDS ───────────────────────────────────────

// bcryptCost is the work factor of stored passwords. Only the tests lower it: with the race
// detector one hash of this cost takes several seconds.
var bcryptCost = 12

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(hash), err
}

func checkPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyHash is compared against when a username does not exist, so a failed login takes
// the same time whether or not the account exists (no username enumeration).
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("wrm-dummy-password"), bcryptCost)

func randomPassword() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"
	b := []byte(randomToken(24))
	out := make([]byte, 16)
	for i := range out {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

// ─── SIGN-IN ─────────────────────────────────────────

type userRow struct {
	ID            int
	Username      string
	Hash          string
	IsAdmin       bool
	Disabled      bool
	TOTPEnabled   bool
	TOTPSecret    string
	TOTPLastStep  int64
	Recovery      string
	MustChange    bool
	FailedLogins  int
	LockedUntil   string
	DisplayName   string
	CreatedAt     string
	LastLoginAt   string
	LastLoginIP   string
	PasswordSetAt string
	Role          string // admin, auditor, operator or user
	BreakGlass    bool
	SSOOnly       bool // signs in only through a directory
	SudoAccess    bool // may use a connection's stored sudo credentials (sudo.go)
	AccessEpoch   int  // counts up when the sign-ins of the account end
}

func loadUser(where string, arg interface{}) (*userRow, error) { return loadUserFrom(db, where, arg) }

func loadUserFrom(d dbHandle, where string, arg interface{}) (*userRow, error) {
	var u userRow
	var isAdmin, disabled, totpEnabled, mustChange, breakGlass, ssoOnly, sudoAccess int
	var role string
	err := d.QueryRowContext(context.Background(), `SELECT id, username, password_hash, is_admin, disabled, totp_enabled, COALESCE(totp_secret,''), totp_last_step,
		COALESCE(recovery_codes,''), must_change_password, failed_logins, COALESCE(locked_until,''), COALESCE(display_name,''),
		created_at, COALESCE(last_login_at,''), COALESCE(last_login_ip,''), COALESCE(password_changed_at,''), COALESCE(role,''), COALESCE(break_glass,0), COALESCE(sso_only,0), COALESCE(sudo_access,0), access_epoch
		FROM users WHERE `+where, arg).Scan(&u.ID, &u.Username, &u.Hash, &isAdmin, &disabled, &totpEnabled, &u.TOTPSecret, &u.TOTPLastStep,
		&u.Recovery, &mustChange, &u.FailedLogins, &u.LockedUntil, &u.DisplayName, &u.CreatedAt, &u.LastLoginAt, &u.LastLoginIP, &u.PasswordSetAt, &role, &breakGlass, &ssoOnly, &sudoAccess, &u.AccessEpoch)
	if err != nil {
		return nil, err
	}
	u.IsAdmin, u.Disabled, u.TOTPEnabled, u.MustChange = isAdmin == 1, disabled == 1, totpEnabled == 1, mustChange == 1
	u.Role, u.BreakGlass, u.SSOOnly = roleOf(u.IsAdmin, role), breakGlass == 1 && u.IsAdmin, ssoOnly == 1
	u.SudoAccess = sudoAccess == 1
	return &u, nil
}

// consumeUserSecondFactor verifies and atomically consumes a one-time factor.
// Callers may hold the same user snapshot: the conditional database update is
// what decides which concurrent request may use a TOTP step or recovery code.
func consumeUserSecondFactor(u *userRow, code string) (method, remaining string, err error) {
	if ok, step := totpVerify(decryptValue(u.TOTPSecret), code, u.TOTPLastStep); ok {
		res, err := db.Exec(`UPDATE users SET totp_last_step=? WHERE id=? AND totp_enabled=1 AND totp_secret=? AND totp_last_step<?`, step, u.ID, u.TOTPSecret, step)
		if err != nil {
			return "", "", err
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return "", "", err
		}
		return "totp", "", nil
	}

	recovery := u.Recovery
	// There are ten recovery codes. A competing request can remove a different
	// code between our read and update; retry against the new set without ever
	// overwriting it with the stale set or accepting the same code twice.
	for attempts := 0; attempts < 10; attempts++ {
		ok, rest := useRecoveryCode(recovery, code)
		if !ok {
			return "", "", nil
		}
		res, err := db.Exec(`UPDATE users SET recovery_codes=? WHERE id=? AND totp_enabled=1 AND totp_secret=? AND COALESCE(recovery_codes,'')=?`, rest, u.ID, u.TOTPSecret, recovery)
		if err != nil {
			return "", "", err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return "", "", err
		}
		if n == 1 {
			return "recovery_code", rest, nil
		}
		if err := db.QueryRow(`SELECT COALESCE(recovery_codes,'') FROM users WHERE id=? AND totp_enabled=1 AND totp_secret=?`, u.ID, u.TOTPSecret).Scan(&recovery); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", nil
			}
			return "", "", err
		}
	}
	return "", "", nil
}

func mfaRequiredByPolicy(isAdmin bool) bool {
	switch getSetting("require_2fa") {
	case "all":
		return true
	case "admins":
		return isAdmin
	}
	return false
}

func restrictionFor(u *userRow) string {
	if u.MustChange {
		return "password"
	}
	if !u.TOTPEnabled && (mfaRequiredByPolicy(u.IsAdmin) || u.BreakGlass) {
		if steps, err := secondSteps(u); err == nil && len(steps) > 0 {
			return "" // a passkey is the second factor
		}
		return "mfa"
	}
	return ""
}

func mePayload(r *http.Request, userID int, restricted string) map[string]interface{} {
	u, err := loadUser("id=?", userID)
	if err != nil {
		return nil
	}
	ldapLink, _ := userLDAPIdentity(u.ID) // only which password field the page shows
	return map[string]interface{}{
		"id": u.ID, "username": u.Username, "display_name": u.DisplayName, "created_at": u.CreatedAt,
		"is_admin": u.IsAdmin, "totp_enabled": u.TOTPEnabled, "must_change_password": u.MustChange,
		"restricted": restricted, "mfa_required": mfaRequiredByPolicy(u.IsAdmin) || u.BreakGlass,
		"role": u.Role, "is_auditor": u.Role == userRoleAuditor, "break_glass": u.BreakGlass, "teams": userTeams(u.ID),
		"sso_only": u.SSOOnly, "sso": userSSOProviders(u.ID), "directory_password": ldapLink != nil,
		"step_up":             map[string]interface{}{"required": settingBool("require_step_up"), "minutes": settingInt("step_up_minutes"), "totp": u.TOTPEnabled},
		"access":              accessInfo(r),
		"jit_enabled":         settingBool("jit_enabled"),
		"pending_approvals":   jitPendingCount(u.ID),
		"active_grants":       jitActiveGrantCount(u.ID),
		"ui_mode_lock":        settingBool("ui_mode_lock"),
		"recovery_codes_left": recoveryCodesLeft(u.Recovery),
		"password_min_length": settingInt("password_min_length"),
		"screen_lock":         screenLockPolicy(u.ID),
		"passkey_login":       passkeyLoginMode(),
		"appearance":          appearancePolicy(),
		"ai_profile":          aiProfileID(u.ID),
		"policy": map[string]interface{}{
			"server_keys":      u.IsAdmin || settingBool("allow_server_keys"),
			"ssh_ca":           sshCAMayUse(u.ID) == nil,
			"link_shares":      u.IsAdmin || settingBool("allow_link_shares"),
			"secret_export":    u.IsAdmin || settingBool("allow_secret_export"),
			"voice":            settingBool("voice_enabled"),
			"broadcast":        settingBool("broadcast_enabled"),
			"desktop":          settingBool("desktop_enabled"),
			"bmc":              settingBool("bmc_enabled"),
			"serial":           serialAllowed(u.ID),
			"network_tools":    networkToolsAllowed(u.ID),
			"notifications":    settingBool("notifications_enabled"),
			"proxies":          proxiesAllowed(u.ID),
			"git":              gitAllowed(),
			"git_checks":       gitChecksAllowed(u.ID),
			"git_update":       gitActionAllowed(u.ID, "git_update"),
			"git_upgrade":      gitActionAllowed(u.ID, "git_upgrade"),
			"git_rollback":     gitActionAllowed(u.ID, "git_rollback"),
			"git_restart":      gitActionAllowed(u.ID, "git_restart"),
			"git_install":      gitActionAllowed(u.ID, "git_install"),
			"bitwarden":        bitwardenAllowed(u.ID),
			"git_medium":       mediumAllowed(u.ID),
			"git_transfer":     gitActionAllowed(u.ID, "git_transfer"),
			"git_gitignore_mr": gitActionAllowed(u.ID, "git_gitignore_mr"),
			"ai":               aiAllowedFlag(u.ID),
			"ai_personal_keys": aiPersonalKeysAllowed(u.ID),
			"mcp":              mcpAllowedFlag(u.ID),
			"mcp_enabled":      settingBool("ai_mcp_enabled"),
			// Connection sandbox content policies (v14.24.0)
			"terminal_clipboard_write": settingBool("terminal_clipboard_write"),
			"terminal_links":           getSetting("terminal_links"),
			"terminal_inline_images":   settingBool("terminal_inline_images"),
			"desktop_clipboard":        settingBool("desktop_clipboard"),
			"desktop_file_transfer":    settingBool("desktop_file_transfer"),
			// v14.65.0: sudo access — administrators always have it (sudo.go)
			"sudo": sudoSwitchedOn() && (u.IsAdmin || u.SudoAccess),
		},
	}
}

// finishLogin creates the session after all checks passed.
func finishLogin(w http.ResponseWriter, r *http.Request, u *userRow, method string) {
	finishLoginAs(w, r, u, method, signedInNow())
}

func finishLoginAs(w http.ResponseWriter, r *http.Request, u *userRow, method string, proof signInProof) {
	if lock, err := effectiveLockdown(); err != nil {
		databaseDown(w, "read the lockdown state", err)
		return
	} else if lock.On && !u.BreakGlass {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"method": method, "reason": "lockdown"})
		jsonError(w, lockdownMessage, 403)
		return
	}
	restricted := restrictionFor(u)
	if _, err := createAuthSessionToken(w, r, u.ID, restricted, proof); err != nil {
		databaseDown(w, "store the sign-in", err)
		return
	}
	// Only a completed sign-in clears the failures. A correct password followed by a wrong
	// second factor must not reset them.
	attemptBack(clientIP(r), strings.ToLower(u.Username), addressLimit(), true)
	db.Exec(`UPDATE users SET last_login_at=?, last_login_ip=?, failed_logins=0, locked_until='' WHERE id=?`,
		time.Now().UTC().Format(time.RFC3339), clientIP(r), u.ID)
	auditLogAs(r, u.ID, u.Username, "auth.login", "", map[string]string{"method": method, "user_agent": truncateStr(r.UserAgent(), 160)})
	if u.BreakGlass {
		breakGlassSignedIn(r, u)
	}
	answerMe(w, r, u.ID, restricted)
}

func answerMe(w http.ResponseWriter, r *http.Request, userID int, restricted string) {
	if me := mePayload(r, userID, restricted); me != nil {
		jsonOK(w, me)
		return
	}
	jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
}

type passwordCheck int

const (
	pwOK passwordCheck = iota
	pwWrong
	pwLocked
	pwUnknown // the directory or the database does not answer; that says nothing about the password
)

// passwordNotChecked answers pwLocked and pwUnknown.
func passwordNotChecked(w http.ResponseWriter, c passwordCheck) {
	if c == pwUnknown {
		jsonError(w, "Your password cannot be checked now: the directory or the database does not answer. Try again later.", http.StatusServiceUnavailable)
		return
	}
	jsonError(w, "Too many attempts. Try again later.", 429)
}

// checkPasswordLimited verifies the signed-in account's password for a sensitive action
// with the limits of startConfirm, so it cannot be guessed after the session was stolen.
// Callers keep their own messages and audit entries.
func checkPasswordLimited(r *http.Request, u *userRow, password string) passwordCheck {
	g, refused := startConfirm(r, u)
	if refused != "" {
		return pwLocked
	}
	defer g.end()
	if ok, err := userCheckPassword(u, password); err != nil {
		logLine("check a password confirmation: %v", err)
		return pwUnknown
	} else if !ok {
		g.wrong("password confirmation")
		return pwWrong
	}
	g.right()
	return pwOK
}

// confirmAccount asks for the account's password, or for an account that signs in only through
// the directory (no password) for a fresh confirmation there. It answers the refusal itself.
func confirmAccount(w http.ResponseWriter, r *http.Request, u *userRow, password, action string) bool {
	if has, err := userHasPassword(u); err != nil {
		databaseDown(w, "read how an account signs in", err)
		return false
	} else if !has {
		return requireStepUpAlways(w, r, action)
	}
	switch checked := checkPasswordLimited(r, u, password); checked {
	case pwOK:
		return true
	case pwLocked, pwUnknown:
		passwordNotChecked(w, checked)
	default:
		jsonError(w, "Wrong password", 400)
	}
	return false
}

// confirmSecondFactor asks for a code of the authenticator app or an unused recovery code. It
// answers the refusal itself.
func confirmSecondFactor(w http.ResponseWriter, r *http.Request, u *userRow, code string) bool {
	g, refused := startConfirm(r, u)
	if refused != "" {
		jsonError(w, refused, 429)
		return false
	}
	defer g.end()
	method, _, err := consumeUserSecondFactor(u, strings.TrimSpace(code))
	if err != nil {
		jsonError(w, "Could not verify the code. Try again.", 500)
		return false
	}
	if method == "" {
		g.wrong("2fa")
		jsonError(w, "Invalid verification code", 400)
		return false
	}
	return true
}

// confirmPasskey checks a passkey of the account, used for this sign-in session (purpose
// step_up). It answers the refusal itself.
func confirmPasskey(w http.ResponseWriter, r *http.Request, s *authSession, u *userRow, p *passkeyProof) bool {
	g, refused := startConfirm(r, u)
	if refused != "" {
		jsonError(w, refused, 429)
		return false
	}
	defer g.end()
	var wrong errPasskeyRefused
	if _, err := p.check(r, s, "step_up"); errors.As(err, &wrong) {
		g.wrong("passkey")
		jsonError(w, "The passkey was not accepted: "+wrong.why, 403)
		return false
	} else if err != nil {
		databaseDown(w, "check a passkey", err)
		return false
	}
	g.right()
	return true
}

// Two-factor step: after a correct password the browser gets a short-lived signed token
// and must present it together with a TOTP or recovery code.
var mfaAttempts = struct {
	sync.Mutex
	m map[string]int
}{m: map[string]int{}}

// mfaToken is what the token says: the first step of this account was done, before its sign-ins
// were ended the next time (Epoch).
type mfaToken struct {
	UserID   int
	Epoch    int
	Identity int // the directory identity of an OIDC sign-in, 0 for a password
	Nonce    string
}

// newMFAToken is the token after the first step. u must be read before that step was checked: a
// password that is reset meanwhile must not get a token of the time after.
func newMFAToken(u *userRow, identityID int) string {
	payload := fmt.Sprintf("%d.%d.%d.%d.%s", u.ID, time.Now().Add(5*time.Minute).Unix(), u.AccessEpoch, identityID, randomToken(12))
	return payload + "." + signValue("mfa", payload)
}

func parseMFAToken(tok string) (t mfaToken, ok bool) {
	i := strings.LastIndex(tok, ".")
	if i < 0 {
		return t, false
	}
	payload, sig := tok[:i], tok[i+1:]
	if !verifySigned(sig, "mfa", payload) {
		return t, false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 5 {
		return t, false
	}
	exp, _ := strconv.ParseInt(parts[1], 10, 64)
	t = mfaToken{UserID: atoiOr(parts[0], 0), Epoch: atoiOr(parts[2], -1), Identity: atoiOr(parts[3], -1), Nonce: parts[4]}
	if t.UserID <= 0 || t.Epoch < 0 || t.Identity < 0 || time.Now().Unix() > exp {
		return mfaToken{}, false
	}
	return t, true
}

const mfaStepExpired = "The sign-in step expired. Enter your password again."

// stillValid: what the first step proved was not withdrawn since. u is the account as it is now.
func (t mfaToken) stillValid(u *userRow) (bool, error) {
	if t.UserID != u.ID || t.Epoch != u.AccessEpoch {
		return false, nil
	}
	if stopped, err := readAccountStopped(u.ID); err != nil || stopped {
		return false, err
	}
	if t.Identity == 0 {
		return true, nil
	}
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM user_identities i JOIN oidc_providers p ON p.id=i.provider_id WHERE i.id=? AND i.user_id=? AND i.revoked=0 AND p.enabled=1`, t.Identity, u.ID).Scan(&n)
	return n > 0, err
}

func apiAuthConfigHandler(w http.ResponseWriter, r *http.Request) {
	n, err := accountCount()
	if err != nil {
		accountsUnreadable(w, err)
		return
	}
	out := map[string]interface{}{
		"version":           AppVersion,
		"first_run":         n == 0,
		"registration_open": n == 0 || getSetting("registration") == "open",
	}
	if n == 0 {
		// The first-run screen offers the security level (preselected when -security-level chose one).
		out["security_level"], out["security_level_fixed"] = securityLevel(), levelChosen() || settingLocked("security_level")
		out["secure_transport"] = secureTransport(r)
		out["https_self_signed_offer"] = httpsSelfSignedOffer(r, true)
		out["setup_code_required"] = setupCodeRequired(r)
		// Access model wizard (v14.46.0): personal or server, and how a server is reached.
		profile := storedInstallProfile()
		if profile == "" {
			profile = inferredInstallProfile()
		}
		out["install_profile"] = profile
		out["access_mode"] = accessMode()
		out["access_allow_cidrs"] = getSetting("access_allow_cidrs")
		out["proxy_ready"] = proxiedTrustReady()
		out["client_ip"] = hostOnly(r.RemoteAddr)
	}
	if msg := signInTransportError(r); msg != "" {
		out["https_required"] = msg
	}
	// Directory sign-in buttons; local_login_limited hides the password form behind "Emergency sign-in".
	limited, err := localLoginLimited()
	if err != nil {
		databaseDown(w, "read how WRM may be signed in to", err)
		return
	}
	out["sso"], out["local_login_limited"] = oidcSignInOptions(), limited
	out["ldap"] = ldapSignInOptions()
	out["passkey"] = passkeyConfig(r)
	// v14.6.2: "Forgot password?" and the e-mail field of self-registration
	out["password_reset"], out["registration_email"] = passwordResetOffered(), n > 0 && registrationNeedsEmail()
	if st := lockdown(); st.On {
		out["lockdown"] = map[string]string{"reason": st.Reason, "at": st.At}
	}
	// The sign-in page's version badge: an available update and its release page.
	if info := lastUpdateInfo(); settingBool("update_check") && updateAvailable(info) {
		out["update"], out["update_url"] = info.Latest, info.URL
	}
	jsonOK(w, out)
}

func apiAuthRegisterHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var payload struct {
		Username         string `json:"username"`
		Password         string `json:"password"`
		SecurityLevel    string `json:"security_level"`
		Email            string `json:"email"`
		SetupCode        string `json:"setup_code"`
		SelfSignedTLS    bool   `json:"https_self_signed"`
		InstallProfile   string `json:"install_profile"`
		AccessMode       string `json:"access_mode"`
		AccessAllowCIDRs string `json:"access_allow_cidrs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	if msg := signInTransportError(r); msg != "" {
		jsonError(w, msg, 403)
		return
	}
	ip := clientIP(r)
	if blocked, wait := loginBlocked(ip); blocked {
		jsonError(w, fmt.Sprintf("Too many attempts. Try again in %d s.", int(wait.Seconds())+1), 429)
		return
	}
	existing, err := accountCount()
	if err != nil {
		accountsUnreadable(w, err)
		return
	}
	first := existing == 0
	if first && setupCodeRequired(r) && !setupCodeMatches(payload.SetupCode) {
		recordLoginResult(ip, false)
		jsonError(w, "Enter the setup code: WRM printed it to its console/log at start and wrote it to "+setupCodeFile+" next to its database.", 403)
		return
	}
	if !first && getSetting("registration") != "open" {
		jsonError(w, "Registration is disabled. Ask an administrator to create an account for you.", 403)
		return
	}
	if limited, err := localLoginLimited(); err != nil {
		databaseDown(w, "read how WRM may be signed in to", err)
		return
	} else if !first && limited {
		jsonError(w, "Accounts come from your organisation's directory: sign in with its button.", 403)
		return
	}
	// Access model choices from the first-run screen (v14.46.0). Validate
	// before creating the account so a bad value never leaves a half-done setup.
	firstProfile, firstMode, firstCIDRs := "", "", ""
	if first {
		level, ok := validSecurityLevel(payload.SecurityLevel)
		if !ok && strings.TrimSpace(payload.SecurityLevel) != "" {
			jsonError(w, "Choose home, business or enterprise for the security level", 400)
			return
		}
		// The chosen level asks for a longer password, the administrator's own included.
		if min, _ := strconv.Atoi(levelNeed(level, "password_min_length")); ok && !levelChosen() && !settingLocked("security_level") && !settingLocked("password_min_length") && len([]rune(payload.Password)) < min {
			jsonError(w, fmt.Sprintf("password must be at least %d characters", min), 400)
			return
		}
		requested := strings.TrimSpace(payload.InstallProfile)
		if requested != "" || strings.TrimSpace(payload.AccessMode) != "" || strings.TrimSpace(payload.AccessAllowCIDRs) != "" {
			profile := requested
			if profile == "" {
				profile = inferredInstallProfile()
			}
			p, ok := validInstallProfile(profile)
			if !ok {
				jsonError(w, "Choose personal or server for the installation profile", 400)
				return
			}
			firstProfile = p
			if p == installProfilePersonal && !isLoopbackPeer(r.RemoteAddr) {
				jsonError(w, "The personal profile keeps the main interface on localhost. Open WRM on this computer (localhost) to choose it, or choose the server profile.", 400)
				return
			}
			if p == installProfileServer {
				mode := strings.TrimSpace(payload.AccessMode)
				if mode == "" {
					mode = accessModeAny
				}
				m, ok := validAccessMode(mode)
				if !ok {
					jsonError(w, "Choose any, allowlist or proxy for the access mode", 400)
					return
				}
				firstMode = m
				switch m {
				case accessModeAllowlist:
					cidrs := strings.TrimSpace(payload.AccessAllowCIDRs)
					if cidrs == "" {
						// Default to the administrator's own address so the first
						// save cannot lock them out.
						ip := net.ParseIP(hostOnly(r.RemoteAddr))
						if ip == nil {
							jsonError(w, "Enter at least one address or CIDR for the allowlist", 400)
							return
						}
						if ip.To4() != nil {
							cidrs = ip.To4().String() + "/32"
						} else {
							cidrs = ip.String() + "/128"
						}
					}
					if err := accessAllowlistCoversPeer(cidrs, r.RemoteAddr); err != nil {
						jsonError(w, err.Error(), 400)
						return
					}
					firstCIDRs = cidrs
				case accessModeProxy:
					if !proxiedTrustReady() {
						jsonError(w, "Proxy access mode needs a non-empty WRM_TRUSTED_PROXIES list (not WRM_TRUST_PROXY=1 trust-any); set it and restart WRM first.", 400)
						return
					}
					if !isTrustedProxyAddr(r.RemoteAddr) {
						jsonError(w, "This connection does not come from WRM_TRUSTED_PROXIES; proxy mode would lock you out", 400)
						return
					}
				}
			}
		}
	}
	payload.Username = strings.TrimSpace(payload.Username)
	if err := validUsername(payload.Username); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if err := validatePassword(payload.Password); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	// With mail set up, a self-registered account starts once its e-mail address is confirmed.
	pendingAddr := ""
	if !first && registrationNeedsEmail() {
		addr, ok := validMailAddr(payload.Email)
		if !ok {
			jsonError(w, "Enter a valid e-mail address: WRM sends a link to it to confirm the account.", 400)
			return
		}
		pendingAddr = addr
	}
	hash, err := hashPassword(payload.Password)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	if pendingAddr != "" {
		if err := registerPending(r, payload.Username, hash, pendingAddr); err != nil {
			recordLoginResult(ip, false)
			jsonError(w, "Username already exists", 400)
			return
		}
		jsonOK(w, map[string]interface{}{"pending_confirmation": true, "email": pendingAddr})
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var id int
	if first {
		id, err = createFirstAdmin(r, payload.Username, hash, now, firstRunChoices{profile: firstProfile, mode: firstMode, cidrs: firstCIDRs, level: payload.SecurityLevel, selfSigned: payload.SelfSignedTLS && !tlsConfigured()})
	} else {
		var res sql.Result
		if res, err = db.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at, password_changed_at) VALUES (?,?,0,?,?)`, payload.Username, hash, now, now); err == nil {
			n, _ := res.LastInsertId()
			id = int(n)
		}
	}
	var choice firstRunChoiceError
	switch {
	case errors.As(err, &choice):
		jsonError(w, choice.Error(), 400)
		return
	case errors.Is(err, errFirstAdminExists):
		jsonError(w, err.Error(), 409)
		return
	case err != nil && strings.Contains(err.Error(), "UNIQUE"):
		recordLoginResult(ip, false)
		jsonError(w, "Username already exists", 400)
		return
	case err != nil:
		accountsUnreadable(w, err)
		return
	}
	if !first {
		auditLogAs(r, id, payload.Username, "auth.register", "", map[string]bool{"admin": false})
	}
	if first && payload.SelfSignedTLS && !tlsConfigured() {
		if _, _, err := configureSelfSignedHTTPS(r, id); err == nil {
			removeDeviation(r, id, "require_https", "self-signed HTTPS will be on after the restart")
			w.Header().Set("X-WRM-Restart-Required", "1")
		} else {
			log.Printf("self-signed HTTPS at first run: %v", err)
			auditLogAs(r, id, payload.Username, "system.https_self_signed_failed", "", map[string]string{"error": truncateStr(err.Error(), 200)})
		}
	}
	// From here on the account exists: an error is about the sign-in only, and the page says so.
	w.Header().Set("X-WRM-Account-Created", "1")
	u, err := loadUser("id=?", id)
	if err != nil {
		databaseDown(w, "sign in to the new account", err)
		return
	}
	finishLogin(w, r, u, "register")
}

func apiAuthLoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var payload struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	if msg := signInTransportError(r); msg != "" {
		jsonError(w, msg, 403)
		return
	}
	ip := clientIP(r)
	username := strings.TrimSpace(payload.Username)
	u, err := loadUser("username=?", username)
	if errors.Is(err, sql.ErrNoRows) {
		u = nil
	} else if err != nil { // not a wrong password, and no failed attempt
		logLine("sign-in: %v", err)
		jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
		return
	}
	g, refused := startGuess(r, username, u)
	if refused != "" {
		jsonError(w, refused, 429)
		return
	}
	defer g.end()
	// Directory (LDAP / AD) accounts: a WRM account linked to a directory, or a name that is
	// not a WRM user and may be a directory user.
	if res, handled := ldapSignIn(r, username, payload.Password, u); handled {
		ldapFinishLogin(w, r, g, username, res)
		return
	}
	if u == nil {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(payload.Password))
		g.wrong("unknown user")
		auditLogAs(r, 0, username, "auth.login_failed", "", map[string]string{"reason": "unknown user"})
		jsonError(w, "Invalid credentials", 401)
		return
	}
	ok := checkPassword(u.Hash, payload.Password)
	if !ok && strings.TrimSpace(payload.Password) != payload.Password {
		ok = checkPassword(u.Hash, strings.TrimSpace(payload.Password)) // accounts registered by versions that trimmed passwords
	}
	if !ok {
		g.wrong("wrong password")
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "wrong password"})
		jsonError(w, "Invalid credentials", 401)
		return
	}
	if u.Disabled && userActivationPending(u.ID) {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "account not confirmed"})
		jsonError(w, "Confirm your e-mail address first: open the link WRM sent you when you registered.", 403)
		return
	}
	if u.Disabled {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "account disabled"})
		jsonError(w, "This account is disabled. Contact an administrator.", 403)
		return
	}
	if limited, err := localLoginLimited(); err != nil {
		databaseDown(w, "read how WRM may be signed in to", err)
		return
	} else if limited && !u.BreakGlass {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "local sign-in limited to break-glass administrators"})
		jsonError(w, "Sign in with your organisation's account. Sign-in with a local WRM password is kept for emergency administrators only.", 403)
		return
	}
	if u.BreakGlass && !breakGlassIPAllowed(ip) {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "break-glass account from a network not in break_glass_ips"})
		jsonError(w, "This emergency (break-glass) account may only sign in from the networks the administrator allowed.", 403)
		return
	}
	if askSecondStep(w, u) {
		return
	}
	finishLogin(w, r, u, "password")
}

// POST /api/auth/mfa {mfa_token, code}  — code is a 6-digit TOTP or a recovery code
func apiAuthMFAHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var payload struct {
		Token string `json:"mfa_token"`
		Code  string `json:"code"`
	}
	json.NewDecoder(r.Body).Decode(&payload)
	if msg := signInTransportError(r); msg != "" {
		jsonError(w, msg, 403)
		return
	}
	if blocked, wait := loginBlocked(clientIP(r)); blocked {
		jsonError(w, fmt.Sprintf("Too many failed attempts. Try again in %d s.", int(wait.Seconds())+1), 429)
		return
	}
	tok, ok := parseMFAToken(payload.Token)
	if !ok {
		jsonError(w, mfaStepExpired, 401)
		return
	}
	mfaAttempts.Lock()
	mfaAttempts.m[tok.Nonce]++
	attempts := mfaAttempts.m[tok.Nonce]
	if len(mfaAttempts.m) > 10000 {
		mfaAttempts.m = map[string]int{}
	}
	mfaAttempts.Unlock()
	if attempts > 5 {
		jsonError(w, "Too many wrong codes. Enter your password again.", 401)
		return
	}
	u, err := loadUser("id=?", tok.UserID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		databaseDown(w, "sign-in, second step", err)
		return
	}
	if err != nil || u.Disabled || !u.TOTPEnabled {
		jsonError(w, "Invalid sign-in", 401)
		return
	}
	if valid, err := tok.stillValid(u); err != nil {
		databaseDown(w, "sign-in, second step", err)
		return
	} else if !valid {
		jsonError(w, mfaStepExpired, 401)
		return
	}
	g, refused := startGuess(r, u.Username, u)
	if refused != "" {
		jsonError(w, refused, 429)
		return
	}
	defer g.end()
	code := strings.TrimSpace(payload.Code)
	method, remaining, err := consumeUserSecondFactor(u, code)
	if err != nil {
		jsonError(w, "Could not verify the code. Try again.", 500)
		return
	}
	if method == "" {
		g.wrong("2fa")
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"reason": "wrong 2FA code"})
		jsonError(w, "Invalid verification code", 401)
		return
	}
	if method == "recovery_code" {
		auditLogAs(r, u.ID, u.Username, "auth.recovery_code_used", "", map[string]int{"left": recoveryCodesLeft(remaining)})
	}
	if tok.Identity > 0 {
		// The second step of a directory sign-in: the session belongs to that identity.
		proof := signedInNow()
		proof.Identity = tok.Identity
		finishLoginAs(w, r, u, "oidc+"+method, proof)
		return
	}
	finishLogin(w, r, u, method)
}

func apiAuthLogoutHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err == nil {
		lockBitwardenUser(s.UserID)
		if _, err = endSignIns("You signed out", `DELETE FROM auth_sessions WHERE id=? RETURNING id`, s.ID); err == nil {
			auditLog(r, s.UserID, "auth.logout", "", nil)
		}
	}
	clearAuthCookie(w, r)
	if err != nil && !errors.Is(err, errUnauthenticated) {
		// This browser forgot the session, but a copy of its cookie would still work.
		notStored(w, "sign out", "This browser is signed out, but WRM could not end the sign-in session: end it in your account settings after you sign in again.", err)
		return
	}
	jsonOK(w, map[string]string{"status": "ok"})
}

func apiAuthMeHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil {
		notSignedIn(w, err)
		return
	}
	me := mePayload(r, s.UserID, s.Restricted)
	if me == nil {
		jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
		return
	}
	me["screen_locked"] = s.LockedAt != "" && screenLockMode() != "browser"
	jsonOK(w, me)
}

func apiAuthKeepaliveHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	jsonOK(w, map[string]interface{}{"user_id": userID, "status": "alive"})
}

// POST /api/auth/password {current_password, new_password}
func apiAuthPasswordHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	s, err := lookupSession(r)
	if err != nil {
		notSignedIn(w, err)
		return
	}
	if screenLockRefuses(s, r) {
		writeScreenLocked(w)
		return
	}
	var p struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	json.NewDecoder(r.Body).Decode(&p)
	u, err := loadUser("id=?", s.UserID)
	if err != nil {
		databaseDown(w, "read the signed-in account", err)
		return
	}
	if link, err := userLDAPIdentity(u.ID); err != nil {
		databaseDown(w, "read the directory link of an account", err)
		return
	} else if link != nil {
		jsonError(w, "Your password is managed by your organisation's directory; change it there", 400)
		return
	}
	switch checked := checkPasswordLimited(r, u, p.Current); checked {
	case pwLocked, pwUnknown:
		passwordNotChecked(w, checked)
		return
	case pwWrong:
		auditLogAs(r, u.ID, u.Username, "auth.password_change_failed", "", nil)
		jsonError(w, "Current password is wrong", 400)
		return
	}
	if err := validatePassword(p.New); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if p.New == p.Current {
		jsonError(w, "The new password must be different", 400)
		return
	}
	hash, err := hashPassword(p.New)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	firstPassword := u.MustChange // the administrator may just have set the address of a new account
	u.MustChange = false
	restricted := restrictionFor(u)
	n, err := changeSignIn(r, u.ID, s.ID, u.ID, "password changed", func(tx *allOrNothing) {
		tx.Exec(`UPDATE users SET password_hash=?, must_change_password=0, password_changed_at=? WHERE id=?`, hash, nowRFC(), u.ID)
		tx.Exec(`UPDATE auth_sessions SET restricted=? WHERE id=?`, restricted, s.ID)
	})
	if err != nil {
		signInUnchanged(w, u.ID, err)
		return
	}
	if !firstPassword {
		mailDropPending(u.ID)
	}
	auditLogAs(r, u.ID, u.Username, "auth.password_changed", "", map[string]int64{"other_sessions_revoked": n})
	answerMe(w, r, u.ID, restricted)
}

// ─── TWO-FACTOR MANAGEMENT ───────────────────────────
// POST /api/auth/2fa/setup                     → {secret, uri, qr}
// POST /api/auth/2fa/enable  {code}            → {recovery_codes}
// POST /api/auth/2fa/disable {password, code}
// POST /api/auth/2fa/recovery {password, code} or {passkey} → {recovery_codes}

func apiAuth2FAHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	s, err := lookupSession(r)
	if err != nil {
		notSignedIn(w, err)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/auth/2fa/")
	if s.Restricted == "password" || (s.Restricted == "mfa" && action != "setup" && action != "enable") {
		jsonError(w, restrictedMessage(s.Restricted), 403)
		return
	}
	u, err := loadUser("id=?", s.UserID)
	if err != nil {
		databaseDown(w, "read the signed-in account", err)
		return
	}
	var p struct {
		Code     string `json:"code"`
		Password string `json:"password"`

		Passkey *passkeyProof `json:"passkey"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&p)
	switch action {
	case "setup":
		if u.TOTPEnabled {
			jsonError(w, "Two-factor authentication is already enabled", 400)
			return
		}
		// An authenticator is a key to the account: nobody binds theirs at an unattended browser.
		// A session that must set up 2FA first (restricted) comes straight from the sign-in.
		if s.Restricted == "" && !requireStepUpAlways(w, r, "2fa_setup") {
			return
		}
		if s.Restricted != "" {
			if has, err := hasSecondFactor(u); err != nil {
				databaseDown(w, "read the second factors of an account", err)
				return
			} else if has {
				jsonError(w, errFactorExists.Error(), 403)
				return
			}
		}
		secret := newTOTPSecret()
		if _, err := db.Exec(`UPDATE users SET totp_pending=? WHERE id=?`, encryptValue(secret), u.ID); err != nil {
			unchanged(w, "start the setup of 2FA", err)
			return
		}
		uri := totpURI(u.Username, secret)
		jsonOK(w, map[string]string{"secret": secret, "uri": uri, "qr": qrDataURL(uri)})
	case "enable":
		var pending string
		if err := db.QueryRow(`SELECT COALESCE(totp_pending,'') FROM users WHERE id=?`, u.ID).Scan(&pending); err != nil {
			databaseDown(w, "read the started setup of 2FA", err)
			return
		}
		secret := decryptValue(pending)
		if secret == "" {
			jsonError(w, "Start the setup again", 400)
			return
		}
		ok, step := totpVerify(secret, p.Code, 0)
		if !ok {
			jsonError(w, "Invalid code — check the time on your phone and try again", 400)
			return
		}
		codes, hashed := newRecoveryCodes()
		none := noSecondFactorSQL()
		if err := inTx(func(tx *allOrNothing) {
			if s.Restricted == "mfa" {
				firstFactor(tx, s, none)
			}
			tx.Exec(`UPDATE users SET totp_secret=?, totp_enabled=1, totp_pending='', totp_last_step=?, recovery_codes=? WHERE id=?`,
				encryptValue(secret), step, hashed, u.ID)
		}); errors.Is(err, errFactorExists) {
			jsonError(w, err.Error(), 403)
			return
		} else if err != nil {
			unchanged(w, "turn 2FA on", err)
			return
		}
		auditLogAs(r, u.ID, u.Username, "auth.2fa_enabled", "", nil)
		jsonOK(w, map[string]interface{}{"recovery_codes": codes})
	case "disable":
		if !u.TOTPEnabled {
			jsonError(w, "Two-factor authentication is not enabled", 400)
			return
		}
		if mfaRequiredByPolicy(u.IsAdmin) {
			jsonError(w, "Two-factor authentication is required by the security policy", 403)
			return
		}
		// As with removing a passkey: a break-glass account keeps its last second factor.
		if u.BreakGlass {
			pk := 0
			if passkeyLoginMode() != "off" {
				if pk, err = userPasskeyCount(u.ID); err != nil {
					databaseDown(w, "read the second factors of an account", err)
					return
				}
			}
			if pk == 0 {
				jsonError(w, "This is your only second factor, and a break-glass account must have one. Add a passkey first.", 403)
				return
			}
		}
		if !confirmAccount(w, r, u, p.Password, "2fa_disable") || !confirmSecondFactor(w, r, u, p.Code) {
			return
		}
		res, err := db.Exec(`UPDATE users SET totp_secret='', totp_enabled=0, totp_pending='', recovery_codes='' WHERE id=? AND totp_enabled=1 AND totp_secret=?`, u.ID, u.TOTPSecret)
		if err != nil {
			jsonError(w, "Could not disable two-factor authentication. Try again.", 500)
			return
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			jsonError(w, "Two-factor settings changed. Try again.", 409)
			return
		}
		auditLogAs(r, u.ID, u.Username, "auth.2fa_disabled", "", nil)
		jsonOK(w, map[string]bool{"ok": true})
	case "recovery":
		if !u.TOTPEnabled {
			jsonError(w, "Two-factor authentication is not enabled", 400)
			return
		}
		// Each new code is a second factor, so the password alone must not give any. A passkey
		// confirms by itself, as in the step-up; it also helps when the authenticator is lost.
		if p.Passkey != nil {
			if !confirmPasskey(w, r, s, u, p.Passkey) {
				return
			}
		} else if !confirmAccount(w, r, u, p.Password, "2fa_recovery") || !confirmSecondFactor(w, r, u, p.Code) {
			return
		}
		codes, hashed := newRecoveryCodes()
		res, err := db.Exec(`UPDATE users SET recovery_codes=? WHERE id=? AND totp_enabled=1 AND totp_secret=?`, hashed, u.ID, u.TOTPSecret)
		if err != nil {
			unchanged(w, "store new recovery codes", err)
			return
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			jsonError(w, "Two-factor settings changed. Try again.", 409)
			return
		}
		auditLogAs(r, u.ID, u.Username, "auth.recovery_codes_regenerated", "", nil)
		jsonOK(w, map[string]interface{}{"recovery_codes": codes})
	default:
		jsonError(w, "Not found", 404)
	}
}

// ─── OWN SIGN-IN SESSIONS ────────────────────────────
// GET    /api/auth/sessions           list my sessions (devices)
// DELETE /api/auth/sessions/{id}      sign out one session
// DELETE /api/auth/sessions           sign out all other sessions

func apiAuthSessionsHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil || s.Restricted != "" {
		notSignedIn(w, err)
		return
	}
	if screenLockRefuses(s, r) {
		writeScreenLocked(w)
		return
	}
	idStr := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/auth/sessions"), "/")
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query(`SELECT id, COALESCE(created_at,''), COALESCE(last_active_at,''), COALESCE(ip,''), COALESCE(user_agent,'') FROM auth_sessions WHERE user_id=? ORDER BY last_active_at DESC`, s.UserID)
		if err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		defer rows.Close()
		out := []map[string]interface{}{}
		for rows.Next() {
			var id int
			var created, last, ip, ua string
			rows.Scan(&id, &created, &last, &ip, &ua)
			out = append(out, map[string]interface{}{"id": id, "created_at": created, "last_active_at": last, "ip": ip, "user_agent": ua, "current": id == s.ID})
		}
		jsonOK(w, out)
	case http.MethodDelete:
		if idStr == "" {
			n, err := revokeUserSessions(s.UserID, s.ID)
			if err != nil {
				jsonError(w, "Database busy, try again", 503)
				return
			}
			auditLog(r, s.UserID, "auth.sessions_revoked", "", map[string]int64{"count": n})
			jsonOK(w, map[string]int64{"revoked": n})
			return
		}
		id, _ := strconv.Atoi(idStr)
		n, err := endSignIns(signInEnded, `DELETE FROM auth_sessions WHERE id=? AND user_id=? RETURNING id`, id, s.UserID)
		if err != nil {
			log.Printf("revoke session: %v", err)
			jsonError(w, "Database busy, try again", 503)
			return
		}
		if n == 0 {
			jsonError(w, "Not found", 404)
			return
		}
		auditLog(r, s.UserID, "auth.session_revoked", strconv.Itoa(id), nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// ─── USER DIRECTORY (for sharing) ────────────────────

func apiUsersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if _, ok := requireAuth(w, r); !ok {
		return
	}
	q := "%" + strings.TrimSpace(r.URL.Query().Get("q")) + "%"
	rows, err := db.Query(`SELECT id, username, COALESCE(display_name,'') FROM users WHERE disabled=0 AND (username LIKE ? OR display_name LIKE ?) ORDER BY username LIMIT 200`, q, q)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()
	users := []map[string]interface{}{}
	for rows.Next() {
		var id int
		var username, dn string
		rows.Scan(&id, &username, &dn)
		users = append(users, map[string]interface{}{"id": id, "username": username, "display_name": dn})
	}
	jsonOK(w, users)
}

// ─── ADMIN: USER MANAGEMENT ──────────────────────────

// activeAdminCount counts the administrators who can still sign in: with the WRM password where
// the policy allows it, or through a directory that is on (these refuse break-glass accounts).
// except leaves accounts out.
func activeAdminCount(d dbHandle, except ...int) (int, error) {
	return activeAdminCountUnder(d, localLoginPolicy(), except...)
}

// activeAdminCountUnder counts as if localLoginPolicy() were policy.
func activeAdminCountUnder(d dbHandle, policy int, except ...int) (int, error) {
	q, args := `SELECT COUNT(*) FROM users u WHERE u.is_admin=1 AND u.disabled=0 AND (`+localSignInSQL+` OR COALESCE(u.break_glass,0)=0 AND (`+enabledOIDCSQL+` OR `+enabledLDAPSQL+`))`, []interface{}{policy}
	for _, id := range except {
		q += ` AND u.id<>?`
		args = append(args, id)
	}
	var n int
	err := d.QueryRowContext(context.Background(), q, args...).Scan(&n)
	return n, err
}

var errLastAdmin = errors.New("this is the last active administrator who can sign in")

// keepsAdmin runs change and ends the transaction when it takes away the last administrator who
// can sign in, or the last one that is active. When nobody could sign in before, the change is not
// the reason: an administrator with an open session may still stop another one. Two can remove
// each other at the same time; only one of these changes may be stored.
func (t *allOrNothing) keepsAdmin(change func()) {
	if t.err != nil {
		return
	}
	signIn, active := t.adminCounts()
	if t.err == nil {
		change()
	}
	signInNow, activeNow := t.adminCounts()
	if t.err == nil && (signIn > 0 && signInNow == 0 || active > 0 && activeNow == 0) {
		t.err = errLastAdmin
	}
}

func (t *allOrNothing) adminCounts() (signIn, active int) {
	if t.err == nil {
		signIn, t.err = activeAdminCount(t)
	}
	t.scan(`SELECT COUNT(*) FROM users WHERE is_admin=1 AND disabled=0`, nil, &active)
	return signIn, active
}

// isLastAdmin: would WRM lose the last administrator who can sign in, or the last active one,
// with this account?
func isLastAdmin(id int) (bool, error) {
	others, err := activeAdminCount(db, id)
	if err != nil || others > 0 {
		return false, err
	}
	all, err := activeAdminCount(db)
	if err != nil || all > 0 {
		return true, err
	}
	var active int
	err = db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin=1 AND disabled=0 AND id<>?`, id).Scan(&active)
	return active == 0, err
}

// ensureAdminExists promotes the oldest account when no active administrator is left. It is one
// statement: a count that failed must not make somebody an administrator.
func ensureAdminExists() {
	if _, err := db.Exec(`UPDATE users SET is_admin=1, disabled=0 WHERE id=(SELECT MIN(id) FROM users) AND NOT EXISTS (SELECT 1 FROM users WHERE is_admin=1 AND disabled=0)`); err != nil {
		logLine("check that an active administrator is left: %v", err)
	}
}

func apiAdminUsersHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query(`SELECT u.id, u.username, COALESCE(u.display_name,''), u.is_admin, COALESCE(u.role,''), COALESCE(u.break_glass,0), u.disabled, u.totp_enabled, u.created_at, COALESCE(u.sudo_access,0),
			COALESCE(u.last_login_at,''), COALESCE(u.last_login_ip,''), COALESCE(u.locked_until,''), u.must_change_password,
			COALESCE(u.email,''), COALESCE(u.email_verified,0), COALESCE(u.email_pending,''), COALESCE(u.activation_pending,0),
			(SELECT COUNT(*) FROM connections c WHERE c.user_id=u.id),
			(SELECT COUNT(*) FROM share_links s WHERE s.owner_id=u.id),
			(SELECT COUNT(*) FROM auth_sessions a WHERE a.user_id=u.id),
			(SELECT COUNT(*) FROM passkeys p WHERE p.user_id=u.id)
			FROM users u ORDER BY u.username`)
		if err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		defer rows.Close()
		now, connected := time.Now(), usersConnected()
		users := []map[string]interface{}{}
		for rows.Next() {
			var id, isAdmin, breakGlass, disabled, totp, mustChange, nConn, nShares, nSess, nPasskeys, emailOK, actPending, sudoAccess int
			var username, dn, role, created, lastLogin, lastIP, lockedUntil, email, emailPending string
			rows.Scan(&id, &username, &dn, &isAdmin, &role, &breakGlass, &disabled, &totp, &created, &sudoAccess, &lastLogin, &lastIP, &lockedUntil, &mustChange, &email, &emailOK, &emailPending, &actPending, &nConn, &nShares, &nSess, &nPasskeys)
			locked := false
			if t, ok := parseTS(lockedUntil); ok && now.Before(t) {
				locked = true
			}
			users = append(users, map[string]interface{}{
				"id": id, "username": username, "display_name": dn, "is_admin": isAdmin == 1, "disabled": disabled == 1,
				"totp_enabled": totp == 1, "created_at": created, "last_login_at": lastLogin, "last_login_ip": lastIP,
				"locked": locked, "must_change_password": mustChange == 1, "connections": nConn, "shares": nShares,
				"sessions": nSess, "passkeys": nPasskeys,
				"role": roleOf(isAdmin == 1, role), "break_glass": breakGlass == 1 && isAdmin == 1,
				"sudo_access": sudoAccess == 1,
				"email":       email, "email_verified": emailOK == 1, "email_pending": emailPending,
				"activation_pending": actPending == 1 && disabled == 1,
			})
		}
		rows.Close()
		for _, u := range users {
			id := u["id"].(int)
			u["online"] = userOnline(id, connected)
			u["teams"] = userTeams(id)
			sso := []string{}
			for _, p := range userSSOProviders(id) {
				sso = append(sso, p["name"].(string))
			}
			u["sso"], u["sso_only"] = sso, userSSOOnly(id)
		}
		jsonOK(w, users)
	case http.MethodPost:
		var p struct {
			Username       string `json:"username"`
			DisplayName    string `json:"display_name"`
			Password       string `json:"password"`
			IsAdmin        bool   `json:"is_admin"`
			Role           string `json:"role"`
			MustChange     *bool  `json:"must_change_password"`
			RecordingLevel string `json:"recording_level"`
			Email          string `json:"email"`
			Invite         bool   `json:"invite"`
			SudoAccess     bool   `json:"sudo_access"` // v14.65.0: may use stored sudo credentials (sudo.go)
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		p.Username = strings.TrimSpace(p.Username)
		if err := validUsername(p.Username); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		role := userRoleUser
		if p.IsAdmin {
			role = userRoleAdmin
		}
		if p.Role != "" {
			rv, ok := validUserRole(p.Role)
			if !ok {
				jsonError(w, "Unknown role (admin, auditor, operator or user)", 400)
				return
			}
			role = rv
		}
		p.IsAdmin = role == userRoleAdmin
		if (p.IsAdmin || role == userRoleAuditor || p.SudoAccess) && !requireStepUp(w, r, "user_create_privileged") {
			return
		}
		// v14.6.2: an e-mail address, optionally with an invitation to choose the password.
		addr := ""
		if strings.TrimSpace(p.Email) != "" || p.Invite {
			a, ok := validMailAddr(p.Email)
			if !ok {
				jsonError(w, "Enter a valid e-mail address", 400)
				return
			}
			addr = a
		}
		if p.Invite && !mailLinksReady() {
			jsonError(w, "WRM cannot send the invitation: set up Admin → E-mail first (including WRM's address for links)", 400)
			return
		}
		generated := ""
		if p.Invite {
			p.Password = randomPassword() // nobody knows it; the user chooses one through the link
			p.MustChange = new(bool)
		} else if p.Password == "" {
			generated = randomPassword()
			p.Password = generated
		} else if err := validatePassword(p.Password); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		mustChange := p.MustChange == nil || *p.MustChange
		p.RecordingLevel = strings.TrimSpace(p.RecordingLevel)
		if !validRecordingLevel(p.RecordingLevel) {
			jsonError(w, "Recording level must be empty (server settings), none, metadata or input", 400)
			return
		}
		hash, err := hashPassword(p.Password)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		res, err := db.Exec(`INSERT INTO users (username, display_name, password_hash, is_admin, role, must_change_password, recording_level, created_at, password_changed_at, sudo_access) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			p.Username, truncateStr(strings.TrimSpace(p.DisplayName), 80), hash, boolToInt(p.IsAdmin), storedRole(role), boolToInt(mustChange), p.RecordingLevel, now, now, boolToInt(p.SudoAccess))
		if err != nil {
			jsonError(w, "Username already exists", 400)
			return
		}
		id, _ := res.LastInsertId()
		auditLog(r, adminID, "admin.user_created", p.Username, map[string]interface{}{"admin": p.IsAdmin, "role": role, "must_change_password": mustChange, "recording_level": p.RecordingLevel})
		out := map[string]interface{}{"id": id, "username": p.Username, "generated_password": generated, "recording_level": p.RecordingLevel}
		if p.Invite {
			inviteUser(r, adminID, int(id), p.Username, addr)
			out["invited"] = addr
		} else if addr != "" {
			if err := adminSetUserEmail(r, adminID, int(id), addr); err != nil {
				out["email_error"] = err.Error()
			}
		}
		jsonOK(w, out)
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// /api/admin/users/{id}                 PUT {is_admin?, disabled?, display_name?} · DELETE
// /api/admin/users/{id}/reset-password  POST {password?, must_change_password?}
// /api/admin/users/{id}/reset-2fa       POST
// /api/admin/users/{id}/revoke-sessions POST
// /api/admin/users/{id}/unlock          POST
func apiAdminUserByIDHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/users/"), "/"), "/")
	id, err := strconv.Atoi(parts[0])
	if err != nil {
		jsonError(w, "Bad ID", 400)
		return
	}
	target, err := loadUser("id=?", id)
	if err != nil {
		answerNotFound(w, "User not found", err)
		return
	}
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	lastAdmin := false
	if target.IsAdmin && !target.Disabled {
		if lastAdmin, err = isLastAdmin(id); err != nil {
			databaseDown(w, "count the administrators", err)
			return
		}
	}
	switch {
	case action == "" && r.Method == http.MethodPut:
		var p struct {
			IsAdmin        *bool   `json:"is_admin"`
			Role           *string `json:"role"`
			BreakGlass     *bool   `json:"break_glass"`
			Disabled       *bool   `json:"disabled"`
			DisplayName    *string `json:"display_name"`
			RecordingLevel *string `json:"recording_level"`
			Email          *string `json:"email"`
			SudoAccess     *bool   `json:"sudo_access"` // v14.65.0: may use stored sudo credentials (sudo.go)
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		newRole := target.Role
		if p.IsAdmin != nil && *p.IsAdmin != target.IsAdmin {
			newRole = map[bool]string{true: userRoleAdmin, false: userRoleUser}[*p.IsAdmin]
		}
		if p.Role != nil {
			rv, ok := validUserRole(*p.Role)
			if !ok {
				jsonError(w, "Unknown role (admin, auditor, operator or user)", 400)
				return
			}
			newRole = rv
		}
		privileged := newRole != target.Role || (p.Disabled != nil && *p.Disabled != target.Disabled) || (p.BreakGlass != nil && *p.BreakGlass != target.BreakGlass) || p.Email != nil || (p.SudoAccess != nil && *p.SudoAccess != target.SudoAccess)
		if privileged && !requireStepUp(w, r, "user_update") {
			return
		}
		if p.BreakGlass != nil && *p.BreakGlass && newRole != userRoleAdmin {
			jsonError(w, "Only an administrator can be a break-glass account", 400)
			return
		}
		isAdmin := newRole == userRoleAdmin
		if newRole != target.Role && target.IsAdmin && !isAdmin && (id == adminID || lastAdmin) {
			jsonError(w, "You cannot remove admin rights from yourself or from the last administrator who can sign in", 400)
			return
		}
		disable := p.Disabled != nil && *p.Disabled && !target.Disabled
		if disable && (id == adminID || lastAdmin) {
			jsonError(w, "You cannot disable yourself or the last administrator who can sign in", 400)
			return
		}
		if p.RecordingLevel != nil {
			if *p.RecordingLevel = strings.TrimSpace(*p.RecordingLevel); !validRecordingLevel(*p.RecordingLevel) {
				jsonError(w, "Recording level must be empty (server settings), none, metadata or input", 400)
				return
			}
		}
		changes := map[string]interface{}{}
		signOut := false
		change := func(tx *allOrNothing) {
			if newRole != target.Role {
				tx.Exec(`UPDATE users SET is_admin=?, role=?, break_glass=CASE WHEN ?=1 THEN break_glass ELSE 0 END WHERE id=?`, boolToInt(isAdmin), storedRole(newRole), boolToInt(isAdmin), id)
				changes["role"] = newRole
				if isAdmin != target.IsAdmin {
					changes["is_admin"] = isAdmin
				}
			}
			if p.BreakGlass != nil && *p.BreakGlass != target.BreakGlass {
				tx.Exec(`UPDATE users SET break_glass=? WHERE id=?`, boolToInt(*p.BreakGlass), id)
				changes["break_glass"] = *p.BreakGlass
				signOut = *p.BreakGlass && !target.TOTPEnabled // the next sign-in must set up 2FA
			}
			if p.SudoAccess != nil && *p.SudoAccess != target.SudoAccess {
				tx.Exec(`UPDATE users SET sudo_access=? WHERE id=?`, boolToInt(*p.SudoAccess), id)
				changes["sudo_access"] = *p.SudoAccess
			}
			if p.Disabled != nil && *p.Disabled != target.Disabled {
				tx.Exec(`UPDATE users SET disabled=? WHERE id=?`, boolToInt(*p.Disabled), id)
				if !*p.Disabled {
					tx.Exec(`UPDATE users SET activation_pending=0 WHERE id=?`, id) // an administrator lets an unconfirmed account in
				}
				changes["disabled"] = *p.Disabled
			}
			if p.Disabled != nil && *p.Disabled && dropActivation(tx, id) { // also when it waits for its first sign-in
				changes["disabled"] = true
			}
			if p.DisplayName != nil {
				tx.Exec(`UPDATE users SET display_name=? WHERE id=?`, truncateStr(strings.TrimSpace(*p.DisplayName), 80), id)
				changes["display_name"] = *p.DisplayName
			}
			if p.RecordingLevel != nil {
				tx.Exec(`UPDATE users SET recording_level=? WHERE id=?`, *p.RecordingLevel, id)
				changes["recording_level"] = *p.RecordingLevel
			}
		}
		breakGlass := p.BreakGlass != nil && *p.BreakGlass != target.BreakGlass
		store := func(tx *allOrNothing) {
			if !target.IsAdmin || !disable && isAdmin && !breakGlass {
				change(tx)
			} else {
				tx.keepsAdmin(func() { change(tx) })
			}
			// Directories do not let a break-glass account in.
			if breakGlass && *p.BreakGlass && (tx.err == nil || errors.Is(tx.err, errLastAdmin)) {
				if local, err := signsInLocally(tx, id, 0); err != nil {
					tx.err = err
				} else if !local {
					tx.err = errBreakGlassPassword
				}
			}
		}
		if disable {
			ended, err := endUserAccess(r, id, adminID, "the account was disabled", store)
			if errors.Is(err, errBreakGlassPassword) {
				breakGlassNeedsPassword(w)
				return
			}
			if errors.Is(err, errLastAdmin) {
				jsonError(w, "You cannot disable yourself or the last administrator who can sign in", 400)
				return
			}
			if err != nil {
				notStored(w, "disable an account", "What the account had open was ended, but the account is not disabled.", err)
				return
			}
			for k, v := range ended {
				changes[k] = v
			}
		} else {
			var sessions map[int]bool
			if err := inTx(func(tx *allOrNothing) {
				if store(tx); signOut {
					sessions = endUserSessions(tx, id, 0)
				}
			}); errors.Is(err, errBreakGlassPassword) {
				breakGlassNeedsPassword(w)
				return
			} else if errors.Is(err, errLastAdmin) && isAdmin { // break-glass was taken away
				noAdminLeft(w)
				return
			} else if errors.Is(err, errLastAdmin) {
				jsonError(w, "You cannot remove admin rights from yourself or from the last administrator who can sign in", 400)
				return
			} else if err != nil {
				unchanged(w, "change an account", err)
				return
			}
			endSessions(sessions, signInEnded)
		}
		if newRole != target.Role {
			// Auditors cannot keep terminals or AI sessions open.
			if newRole == userRoleAuditor {
				disconnectUserEverywhere(id, adminID, "Your role changed to security auditor")
			}
			hub.sendAll([]byte(`{"type":"ai_policy_changed"}`))
			rolesChanged()
		}
		if p.Email != nil {
			if err := adminSetUserEmail(r, adminID, id, *p.Email); err != nil {
				if len(changes) > 0 {
					auditLog(r, adminID, "admin.user_updated", target.Username, changes)
				}
				jsonError(w, err.Error(), 400)
				return
			}
		}
		auditLog(r, adminID, "admin.user_updated", target.Username, changes)
		jsonOK(w, map[string]bool{"ok": true})
	case action == "stop" && r.Method == http.MethodPost:
		stopUser(w, r, adminID, target)
	case action == "handover" && r.Method == http.MethodGet:
		to, why := suggestedHandover(id)
		jsonOK(w, map[string]interface{}{"owned": ownedCounts(id), "suggested_user_id": to, "suggested_username": usernameOf(to), "suggested_reason": why, "teams": userTeams(id)})
	case action == "" && r.Method == http.MethodDelete:
		if id == adminID || lastAdmin {
			jsonError(w, "You cannot delete your own account or the last administrator who can sign in", 400)
			return
		}
		if !requireStepUp(w, r, "user_delete") {
			return
		}
		details := map[string]interface{}{}
		if to := atoiOr(r.URL.Query().Get("transfer_to"), 0); to > 0 {
			if to == id || userRole(to) == "" || userRole(to) == userRoleAuditor {
				jsonError(w, "Choose an active account (not a security auditor) to receive the connections", 400)
				return
			}
			moved, err := handOver(id, to)
			if err != nil {
				jsonError(w, "Handover failed: "+err.Error(), 500)
				return
			}
			details["transferred_to"], details["moved"] = usernameOf(to), moved
			auditLog(r, adminID, "admin.user_handover", target.Username, details)
		}
		if err := deleteUserCompletely(id); errors.Is(err, errLastAdmin) {
			jsonError(w, "You cannot delete your own account or the last administrator who can sign in", 400)
			return
		} else if err != nil {
			log.Printf("delete user %d: %v", id, err)
			msg := "The account could not be deleted and is unchanged."
			if left, err := loadUser("id=?", id); err == nil && left.Disabled {
				details["disabled"] = true
				msg = "The account could not be deleted. It is now disabled and signed out, and its data is still there: enable it again if it should stay."
			}
			auditLog(r, adminID, "admin.user_delete_failed", target.Username, details)
			jsonError(w, msg+" Try again; if it stays, the server log names the reason.", 500)
			return
		}
		auditLog(r, adminID, "admin.user_deleted", target.Username, details)
		jsonOK(w, map[string]interface{}{"ok": true, "moved": details["moved"]})
	case action == "reset-password" && r.Method == http.MethodPost:
		if !requireStepUp(w, r, "user_reset_password") {
			return
		}
		var p struct {
			Password   string `json:"password"`
			MustChange *bool  `json:"must_change_password"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		generated := ""
		if p.Password == "" {
			generated = randomPassword()
			p.Password = generated
		} else if err := validatePassword(p.Password); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		if link, err := userLDAPIdentity(id); err != nil {
			databaseDown(w, "read the directory link of an account", err)
			return
		} else if link != nil {
			jsonError(w, target.Username+" signs in with the password of the directory. Reset it there, or remove the link in Admin → Directory sign-in first; WRM then accepts a password of its own again.", 409)
			return
		}
		mustChange := p.MustChange == nil || *p.MustChange
		hash, err := hashPassword(p.Password)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		if _, err := changeSignIn(r, id, 0, adminID, "password reset by an administrator", func(tx *allOrNothing) {
			tx.Exec(`UPDATE users SET password_hash=?, must_change_password=?, failed_logins=0, locked_until='', password_changed_at=?, sso_only=0 WHERE id=?`,
				hash, boolToInt(mustChange), nowRFC(), id)
		}); err != nil {
			signInUnchanged(w, id, err)
			return
		}
		mailDropPending(id)
		auditLog(r, adminID, "admin.user_password_reset", target.Username, map[string]bool{"must_change_password": mustChange})
		jsonOK(w, map[string]interface{}{"ok": true, "generated_password": generated})
	case action == "reset-2fa" && r.Method == http.MethodPost:
		if !requireStepUp(w, r, "user_reset_2fa") {
			return
		}
		if _, err := changeSignIn(r, id, 0, adminID, "2FA reset by an administrator", func(tx *allOrNothing) {
			tx.Exec(`UPDATE users SET totp_secret='', totp_enabled=0, totp_pending='', recovery_codes='' WHERE id=?`, id)
			tx.Exec(`DELETE FROM passkeys WHERE user_id=?`, id)
		}); err != nil {
			signInUnchanged(w, id, err)
			return
		}
		auditLog(r, adminID, "admin.user_2fa_reset", target.Username, nil)
		jsonOK(w, map[string]bool{"ok": true})
	case action == "revoke-sessions" && r.Method == http.MethodPost:
		n, err := revokeUserSessions(id, 0)
		if err != nil {
			jsonError(w, "Database busy, try again", 503)
			return
		}
		res := disconnectUserEverywhere(id, adminID, "An administrator signed you out")
		auditLog(r, adminID, "admin.user_sessions_revoked", target.Username, withNotReached(res, map[string]interface{}{"count": n}))
		jsonOK(w, withNotReached(res, map[string]interface{}{"ok": true, "revoked": n}))
	case action == "unlock" && r.Method == http.MethodPost:
		if _, err := db.Exec(`UPDATE users SET failed_logins=0, locked_until='' WHERE id=?`, id); err != nil {
			unchanged(w, "unlock an account", err)
			return
		}
		auditLog(r, adminID, "admin.user_unlocked", target.Username, nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// deleteUserCompletely removes an account with everything it owns (connections with their
// encrypted secrets, folders, sessions, shares) and disconnects it everywhere. On an error
// the account stays, stopped, with everything it owns.
func deleteUserCompletely(id int) error {
	// Stopped first, so nothing opens while its data is removed.
	if err := inTx(func(tx *allOrNothing) {
		tx.keepsAdmin(func() { tx.Exec(`UPDATE users SET disabled=1 WHERE id=?`, id) })
	}); err != nil {
		return err
	}
	disconnectUserEverywhere(id, 0, "Your account was deleted")
	shareIDs, err := readIDs(db, `SELECT id FROM share_links WHERE owner_id=?`, id)
	if err != nil {
		return err
	}
	for _, sid := range shareIDs {
		closeShareEverywhere(sid, "The share was removed")
	}
	addons, err := loadPersonalAddonRecords(id, false)
	if err != nil {
		return err
	}
	instances, err := readIDs(db, `SELECT id FROM addon_instances WHERE addon_owner=? OR owner_id=?`, id, id)
	if err != nil {
		return err
	}
	for _, iid := range instances {
		addonAppStop(iid, "account deleted")
	}
	if err := inTx(func(tx *allOrNothing) {
		forgetUserAddons(tx, id)
		tx.Exec(`DELETE FROM share_teams WHERE share_id IN (SELECT id FROM share_links WHERE owner_id=?)`, id)
		tx.Exec(`DELETE FROM team_members WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM share_links WHERE owner_id=?`, id)
		tx.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM ssh_key_deployments WHERE conn_id IN (SELECT id FROM connections WHERE user_id=?) OR key_id IN (SELECT id FROM ssh_keys WHERE user_id=?)`, id, id)
		tx.Exec(`DELETE FROM connections WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM folders WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM snippets WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM user_ui WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM user_events WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM bookmarks WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM connection_tunnels WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM ssh_keys WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM credential_grants WHERE user_id=? OR credential_id IN (SELECT id FROM credentials WHERE owner_id=?)`, id, id)
		tx.Exec(`DELETE FROM credentials WHERE owner_id=?`, id)
		tx.Exec(`DELETE FROM inventory_sources WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM ai_providers WHERE scope='user' AND user_id=?`, id)
		tx.Exec(`DELETE FROM proxy_grants WHERE user_id=? OR proxy_id IN (SELECT id FROM proxies WHERE owner_id=?)`, id, id)
		tx.Exec(`DELETE FROM proxies WHERE owner_id=?`, id)
		tx.Exec(`DELETE FROM putty_sessions WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM known_hosts WHERE host LIKE ?`, userHostKey(id, "%"))
		tx.Exec(`DELETE FROM notify_subscriptions WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM notify_prefs WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM notify_pending WHERE user_id=?`, id)
		for _, t := range []string{"git_workspace", "git_targets", "git_installs", "git_runs", "git_pending_restarts", "git_feeds", "git_pipelines", "visual_labels", "monitor_profiles", "monitor_samples", "git_review_tickets", "git_review_manifests", "cluster_homes", "cluster_files"} {
			tx.Exec(`DELETE FROM `+t+` WHERE user_id=?`, id)
		}
		tx.Exec(`DELETE FROM git_blobs WHERE source_id IN (SELECT id FROM git_sources WHERE user_id=?)`, id)
		tx.Exec(`DELETE FROM git_trees WHERE source_id IN (SELECT id FROM git_sources WHERE user_id=?)`, id)
		for _, table := range []string{"git_relay_cache", "git_relay_members", "git_relay_meta"} {
			tx.Exec(`DELETE FROM `+table+` WHERE source_id IN(SELECT id FROM git_sources WHERE user_id=?)`, id)
		}
		tx.Exec(`DELETE FROM git_relay_members WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM git_sources WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM auth_sessions WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM user_identities WHERE user_id=?`, id)
		tx.Exec(`DELETE FROM users WHERE id=?`, id)
	}); err != nil {
		return err
	}
	for _, a := range addons {
		addonFilesRemoved(addonRef{Owner: id, ID: a.ID})
	}
	return nil
}

// allOrNothing is a transaction that keeps its first error and runs nothing after it.
type allOrNothing struct {
	*sql.Tx
	err   error
	after []func()
}

func (t *allOrNothing) Exec(query string, args ...interface{}) {
	if t.err == nil {
		_, t.err = t.Tx.Exec(query, args...)
	}
}

// disconnectUserEverywhere ends everything the user has open and says how much. What others have
// open through the user's shares and proxies ends too when these no longer give access.
func disconnectUserEverywhere(userID, byID int, reason string) map[string]int {
	return everyNode(nodeOrder{Do: orderUserLeaves, User: userID, By: byID, Reason: reason})
}

func disconnectUserHere(userID, byID int, reason string) map[string]int {
	return endHere(byID, func(l liveAccess) string {
		if l.UserID == userID {
			return reason
		}
		if l.ShareOwner == userID || l.loginOwner == userID {
			why, _ := l.refused()
			return why
		}
		return ""
	})
}
