package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// endUserAccess ends everything a user has open in WRM (live_access.go), the sign-in sessions
// and the AI connections (MCP tokens), and what others have open through the user's shares when
// the account is stopped. It is the one path for every way an account can be stopped: an
// administrator disabling it, the directory refusing it (OIDC revalidation, LDAP sync) and SCIM
// deprovisioning.
//
// store writes the new state of the account. It is stored together with the end of the sign-in
// sessions and AI connections or, with an error, none of it: then the access is still given and
// the caller must not report it as ended, but what was open has ended anyway.
func endUserAccess(r *http.Request, userID, byID int, reason string, store func(*allOrNothing)) (map[string]interface{}, error) {
	out := map[string]interface{}{}
	sessions, grants, err := storeAccessEnd(userID, 0, byID, reason, store)
	if errors.Is(err, errLastAdmin) {
		return nil, err // the account stays as it is
	}
	for k, v := range disconnectUserEverywhere(userID, byID, "Your access ended: "+reason) {
		out[k] = v
	}
	endSessions(sessions, signInEnded)
	out["sessions_ended"] = int64(len(sessions))
	mcpShutdown(byID, reason, userID)
	dropStarted(userID)
	mcpRevoked(r, grants, byID, reason)
	out["ai_connections_revoked"] = len(grants)
	out["medium_jobs_stopped"] = mdCancelUserJobs(userID, "access ended: "+reason)
	shares := 0
	if err == nil && accountStopped(userID) {
		db.QueryRow(`SELECT COUNT(*) FROM share_links WHERE owner_id=? AND active=1`, userID).Scan(&shares)
	}
	out["shares_paused"] = shares
	return out, err
}

