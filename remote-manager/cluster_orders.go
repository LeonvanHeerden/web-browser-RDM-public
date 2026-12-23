package main

import "strconv"

// ─── WHAT EVERY NODE DOES IN ITS OWN MEMORY (see everyNode) ─

const (
	orderUserLeaves  = "user_leaves"  // User loses everything that is open
	orderSignIns     = "sign_ins"     // the sign-in sessions IDs ended
	orderConnections = "connections"  // the connections IDs were deleted
	orderGrant       = "grant"        // the just-in-time grant IDs[0] ended
	orderShareCheck  = "share_check"  // who may still use the share IDs[0]?
	orderShareClose  = "share_close"  // nobody may use the share IDs[0]
	orderShareLeave  = "share_leave"  // the person Key may not use the share IDs[0]
	orderLockdown    = "lockdown"     // WRM is in lockdown
	orderAIOff       = "ai_off"       // every AI session ends
	orderMCPUser     = "mcp_user"     // the AI connections of User end (0 = all)
	orderMCPGrant    = "mcp_grant"    // the AI connection Key was revoked
	orderMediumStop  = "medium_stop"  // the Medium jobs of User stop (0 = all)
	orderTerminal    = "terminal_end" // the terminal Key ends
	orderStarted     = "started"      // what User (0 = everybody) started in a browser is withdrawn (dropStarted)
	orderRecheck     = "recheck"      // roles or teams changed (rolesChanged)
)

const endedCount = "ended" // the only count of orders that end one kind of thing

func init() {
	one := func(f func(o nodeOrder) int) func(nodeOrder) map[string]int {
		return func(o nodeOrder) map[string]int { return map[string]int{endedCount: f(o)} }
	}
	none := func(f func(o nodeOrder)) func(nodeOrder) map[string]int {
		return func(o nodeOrder) map[string]int { f(o); return map[string]int{} }
	}
	for name, do := range map[string]func(nodeOrder) map[string]int{
		orderUserLeaves:  func(o nodeOrder) map[string]int { return disconnectUserHere(o.User, o.By, o.Reason) },
		orderSignIns:     none(func(o nodeOrder) { endSessionsHere(idSet(o.IDs), o.Reason) }),
		orderConnections: none(func(o nodeOrder) { endConnectionsHere(idSet(o.IDs), o.Reason) }),
		orderGrant:       func(o nodeOrder) map[string]int { return jitEndGrantHere(o.IDs[0], o.Reason) },
		orderShareCheck:  none(func(o nodeOrder) { revalidateShareHere(o.IDs[0]) }),
		orderShareClose:  none(func(o nodeOrder) { closeShareHere(o.IDs[0], o.Reason) }),
		orderShareLeave:  none(func(o nodeOrder) { endShareAccessHere(o.IDs[0], o.Key, o.Reason) }),
		orderLockdown: func(o nodeOrder) map[string]int {
			if clusterOn() { // maybe another node turned it on
				if st, err := readLockdownState(); err == nil {
					setLockdownCache(st)
				}
			}
			return lockdownHere(o.By, o.Reason)
		},
		orderAIOff: one(func(o nodeOrder) int { return aiKillAllHere(o.By, o.Reason) }),
		orderMCPUser: one(func(o nodeOrder) int {
			if o.User == 0 {
				return mcpShutdownHere(o.By, o.Reason, nil)
			}
			return mcpShutdownHere(o.By, o.Reason, func(uid int) bool { return uid == o.User })
		}),
		orderMCPGrant: one(func(o nodeOrder) int {
			id, err := strconv.ParseInt(o.Key, 10, 64)
			if err != nil {
				return 0
			}
			return mcpEndGrantHere(id, o.By, o.Reason)
		}),
		orderStarted: none(func(o nodeOrder) {
			mcpDropCodes(o.User)
			oidcDropPending(o.User)
		}),
		orderRecheck:    none(func(nodeOrder) { rolesChangedHere() }),
		orderMediumStop: one(func(o nodeOrder) int { return mdCancelUserJobsHere(o.User, o.Reason) }),
		orderTerminal: one(func(o nodeOrder) int {
			return killTerminals(func(t *termSession) bool { return t.ID == o.Key }, o.Reason)
		}),
	} {
		nodeWork[name] = do
	}
}

func init() {
	nodeMessages[msgSettings] = func(nodeMessage) { wakeSettings() } // one round for many changes (followNodes)
}

func idList(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out
}
