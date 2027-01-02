package main

// Lockdown and Stop user (v12.6.26).
//
// Lockdown is the emergency brake for the whole installation: while it is on, only break-glass
// administrators can sign in or keep a session, the AI kill switch is in force (AI sessions
// and AI connections end and cannot start), shares and guest links are paused, and the
// terminals, tunnels and rooms of everyone else end. It is turned on and off
//
//   - in Admin → Security (step-up, with a reason; off only by a break-glass administrator,
//     the only accounts that can still sign in),
//   - with "wrm -lockdown on|off [-lockdown-reason …]" on the WRM host, also while WRM runs
//     (the running server reads the state from the database every few seconds), and
//   - with the environment variable WRM_LOCKDOWN=1, which forces it on until it is removed.
//
// Stop user ends everything one account has open and disables it, in one step, and says what
// was ended.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const lockdownEnv = "WRM_LOCKDOWN"

type lockdownState struct {
	On     bool   `json:"on"`
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
	At     string `json:"at,omitempty"`
	Source string `json:"source,omitempty"` // ui | cli | env
}

var lockdownCache = struct {
	sync.RWMutex
	st     lockdownState
	loaded bool
}{}

func lockdownFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(lockdownEnv))) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

func readLockdownState() (lockdownState, error) {
	var st lockdownState
	raw, err := readInternalSetting(context.Background(), db, "lockdown")
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &st)
	}
	return st, err
}

func setLockdownCache(st lockdownState) {
	lockdownCache.Lock()
	lockdownCache.st, lockdownCache.loaded = st, true
	lockdownCache.Unlock()
}

// lockdownForced names the environment variable that forces the lockdown, "" when none does. Set for
// one node, it counts for all of them: people sign in anywhere.
func lockdownForced() string {
	if lockdownFromEnv() {
		return lockdownEnv
	}
	if c := cluster; c != nil {
		for _, n := range c.others() {
			if strings.Contains(n.Info, nodeInLockdown) {
				return lockdownEnv + " of node " + n.Name
			}
		}
	}
	return ""
}

const nodeInLockdown = `"lockdown":true` // in clusterNode.Info

// effectiveLockdown returns the effective state: the environment variable wins. The state that
// was read last counts while the database is away; an error means that it was never read.
func effectiveLockdown() (lockdownState, error) {
	if where := lockdownForced(); where != "" {
		return lockdownState{On: true, Reason: "set by the environment variable " + where, Source: "env"}, nil
	}
	lockdownCache.RLock()
	st, loaded := lockdownCache.st, lockdownCache.loaded
	lockdownCache.RUnlock()
	if loaded {
		return st, nil
	}
	st, err := readLockdownState()
	if err != nil {
		return st, err
	}
	setLockdownCache(st)
	return st, nil
}

// lockdown is effectiveLockdown for callers that only refuse: a state that could not be read
// counts as a lockdown, but nobody is signed out for it.
func lockdown() lockdownState {
	st, err := effectiveLockdown()
	if err != nil {
		return lockdownState{On: true, Reason: "WRM cannot read from its database whether it is in lockdown"}
	}
	return st
}

func lockdownActive() bool { return lockdown().On }

// lockdownRefuses: during a lockdown only break-glass administrators may use WRM.
func lockdownRefuses(userID int) bool {
	return lockdownActive() && !userIsBreakGlass(userID)
}

const isBreakGlassSQL = `break_glass=1 AND is_admin=1 AND disabled=0`

func userIsBreakGlass(userID int) bool {
	if userID <= 0 {
		return false
	}
	var n int
	return db.QueryRow(`SELECT 1 FROM users WHERE id=? AND `+isBreakGlassSQL, userID).Scan(&n) == nil
}

const lockdownMessage = "WRM is in lockdown: only break-glass administrators can sign in. Ask your security team."

