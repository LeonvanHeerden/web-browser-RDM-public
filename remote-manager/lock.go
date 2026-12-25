package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ─── SCREEN LOCK (#115) ──────────────────────────────
//
// The lock detaches the interface from the screen after a period without
// activity. It is a presence check, not a second session: the cookie and the
// running terminals, tunnels and AI sessions stay alive, and every request
// still passes the normal authentication and CSRF checks. Unlocking asks for
// the signed-in account's password; the attempt is audited either way.
//
// v13.7: the lock is remembered per sign-in session (auth_sessions.locked_at), so reloading
// the page or opening a new tab shows the lock screen again. screen_lock_mode decides how
// strict it is:
//   - browser:  only the page covers itself (the behaviour before v13.7);
//   - remember: the server remembers the lock, but the API keeps answering;
//   - server:   while locked, this sign-in session can only reach the endpoints in
//               screenLockAllowedPaths (423 Locked otherwise). Terminals, tunnels, AI runs
//               and MCP connections that are already running keep going.
// Unlocking accepts the account password (local or directory) or, when allowed, a personal
// PIN. screen_lock_max_failures signs the session out after that many wrong attempts.

var lockAttempts = struct {
	sync.Mutex
	m map[int][]time.Time
}{m: map[int][]time.Time{}}

// lockThrottled allows five attempts per minute per account.
func lockThrottled(userID int) bool {
	lockAttempts.Lock()
	defer lockAttempts.Unlock()
	now := time.Now()
	keep := []time.Time{}
	for _, t := range lockAttempts.m[userID] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 5 {
		lockAttempts.m[userID] = keep
		return true
	}
	lockAttempts.m[userID] = append(keep, now)
	return false
}

func screenLockMode() string { return getSetting("screen_lock_mode") }

// screenLockAllowedPaths answer a locked sign-in session: what the lock screen needs, and what
// works without a session anyway (signing in, links from an e-mail, incoming machine calls).
// Everything else under /api/ and /ws/ is refused in authGate, so a new route is covered by itself.
var screenLockAllowedPaths = map[string]bool{
	"/api/auth/me": true, "/api/auth/logout": true, "/api/auth/keepalive": true,
	"/api/auth/lock": true, "/api/auth/lock/verify": true, "/api/me/ui/lock": true, "/api/me/ui/appearance": true,

	"/api/health": true, "/api/version": true,
	"/api/auth/config": true, "/api/auth/register": true, "/api/auth/login": true, "/api/auth/mfa": true,
	"/api/auth/passkey/begin": true, "/api/auth/passkey/finish": true, "/api/auth/passkey/confirm": true,
	"/api/auth/oidc/start":    true, // for signing in; the handler refuses what it starts for a locked session
	"/api/auth/oidc/callback": true, "/api/auth/oidc/result": true,
	"/api/auth/verify-email": true, "/api/auth/forgot": true, "/api/auth/reset": true, "/api/auth/activate": true,
	backupReportPath: true,
}

func writeScreenLocked(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusLocked)
	json.NewEncoder(w).Encode(map[string]interface{}{"error": "WRM is locked; unlock it first", "screen_locked": true})
}

// screenLockRefuses: this request comes from a locked sign-in session and must wait for the unlock.
func screenLockRefuses(s *authSession, r *http.Request) bool {
	if s == nil || s.LockedAt == "" || screenLockAllowedPaths[r.URL.Path] || strings.HasPrefix(r.URL.Path, "/api/hooks/") {
		return false
	}
	return screenLockMode() == "server"
}

// screenLockPolicy is what the page needs to know to lock itself the way the administrator wants.
func screenLockPolicy(userID int) map[string]interface{} {
	var pin string
	db.QueryRow(`SELECT COALESCE(lock_pin_hash,'') FROM users WHERE id=?`, userID).Scan(&pin)
	return map[string]interface{}{
		"mode": screenLockMode(), "max_minutes": settingInt("screen_lock_max_minutes"),
		"pin_allowed": settingBool("screen_lock_pin"), "has_pin": pin != "" && settingBool("screen_lock_pin"),
		"max_failures": settingInt("screen_lock_max_failures"), "passkey": passkeyConfirms(userID),
	}
}

