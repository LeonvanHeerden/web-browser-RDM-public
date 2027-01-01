// sudo.go — per-connection sudo access (v14.65.0).
//
// A connection can store sudo settings in its own table (connection_sudo):
// whether sudo is enabled, which password to use (the login password, a
// specific stored password, or passwordless), which WRM facilities may use it,
// and which OS family the host belongs to. The specific password is encrypted
// at rest like every other secret and is never sent to the browser.
//
// Every use of the stored credentials re-checks the permission server-side:
// a request-driven flow needs the signed-in user's sudo access (users.sudo_access,
// administrators always have it), a background flow (the monitoring poller, which
// has no session) needs the connection owner's sudo access. A response that
// carries sudo details is checked the same way, so a direct request without the
// normal UI flow cannot obtain them.

package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// sudoFacilities are the WRM flows that may use a connection's stored sudo
// credentials. The file manager is the foundation flow: it uses the stored
// credentials whenever sudo is enabled on the connection (gated only by the
// user's sudo access), and these facilities gate the automated flows.
var sudoFacilities = []string{"ai", "scripts", "security", "install", "system", "monitoring"}

func validSudoFacility(f string) bool {
	for _, s := range sudoFacilities {
		if f == s {
			return true
		}
	}
	return false
}

// normalizeSudoFacilities writes a facility list in the canonical order, dropping
// unknown or empty entries.
func normalizeSudoFacilities(list string) string {
	var kept []string
	for _, f := range sudoFacilities {
		if strings.Contains(","+list+",", ","+f+",") {
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, ",")
}

// sudoModes are the password choices: empty (off), the connection's login
// password, a specific stored password, or passwordless sudo.
var sudoModes = []string{"", "current", "specific", "none"}

func validSudoMode(m string) bool {
	for _, s := range sudoModes {
		if m == s {
			return true
		}
	}
	return false
}

// sudoOSHints are the OS families the prompt catalogue knows.
var sudoOSHints = []string{"", "linux", "darwin", "freebsd", "windows"}

func validSudoOSHint(h string) bool {
	for _, s := range sudoOSHints {
		if h == s {
			return true
		}
	}
	return false
}

// connectionSudo is one connection's sudo configuration.
type connectionSudo struct {
	ConnID      int
	Enabled     bool
	Mode        string // "" off, "current", "specific", "none"
	PasswordEnc string // encrypted (specific mode only); never sent to the browser
	Facilities  string // canonical CSV subset of sudoFacilities
	OSHint      string // "" linux darwin freebsd windows
	UpdatedAt   string
}

// connectionSudoExport is a connection's sudo configuration as it appears in a
// configuration export. The settings themselves are not secret; the specific
// password is only included when the export carries secrets and the connection
// is not JIT-locked. On import the password is re-encrypted and the whole
// configuration is only stored when the importing user has sudo access.
type connectionSudoExport struct {
	Enabled    bool   `json:"enabled"`
	Mode       string `json:"mode"`
	Password   string `json:"password,omitempty"` // plaintext, secrets export only
	Facilities string `json:"facilities"`         // canonical CSV subset of sudoFacilities
	OSHint     string `json:"os_hint"`
}

// loadSudoConfig reads a connection's sudo settings; sql.ErrNoRows when the
// connection has none.
func loadSudoConfig(connID int) (*connectionSudo, error) {
	var s connectionSudo
	var enabled int
	err := db.QueryRow(`SELECT conn_id, enabled, mode, password, facilities, os_hint, updated_at
		FROM connection_sudo WHERE conn_id=?`, connID).
		Scan(&s.ConnID, &enabled, &s.Mode, &s.PasswordEnc, &s.Facilities, &s.OSHint, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	s.Enabled = enabled == 1
	return &s, nil
}

// sqlExecutor is satisfied by *sql.DB and *sql.Tx, so the sudo settings can be
// written inside the import transaction as well as on their own.
type sqlExecutor interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

// saveSudoConfig writes a connection's sudo settings (insert or replace).
func saveSudoConfig(exec sqlExecutor, s *connectionSudo) error {
	s.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_, err := exec.Exec(`INSERT INTO connection_sudo (conn_id, enabled, mode, password, facilities, os_hint, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(conn_id) DO UPDATE SET enabled=excluded.enabled, mode=excluded.mode,
		password=excluded.password, facilities=excluded.facilities, os_hint=excluded.os_hint,
		updated_at=excluded.updated_at`,
		s.ConnID, boolToInt(s.Enabled), s.Mode, s.PasswordEnc, s.Facilities, s.OSHint, s.UpdatedAt)
	return err
}

// deleteSudoConfig removes a connection's sudo settings (connection delete).
func deleteSudoConfig(connID int) {
	db.Exec(`DELETE FROM connection_sudo WHERE conn_id=?`, connID)
}

// userMaySudo reports whether an account may use stored sudo credentials.
// Administrators always may; everyone else needs the sudo_access permission.
func userMaySudo(userID int) bool {
	if userID <= 0 {
		return false
	}
	u, err := loadUser("id=?", userID)
	if err != nil {
		return false
	}
	return u.IsAdmin || u.SudoAccess
}

// sudoForRequest returns the connection's sudo configuration and the resolved
// password for a flow the signed-in user drives, or nil when sudo is not
// available to this user for this facility. The connection is loaded here
// because a "current" password comes from it. The database itself failing is
// an error; "not allowed" is not.
func sudoForRequest(userID, connID int, facility string) (*connectionSudo, string) {
	if !userMaySudo(userID) {
		return nil, ""
	}
	s, err := loadSudoConfig(connID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logLine("sudo: connection #%d: %v", connID, err)
		}
		return nil, ""
	}
	if !s.Enabled || !sudoFacilityAllowed(s, facility) {
		return nil, ""
	}
	switch s.Mode {
	case "current":
		c, err := loadConnectionRaw(connID)
		if err != nil {
			logLine("sudo: connection #%d: %v", connID, err)
			return nil, ""
		}
		return s, c.Password
	case "specific":
		return s, decryptValue(s.PasswordEnc)
	}
	return s, ""
}

// sudoForBackground is sudoForRequest for flows with no signed-in user (the
// monitoring poller): the connection's owner must have sudo access. The
// connection is loaded here because a "current" password comes from it.
func sudoForBackground(connID int, facility string) (*connectionSudo, string) {
	var ownerID int
	if err := db.QueryRow(`SELECT COALESCE(user_id, 0) FROM connections WHERE id=?`, connID).Scan(&ownerID); err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
		return nil, ""
	}
	if !userMaySudo(ownerID) {
		return nil, ""
	}
	s, err := loadSudoConfig(connID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logLine("sudo: connection #%d: %v", connID, err)
		}
		return nil, ""
	}
	if !s.Enabled || !sudoFacilityAllowed(s, facility) {
		return nil, ""
	}
	switch s.Mode {
	case "current":
		c, err := loadConnectionRaw(connID)
		if err != nil {
			logLine("sudo: connection #%d: %v", connID, err)
			return nil, ""
		}
		return s, c.Password
	case "specific":
		return s, decryptValue(s.PasswordEnc)
	}
	return s, ""
}