func breakGlassAdminCount() (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE ` + isBreakGlassSQL).Scan(&n)
	return n, err
}

// setLockdown stores the new state; enforcement follows from lockdownApply.
func setLockdown(on bool, reason, by, source string) (lockdownState, error) {
	st := lockdownState{On: on, Reason: truncateStr(strings.TrimSpace(reason), 300), By: by, At: nowRFC(), Source: source}
	b, _ := json.Marshal(st)
	if err := setInternal("lockdown", string(b)); err != nil {
		return st, err
	}
	return st, nil
}

// lockdownApply makes a state that just turned on take effect: everyone but the break-glass
// administrators loses their sessions, terminals, rooms and tunnels; all AI sessions and AI
// connections end. It returns what was ended. With an error the sign-in sessions are still
// stored, and WRM refuses them only while the lockdown lasts.
func lockdownApply(r *http.Request, byID int, reason string) (map[string]int, error) {
	return lockdownSignOut(everyNode(nodeOrder{Do: orderLockdown, By: byID, Reason: reason}))
}

// lockdownSignOut ends the sign-in sessions after everything that runs was ended.
func lockdownSignOut(out map[string]int) (map[string]int, error) {
	n, err := endSignIns(signInEnded, `DELETE FROM auth_sessions WHERE user_id NOT IN (SELECT id FROM users WHERE `+isBreakGlassSQL+`) RETURNING id`)
	out["sessions_ended"] = int(n)
	// Sign-ins that wait for their second step must not go on after the lockdown either.
	_, epochErr := db.Exec(`UPDATE users SET access_epoch=access_epoch+1 WHERE id NOT IN (SELECT id FROM users WHERE ` + isBreakGlassSQL + `)`)
	return out, errors.Join(err, epochErr)
}

func lockdownHere(byID int, reason string) map[string]int {
	out := map[string]int{}
	msg := "WRM is in lockdown"
	if reason != "" {
		msg += ": " + reason
	}
	out["medium_jobs_stopped"] = mdCancelUserJobsHere(0, msg)
	ai := aiKillAllHere(byID, "lockdown")
	exempt, exemptErr := deletedIDs(db, `SELECT id FROM users WHERE `+isBreakGlassSQL)
	for k, n := range endHere(byID, func(l liveAccess) string {
		if exemptErr == nil && exempt[l.UserID] || exemptErr != nil && l.breakGlass {
			return ""
		}
		return msg
	}) {
		out[k] = n
	}
	out["ai_sessions_ended"] += ai
	out["ai_connections_ended"] = mcpShutdownHere(byID, "lockdown", nil)
	return out
}

// lockdownWatch notices a lockdown set by "wrm -lockdown" (or by another instance on the same
// database) and applies it.
type lockdownWatch struct {
	applied bool // the lockdown that is on was applied
	started bool
}

func lockdownWatchLoop() {
	var watch lockdownWatch
	watch.tick()
	for range time.Tick(5 * time.Second) {
		watch.tick()
	}
}

func (l *lockdownWatch) tick() {
	if st, err := readLockdownState(); err != nil {
		logLine("read the lockdown state: %v (it stays as it was)", err)
	} else {
		setLockdownCache(st)
	}
	st, err := effectiveLockdown()
	if err != nil {
		return // never read yet: requests are refused, and nothing is ended for good
	}
	atStart := !l.started
	l.started = true
	if !st.On || l.applied {
		l.applied = st.On
		return
	}
	res, err := lockdownSignOut(lockdownHere(0, st.Reason)) // every node watches for itself
	if err != nil {
		logLine("apply the lockdown: %v (again in a moment)", err)
		return
	}
	l.applied = true
	d := map[string]interface{}{"source": st.Source, "ended": res}
	if atStart {
		d["at_start"] = true
	}
	if clusterOn() {
		d["node"] = clusterNodeName()
	}
	auditLogAs(nil, 0, nonEmpty(st.By, "system"), "security.lockdown_enforced", "", d)
}

func lockdownJSON() map[string]interface{} {
	st := lockdown()
	exempt, _ := breakGlassAdminCount()
	return map[string]interface{}{"on": st.On, "reason": st.Reason, "by": st.By, "at": st.At, "source": st.Source,
		"env": lockdownForced() != "", "break_glass_admins": exempt}
}

// GET/POST /api/admin/lockdown {on, reason}
func apiAdminLockdownHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		jsonOK(w, lockdownJSON())
	case http.MethodPost:
		var in struct {
			On     bool   `json:"on"`
			Reason string `json:"reason"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in) != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		if where := lockdownForced(); where != "" {
			jsonError(w, "Lockdown is forced by the environment variable "+where+"; remove it and restart WRM to end it", 409)
			return
		}
		if !requireStepUpAlways(w, r, "security.lockdown") {
			return
		}
		u, err := loadUser("id=?", adminID)
		if err != nil {
			databaseDown(w, "read the signed-in account", err)
			return
		}
		if in.On {
			if strings.TrimSpace(in.Reason) == "" {
				jsonError(w, "Write why WRM goes into lockdown; everyone sees it", 400)
				return
			}
			if n, err := breakGlassAdminCount(); err != nil {
				databaseDown(w, "count the break-glass administrators", err)
				return
			} else if n == 0 {
				jsonError(w, "There is no break-glass administrator: nobody could sign in during the lockdown. Mark an administrator as break-glass first (Admin panel → Users).", 409)
				return
			}
			st, err := setLockdown(true, in.Reason, u.Username, "ui")
			if err != nil {
				// Not on, but whoever pressed this wants everything to stop now.
				lockdownApply(r, adminID, strings.TrimSpace(in.Reason))
				notStored(w, "turn the lockdown on", "WRM is not in lockdown: what was open was ended, but people can sign in again.", err)
				return
			}
			setLockdownCache(st)
			res, err := lockdownApply(r, adminID, st.Reason)
			if err != nil {
				logLine("end the sign-in sessions for the lockdown: %v", err) // refused all the same
			}
			auditLog(r, adminID, "security.lockdown_on", "", map[string]interface{}{"reason": st.Reason, "ended": res})
			out := lockdownJSON()
			out["ended"] = res
			out["you_signed_out"] = !u.BreakGlass
			jsonOK(w, out)
			return
		}
		if !u.BreakGlass {
			jsonError(w, "Only a break-glass administrator can end the lockdown (or wrm -lockdown off on the WRM host)", 403)
			return
		}
		st, err := setLockdown(false, in.Reason, u.Username, "ui")
		if err != nil {
			unchanged(w, "end the lockdown", err)
			return
		}
		setLockdownCache(st)
		auditLog(r, adminID, "security.lockdown_off", "", map[string]interface{}{"reason": st.Reason})
		jsonOK(w, lockdownJSON())
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// lockdownAuditKey loads the key that signs the audit entry of the command. The lockdown must
// also work while the key store is out of reach; the entry then has no signature.
func lockdownAuditKey() {
	if len(encryptionKey) > 0 {
		return
	}
	check, err := storedKeyCheck(context.Background(), db)
	if err == nil {
		var k *dataKey
		if k, err = loadDataKey(check, keyLoadOptions{readOnly: true, attempts: 1}); err == nil && k != nil {
			encryptionKey = k.Key
			return
		}
	}
	log.Printf("WARNING: the encryption key could not be read (%v); the audit entry of this command is not signed", err)
}

