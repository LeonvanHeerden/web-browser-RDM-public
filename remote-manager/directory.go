package main

import (
	"net/http"
)

// endUserAccess ends everything a user has open in WRM (live_access.go), the sign-in sessions
// and the AI connections (MCP tokens), and what others have open through the user's shares when
// the account is stopped. It is the one path for every way an account can be stopped: an
// administrator disabling it, the directory refusing it (OIDC revalidation, LDAP sync) and SCIM
// deprovisioning. The caller stores the new state first, so nothing opens in the meantime.
func endUserAccess(r *http.Request, userID, byID int, reason string) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range disconnectUserEverywhere(userID, byID, "Your access ended: "+reason) {
		out[k] = v
	}
	out["sessions_ended"], _ = revokeUserSessions(userID, 0)
	mcpShutdown(byID, reason, func(uid int) bool { return uid == userID })
	out["ai_connections_revoked"] = mcpRevokeWhere(r, "user_id=?", []interface{}{userID}, byID, reason)
	out["medium_jobs_stopped"] = mdCancelUserJobs(userID, "access ended: "+reason)
	shares := 0
	if accountStopped(userID) {
		db.QueryRow(`SELECT COUNT(*) FROM share_links WHERE owner_id=? AND active=1`, userID).Scan(&shares)
	}
	out["shares_paused"] = shares
	return out
}