var screenLockReasons = map[string]bool{"manual": true, "idle": true, "hidden": true, "os_locked": true, "sleep": true, "start": true, "shortcut": true, "other_tab": true}

// GET  /api/auth/lock            → {"locked": bool, "mode": "..."}
// POST /api/auth/lock {"reason"} → locks this sign-in session (the page covers itself too)
func apiAuthLockHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil || s.Restricted != "" {
		notSignedIn(w, err)
		return
	}
	mode := screenLockMode()
	switch r.Method {
	case http.MethodGet:
		jsonOK(w, map[string]interface{}{"locked": s.LockedAt != "" && mode != "browser", "mode": mode})
	case http.MethodPost:
		var p struct {
			Reason string `json:"reason"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&p)
		reason := "manual"
		if screenLockReasons[p.Reason] {
			reason = p.Reason
		}
		if s.LockedAt == "" {
			if mode != "browser" {
				if _, err := db.Exec(`UPDATE auth_sessions SET locked_at=?, lock_failures=0 WHERE id=?`, nowRFC(), s.ID); err != nil {
					notStored(w, "lock a sign-in session", "Only this page is locked.", err)
					return
				}
			}
			auditLog(r, s.UserID, "auth.locked", "", map[string]string{"reason": reason, "mode": mode})
		}
		jsonOK(w, map[string]interface{}{"locked": true, "mode": mode})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// POST /api/auth/lock/verify {"password": "..."}, {"pin": "..."} or {"passkey": {...}}
func apiAuthLockVerifyHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil || s.Restricted != "" {
		notSignedIn(w, err)
		return
	}
	userID := s.UserID
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var p struct {
		Password string `json:"password"`
		PIN      string `json:"pin"`

		Passkey *passkeyProof `json:"passkey"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&p) != nil || (p.Password == "" && p.PIN == "" && p.Passkey == nil) {
		jsonError(w, "Enter your password", 400)
		return
	}
	if lockThrottled(userID) {
		jsonError(w, "Too many attempts; wait a minute", 429)
		return
	}
	u, err := loadUser("id=? AND disabled=0", userID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		databaseDown(w, "read the signed-in account", err)
		return
	} else if err != nil {
		jsonError(w, "Account not found", 403)
		return
	}
	// Counted for this session, not for the account: somebody else who guesses at the sign-in
	// page must not keep the owner from unlocking.
	guesses := "unlock:" + strconv.Itoa(s.ID)
	if wait := attemptStart(guesses, "", nameLimit()); wait > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(429)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Too many wrong attempts; try again later or sign out", "wait_minutes": int(wait.Minutes()) + 1})
		return
	}
	method, ok := "account", false // audit value: "account" (sign-in secret), "pin" or "passkey"
	if p.Passkey != nil {
		method = "passkey"
		var refused errPasskeyRefused
		if _, err = p.Passkey.check(r, s, "unlock"); errors.As(err, &refused) {
			err = nil
		} else {
			ok = err == nil
		}
	} else if p.PIN != "" {
		method = "pin"
		var pinHash string
		err = db.QueryRow(`SELECT COALESCE(lock_pin_hash,'') FROM users WHERE id=?`, userID).Scan(&pinHash)
		ok = err == nil && settingBool("screen_lock_pin") && pinHash != "" && checkPassword(pinHash, p.PIN)
	} else {
		ok, err = userCheckPassword(u, p.Password)
	}
	if err != nil { // not a wrong attempt
		attemptBack(guesses, "", nameLimit(), false)
		databaseDown(w, "check an unlock", err)
		return
	}
	if !ok {
		var fails int
		auditLog(r, userID, "auth.unlock_failed", "", map[string]string{"method": method})
		if err := db.QueryRow(`UPDATE auth_sessions SET lock_failures=lock_failures+1 WHERE id=? RETURNING lock_failures`, s.ID).Scan(&fails); err != nil {
			databaseDown(w, "count a wrong unlock", err)
			return
		}
		if max := settingInt("screen_lock_max_failures"); max > 0 && fails >= max {
			_, err := endSignIns("Too many wrong attempts to unlock WRM", `DELETE FROM auth_sessions WHERE id=? RETURNING id`, s.ID)
			clearAuthCookie(w, r)
			if err != nil {
				notStored(w, "sign out after wrong unlocks", "Too many wrong attempts; this browser was signed out, but WRM could not end the sign-in session.", err)
				return
			}
			auditLog(r, userID, "auth.lock_signed_out", "", map[string]int{"failures": fails})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]interface{}{"error": "Too many wrong attempts; you were signed out", "signed_out": true})
			return
		}
		if method == "passkey" {
			jsonError(w, "The passkey was not accepted", 403)
		} else if method == "pin" {
			jsonError(w, "The PIN is not correct", 403)
		} else {
			jsonError(w, "The password is not correct", 403)
		}
		return
	}
	// A right PIN takes back only itself: it does not vouch for guesses of the password.
	attemptBack(guesses, "", nameLimit(), method != "pin")
	if _, err := db.Exec(`UPDATE auth_sessions SET locked_at='', lock_failures=0 WHERE id=?`, s.ID); err != nil {
		databaseDown(w, "unlock a sign-in session", err)
		return
	}
	auditLog(r, userID, "auth.unlocked", "", map[string]string{"method": method})
	jsonOK(w, map[string]bool{"ok": true})
}

