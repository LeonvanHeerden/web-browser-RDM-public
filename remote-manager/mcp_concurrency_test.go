package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMCPConcurrentToolCallsBoundedAndReleased(t *testing.T) {
	e := newMCPEnv(t)
	tok, _ := e.pat("ask", []string{"run_with_approval"}, nil)
	clients := []*mcpTestClient{e.client(tok), e.client(tok)}
	for _, c := range clients {
		c.initialize(false)
	}
	sid := clients[0].open("demo-api")
	s := mcpSessionOf(sid)
	finished := make(chan struct{}, mcpMaxOpenCalls)
	cancels := make([]context.CancelFunc, 0, mcpMaxOpenCalls)
	t.Cleanup(func() {
		for _, cancel := range cancels {
			cancel()
		}
	})
	start := func(i int, command string) {
		c := clients[i%len(clients)]
		body, _ := json.Marshal(map[string]interface{}{
			"jsonrpc": "2.0", "id": 100 + i, "method": "tools/call",
			"params": map[string]interface{}{"name": "run_command", "arguments": map[string]interface{}{
				"session_id": sid, "command": command, "reason": "concurrency test",
			}},
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancels = append(cancels, cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.srv+"/mcp", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Mcp-Session-Id", c.session)
		req.Header.Set("MCP-Protocol-Version", c.version)
		if i%2 == 0 {
			req.Header.Set("Accept", "text/event-stream")
		}
		go func() {
			defer func() { finished <- struct{}{} }()
			res, err := http.DefaultClient.Do(req)
			if err == nil {
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
		}()
	}
	pending := func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.pending)
	}
	working := func() int {
		mcpWork.Lock()
		defer mcpWork.Unlock()
		return mcpTaken()
	}
	// Calls that wait for an approval do not take the places of those that work.
	for i := 0; i < mcpMaxConcurrentCalls+1; i++ {
		start(i, fmt.Sprintf("touch ~/mcp-limit-%d", i))
		waitMCPCondition(t, func() bool { return pending() == i+1 }, "the call to reach its approval")
	}
	if text, isErr := clients[0].call("run_command", map[string]interface{}{"session_id": sid, "command": "pwd"}); isErr {
		t.Fatalf("a call beside waiting ones: %q", text)
	}
	// But one user cannot leave any number of them open.
	for i := mcpMaxConcurrentCalls + 1; i < mcpMaxOpenCalls; i++ {
		start(i, fmt.Sprintf("touch ~/mcp-limit-%d", i))
		waitMCPCondition(t, func() bool { return pending() == i+1 }, "the call to reach its approval")
	}
	waitMCPCondition(t, func() bool { return working() == 0 }, "waiting calls to give their places back")
	text, isErr := clients[0].call("run_command", map[string]interface{}{"session_id": sid, "command": "pwd"})
	if !isErr || !strings.Contains(text, "wait for an approval") {
		t.Fatalf("overflow must fail: error=%v text=%q", isErr, text)
	}
	if n := pending(); n != mcpMaxOpenCalls {
		t.Fatalf("the refusal waited for a free place: %d calls still wait for approval", n)
	}
	text, isErr = clients[1].call("open_session", map[string]interface{}{"connection": "demo-api"})
	if !isErr || !strings.Contains(text, "wait for an approval") {
		t.Fatalf("open_session must share the work limit: error=%v text=%q", isErr, text)
	}
	// Lightweight discovery and the regular web API remain reachable while all work slots wait.
	if _, isErr := clients[1].call("list_connections", nil); isErr {
		t.Fatal("list_connections must remain available at the work limit")
	}
	res, err := http.Get(e.srv + "/api/version")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("regular API at MCP limit: %d", res.StatusCode)
	}
	for _, cancel := range cancels {
		cancel()
	}
	for range cancels {
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled MCP request did not finish")
		}
	}
	waitMCPCondition(t, func() bool {
		mcpWork.Lock()
		defer mcpWork.Unlock()
		return len(mcpWork.byUser) == 0 && len(mcpWork.open) == 0
	}, "cancelled calls to release all slots")
	text, isErr = clients[0].call("open_session", map[string]interface{}{"connection": "demo-api"})
	if isErr {
		t.Fatalf("a call after cancellation must run: %s", text)
	}
	mcpWork.Lock()
	defer mcpWork.Unlock()
	if len(mcpWork.byUser) != 0 || len(mcpWork.open) != 0 {
		t.Fatalf("places left behind: %v %v", mcpWork.byUser, mcpWork.open)
	}
}

// One user's working calls leave room for the others, and everybody together has a limit.
func TestMCPWorkIsLimitedPerUser(t *testing.T) {
	take := func(user int) (*mcpSlot, string) {
		w := httptest.NewRecorder()
		return mcpStartToolCall(w, json.RawMessage("1"), user), w.Body.String()
	}
	var held []*mcpSlot
	defer func() {
		for _, s := range held {
			s.release()
			s.release() // twice must not count twice
		}
		mcpWork.Lock()
		defer mcpWork.Unlock()
		if len(mcpWork.byUser) != 0 || len(mcpWork.open) != 0 {
			t.Errorf("places left behind: %v %v", mcpWork.byUser, mcpWork.open)
		}
	}()
	for user := 1; user <= mcpMaxCallsAllUsers/mcpMaxConcurrentCalls; user++ {
		for i := 0; i < mcpMaxConcurrentCalls; i++ {
			s, text := take(user)
			if s == nil {
				t.Fatalf("user %d call %d refused: %s", user, i, text)
			}
			held = append(held, s)
		}
		if s, text := take(user); s != nil || !strings.Contains(text, "busy") {
			t.Fatalf("user %d got more than %d places: %s", user, mcpMaxConcurrentCalls, text)
		}
	}
	if s, _ := take(99); s != nil {
		t.Fatal("more calls work than allowed for everybody")
	}
	// a call that waits for a person makes room, and goes on without waiting for a place
	resume := mcpPark(withMCPSlot(context.Background(), held[0]))
	s, text := take(99)
	if s == nil {
		t.Fatalf("no room beside a waiting call: %s", text)
	}
	held = append(held, s)
	resume()
	if !held[0].working {
		t.Fatal("an approved call did not go on")
	}
}

func waitMCPCondition(t *testing.T, check func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for " + what)
}

// Calls that go on after an approval may be more than a user can start; the others keep their places.
func TestMCPApprovedCallsLeaveRoomForOthers(t *testing.T) {
	take := func(user int) *mcpSlot { return mcpStartToolCall(httptest.NewRecorder(), json.RawMessage("1"), user) }
	var held []*mcpSlot
	defer func() {
		for _, s := range held {
			s.release()
		}
	}()
	var resume []func()
	for i := 0; i < mcpMaxOpenCalls; i++ {
		s := take(1)
		if s == nil {
			t.Fatalf("call %d of user 1 was refused", i)
		}
		held = append(held, s)
		resume = append(resume, mcpPark(withMCPSlot(context.Background(), s)))
	}
	for _, r := range resume {
		r()
	}
	if s := take(1); s != nil {
		held = append(held, s)
		t.Error("user 1 has no place left")
	}
	s := take(2)
	if s == nil {
		t.Fatal("the approved calls of user 1 took the place of user 2")
	}
	held = append(held, s)
}
