package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// ─── AI: APPROVALS KEPT FOR LATER, AND WHY A DECISION FAILED ─
//
// Over MCP the AI app often stops waiting before anybody answers (its own tool timeout, or
// nobody looked). The request then stays open in WRM. With ai_mcp_later_approval = run (the
// default) approving it runs the call at once, the user sees the output in the live view, and
// when the AI repeats the same call it gets that output instead of running it a second time.
// With "repeat" an approval only lets the AI repeat the same call once.
//
// A decision on a request that is no longer waiting says what happened to it (approved or
// denied by whom, in WRM or in the AI app, or closed) instead of a bare error.

// aiViaMCPDeclined: the AI app closed WRM's approval question without an answer.
const aiViaMCPDeclined = "mcp_declined"

func aiLaterRunsNow() bool { return getSetting("ai_mcp_later_approval") != "repeat" }

// aiLaterRun is a call WRM ran when the user approved it after the AI stopped waiting.
type aiLaterRun struct {
	at   time.Time
	by   string
	done chan struct{}
	res  aiToolResult
	// note says what the user made of the call before approving it ("" when nothing was changed)
	note string
	// denied: the mode or the policies changed after the approval, and nothing ran
	denied bool
}

// aiEditedNote tells the AI that something else ran than what it sent.
func aiEditedNote(by string, pl *aiPlanned) string {
	return by + " changed this call before approving it. This ran instead of what you sent:\n" + redactText(truncateStr(nonEmpty(pl.Diff, pl.Act.Command), 8000)) + "\n"
}

// runLater runs an approved request kept for later, in the background.
func (s *aiSession) runLater(a *aiApproval, by string, edited bool) {
	lr := &aiLaterRun{at: time.Now(), by: by, done: make(chan struct{})}
	if edited {
		lr.note = " " + aiEditedNote(by, a.pl)
	}
	s.mu.Lock()
	if s.laterRuns == nil {
		s.laterRuns = map[string]*aiLaterRun{}
	}
	s.laterRuns[a.key] = lr
	ctx := s.ctx
	s.mu.Unlock()
	pl := *a.pl
	s.audit(nil, "ai.later_run", map[string]interface{}{"approval": a.ID, "tool": a.Tool, "by": by})
	lr.start(a.call, func() {
		deny := func(rule, why string) {
			s.mu.Lock()
			s.denials++
			s.mu.Unlock()
			s.audit(nil, "ai.tool_denied", map[string]interface{}{"tool": a.Tool, "rule": rule, "reason": why, "later_run": true})
			text := "Denied by WRM when it was to run after the approval: " + why + "."
			s.emit("tool_result", map[string]interface{}{"call_id": a.call.ID, "tool": a.call.Name, "exit_code": 1, "output": text, "later_run": true})
			s.transcript("tool_result", "WRM", text, map[string]interface{}{"call_id": a.call.ID, "tool": a.call.Name, "exit_code": 1, "later_run": true})
			lr.denied, lr.res = true, aiToolResult{ID: a.call.ID, Name: a.call.Name, IsError: true, Content: text}
		}
		// the mode or the policies may have changed since the request was made: check again
		if err := s.recheckMode(); err != nil {
			deny("mode", err.Error())
			return
		}
		if dec := s.decideNow(a.Tool, &pl); dec.Action == aiDeny {
			deny(nonEmpty(dec.Rule, "mode"), nonEmpty(dec.Reason, "it is not allowed any more"))
			return
		}
		pl.Approved = true
		pl.ForceRedact = pl.ForceRedact || pl.Rule == "sensitive_read"
		lr.res = s.run(ctx, a.call, &pl)
	})
}

// start runs f, which sets the result, in the background.
func (lr *aiLaterRun) start(call aiToolCall, f func()) {
	go func() {
		defer close(lr.done)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic in an approved AI request (recovered): %v\n%s", r, debug.Stack())
				lr.res = aiToolResult{ID: call.ID, Name: call.Name, IsError: true, Content: "internal error: the approved call stopped unexpectedly; check on the server what it did before you repeat it"}
			}
		}()
		f()
	}()
}

// aiCrossing: an app that stops waiting so soon after the approval gave up on the question and
// not on the command.
const aiCrossing = 5 * time.Second

// runApproved runs a call that the user approved while the app waited. When the app leaves in
// that moment, the call goes on in WRM, once, and the app finds the output when it repeats the
// call. An app that leaves later stops the command.
func (s *aiSession) runApproved(ctx context.Context, call aiToolCall, key, by string, edited bool, pl *aiPlanned) aiToolResult {
	lr := &aiLaterRun{at: time.Now(), by: by, done: make(chan struct{})}
	note := ""
	if edited {
		note = aiEditedNote(by, pl)
		lr.note = " " + note
		note = "[" + note + "]\n"
	}
	own, stop := context.WithCancel(context.WithoutCancel(ctx))
	ended := context.AfterFunc(s.ctx, stop)
	lr.start(call, func() {
		defer stop()
		defer ended()
		lr.res = s.run(own, call, pl)
	})
	select {
	case <-lr.done:
	case <-ctx.Done():
		if time.Since(lr.at) < aiCrossing {
			s.mu.Lock()
			if s.laterRuns == nil {
				s.laterRuns = map[string]*aiLaterRun{}
			}
			s.laterRuns[key] = lr
			s.mu.Unlock()
			return aiToolResult{ID: call.ID, Name: call.Name, IsError: true, Content: "Not finished yet: the approved call is running in WRM. Call the tool again with the same arguments in a moment to get its output."}
		}
		stop()
		<-lr.done
	}
	res := lr.res
	res.Content = note + res.Content
	return res
}

