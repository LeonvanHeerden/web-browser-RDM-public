package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Plan mode (v14.29.0, UX-02): when a session starts with plan mode, the first turn asks
// the model for a structured plan instead of tool calls. The user approves, edits or denies
// the plan; execution then runs step by step through the normal tool loop, where every
// change still follows the session's permission mode and may need approval. Plan approval
// never auto-approves a tool call and never overrides destructive or step-up rules.

type aiPlanStep struct {
	Title  string `json:"title"`
	Target string `json:"target,omitempty"`
	Effect string `json:"effect,omitempty"`
	Risk   string `json:"risk,omitempty"` // read | change | destructive | unknown (display only)
}

type aiProposedPlan struct {
	Summary string       `json:"summary"`
	Steps   []aiPlanStep `json:"steps"`
}

type aiPlanDecision struct {
	Approved bool
	Plan     *aiProposedPlan
	Note     string
	By       string
	Outcome  string // approved | denied | timeout | cancelled
}

// aiPlanTimeout is how long a plan waits for the user's decision (a variable so tests can
// shorten it).
var aiPlanTimeout = func() time.Duration { return 30 * time.Minute }

// normalizeAIPlan trims, caps and validates a plan (from the model or an edited plan).
func normalizeAIPlan(p *aiProposedPlan) error {
	if p == nil {
		return errors.New("the plan is empty")
	}
	p.Summary = truncateStr(strings.TrimSpace(p.Summary), 1000)
	if len(p.Steps) == 0 {
		return errors.New("the plan needs at least one step")
	}
	if len(p.Steps) > 20 {
		p.Steps = p.Steps[:20]
	}
	clean := make([]aiPlanStep, 0, len(p.Steps))
	for i := range p.Steps {
		s := p.Steps[i]
		s.Title = truncateStr(strings.TrimSpace(s.Title), 200)
		s.Target = truncateStr(strings.TrimSpace(s.Target), 300)
		s.Effect = truncateStr(strings.TrimSpace(s.Effect), 300)
		s.Risk = strings.ToLower(strings.TrimSpace(s.Risk))
		switch s.Risk {
		case "read", "change", "destructive", "unknown":
		default:
			s.Risk = "unknown"
		}
		if s.Title == "" {
			return fmt.Errorf("step %d has no title", i+1)
		}
		clean = append(clean, s)
	}
	p.Steps = clean
	if p.Summary == "" {
		p.Summary = clean[0].Title
	}
	return nil
}

func cloneAIPlan(p *aiProposedPlan) *aiProposedPlan {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Steps = append([]aiPlanStep{}, p.Steps...)
	return &cp
}

// parseAIPlan reads a plan from the model's text: plain JSON, or JSON inside a markdown
// fence or with surrounding prose.
func parseAIPlan(text string) (*aiProposedPlan, error) {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		if i := strings.Index(t, "\n"); i >= 0 {
			t = t[i+1:]
		}
		if j := strings.LastIndex(t, "```"); j >= 0 {
			t = t[:j]
		}
		t = strings.TrimSpace(t)
	}
	start, end := strings.Index(t, "{"), strings.LastIndex(t, "}")
	if start < 0 || end <= start {
		return nil, errors.New("the model did not return a plan in JSON")
	}
	var p aiProposedPlan
	if err := json.Unmarshal([]byte(t[start:end+1]), &p); err != nil {
		return nil, fmt.Errorf("the model did not return a valid plan: %s", truncateStr(err.Error(), 160))
	}
	if err := normalizeAIPlan(&p); err != nil {
		return nil, fmt.Errorf("the plan is not valid: %s", err.Error())
	}
	return &p, nil
}

func aiPlanText(p *aiProposedPlan) string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	if p.Summary != "" {
		b.WriteString(p.Summary + "\n")
	}
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "%d. %s", i+1, s.Title)
		if s.Target != "" {
			b.WriteString(" [" + s.Target + "]")
		}
		if s.Effect != "" {
			b.WriteString(" — " + s.Effect)
		}
		fmt.Fprintf(&b, " (%s)\n", nonEmpty(s.Risk, "unknown"))
	}
	return strings.TrimSpace(b.String())
}

const aiPlanSystemPrompt = `

PLAN MODE (first step): do NOT call any tools yet. Read the user's request and answer with ONLY a JSON object (no markdown, no prose) describing your plan for the user to approve or edit:
{"summary":"one sentence","steps":[{"title":"short step","target":"server, service or path","effect":"what it will do","risk":"read|change|destructive|unknown"}]}
Use 1 to 12 concrete steps. If information is missing, say so in the summary and plan the read-only steps that gather it. After the plan is approved, every change still follows the session's permission mode and may need approval.`