// storeAccessEnd stores a change of an account and, in the same transaction, deletes its sign-in
// sessions but exceptSessionID (0 = all) and revokes its AI connections. With an error nothing of
// it is stored. The caller ends what the returned sessions (endSessions) and AI connections
// (mcpRevoked) have open.
func storeAccessEnd(userID, exceptSessionID, byID int, reason string, store func(*allOrNothing)) (map[int]bool, []*mcpGrant, error) {
	by := mcpRevoker(byID)
	var sessions map[int]bool
	var grants []*mcpGrant
	err := inTx(func(tx *allOrNothing) {
		if store(tx); tx.err == nil {
			sessions = endUserSessions(tx, userID, exceptSessionID)
		}
		if tx.err == nil {
			grants, tx.err = mcpStoreRevoked(tx, by, reason, "user_id=?", userID)
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return sessions, grants, nil
}

// ─── WAYS TO SIGN IN ─────────────────────────────────

// enabledOIDCSQL, enabledLDAPSQL say for a user u whether a directory that is on still lets the
// account in.
const (
	enabledOIDCSQL = `EXISTS (SELECT 1 FROM user_identities wi JOIN oidc_providers wp ON wp.id=wi.provider_id WHERE wi.user_id=u.id AND wi.revoked=0 AND wp.enabled=1)`
	enabledLDAPSQL = `EXISTS (SELECT 1 FROM ldap_identities wi JOIN ldap_directories wd ON wd.id=wi.directory_id WHERE wi.user_id=u.id AND wi.revoked=0 AND wd.enabled=1)`
)

// localSignInSQL says for a user u whether the account may sign in with its WRM password, as
// apiAuthLoginHandler and localLoginLimited decide it. Its parameter is localLoginPolicy().
const localSignInSQL = `(COALESCE(u.sso_only,0)=0
	AND NOT EXISTS (SELECT 1 FROM ldap_identities wi JOIN ldap_directories wd ON wd.id=wi.directory_id WHERE wi.user_id=u.id AND wd.enabled=1)
	AND ` + localPolicySQL + `)`

// localPolicySQL is the part of localSignInSQL that the policy decides, with the same parameter.
const localPolicySQL = `(COALESCE(u.break_glass,0)=1 OR ?=0 OR NOT EXISTS (SELECT 1 FROM oidc_providers WHERE enabled=1) AND NOT EXISTS (SELECT 1 FROM ldap_directories WHERE enabled=1))`

// signsInLocally: may the account sign in with its WRM password once the LDAP identity without is
// gone (0 = none)? An identity at a directory that is on asks for the directory password instead.
func signsInLocally(d dbHandle, userID, without int) (bool, error) {
	var n int
	err := d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM users u WHERE u.id=? AND COALESCE(u.sso_only,0)=0
		AND NOT EXISTS (SELECT 1 FROM ldap_identities wi JOIN ldap_directories wd ON wd.id=wi.directory_id WHERE wi.user_id=u.id AND wi.id<>? AND wd.enabled=1)
		AND `+localPolicySQL, userID, without, localLoginPolicy()).Scan(&n)
	return n > 0, err
}

// localLoginPolicy is 1 when the policy (local_login) keeps password sign-in for break-glass
// administrators. Transactions ask for it, so unlike getSetting it never reads the database.
func localLoginPolicy() int {
	if env, _ := settingEnv("local_login"); env == "all" || env == "break_glass" {
		return boolToInt(env == "break_glass")
	}
	settingsStore.RLock()
	defer settingsStore.RUnlock()
	return boolToInt(settingsStore.values["local_login"] == "break_glass")
}

// otherIdentity: may the account sign in through a directory that is on with another identity than
// this one (0 = none of that kind), verified at or after since ("" = whenever)?
func otherIdentity(userID, oidcID, ldapID int, since string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM user_identities i JOIN oidc_providers p ON p.id=i.provider_id WHERE i.user_id=?1 AND i.id<>?2 AND i.revoked=0 AND p.enabled=1 AND i.last_ok_at>=?4)
		+ (SELECT COUNT(*) FROM ldap_identities i JOIN ldap_directories d ON d.id=i.directory_id WHERE i.user_id=?1 AND i.id<>?3 AND i.revoked=0 AND d.enabled=1 AND i.last_ok_at>=?4)`,
		userID, oidcID, ldapID, since).Scan(&n)
	return n > 0, err
}

// revokeOffIdentities ends the identities of an account whose access ends at directories that are off.
// Nobody would check them any more, and accountStopped would still count them.
func revokeOffIdentities(tx *allOrNothing, userID int) {
	tx.Exec(`UPDATE user_identities SET revoked=1 WHERE user_id=? AND provider_id IN (SELECT id FROM oidc_providers WHERE enabled=0)`, userID)
	tx.Exec(`UPDATE ldap_identities SET revoked=1 WHERE user_id=? AND directory_id IN (SELECT id FROM ldap_directories WHERE enabled=0)`, userID)
}

var errBreakGlassPassword = errors.New("a break-glass account signs in with a WRM password, and this one has none that counts")

// noAdminLeft answers a change after which no administrator could sign in. The page shows its own
// text for the code.
func noAdminLeft(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	json.NewEncoder(w).Encode(map[string]string{"code": "no_admin_left",
		"error": "Nothing was changed: no administrator could sign in to WRM afterwards. First set up an administrator with a local WRM password, best a break-glass administrator, then try again."})
}

// breakGlassNeedsPassword answers when an account should become a break-glass account that could
// not sign in as one.
func breakGlassNeedsPassword(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	json.NewEncoder(w).Encode(map[string]string{"code": "break_glass_password",
		"error": "Nothing was changed: a break-glass administrator signs in with a WRM password, and this account signs in through a directory. Set a WRM password for it and remove its LDAP link first, or use another account."})
}

// adminUnderBreakGlassPolicy answers the request and is false when the setting local_login =
// break_glass would leave no administrator who can sign in, although one can now.
func adminUnderBreakGlassPolicy(w http.ResponseWriter) bool {
	now, err := activeAdminCount(db)
	then := 0
	if err == nil {
		then, err = activeAdminCountUnder(db, 1)
	}
	if err != nil {
		databaseDown(w, "count the administrators", err)
		return false
	}
	if now > 0 && then == 0 {
		noAdminLeft(w)
		return false
	}
	return true
}