// laterRun returns the run of an approved later request for the same call.
func (s *aiSession) laterRun(key string) *aiLaterRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.laterRuns[key]
}

// laterRunResult answers a repeated call with the output of the run the user approved, once.
// While the call still runs its output stays here: an app that stops waiting again must find it
// the next time, or it would ask for the same command and run it twice.
func (s *aiSession) laterRunResult(ctx context.Context, call aiToolCall, key string, lr *aiLaterRun) aiToolResult {
	select {
	case <-lr.done:
	case <-ctx.Done():
		return aiToolResult{ID: call.ID, Name: call.Name, IsError: true, Content: "Not finished yet: the approved call is still running in WRM. Call the tool again with the same arguments in a moment to get its output."}
	}
	s.mu.Lock()
	if s.laterRuns[key] == lr {
		delete(s.laterRuns, key)
	}
	s.mu.Unlock()
	when := lr.at.UTC().Format("15:04:05 UTC")
	if lr.denied {
		return aiToolResult{ID: call.ID, Name: call.Name, IsError: true,
			Content: "[" + lr.by + " approved this call in WRM at " + when + ", after you had stopped waiting, but WRM did not run it.] " + lr.res.Content + " Tell the user."}
	}
	s.audit(nil, "ai.approved", map[string]interface{}{"tool": call.Name, "via": "later_run", "by": lr.by})
	s.emit("approval_resolved", map[string]interface{}{"call_id": call.ID, "outcome": "approved", "via": "later_run", "by": lr.by})
	code := 0
	if lr.res.IsError {
		code = 1
	}
	s.emit("tool_result", map[string]interface{}{"call_id": call.ID, "tool": call.Name, "exit_code": code, "later_run": true, "ran_at": lr.at.UTC().Format(time.RFC3339)})
	s.transcript("tool_result", "WRM", "(the output of the run approved by "+lr.by+" at "+when+" was handed to the AI)", map[string]interface{}{"call_id": call.ID, "tool": call.Name, "later_run": true})
	return aiToolResult{ID: call.ID, Name: call.Name, IsError: lr.res.IsError,
		Content: "[" + lr.by + " approved this call in WRM at " + when + ", after you had stopped waiting, and WRM ran it then." + lr.note + " This is its output; it was not run again.]\n" + lr.res.Content}
}

// ── a decision on a request that no longer waits ─────

type aiNotPendingErr struct {
	Info map[string]interface{}
}

func (e *aiNotPendingErr) Error() string {
	i := e.Info
	outcome, _ := i["outcome"].(string)
	by, _ := i["by"].(string)
	where := " in WRM"
	if v, _ := i["via"].(string); strings.HasPrefix(v, "mcp") {
		where = " in the AI app"
	}
	if by != "" && by != "WRM" {
		by = " by " + by
	} else {
		by = ""
	}
	switch outcome {
	case "approved", "denied":
		return "This request was already " + outcome + by + where + "."
	case "timeout", "cancelled":
		return "The AI stopped waiting for this request and it was closed. Ask the AI to repeat it."
	}
	return "This request is no longer waiting (the AI session ended or the request expired). Ask the AI to repeat it."
}

// aiNotPending looks up the last decision on an approval in the stored transcript.
func aiNotPending(sessionID int64, approvalID string) error {
	info := map[string]interface{}{"approval": approvalID, "outcome": ""}
	var actor, ts, meta string
	if db.QueryRow(`SELECT actor, ts, meta FROM ai_messages WHERE session_id=? AND kind='decision'
		AND CASE WHEN json_valid(meta) THEN json_extract(meta, '$.approval') END = ? ORDER BY seq DESC, id DESC LIMIT 1`, sessionID, approvalID).Scan(&actor, &ts, &meta) == nil {
		var m map[string]interface{}
		if json.Unmarshal([]byte(meta), &m) == nil {
			for _, k := range []string{"outcome", "via", "later", "run_now", "kept_for_later"} {
				if v, ok := m[k]; ok {
					info[k] = v
				}
			}
		}
		info["by"] = actor
		info["at"] = ts
	}
	return &aiNotPendingErr{Info: info}
}

// aiDecisionError answers a failed decision: 409 with what happened to the request.
func aiDecisionError(w http.ResponseWriter, err error) {
	var np *aiNotPendingErr
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(409)
	out := map[string]interface{}{"error": err.Error()}
	if errors.As(err, &np) {
		out["decided"] = np.Info
	}
	json.NewEncoder(w).Encode(out)
}
