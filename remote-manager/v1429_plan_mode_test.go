package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// v14.29.0: plan mode — the assistant proposes a structured plan (without tools); the user
// approves or edits it; execution then runs through the normal tool loop where changes
// still need approval. Destructive rules are not relaxed by an approved plan.

func planEventData(s *aiSession, typ string) map[string]interface{} {
	evs, _, _ := s.eventsSince(0)
	for i := range evs {
		if evs[i].Type == typ {
			return evs[i].Data
		}
	}
	return nil
}

func startPlanSession(t *testing.T, e *aiEnv, mode string) *aiSession {
	t.Helper()
	code, v := e.user.aiDo("POST", "/api/ai/sessions", map[string]interface{}{"conn_id": e.connID, "provider_id": e.provID, "mode": mode, "plan": true})
	if code != 200 {
		t.Fatalf("start plan session: %d %v", code, v)
	}
	s := aiGet(int64(asMap(v)["id"].(float64)))
	if s == nil {
		t.Fatal("session not registered")
	}
	if s.view()["plan_mode"] != true || s.view()["plan_state"] != "" {
		t.Fatalf("plan fields at start: %v", s.view())
	}
	return s
}

func TestV1429ParsePlan(t *testing.T) {
	p, err := parseAIPlan(`{"summary":"Restart app","steps":[{"title":"Read logs","target":"~/app.log","effect":"inspect","risk":"READ"},{"title":"Restart","target":"demo-api","effect":"restart service","risk":"weird"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Summary != "Restart app" || len(p.Steps) != 2 || p.Steps[0].Risk != "read" || p.Steps[1].Risk != "unknown" {
		t.Fatalf("parsed plan: %+v", p)
	}
	fenced := "Here is the plan:\n```json\n{\"summary\":\"\",\"steps\":[{\"title\":\"Check disk\",\"risk\":\"read\"}]}\n```\n"
	p, err = parseAIPlan(fenced)
	if err != nil || p.Summary != "Check disk" || len(p.Steps) != 1 {
		t.Fatalf("fenced plan: %+v %v", p, err)
	}
	for _, bad := range []string{"not json", `{"summary":"x","steps":[]}`, `{"summary":"x","steps":[{"target":"~"}]}`} {
		if _, err := parseAIPlan(bad); err == nil {
			t.Errorf("invalid plan accepted: %s", bad)
		}
	}
}

func TestV1429PlanApproveStillAsksForChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake SSH host executes POSIX sh commands and cannot run them on Windows")
	}
	var home string
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		switch n {
		case 0:
			return fakeTurn{Text: `{"summary":"Inspect and create a marker file","steps":[{"title":"Inspect home","target":"~","effect":"list files","risk":"read"},{"title":"Create marker","target":"~/planned","effect":"create a file","risk":"change"}]}`}
		case 1:
			return fakeTurn{Text: "Creating the marker.", Calls: []fakeCall{{"run_command", `{"command":"touch ` + home + `/planned","reason":"create marker"}`}}}
		}
		return fakeTurn{Text: "Done."}
	})
	home = e.host.home
	s := startPlanSession(t, e, "ask")
	e.prompt(s, "create the marker")
	aiWaitUntil(t, "the plan request", 20*time.Second, func() bool { return planEventData(s, "plan_required") != nil })
	if s.view()["plan_state"] != "pending" {
		t.Fatalf("plan state while waiting: %v", s.view()["plan_state"])
	}
	if tools, ok := e.llm.body(0)["tools"].([]interface{}); ok && len(tools) > 0 {
		t.Fatalf("the plan request must not expose tools: %v", tools)
	}
	if !strings.Contains(e.llm.rawBody(0), "PLAN MODE") {
		t.Fatal("plan system prompt missing in the first request")
	}
	pe := planEventData(s, "plan_required")
	plan, _ := pe["plan"].(*aiProposedPlan)
	if plan == nil || len(plan.Steps) != 2 {
		t.Fatalf("plan event: %v", pe)
	}
	// approving the plan
	if code, v := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/plan", s.ID), map[string]interface{}{"decision": "approve"}); code != 200 {
		t.Fatalf("plan approve: %d %v", code, v)
	}
	// the approved plan does not auto-approve the change: ask mode still asks
	a := e.waitApproval(s)
	if a.Command != "touch "+home+"/planned" || a.Risk != "change" {
		t.Fatalf("tool approval after plan: command=%q risk=%q", a.Command, a.Risk)
	}
	if tools, ok := e.llm.body(1)["tools"].([]interface{}); !ok || len(tools) == 0 {
		t.Fatalf("tools missing after plan approval: %v", e.llm.body(1)["tools"])
	}
	e.decide(s, a, map[string]interface{}{"decision": "approve"})
	e.waitIdle(s)
	if !aiFileExists(home + "/planned") {
		t.Fatal("approved command did not run")
	}
	v := s.view()
	if v["plan_state"] != "approved" {
		t.Fatalf("plan state after approval: %v", v["plan_state"])
	}
	pr := planEventData(s, "plan_resolved")
	if pr == nil || pr["outcome"] != "approved" || pr["by"] == "" {
		t.Fatalf("plan_resolved event: %v", pr)
	}
	if aiAuditCount("ai.plan_requested", s.ID) != 1 || aiAuditCount("ai.plan_approved", s.ID) != 1 {
		t.Fatalf("plan audit: requested=%d approved=%d", aiAuditCount("ai.plan_requested", s.ID), aiAuditCount("ai.plan_approved", s.ID))
	}
	// a second decision on the same plan is refused
	if code, _ := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/plan", s.ID), map[string]interface{}{"decision": "deny"}); code != 409 {
		t.Fatalf("second plan decision status: %d", code)
	}
}

