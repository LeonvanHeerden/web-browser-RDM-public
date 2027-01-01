package main

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ─── THE FIRST ADMINISTRATOR ─────────────────────────
//
// The first-run screen creates an account and chooses who may reach WRM and how strict it is. All
// of it is stored at once or not at all: an account without the chosen limits would leave WRM
// open to everybody without a word, and could not be created a second time.

var errFirstAdminExists = errors.New("The administrator account was just created. Sign in, or ask the administrator for an account.")

// firstRunChoices is what the first-run screen sends besides the account; "" was not chosen.
type firstRunChoices struct{ profile, mode, cidrs, level string }

const firstRunHTTPNote = "Chosen on the first-run screen over plain HTTP. Turn on HTTPS, then remove this deviation."

func createFirstAdmin(r *http.Request, username, hash, now string, c firstRunChoices) (int, error) {
	level, ok := validSecurityLevel(c.level)
	if !ok || levelChosen() {
		level = ""
	}
	chosen := [][2]string{}
	for _, s := range [][2]string{{"install_profile", c.profile}, {"access_allow_cidrs", c.cidrs}, {"access_mode", c.mode}, {"security_level", level}} {
		if s[1] == "" || settingLocked(s[0]) { // a value from the environment counts, as everywhere
			continue
		}
		spec, _ := settingSpecFor(s[0])
		v, err := validateSetting(spec, s[1])
		if err != nil {
			return 0, firstRunChoiceError{fmt.Errorf("%s: %w", s[0], err)}
		}
		chosen = append(chosen, [2]string{s[0], v})
	}
	if settingLocked("security_level") {
		level = ""
	}
	// Choosing Business over plain HTTP must not lock the administrator out of the next sign-in.
	overHTTP := level != "" && levelNeed(level, "require_https") == "1" && !secureTransport(r) && !settingBool("require_https") && !settingLocked("require_https") && !tlsConfigured()
	https := getSetting("require_https")

	id := 0
	settingsWrite.Lock()
	err := inTx(func(tx *allOrNothing) {
		// The database decides: of several first registrations at once, one becomes administrator.
		id = tx.insert(`INSERT INTO users (username, password_hash, is_admin, created_at, password_changed_at) SELECT ?,?,1,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`, username, hash, now, now)
		if id == 0 {
			if tx.err == nil {
				tx.err = errFirstAdminExists
			}
			return
		}
		for _, s := range chosen {
			tx.count(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, s[0], s[1])
		}
		if overHTTP {
			tx.count(storeDeviation, "require_https", https, levelNeed(level, "require_https"), level, firstRunHTTPNote, id, username, time.Now().UTC().Format(time.RFC3339))
		}
	})
	settingsWrite.Unlock()
	if errors.Is(err, errFirstAdminExists) {
		return 0, err
	}

	// done makes the stored choices count in the running server. by is nil in the background.
	done := func(by *http.Request, id int) {
		settingsWrite.Lock()
		settingsStore.Lock()
		for _, s := range chosen {
			settingsStore.values[s[0]] = s[1]
		}
		settingsStore.Unlock()
		settingsWrite.Unlock()
		clearSetupCode()
		if len(chosen) > 0 {
			tellNodes(msgSettings, 0, nil)
		}
		auditLogAs(by, id, username, "auth.register", "", map[string]bool{"admin": true})
		if c.profile != "" && !settingLocked("install_profile") {
			auditLogAs(by, id, username, "access.install_profile_set", c.profile, map[string]string{"profile": c.profile, "access_mode": c.mode})
		}
		if level != "" {
			auditLogAs(by, id, username, "security.level_changed", level, map[string]string{"from": "home", "to": level, "by": "first-run screen"})
			if overHTTP {
				auditDeviation(by, id, username, "require_https", https, level, firstRunHTTPNote)
			}
			// What this cannot raise now, the next start raises.
			settingsChanged(id, enforceSecurityLevel(by, id, "first-run screen"))
		}
	}
	if err == nil {
		done(r, id)
		return id, nil
	}

	// The database may have stored everything although its answer was lost. The salted hash says
	// whether an account is the one of this request.
	stored := func() (int, error) {
		found := 0
		err := db.QueryRow(`SELECT id FROM users WHERE username=? AND password_hash=?`, username, hash).Scan(&found)
		return found, noRow(err)
	}
	found, readErr := stored()
	if readErr == nil && found == 0 {
		return 0, err
	}
	if readErr == nil {
		done(r, found)
		return found, nil
	}
	go func() {
		for range 300 {
			time.Sleep(firstAdminRetry)
			if found, err := stored(); err == nil {
				if found != 0 {
					done(nil, found)
				}
				return
			}
		}
		logLine("first run: the database does not say whether the administrator account was stored; restart WRM when it answers")
	}()
	return 0, err
}

var firstAdminRetry = 2 * time.Second

// firstRunChoiceError is about a value of the form, not about the database.
type firstRunChoiceError struct{ error }
