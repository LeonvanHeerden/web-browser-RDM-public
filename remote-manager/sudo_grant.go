// sudo_grant.go — the one place that gives out a connection's stored sudo password
// (v14.65.0).
//
// Every use goes through sudoFor, which answers "no" unless all of this holds now,
// not only when the settings were saved:
//
//   - the feature is on, and the person who acts has sudo access;
//   - that person owns the connection: a share never uses or redirects the password;
//   - the connection still leads where it led when the password was stored;
//   - sudo has not refused this password since the settings were saved;
//   - just-in-time access, where a rule covers the connection, is granted.
//
// Before a password is used for work, sudo checks it on its own (check), and one
// wrong password stops further tries. A command that runs as root, or one the
// assistant wrote, never has it on its input. Each use is audited.

package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// sudoFiles is the file manager: it may use the stored password whenever sudo is
// enabled on the connection, without a facility of its own.
const sudoFiles = "files"

// sudoGrant is permission to use one connection's sudo settings for one piece of work.
type sudoGrant struct {
	connID, actorID    int
	connName, facility string
	pw                 string // empty: the server's sudo needs no password
	req                *http.Request
}

// sudoFor returns the grant for actorID to use sudo on connection connID for a
// facility, or nil. r is the request of a person who waits for the answer, nil
// for background work (the monitoring poller acts as the owner).
func sudoFor(r *http.Request, actorID, connID int, facility string) *sudoGrant {
	if actorID <= 0 || connID <= 0 || !userMaySudo(actorID) {
		return nil
	}
	s, err := loadSudoConfig(connID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logLine("sudo: connection #%d: %v", connID, err)
		}
		return nil
	}
	if !s.Enabled || s.Mode == "" || s.Mode == "prompt" || s.OSHint == "windows" || s.Blocked != "" {
		return nil
	}
	if facility != sudoFiles && !sudoFacilityAllowed(s, facility) {
		return nil
	}
	c, err := loadConnectionRaw(connID)
	if err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
		return nil
	}
	if c.UserID != actorID || !isSSHProtocol(c) {
		return nil
	}
	g := &sudoGrant{connID: connID, actorID: actorID, connName: c.Name, facility: facility, req: r}
	if sudoStoresPassword(s.Mode) {
		if !sudoStillBound(r, actorID, s, c) {
			return nil
		}
		if s.Mode == "current" {
			g.pw = c.Password
		} else {
			g.pw = decryptValue(s.PasswordEnc)
		}
		if g.pw == "" || strings.ContainsAny(g.pw, "\r\n") {
			return nil
		}
	}
	if r != nil {
		_, err = jitCheckReq(r, actorID, connID, "sudo")
	} else {
		_, err = jitAllows(actorID, connID, "sudo")
	}
	if err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
		return nil
	}
	return g
}

// ─── WHERE THE PASSWORD MAY GO ───────────────────────────

// sudoTarget is a fingerprint of everything that decides which server and which
// account receive the sudo password: address, login and route.
func sudoTarget(c Connection) (string, error) {
	var parts []string
	login := func(c Connection) {
		parts = append(parts, connAddress(c), c.Username, c.AuthMethod, strconv.Itoa(derefInt(c.CredentialID)))
		if c.AuthMethod == "CREDENTIAL" && c.CredentialID != nil {
			if cr, err := loadCredential(*c.CredentialID); err == nil {
				parts = append(parts, cr.Username)
			}
		}
	}
	proxy := func(c Connection) error {
		if derefInt(c.ProxyID) <= 0 {
			return nil
		}
		p, err := loadProxy(*c.ProxyID)
		if err != nil {
			return err
		}
		parts = append(parts, "proxy", p.Kind, strings.ToLower(p.Host), strconv.Itoa(p.Port), p.Username, strconv.Itoa(derefInt(p.TunnelID)))
		return nil
	}
	login(c)
	if err := proxy(c); err != nil {
		return "", err
	}
	seen := map[int]bool{c.ID: true}
	for hop := derefInt(c.JumpID); hop > 0 && !seen[hop]; {
		seen[hop] = true
		j, err := loadConnectionRaw(hop)
		if err != nil {
			return "", err
		}
		parts = append(parts, "jump", strconv.Itoa(hop))
		login(j)
		if err := proxy(j); err != nil {
			return "", err
		}
		hop = derefInt(j.JumpID)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:]), nil
}