func TestV1429PlanDenyAndEdit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake SSH host executes POSIX sh commands and cannot run them on Windows")
	}
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		if n == 0 {
			return fakeTurn{Text: `{"summary":"Original plan","steps":[{"title":"Step one","target":"demo-api","effect":"do something","risk":"change"}]}`}
		}
		return fakeTurn{Text: `{"summary":"Second plan","steps":[{"title":"Read only","target":"~","effect":"inspect","risk":"read"}]}`}
	})
	s := startPlanSession(t, e, "ask")
	e.prompt(s, "do something")
	aiWaitUntil(t, "the plan request", 20*time.Second, func() bool { return planEventData(s, "plan_required") != nil })
	if code, v := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/plan", s.ID), map[string]interface{}{"decision": "deny"}); code != 200 {
		t.Fatalf("plan deny: %d %v", code, v)
	}
	e.waitIdle(s)
	if s.view()["plan_state"] != "denied" {
		t.Fatalf("plan state after deny: %v", s.view()["plan_state"])
	}
	if e.llm.requests() != 1 {
		t.Fatalf("denied plan still called the model: %d requests", e.llm.requests())
	}
	if pr := planEventData(s, "plan_resolved"); pr == nil || pr["outcome"] != "denied" {
		t.Fatalf("plan_resolved after deny: %v", pr)
	}
	if aiAuditCount("ai.plan_denied", s.ID) != 1 {
		t.Fatal("plan denial not audited")
	}

	// a new prompt proposes a new plan; the user edits it and approves the edited version
	e.prompt(s, "try again")
	aiWaitUntil(t, "the second plan request", 20*time.Second, func() bool {
		evs, _, _ := s.eventsSince(0)
		n := 0
		for i := range evs {
			if evs[i].Type == "plan_required" {
				n++
			}
		}
		return n >= 2
	})
	edited := map[string]interface{}{"summary": "Edited plan", "steps": []map[string]interface{}{{"title": "Inspect only", "target": "~", "effect": "list files", "risk": "read"}}}
	if code, v := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/plan", s.ID), map[string]interface{}{"decision": "approve", "plan": edited}); code != 200 {
		t.Fatalf("plan approve edited: %d %v", code, v)
	}
	e.waitIdle(s)
	pv, _ := s.view()["plan"].(*aiProposedPlan)
	if pv == nil || pv.Summary != "Edited plan" || len(pv.Steps) != 1 || pv.Steps[0].Title != "Inspect only" {
		t.Fatalf("approved edited plan: %+v", pv)
	}
	if s.view()["plan_state"] != "approved" {
		t.Fatalf("plan state after edited approval: %v", s.view()["plan_state"])
	}
}

func TestV1429PlanInvalidAndTimeout(t *testing.T) {
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		if n == 0 {
			return fakeTurn{Text: "I would inspect the server first."}
		}
		return fakeTurn{Text: `{"summary":"Plan","steps":[{"title":"Read","target":"~","effect":"inspect","risk":"read"}]}`}
	})
	s := startPlanSession(t, e, "read_only")
	e.prompt(s, "look around")
	e.waitIdle(s)
	if s.view()["plan_state"] != "" || planEventData(s, "plan_required") != nil {
		t.Fatalf("invalid plan accepted: state=%v", s.view()["plan_state"])
	}
	if aiAuditCount("ai.plan_invalid", s.ID) != 1 {
		t.Fatal("invalid plan not audited")
	}

	// timeout: nobody answers the plan
	old := aiPlanTimeout
	aiPlanTimeout = func() time.Duration { return 250 * time.Millisecond }
	defer func() { aiPlanTimeout = old }()
	e.prompt(s, "look again")
	aiWaitUntil(t, "the plan timeout", 10*time.Second, func() bool {
		pr := planEventData(s, "plan_resolved")
		return pr != nil && pr["outcome"] == "timeout"
	})
	e.waitIdle(s)
	if s.view()["plan_state"] != "" {
		t.Fatalf("plan state after timeout: %v", s.view()["plan_state"])
	}
	if aiAuditCount("ai.plan_timeout", s.ID) != 1 {
		t.Fatal("plan timeout not audited")
	}
}

func TestV1429PlanModeOnlyForAssistantPanel(t *testing.T) {
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn { return fakeTurn{Text: "ok"} })
	code, _ := e.user.aiDo("POST", "/api/ai/sessions", map[string]interface{}{"conn_id": e.connID, "provider_id": e.provID, "mode": "read_only", "purpose": "logs", "plan": true})
	if code == 200 {
		t.Fatalf("plan mode accepted for the log assistant: %d", code)
	}
}
