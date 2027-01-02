// sudo.go — per-connection sudo access (v14.65.0): the settings and their storage.
//
// A connection can store sudo settings in its own table (connection_sudo):
// whether sudo is enabled, where the password comes from (the login password, a
// specific stored one, none, or typed at the time of use), which WRM facilities
// may use it, and which OS family the host belongs to. The specific password is
// encrypted at rest like every other secret and is never sent to the browser.
//
// A stored password is only given out by sudoFor (sudo_grant.go).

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
// password, a specific stored password, passwordless sudo, or a password the
// person types each time (nothing is stored; the file manager only).
var sudoModes = []string{"", "current", "specific", "none", "prompt"}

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
	Mode        string // "" off, "current", "specific", "none", "prompt"
	PasswordEnc string // encrypted (specific mode only); never sent to the browser
	Facilities  string // canonical CSV subset of sudoFacilities
	OSHint      string // "" linux darwin freebsd windows
	UpdatedAt   string
	Target      string // where the stored password may go (sudoTarget)
	Blocked     string // when sudo refused the password; empty = usable
}

// sudoStoresPassword reports whether a mode gives WRM a password to use.
func sudoStoresPassword(mode string) bool { return mode == "current" || mode == "specific" }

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
	err := db.QueryRow(`SELECT conn_id, enabled, mode, password, facilities, os_hint, updated_at, target, blocked
		FROM connection_sudo WHERE conn_id=?`, connID).
		Scan(&s.ConnID, &enabled, &s.Mode, &s.PasswordEnc, &s.Facilities, &s.OSHint, &s.UpdatedAt, &s.Target, &s.Blocked)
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

// storeSudoConfig saves a connection's sudo settings with the stored password
// bound to where the connection leads now.
func storeSudoConfig(s *connectionSudo) error {
	s.Target = ""
	if sudoStoresPassword(s.Mode) {
		c, err := loadConnectionRaw(s.ConnID)
		if err != nil {
			return err
		}
		if s.Target, err = sudoTarget(c); err != nil {
			return err
		}
	}
	return saveSudoConfig(db, s)
}

// saveSudoConfig writes a connection's sudo settings (insert or replace). A save
// ends a block. It reads nothing, so it can run inside a transaction; there the
// caller binds the password after the commit (sudoBind). An unbound password is
// never used.
func saveSudoConfig(exec sqlExecutor, s *connectionSudo) error {
	s.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.Blocked = ""
	_, err := exec.Exec(`INSERT INTO connection_sudo (conn_id, enabled, mode, password, facilities, os_hint, updated_at, target, blocked)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(conn_id) DO UPDATE SET enabled=excluded.enabled, mode=excluded.mode,
		password=excluded.password, facilities=excluded.facilities, os_hint=excluded.os_hint,
		updated_at=excluded.updated_at, target=excluded.target, blocked=excluded.blocked`,
		s.ConnID, boolToInt(s.Enabled), s.Mode, s.PasswordEnc, s.Facilities, s.OSHint, s.UpdatedAt, s.Target, s.Blocked)
	return err
}

// deleteSudoConfig removes a connection's sudo settings (connection delete).
func deleteSudoConfig(connID int) {
	db.Exec(`DELETE FROM connection_sudo WHERE conn_id=?`, connID)
}

// sudoSwitchedOn is the administrators' switch for the whole feature.
func sudoSwitchedOn() bool { return settingBool("sudo_enabled") }

// userMaySudo reports whether an account may use stored sudo credentials: the
// feature is on and the account is an administrator or has the permission.
func userMaySudo(userID int) bool {
	if userID <= 0 || !sudoSwitchedOn() {
		return false
	}
	u, err := loadUser("id=?", userID)
	if err != nil {
		return false
	}
	return !u.Disabled && (u.IsAdmin || u.SudoAccess)
}

// sudoFacilityAllowed reports whether a configuration lists the facility.
func sudoFacilityAllowed(s *connectionSudo, facility string) bool {
	return strings.Contains(","+s.Facilities+",", ","+facility+",")
}

// sudoHasPassword reports whether a configuration stores a specific password
// (for the UI; the password itself never leaves the server).
func sudoHasPassword(s *connectionSudo) bool {
	return s.Mode == "specific" && s.PasswordEnc != ""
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
		sudoRecheckConnection(r, userID, cur.ID)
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
			"blocked":      s.Blocked != "",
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
			jsonError(w, "Sudo password mode must be current, specific, none or prompt", 400)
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
			if facilities == "" && s.Mode != "prompt" {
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
		if err := storeSudoConfig(s); err != nil {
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