// sudoStillBound reports whether a stored password may still go where c leads.
// When the destination changed, the sudo settings are removed.
func sudoStillBound(r *http.Request, actorID int, s *connectionSudo, c Connection) bool {
	target, err := sudoTarget(c)
	if err != nil {
		logLine("sudo: connection #%d: %v", c.ID, err)
		return false // not known: use nothing, remove nothing
	}
	if target == s.Target {
		return true
	}
	deleteSudoConfig(c.ID)
	auditLogRef(r, actorID, usernameOf(actorID), "connection.sudo_dropped", c.Name,
		map[string]interface{}{"id": c.ID, "reason": "the host, port, login or route changed"}, auditRef{ConnID: c.ID})
	return false
}

// sudoRecheckConnection removes the stored password of one connection whose
// destination changed.
func sudoRecheckConnection(r *http.Request, actorID, connID int) {
	s, err := loadSudoConfig(connID)
	if err != nil || !s.Enabled || !sudoStoresPassword(s.Mode) {
		return
	}
	if c, err := loadConnectionRaw(connID); err == nil {
		sudoStillBound(r, actorID, s, c)
	}
}

// sudoRecheck does that for every connection of an owner, after a change that can
// move more than one of them (a jump host, a proxy, a folder).
func sudoRecheck(r *http.Request, actorID, ownerID int) {
	var ids []int
	err := eachRow(`SELECT s.conn_id FROM connection_sudo s JOIN connections c ON c.id=s.conn_id WHERE c.user_id=? AND s.enabled=1`,
		func(sc rowScanner) error {
			var id int
			err := sc.Scan(&id)
			ids = append(ids, id)
			return err
		}, ownerID)
	if err != nil {
		logLine("sudo: account #%d: %v", ownerID, err)
		return
	}
	for _, id := range ids {
		sudoRecheckConnection(r, actorID, id)
	}
}

// sudoBind binds a password that was stored inside a transaction (an import).
func sudoBind(connID int) {
	c, err := loadConnectionRaw(connID)
	if err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
		return
	}
	target, err := sudoTarget(c)
	if err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
		return
	}
	if _, err := db.Exec(`UPDATE connection_sudo SET target=? WHERE conn_id=? AND target=''`, target, connID); err != nil {
		logLine("sudo: connection #%d: %v", connID, err)
	}
}

// sudoUnblock allows the next try, after the login password changed.
func sudoUnblock(connID int) {
	db.Exec(`UPDATE connection_sudo SET blocked='' WHERE conn_id=?`, connID)
}

// ─── THE CHECK BEFORE A USE ──────────────────────────────

// sudoCheckScript asks sudo whether the password (its one line of input) is
// accepted, without running anything. When sudo needs no password, it is not sent.
const sudoCheckScript = `IFS= read -r sudo_pw; sudo -n -v 2>/dev/null || printf '%s\n' "$sudo_pw" | sudo -S -p '' -v`

const sudoCheckTimeout = 30 * time.Second

var sudoCheckLocks sync.Map // connection id → *sync.Mutex

// check is called before a grant is used. It verifies the password on its own,
// blocks the settings when sudo refuses it (so that a wrong password does not
// lock the account), and records the use.
func (g *sudoGrant) check(cl *ssh.Client) bool {
	if g == nil {
		return false
	}
	if g.pw != "" {
		v, _ := sudoCheckLocks.LoadOrStore(g.connID, &sync.Mutex{})
		mu := v.(*sync.Mutex)
		mu.Lock() // one try at a time: parallel work must not add up failed attempts
		defer mu.Unlock()
		if s, err := loadSudoConfig(g.connID); err != nil || s.Blocked != "" {
			return false
		}
		if err := sudoVerify(cl, g.pw); err != nil {
			var exit *ssh.ExitError
			if errors.As(err, &exit) && exit.ExitStatus() != 127 { // 127: there is no sudo
				db.Exec(`UPDATE connection_sudo SET blocked=? WHERE conn_id=?`, nowRFC(), g.connID)
				g.audit("connection.sudo_blocked")
			}
			logLine("sudo: connection #%d: sudo did not accept the password or could not run: %v", g.connID, err)
			return false
		}
	}
	g.audit("connection.sudo_used")
	return true
}

func sudoVerify(cl *ssh.Client, pw string) error {
	sess, err := cl.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	sess.Stdin = strings.NewReader(pw + "\n")
	done := make(chan error, 1)
	go func() { done <- sess.Run("sh -c " + shellQuote(sudoCheckScript)) }()
	select {
	case err = <-done:
		return err
	case <-time.After(sudoCheckTimeout):
		return errors.New("the server did not answer in time")
	}
}