// sudoFacilityAllowed reports whether a configuration lists the facility.
func sudoFacilityAllowed(s *connectionSudo, facility string) bool {
	return strings.Contains(","+s.Facilities+",", ","+facility+",")
}

// sudoPassword resolves the password a configuration supplies: the connection's
// login password (already decrypted by the loaders), the stored specific
// password, or nothing for passwordless sudo.
func sudoPassword(s *connectionSudo, c Connection) string {
	switch s.Mode {
	case "current":
		return c.Password
	case "specific":
		return decryptValue(s.PasswordEnc)
	}
	return ""
}

// sudoHasPassword reports whether a configuration stores a specific password
// (for the UI; the password itself never leaves the server).
func sudoHasPassword(s *connectionSudo) bool {
	return s.Mode == "specific" && s.PasswordEnc != ""
}

// sudoWrapScript wraps a script so it runs as root with the connection's stored
// sudo password, and so the password can reach sudo and nothing else. The
// caller sends the password as the first line of standard input (sudoStdin);
// the wrapper reads that line first, then:
//
//   - if sudo needs no password here (NOPASSWD, or a cached ticket: sudo -n -v
//     succeeds), the script runs under sudo -n and the password is dropped;
//   - otherwise the password line goes to sudo -S alone, followed by the rest of
//     the input, so sudo consumes exactly that line and the script never sees it.
//
// So a script cannot print or read the password, and a password is never typed
// into a program that did not ask for it. The remote runs the result with
// sh -c, so the wrapper is POSIX shell. With no password the script is returned
// unchanged — a script that has its own passwordless-sudo prelude applies it,
// and one that does not simply runs without sudo, as before.
func sudoWrapScript(script, pw string) (string, string) {
	if pw == "" {
		return script, ""
	}
	q := shellQuote(script)
	inner := "IFS= read -r sudo_pw; if sudo -n -v 2>/dev/null; then sudo -n sh -c " + q +
		"; else (printf '%s\\n' \"$sudo_pw\"; cat) | sudo -S -p '' sh -c " + q + "; fi"
	return "sh -c " + shellQuote(inner), pw + "\n"
}

// sudoStdin puts the sudo password line in front of the command's own input;
// sudoWrapScript's wrapper reads that line first.
func sudoStdin(pw, input string) string {
	if pw == "" {
		return input
	}
	return pw + "\n" + input
}

// aiUsesSudo reports whether a shell line invokes sudo in a command position
// (an argument that merely reads "sudo" does not count). It is conservative: a
// line the parser cannot read counts as "no sudo".
func aiUsesSudo(cmd string) bool {
	p := shParse(cmd)
	if p.Err != "" {
		return false
	}
	for _, seg := range p.Segs {
		i := 0
		for i < len(seg.Words) && isEnvAssign(seg.Words[i]) {
			i++
		}
		if i >= len(seg.Words) {
			continue
		}
		if name, ok := cmdName(seg.Words[i]); ok && name == "sudo" {
			return true
		}
	}
	return false
}

