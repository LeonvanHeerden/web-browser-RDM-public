package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Approvals kept for later outlive their AI session: an MCP app often closes its session
// right after WRM stopped waiting. The user can still approve such a request in WRM (same
// URL, the ended session's id), and the approval then covers the same call once in any new
// session of that user on the same connection.
var aiLaterStore = struct {
	sync.Mutex
	open     map[string]*aiLaterOpen // approval id → kept request of an ended session
	approved map[string]time.Time    // user, connection, call key → valid until
}{open: map[string]*aiLaterOpen{}, approved: map[string]time.Time{}}

type aiLaterOpen struct {
	s     *aiSession
	a     *aiApproval
	scope string // mode + grant policy signature the request was reviewed under
}

// aiApprovalRisk classifies an approval for display only (read, change, destructive,
// unknown). It never changes a decision: the permission engine already decided.
func aiApprovalRisk(pl *aiPlanned) string {
	if pl == nil {
		return "unknown"
	}
	rule := pl.Rule
	if pl.BaseRule != "" {
		rule = pl.BaseRule
	}
	if pl.Act.Kind == "read" || rule == "sensitive_read" || pl.Rule == "sensitive_read" {
		return "read"
	}
	if pl.Host != nil || pl.NoEdit {
		return "unknown"
	}
	if pl.Transfer || pl.Write {
		return "change"
	}
	if rule == "power" || rule == "full_access" || aiRuleIsDestructive(rule) {
		return "destructive"
	}
	return "change"
}

func aiLaterKey(tokenID int64, userID, connID int, scope, key string) string {
	return strconv.FormatInt(tokenID, 10) + "\x00" + strconv.Itoa(userID) + "\x00" + strconv.Itoa(connID) + "\x00" + scope + "\x00" + key
}

// aiLaterScopeOf binds a kept approval to the exact mode and grant policy it was reviewed under.
func aiLaterScopeOf(mode, policy string) string { return mode + "\x00" + policy }

// aiSessionKeepsLater reports whether an ending session may hand its "kept for later"
// approvals to the user's store. Only a normal MCP session close/disconnect and idle end
// qualify; revocation, permissions changes, lockdown, kill switch and policy changes
// discard them.
func aiSessionKeepsLater(s *aiSession, by int, reason string) bool {
	if s.Transport != "mcp" {
		return false
	}
	if by == 0 && strings.HasPrefix(reason, "idle for more than") {
		return true
	}
	return by == s.UserID && (reason == "closed by the MCP client" || reason == "the MCP client ended the session")
}

// aiKeepLater moves an ending session's requests kept for later, and its later approvals
// the AI did not use yet, to the user's store; s.mu is held.
func (s *aiSession) aiKeepLater(now time.Time) {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	scope := aiLaterScopeOf(s.Mode, s.grantPolicy)
	for _, a := range s.pending {
		if a.Later && now.Before(a.Expires) {
			a.RunNow = false // the session has ended: an approval lets a new session run it once
			aiLaterStore.open[a.ID] = &aiLaterOpen{s: s, a: a, scope: scope}
		}
	}
	for k, until := range s.approvedLater {
		if now.Before(until) {
			aiLaterStore.approved[aiLaterKey(s.TokenID, s.UserID, s.ConnID, scope, k)] = until
		}
	}
}

// aiTakeStoredLater uses up an approval given after the session that asked had ended. The
// exact connection, mode and permission policy must match, so editing the connection or
// reusing the approval in another mode cannot run it.
func aiTakeStoredLater(tokenID int64, userID, connID int, scope, key string) bool {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	k := aiLaterKey(tokenID, userID, connID, scope, key)
	until, ok := aiLaterStore.approved[k]
	delete(aiLaterStore.approved, k)
	return ok && time.Now().Before(until)
}

// aiLaterForgetToken discards every kept request and later approval of an AI connection
// when it is revoked, edited, killed or the assistant policy ends.
func aiLaterForgetToken(tokenID int64) {
	if tokenID <= 0 {
		return
	}
	prefix := strconv.FormatInt(tokenID, 10) + "\x00"
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	for id, o := range aiLaterStore.open {
		if o.s != nil && o.s.TokenID == tokenID {
			delete(aiLaterStore.open, id)
		}
	}
	for k := range aiLaterStore.approved {
		if strings.HasPrefix(k, prefix) {
			delete(aiLaterStore.approved, k)
		}
	}
}