func (g *sudoGrant) audit(action string) {
	auditLogRef(g.req, g.actorID, usernameOf(g.actorID), action, g.connName,
		map[string]interface{}{"id": g.connID, "facility": g.facility}, auditRef{ConnID: g.connID})
}

// ─── SCRIPTS ─────────────────────────────────────────────

// sudoSignIn reads the password line, lets sudo remember the sign-in for this
// shell, and forgets the password before anything else runs. It stops with a
// message when sudo cannot be used without the password afterwards.
const sudoSignIn = `IFS= read -r sudo_pw
sudo -n -v 2>/dev/null || printf '%s\n' "$sudo_pw" | sudo -S -p '' -v || exit 1
unset sudo_pw
sudo -n -v 2>/dev/null || { echo 'WRM: sudo does not remember the sign-in here (timestamp_timeout=0?), so nothing was run' >&2; exit 1; }
`

// sudoEnd removes the remembered sign-in and keeps the exit status. The lines
// after the work also keep the shell from replacing itself with its last command,
// which would lose the sign-in.
const sudoEnd = `
sudo_rc=$?
sudo -k 2>/dev/null
exit $sudo_rc
`

// rootScript runs one of WRM's own scripts as root. It returns the script and the
// line to put in front of the script's input. Without a password the script is
// unchanged: WRM's scripts use sudo -n themselves.
func (g *sudoGrant) rootScript(script string) (string, string) {
	if g.pw == "" {
		return script, ""
	}
	return sudoSignIn + "sudo -n sh -c " + shellQuote(script) + sudoEnd, g.pw + "\n"
}

// signedInScript runs a command as the login user, with sudo already signed in:
// only what the command itself puts behind sudo runs as root.
func (g *sudoGrant) signedInScript(command string) (string, string) {
	if g.pw == "" {
		return command, ""
	}
	return sudoSignIn + command + sudoEnd, g.pw + "\n"
}

// ─── HELPERS FOR READ-ONLY SCRIPTS ───────────────────────

// sudoHelperFuncs let WRM's reading scripts use root for one step only, when the
// login user cannot do it. wrm_root is only for commands that take their input
// from arguments, never from standard input. The reading script keeps the
// password in a variable it does not export: sudo forgets a sign-in across the
// subshells these scripts are made of, so each step has to give it again.
const sudoHelperFuncs = `wrm_file() { [ -f "$1" ] || { [ ! -e "$1" ] && wrm_root test -f "$1"; }; }
wrm_link() { [ -h "$1" ] || { [ ! -e "$1" ] && wrm_root test -h "$1"; }; }
wrm_dir() { [ -d "$1" ] || { [ ! -e "$1" ] && wrm_root test -d "$1"; }; }
wrm_as() { wrm_p=$1; shift; if [ -r "$wrm_p" ] || [ -z "$wrm_sudo" ]; then "$@"; else wrm_root "$@"; fi; }
wrm_find() { if [ -n "$wrm_sudo" ]; then wrm_root find "$@"; else find "$@"; fi; }
wrm_journal() { if [ -z "$wrm_sudo" ] || [ "$(id -u)" = 0 ] || id -nG | tr ' ' '\n' | grep -qxE 'adm|systemd-journal|wheel'; then journalctl "$@"; else wrm_root journalctl "$@"; fi; }
`

// sudoNoHelpers makes every helper run as the login user.
const sudoNoHelpers = "wrm_sudo=\nwrm_root() { return 1; }\n" + sudoHelperFuncs

// sudoHelpers returns the shell functions to put in front of a reading script,
// and the line to put in front of its input. g may be nil.
func sudoHelpers(cl *ssh.Client, g *sudoGrant) (string, string) {
	if !g.check(cl) {
		return sudoNoHelpers, ""
	}
	if g.pw == "" {
		return "wrm_sudo=1\nwrm_root() { sudo -n -- \"$@\" </dev/null 2>/dev/null; }\n" + sudoHelperFuncs, ""
	}
	return `IFS= read -r wrm_pw
wrm_sudo=1
if sudo -n true 2>/dev/null; then wrm_root() { sudo -n -- "$@" </dev/null 2>/dev/null; }
else wrm_root() { printf '%s\n' "$wrm_pw" | sudo -S -p '' -- "$@" 2>/dev/null; }; fi
` + sudoHelperFuncs, g.pw + "\n"
}
