package main

import (
	"strconv"
	"time"
)

// ─── AI SESSIONS OF OTHER USERS WITH SEVERAL NODES ───────
//
// The AI sessions, approvals and AI connections of a user are in the memory of the user's home
// (cluster.go). What an administrator lists or ends there goes through every node.

const (
	orderAISession  = "ai_session"  // the AI session Key ends
	orderAIUser     = "ai_user"     // the AI sessions of User end
	orderAIUserOff  = "ai_user_off" // User may not use AI any more
	orderAIProvider = "ai_provider" // the AI provider IDs[0] was deleted

	viewAI  = "ai"  // []map: AI sessions that run (Key = one of them)
	viewMCP = "mcp" // []mcpUse: what the AI connections have open

	msgAIBlast = "ai_blast" // the AI of User was turned off after repeated blocked commands
)

// mcpUse is what one AI connection has open at one node.
type mcpUse struct {
	Grant    int64                    `json:"grant"`
	Sessions []map[string]interface{} `json:"sessions"`
	Clients  int                      `json:"clients"`
}

func init() {
	count := func(f func(o nodeOrder) int) func(nodeOrder) map[string]int {
		return func(o nodeOrder) map[string]int { return map[string]int{endedCount: f(o)} }
	}
	nodeWork[orderAISession] = count(func(o nodeOrder) int {
		return aiKillWhere(func(s *aiSession) bool { return strconv.FormatInt(s.ID, 10) == o.Key }, o.By, o.Reason)
	})
	nodeWork[orderAIUser] = count(func(o nodeOrder) int {
		return aiKillWhere(func(s *aiSession) bool { return s.UserID == o.User }, o.By, o.Reason)
	})
	nodeWork[orderAIUserOff] = count(func(o nodeOrder) int { return aiEndForUserHere(o.User, o.By, o.Reason) })
	nodeWork[orderAIProvider] = count(func(o nodeOrder) int {
		return aiKillWhere(func(s *aiSession) bool { return s.provider.ID == o.IDs[0] }, o.By, o.Reason)
	})
	nodeViews[viewAI] = func(o nodeOrder) interface{} {
		out := []map[string]interface{}{}
		for _, s := range aiActiveSessions(func(s *aiSession) bool { return o.Key == "" || strconv.FormatInt(s.ID, 10) == o.Key }) {
			out = append(out, s.view())
		}
		return out
	}
	nodeViews[viewMCP] = func(nodeOrder) interface{} { return mcpUsesHere() }
	nodeMessages[msgAIBlast] = func(m nodeMessage) {
		aiBlast.Lock()
		aiBlast.alerted[m.User] = time.Now()
		aiBlast.Unlock()
	}
}

// aiSessionEverywhere is the view of an AI session that runs, at whatever node.
func aiSessionEverywhere(id int64) map[string]interface{} {
	if s := aiGet(id); s != nil {
		return s.view()
	}
	if clusterOn() {
		if list := fromEveryNode[map[string]interface{}](nodeOrder{Do: viewAI, Key: strconv.FormatInt(id, 10)}); len(list) > 0 {
			return list[0]
		}
	}
	return nil
}

// mcpUsesHere is what the AI connections have open at this node.
func mcpUsesHere() []mcpUse {
	uses := map[int64]*mcpUse{}
	of := func(grant int64) *mcpUse {
		if uses[grant] == nil {
			uses[grant] = &mcpUse{Grant: grant, Sessions: []map[string]interface{}{}}
		}
		return uses[grant]
	}
	for _, s := range aiActiveSessions(func(s *aiSession) bool { return s.TokenID > 0 }) {
		v := s.view()
		u := of(s.TokenID)
		u.Sessions = append(u.Sessions, map[string]interface{}{"id": v["id"], "connection": v["connection"], "host": v["host"], "mode": v["mode"],
			"tool_calls": v["tool_calls"], "pending": v["pending"], "started_at": v["started_at"]})
	}
	mcpConns.Lock()
	for _, c := range mcpConns.m {
		of(c.grantID).Clients++
	}
	mcpConns.Unlock()
	out := make([]mcpUse, 0, len(uses))
	for _, u := range uses {
		out = append(out, *u)
	}
	return out
}

// mcpUsesOf adds up a list of mcpUse by AI connection.
func mcpUsesOf(list []mcpUse) map[int64]mcpUse {
	out := map[int64]mcpUse{}
	for _, u := range list {
		sum := out[u.Grant]
		sum.Grant, sum.Clients, sum.Sessions = u.Grant, sum.Clients+u.Clients, append(sum.Sessions, u.Sessions...)
		out[u.Grant] = sum
	}
	return out
}
