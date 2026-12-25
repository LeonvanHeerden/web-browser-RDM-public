package main

import (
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
			sessions, tx.err = deletedIDs(tx, endUserSessionsSQL, userID, exceptSessionID)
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
