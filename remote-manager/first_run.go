// first_run.go — the first administrator and the choices of the first-run screen, stored in
// one database transaction.
//
// Before, the account was inserted first and every choice was saved afterwards on its own,
// and some of those saves ignored their errors. A failure part-way left an administrator with
// a partly applied setup (for example an allowlist mode without its addresses), and the setup
// could not be done again. Now the account and the choices (install profile, access mode and
// allowlist, security level) are written in one transaction: all of them are stored or none.
// The HTTPS file is written before the commit and put back when the transaction fails.
// What follows the commit (audit entries, deviations, enforcement of the level) is derived
// from the stored choices and is re-checked at every start, so a failure there is logged
// and does not leave the setup half done.

package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// firstRunDatabaseMessage is shown when the database cannot be read or written during the setup.
const firstRunDatabaseMessage = "The WRM database cannot be read or written at the moment. Try again; if it stays, the server log names the reason."

// firstRunTakenMessage answers a first registration that lost the race to another one.
const firstRunTakenMessage = "The administrator account was just created. Sign in, or ask the administrator for an account."

// firstRunMu runs one first-run setup at a time in this process. The database decides as well
// (the insert succeeds only while there is no account), but the HTTPS file is written outside
// the transaction and two setups must not write it at the same time.
var firstRunMu sync.Mutex

// firstRunBeforeCommit runs after every write of the setup and before the commit. Tests make
// it fail to show that nothing of a failed setup is left behind.
var firstRunBeforeCommit = func() error { return nil }

// firstRunChoices is what the first-run screen sends, already validated by the handler.
// An empty field means that the choice was not made.
type firstRunChoices struct {
	Username       string
	Hash           string
	InstallProfile string
	AccessMode     string
	AccessCIDRs    string
	SecurityLevel  string
	SelfSignedTLS  bool
}

// firstRunError is a setup that did not complete, with the status and the message for the client.
type firstRunError struct {
	status int
	msg    string
	cause  error
}

func (e *firstRunError) Error() string {
	if e.cause != nil {
		return e.msg + ": " + e.cause.Error()
	}
	return e.msg
}

// firstRunResult is a completed setup.
type firstRunResult struct {
	user            *userRow
	restartRequired bool
}

// settingValue is one validated setting to store with the account.
type settingValue struct {
	key, value string
}

// dbFailure is a first-run write that the database refused.
func dbFailure(err error) *firstRunError {
	return &firstRunError{status: http.StatusServiceUnavailable, msg: firstRunDatabaseMessage, cause: err}
}

// completeFirstRun creates the administrator and stores the choices of the first-run screen.
// Either all of them are stored, or none is and the setup can be started again.
func completeFirstRun(r *http.Request, c firstRunChoices) (*firstRunResult, error) {
	firstRunMu.Lock()
	defer firstRunMu.Unlock()
	n, err := accountCount()
	if err != nil {
		return nil, dbFailure(err)
	}
	if n > 0 {
		return nil, &firstRunError{status: http.StatusConflict, msg: firstRunTakenMessage}
	}
	values, levelStored, err := firstRunSettingValues(c)
	if err != nil {
		return nil, &firstRunError{status: http.StatusInternalServerError, msg: "Server error", cause: err}
	}
	// The HTTPS file is written before the commit, so that a failed setup can put it back.
	var env *selfSignedEnvChange
	if c.SelfSignedTLS && !tlsConfigured() {
		if env, err = planSelfSignedEnv(r); err == nil {
			err = env.apply()
		}
		if err != nil {
			// No account exists yet, so the entry names the username that was being set up.
			auditLogAs(r, 0, c.Username, "system.https_self_signed_failed", "", map[string]string{"error": truncateStr(err.Error(), 200)})
			return nil, &firstRunError{status: http.StatusInternalServerError,
				msg: "HTTPS could not be set up, so the administrator account was not created. The server log names the reason.", cause: err}
		}
	}
	id, user, err := writeFirstRun(c, values)
	if err != nil {
		if env != nil {
			env.restore()
		}
		return nil, err
	}
	// From here the account exists and nothing below may undo it. The effects are derived from
	// the stored choices: a failure is logged, and the next start enforces the level again.
	clearSetupCode()
	auditLogAs(r, id, c.Username, "auth.register", "", map[string]bool{"admin": true})
	if c.InstallProfile != "" {
		auditLogAs(r, id, c.Username, "access.install_profile_set", c.InstallProfile, map[string]string{"profile": c.InstallProfile, "access_mode": c.AccessMode})
	}
	if levelStored {
		firstRunLevelEffects(r, id, c.SecurityLevel)
	}
	res := &firstRunResult{user: user}
	if env != nil {
		log.Printf("Self-signed HTTPS configured in %s (hosts %q); restart WRM to use it", env.path, strings.Join(env.hosts, ","))
		auditLog(r, id, "system.https_self_signed_configured", "", map[string]interface{}{"env_file": env.path, "hosts": strings.Join(env.hosts, ",")})
		removeDeviation(r, id, "require_https", "self-signed HTTPS will be on after the restart")
		res.restartRequired = true
	}
	return res, nil
}