// isEnvAssign reports whether a word is a VAR=VAL assignment, which a shell
// skips before the command it belongs to.
func isEnvAssign(w string) bool {
	i := strings.IndexByte(w, '=')
	return i > 0 && !strings.ContainsRune(w[:i], '/') && !strings.ContainsRune(w[:i], ' ')
}

// connectionSudoHandler serves GET and POST /api/connections/{id}/sudo. GET
// returns the configuration without the password; POST saves it. Both require
// the signed-in user's sudo access — even when a configuration already exists,
// so a direct request cannot obtain sudo details for a connection the user may
// not use. Saving a specific password, changing any of it, needs step-up
// authentication, and JIT-protected connections need their grant.
func connectionSudoHandler(w http.ResponseWriter, r *http.Request, userID int, cur Connection) {
	if !userMaySudo(userID) {
		jsonError(w, "Your account does not have sudo access; ask an administrator to grant it", 403)
		return
	}
	u, err := loadUser("id=?", userID)
	if err != nil {
		databaseDown(w, "read the signed-in account", err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s, err := loadSudoConfig(cur.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				jsonOK(w, map[string]interface{}{
					"enabled": false, "mode": "", "facilities": []string{}, "os_hint": "", "has_password": false,
				})
				return
			}
			databaseDown(w, "read the sudo settings", err)
			return
		}
		jsonOK(w, map[string]interface{}{
			"enabled":      s.Enabled,
			"mode":         s.Mode,
			"facilities":   splitCSV(s.Facilities),
			"os_hint":      s.OSHint,
			"has_password": sudoHasPassword(s),
		})
	case http.MethodPost:
		if _, ok := jitRequire(w, r, userID, cur.ID, "sudo"); !ok {
			return
		}
		if !requireStepUp(w, r, "connection_sudo") {
			return
		}
		var in struct {
			Enabled    bool     `json:"enabled"`
			Mode       string   `json:"mode"`
			Password   string   `json:"password"`
			Facilities []string `json:"facilities"`
			OSHint     string   `json:"os_hint"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		if !validSudoMode(strings.TrimSpace(in.Mode)) {
			jsonError(w, "Sudo password mode must be current, specific or none", 400)
			return
		}
		if !validSudoOSHint(strings.TrimSpace(in.OSHint)) {
			jsonError(w, "Unknown operating system family", 400)
			return
		}
		facilities := normalizeSudoFacilities(strings.Join(in.Facilities, ","))
		s := &connectionSudo{ConnID: cur.ID, Mode: strings.TrimSpace(in.Mode), Facilities: facilities, OSHint: strings.TrimSpace(in.OSHint)}
		if !in.Enabled {
			s.Facilities = ""
		} else {
			if facilities == "" {
				jsonError(w, "Choose at least one facility that may use sudo", 400)
				return
			}
			if !validSudoMode(s.Mode) || s.Mode == "" {
				jsonError(w, "An enabled sudo setting needs a password mode", 400)
				return
			}
			switch s.Mode {
			case "current":
				if cur.Password == "" {
					jsonError(w, "This connection has no login password; use a specific sudo password", 400)
					return
				}
			case "specific":
				pw := strings.TrimSpace(in.Password)
				if pw == "" {
					// Empty keeps the stored one, like every other secret here.
					if old, err := loadSudoConfig(cur.ID); err == nil && old.Mode == "specific" && old.PasswordEnc != "" {
						s.PasswordEnc = old.PasswordEnc
					} else {
						jsonError(w, "A specific sudo password is required", 400)
						return
					}
				} else {
					if len(pw) > 512 {
						jsonError(w, "The sudo password is too long", 400)
						return
					}
					s.PasswordEnc = encryptValue(pw)
					if s.PasswordEnc == "" {
						jsonError(w, "The password could not be stored", 500)
						return
					}
				}
			}
		}
		s.Enabled = in.Enabled
		if !in.Enabled {
			s.Mode = ""
			s.PasswordEnc = ""
		}
		if err := saveSudoConfig(db, s); err != nil {
			databaseDown(w, "save the sudo settings", err)
			return
		}
		auditLogRef(r, userID, u.Username, "connection.sudo_updated", cur.Name, map[string]interface{}{
			"id": cur.ID, "enabled": s.Enabled, "mode": s.Mode, "facilities": s.Facilities, "os_hint": s.OSHint,
		}, auditRef{ConnID: cur.ID})
		jsonOK(w, map[string]interface{}{
			"enabled": s.Enabled, "mode": s.Mode, "facilities": splitCSV(s.Facilities),
			"os_hint": s.OSHint, "has_password": sudoHasPassword(s),
		})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// splitCSV splits a canonical comma list into a slice (no trailing empties).
func splitCSV(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}