// aiLaterForget discards the kept requests and later approvals of the users pred names, or of
// everybody without one (global kill, MCP off, assistant policy change).
func aiLaterForget(pred func(userID int) bool) {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	for id, o := range aiLaterStore.open {
		if pred == nil || pred(o.s.UserID) {
			delete(aiLaterStore.open, id)
		}
	}
	for k := range aiLaterStore.approved {
		f := strings.SplitN(k, "\x00", 3) // aiLaterKey: token, user, …
		if uid, err := strconv.Atoi(f[1]); pred == nil || err != nil || pred(uid) {
			delete(aiLaterStore.approved, k)
		}
	}
}

// errLaterEdit refuses a changed command where the approval only lets the AI repeat its own.
var errLaterEdit = errors.New("the AI no longer waits for this request, so WRM cannot run an edited version of it: approve it unchanged, or deny it and ask the AI for the change")

// aiResolveStoredLater decides a kept request of an ended session (sessionID from the URL).
// found is false when there is no such request for this user.
func aiResolveStoredLater(sessionID int64, approvalID string, userID int, approve bool, command, content *string) (found bool, err error) {
	aiLaterStore.Lock()
	o := aiLaterStore.open[approvalID]
	if o == nil || o.s.ID != sessionID || o.s.UserID != userID {
		aiLaterStore.Unlock()
		return false, nil
	}
	if approve {
		if r, err := o.a.edit(command, content); err != nil || r.Edited {
			aiLaterStore.Unlock()
			return true, errLaterEdit
		}
	}
	delete(aiLaterStore.open, approvalID)
	if time.Now().After(o.a.Expires) {
		aiLaterStore.Unlock()
		return true, fmt.Errorf("the request expired; ask the AI to repeat it")
	}
	outcome := "denied"
	if approve {
		if ok, why := o.s.userAllowed(); !ok {
			aiLaterStore.Unlock()
			return true, fmt.Errorf("the AI connection is no longer active: %s", why)
		}
		outcome = "approved"
		aiLaterStore.approved[aiLaterKey(o.s.TokenID, o.s.UserID, o.s.ConnID, o.scope, o.a.key)] = time.Now().Add(aiLaterTTL)
	}
	aiLaterStore.Unlock()
	d := map[string]interface{}{"approval": o.a.ID, "tool": o.a.Tool, "outcome": outcome, "by": usernameOf(userID), "later": true, "session_ended": true}
	o.s.audit(nil, map[bool]string{true: "ai.approved", false: "ai.denied"}[approve], d)
	return true, nil
}

// aiStoredLaterNeedsHuman reports whether a kept request of an ended session must be
// approved in WRM's UI (never with a plain one-click app decision without step-up).
func aiStoredLaterNeedsHuman(sessionID int64, approvalID string, userID int) bool {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	o := aiLaterStore.open[approvalID]
	return o != nil && o.s.ID == sessionID && o.s.UserID == userID && aiPlanNeedsHuman(o.a.pl)
}

// aiStoredLaterFor lists the user's kept requests of ended sessions (top bar, live panel).
func aiStoredLaterFor(userID int) []map[string]interface{} {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	out := []map[string]interface{}{}
	now := time.Now()
	for _, o := range aiLaterStore.open {
		if o.s.UserID == userID && now.Before(o.a.Expires) {
			out = append(out, map[string]interface{}{"session": o.s.ID, "connection": o.s.ConnName, "host": o.s.Host, "client": o.s.Model, "approval": o.a,
				"session_ended": true, "mode": o.s.Mode, "purpose": o.s.Purpose})
		}
	}
	return out
}

// aiLaterJanitor drops expired entries.
func aiLaterJanitor(now time.Time) {
	aiLaterStore.Lock()
	defer aiLaterStore.Unlock()
	for id, o := range aiLaterStore.open {
		if now.After(o.a.Expires) {
			delete(aiLaterStore.open, id)
		}
	}
	for k, until := range aiLaterStore.approved {
		if now.After(until) {
			delete(aiLaterStore.approved, k)
		}
	}
}

func parseID(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