// validLockPIN: 4 to 12 digits.
func validLockPIN(pin string) bool {
	if len(pin) < 4 || len(pin) > 12 {
		return false
	}
	for _, c := range pin {
		if !unicode.IsDigit(c) || c > '9' {
			return false
		}
	}
	return true
}

// PUT    /api/auth/lock/pin {"pin": "...", "password": "..."} sets the unlock PIN
// DELETE /api/auth/lock/pin                                    removes it
// Setting a PIN needs the account password, or a fresh sign-in/step-up for accounts that only
// sign in through a directory provider.
func apiAuthLockPinHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil || s.Restricted != "" {
		notSignedIn(w, err)
		return
	}
	if screenLockRefuses(s, r) {
		writeScreenLocked(w)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if !settingBool("screen_lock_pin") {
			jsonError(w, "The administrator turned unlocking with a PIN off", 403)
			return
		}
		var p struct {
			PIN      string `json:"pin"`
			Password string `json:"password"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&p) != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		p.PIN = strings.TrimSpace(p.PIN)
		if !validLockPIN(p.PIN) {
			jsonError(w, "The PIN must have 4 to 12 digits", 400)
			return
		}
		u, err := loadUser("id=?", s.UserID)
		hasPassword := false
		if err == nil {
			hasPassword, err = userHasPassword(u)
		}
		if err != nil {
			databaseDown(w, "read how an account signs in", err)
			return
		}
		if hasPassword {
			switch checked := checkPasswordLimited(r, u, p.Password); checked {
			case pwLocked, pwUnknown:
				passwordNotChecked(w, checked)
				return
			case pwWrong:
				auditLog(r, u.ID, "auth.lock_pin_failed", "", nil)
				jsonError(w, "The password is not correct", 403)
				return
			}
		} else if !requireStepUpAlways(w, r, "auth.lock_pin") {
			return
		}
		h, err := hashPassword(p.PIN)
		if err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		if _, err := db.Exec(`UPDATE users SET lock_pin_hash=? WHERE id=?`, h, u.ID); err != nil {
			unchanged(w, "set an unlock PIN", err)
			return
		}
		auditLog(r, u.ID, "auth.lock_pin_set", "", nil)
		jsonOK(w, map[string]bool{"ok": true})
	case http.MethodDelete:
		if _, err := db.Exec(`UPDATE users SET lock_pin_hash='' WHERE id=?`, s.UserID); err != nil {
			unchanged(w, "remove an unlock PIN", err)
			return
		}
		auditLog(r, s.UserID, "auth.lock_pin_removed", "", nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}