// writeFirstRun stores the account and the settings in one transaction and returns the new
// account. The in-memory settings follow the commit, as setSetting does for one setting.
func writeFirstRun(c firstRunChoices, values []settingValue) (int, *userRow, error) {
	settingsWrite.Lock()
	defer settingsWrite.Unlock()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return 0, nil, dbFailure(err)
	}
	defer tx.Rollback() // does nothing once the transaction is committed

	now := time.Now().UTC().Format(time.RFC3339)
	// The insert succeeds only while there is no account, so of two first registrations one wins.
	res, err := tx.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at, password_changed_at) SELECT ?,?,1,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		c.Username, c.Hash, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, nil, &firstRunError{status: http.StatusBadRequest, msg: "Username already exists"}
		}
		return 0, nil, dbFailure(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, nil, &firstRunError{status: http.StatusConflict, msg: firstRunTakenMessage}
	}
	id64, err := res.LastInsertId()
	if err != nil {
		return 0, nil, dbFailure(err)
	}
	id := int(id64)
	for _, v := range values {
		if _, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, v.key, v.value); err != nil {
			return 0, nil, dbFailure(err)
		}
	}
	user, err := loadUserFrom(tx, "id=?", id)
	if err != nil {
		return 0, nil, dbFailure(err)
	}
	if err := firstRunBeforeCommit(); err != nil {
		return 0, nil, &firstRunError{status: http.StatusInternalServerError, msg: "Server error", cause: err}
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, dbFailure(err)
	}
	if len(values) > 0 {
		settingsStore.Lock()
		for _, v := range values {
			settingsStore.values[v.key] = v.value
		}
		settingsStore.Unlock()
		tellNodes(msgSettings, 0, nil)
	}
	return id, user, nil
}

// firstRunSettingValues validates the choices that become settings. A setting the environment
// sets is not stored from the screen, as before. levelStored reports whether the security level
// is among the values; a level that is already set is not changed by the screen.
func firstRunSettingValues(c firstRunChoices) ([]settingValue, bool, error) {
	var out []settingValue
	put := func(key, value string) error {
		if value == "" {
			return nil
		}
		spec, ok := settingSpecFor(key)
		if !ok {
			return fmt.Errorf("unknown setting %q", key)
		}
		if settingLocked(key) {
			log.Printf("first-run screen: %s is set by the environment, the choice is not stored", key)
			return nil
		}
		v, err := validateSetting(spec, value)
		if err != nil {
			return fmt.Errorf("%s: %v", key, err)
		}
		out = append(out, settingValue{key: key, value: v})
		return nil
	}
	if err := put("install_profile", c.InstallProfile); err != nil {
		return nil, false, err
	}
	if err := put("access_mode", c.AccessMode); err != nil {
		return nil, false, err
	}
	if err := put("access_allow_cidrs", c.AccessCIDRs); err != nil {
		return nil, false, err
	}
	levelStored := false
	if c.SecurityLevel != "" && !levelChosen() {
		before := len(out)
		if err := put("security_level", c.SecurityLevel); err != nil {
			return nil, false, err
		}
		levelStored = len(out) > before
	}
	return out, levelStored, nil
}