// ResolvePlan applies the user's decision on the waiting plan. Only the session's user decides.
func (s *aiSession) ResolvePlan(userID int, approve bool, edited *aiProposedPlan, note string) error {
	if userID != s.UserID {
		return fmt.Errorf("only the user of the AI session can decide the plan")
	}
	s.mu.Lock()
	ch := s.planCh
	if s.PlanState != "pending" || ch == nil {
		s.mu.Unlock()
		return fmt.Errorf("no plan is waiting for approval")
	}
	var final *aiProposedPlan
	if approve {
		if edited != nil {
			cp := cloneAIPlan(edited)
			if err := normalizeAIPlan(cp); err != nil {
				s.mu.Unlock()
				return err
			}
			final = cp
		} else if s.Plan != nil {
			final = cloneAIPlan(s.Plan)
		} else {
			s.mu.Unlock()
			return fmt.Errorf("no plan to approve")
		}
	}
	s.planCh = nil
	outcome := "denied"
	if approve {
		outcome = "approved"
	}
	dec := aiPlanDecision{Approved: approve, Plan: final, Note: truncateStr(strings.TrimSpace(note), 500), By: usernameOf(userID), Outcome: outcome}
	select {
	case ch <- dec:
	default:
	}
	s.mu.Unlock()
	return nil
}

// requestPlanApproval publishes the plan and blocks until the user approves, edits, denies
// it, the timeout passes or the turn is cancelled. It returns true only when approved.
func (s *aiSession) requestPlanApproval(ctx context.Context, plan *aiProposedPlan) bool {
	ch := make(chan aiPlanDecision, 1)
	snap := cloneAIPlan(plan)
	s.mu.Lock()
	s.Plan = snap
	s.PlanState = "pending"
	s.planCh = ch
	s.mu.Unlock()
	s.emit("plan_required", map[string]interface{}{"plan": cloneAIPlan(snap)})
	s.transcript("plan", s.Model, aiPlanText(snap), map[string]interface{}{"plan": snap})
	s.audit(nil, "ai.plan_requested", map[string]interface{}{"steps": len(snap.Steps)})
	var dec aiPlanDecision
	timer := time.NewTimer(aiPlanTimeout())
	defer timer.Stop()
	select {
	case dec = <-ch:
	case <-timer.C:
		select {
		case dec = <-ch:
		default:
			dec = aiPlanDecision{Outcome: "timeout"}
		}
	case <-ctx.Done():
		dec = aiPlanDecision{Outcome: "cancelled"}
	}
	if dec.Outcome == "" {
		dec.Outcome = "denied"
		if dec.Approved {
			dec.Outcome = "approved"
		}
	}
	s.mu.Lock()
	if s.planCh == ch {
		s.planCh = nil
	}
	final := s.Plan
	if dec.Approved && dec.Plan != nil {
		final = dec.Plan
		s.Plan = dec.Plan
	}
	switch {
	case dec.Approved:
		s.PlanState = "approved"
	case dec.Outcome == "denied":
		s.PlanState = "denied"
	default:
		s.PlanState = ""
	}
	outPlan := cloneAIPlan(final)
	if dec.Approved {
		s.history = append(s.history, aiMsg{Role: "user", Text: "The user approved this plan:\n\n" + aiPlanText(outPlan) +
			"\n\nExecute the plan step by step. Every change still follows the session's permission mode and may need the user's approval; destructive rules stay in force."})
	}
	s.mu.Unlock()
	ev := map[string]interface{}{"outcome": dec.Outcome, "plan": outPlan}
	if dec.By != "" {
		ev["by"] = dec.By
	}
	if dec.Note != "" {
		ev["note"] = dec.Note
	}
	s.emit("plan_resolved", ev)
	s.transcript("decision", nonEmpty(dec.By, "WRM"), "plan "+dec.Outcome, ev)
	if action := map[string]string{"approved": "ai.plan_approved", "denied": "ai.plan_denied", "timeout": "ai.plan_timeout", "cancelled": "ai.plan_cancelled"}[dec.Outcome]; action != "" {
		s.audit(nil, action, map[string]interface{}{"steps": len(outPlan.Steps), "by": dec.By})
	}
	return dec.Approved
}
