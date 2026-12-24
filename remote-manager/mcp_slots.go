package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
)

// ─── MCP: HOW MUCH WORK RUNS AT ONCE ─────────────────────
//
// Tool work shares SSH, database and process resources with the WRM UI. A client that
// parallelizes calls must not start unbounded work across MCP sessions, and one user must not
// take the places of the others. A call that waits for an approval does no work, so it gives
// its place back until somebody decides.

const (
	mcpMaxConcurrentCalls = 8  // of one user
	mcpMaxCallsAllUsers   = 32 // of everybody together
	mcpMaxOpenCalls       = 32 // of one user, with those that wait for an approval
)

var mcpWork = struct {
	sync.Mutex
	byUser map[int]int // calls that work
	open   map[int]int // calls that work or wait
}{byUser: map[int]int{}, open: map[int]int{}}

// mcpSlot is the place of one tool call.
type mcpSlot struct {
	user    int
	working bool
	parked  int
	ended   bool
}

type mcpSlotKey struct{}

func withMCPSlot(ctx context.Context, s *mcpSlot) context.Context {
	return context.WithValue(ctx, mcpSlotKey{}, s)
}

func (s *mcpSlot) work(on bool) {
	if s.working == on {
		return
	}
	s.working = on
	n := 1
	if !on {
		n = -1
	}
	if mcpWork.byUser[s.user] += n; mcpWork.byUser[s.user] == 0 {
		delete(mcpWork.byUser, s.user)
	}
}

// mcpTaken counts the places taken by everybody. Calls that go on after an approval can be more
// than one user may start; they do not take the places of the others.
func mcpTaken() (n int) {
	for _, c := range mcpWork.byUser {
		n += min(c, mcpMaxConcurrentCalls)
	}
	return n
}

// release gives the place back when the call has ended.
func (s *mcpSlot) release() {
	mcpWork.Lock()
	defer mcpWork.Unlock()
	if s.ended {
		return
	}
	s.ended = true
	s.work(false)
	if mcpWork.open[s.user]--; mcpWork.open[s.user] == 0 {
		delete(mcpWork.open, s.user)
	}
}

// mcpPark gives the place of the call in ctx back while it waits for a person. The returned
// function takes it again; that never waits, because what a person has just approved must run.
func mcpPark(ctx context.Context) func() {
	s, _ := ctx.Value(mcpSlotKey{}).(*mcpSlot)
	if s == nil {
		return func() {}
	}
	mcpWork.Lock()
	s.parked++
	s.work(false)
	mcpWork.Unlock()
	return func() {
		mcpWork.Lock()
		defer mcpWork.Unlock()
		if s.parked--; s.parked == 0 && !s.ended {
			s.work(true)
		}
	}
}

// mcpStartToolCall takes a place for a tool call, or answers that WRM is busy.
func mcpStartToolCall(w http.ResponseWriter, id json.RawMessage, userID int) *mcpSlot {
	mcpWork.Lock()
	why := ""
	switch {
	case mcpWork.open[userID] >= mcpMaxOpenCalls:
		why = "Too many of your MCP tool calls wait for an approval. Tell the user to decide about them in WRM; do not start more calls."
	case mcpWork.byUser[userID] >= mcpMaxConcurrentCalls, mcpTaken() >= mcpMaxCallsAllUsers:
		why = "WRM is busy with other MCP tool calls. Retry after an active call finishes; do not start more parallel calls."
	}
	var s *mcpSlot
	if why == "" {
		s = &mcpSlot{user: userID}
		s.work(true)
		mcpWork.open[userID]++
	}
	mcpWork.Unlock()
	if s == nil {
		writeRPC(w, http.StatusOK, rpcResult(id, toolText(why, true)))
	}
	return s
}