// lockdownCLI implements "wrm -lockdown on|off".
func lockdownCLI(mode, reason string) error {
	var on bool
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "on", "1", "true":
		on = true
	case "off", "0", "false":
	case "status":
		if lockdownFromEnv() {
			fmt.Printf("Lockdown: on (forced by %s)\n", lockdownEnv)
			return nil
		}
		st, err := readLockdownState()
		if err != nil {
			return fmt.Errorf("the lockdown state could not be read: %w", err)
		}
		if st.On {
			fmt.Printf("Lockdown: on since %s by %s: %s\n", st.At, nonEmpty(st.By, "?"), st.Reason)
		} else {
			fmt.Println("Lockdown: off")
		}
		return nil
	default:
		return errors.New("use -lockdown on, off or status")
	}
	if on && strings.TrimSpace(reason) == "" {
		reason = "turned on from the command line"
	}
	if n, err := breakGlassAdminCount(); on && err == nil && n == 0 {
		log.Printf("WARNING: there is no break-glass administrator; nobody can sign in until the lockdown ends (wrm -lockdown off)")
	}
	if _, err := setLockdown(on, reason, "cli", "cli"); err != nil {
		return err
	}
	action := map[bool]string{true: "security.lockdown_on", false: "security.lockdown_off"}[on]
	lockdownAuditKey()
	auditLogAs(nil, 0, "cli", action, "", map[string]interface{}{"reason": reason, "cli": true})
	if on {
		fmt.Println("Lockdown is on. A running WRM applies it within a few seconds: only break-glass administrators can sign in, AI is stopped, shares are paused.")
	} else {
		fmt.Println("Lockdown is off.")
		if lockdownFromEnv() {
			fmt.Printf("Note: %s is set, so WRM started with it stays in lockdown.\n", lockdownEnv)
		}
	}
	return nil
}

// POST /api/admin/users/{id}/stop {reason}: end everything the account has open and disable it.
func stopUser(w http.ResponseWriter, r *http.Request, adminID int, target *userRow) {
	var in struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in)
	}
	if target.ID == adminID {
		jsonError(w, "You cannot stop your own account", 400)
		return
	}
	if target.IsAdmin && !target.Disabled {
		others, err := activeAdminCount(db, target.ID)
		if err != nil {
			databaseDown(w, "count the administrators", err)
			return
		}
		if others == 0 {
			jsonError(w, "The last active administrator who can sign in cannot be stopped", 400)
			return
		}
	}
	if !requireStepUp(w, r, "admin.user_stop") {
		return
	}
	reason := truncateStr(strings.TrimSpace(in.Reason), 300)
	why := "the account was stopped by an administrator"
	if reason != "" {
		why += ": " + reason
	}
	ended, err := endUserAccess(r, target.ID, adminID, why, func(tx *allOrNothing) {
		tx.Exec(`UPDATE users SET disabled=1 WHERE id=?`, target.ID)
		dropActivation(tx, target.ID)
		if target.IsAdmin {
			tx.keepsAdmin()
		}
	})
	if errors.Is(err, errLastAdmin) {
		jsonError(w, "The last active administrator who can sign in cannot be stopped", 400)
		return
	}
	if err != nil {
		notStored(w, "stop an account", "What the account had open was ended, but the account is not disabled.", err)
		return
	}
	d := map[string]interface{}{"reason": reason}
	for k, v := range ended {
		d[k] = v
	}
	auditLog(r, adminID, "admin.user_stopped", target.Username, d)
	ended["disabled"] = true
	jsonOK(w, map[string]interface{}{"ok": true, "user": target.Username, "ended": ended})
}
