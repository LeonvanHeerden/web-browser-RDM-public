package main

import (
	"fmt"
	"runtime"
	"testing"
)

// v14.26.0: the AI activity rail — approvals carry display-only risk and rule fields,
// and the cross-session pending list includes mode and session metadata.
func TestV1426ApprovalRiskClasses(t *testing.T) {
	cases := []struct {
		name string
		pl   *aiPlanned
		want string
	}{
		{"nil", nil, "unknown"},
		{"read", &aiPlanned{Act: aiAction{Kind: "read", Path: "/etc/hosts"}}, "read"},
		{"sensitive read", &aiPlanned{Act: aiAction{Kind: "read", Path: "/root/.env"}, Rule: "sensitive_read"}, "read"},
		{"command", &aiPlanned{Act: aiAction{Kind: "command", Command: "systemctl restart app"}, Rule: "ask"}, "change"},
		{"write", &aiPlanned{Act: aiAction{Kind: "write", Path: "/etc/app.conf"}, Write: true, Rule: "ask"}, "change"},
		{"transfer", &aiPlanned{Act: aiAction{Kind: "command"}, Transfer: true, Rule: "ask"}, "change"},
		{"addon host call", &aiPlanned{Act: aiAction{Kind: "command"}, Host: &aiToolInput{}, Rule: "addons.manage"}, "unknown"},
		{"opaque sandbox request", &aiPlanned{Act: aiAction{Kind: "command", Command: "rm /tmp/x"}, NoEdit: true, Rule: "ask"}, "unknown"},
		{"power", &aiPlanned{Act: aiAction{Kind: "command", Command: "reboot"}, Rule: "power"}, "destructive"},
		{"full access on destructive core", &aiPlanned{Act: aiAction{Kind: "command", Command: "echo x > /dev/sda"}, Rule: "full_access", BaseRule: "pipe_shell"}, "destructive"},
		{"full access on ordinary refusal", &aiPlanned{Act: aiAction{Kind: "command", Command: "curl x"}, Rule: "full_access", BaseRule: "admin_pattern"}, "change"},
		{"full access without base rule", &aiPlanned{Act: aiAction{Kind: "command", Command: "curl x"}, Rule: "full_access"}, "destructive"},
	}
	for _, c := range cases {
		if got := aiApprovalRisk(c.pl); got != c.want {
			t.Errorf("%s: risk %q, want %q", c.name, got, c.want)
		}
	}
}

func TestV1426ApprovalPayloadAndPendingList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake SSH host executes POSIX sh commands and cannot run them on Windows")
	}
	var home string
	e := newAIEnv(t, func(n int, body map[string]interface{}) fakeTurn {
		if len(lastToolResults(body)) > 0 {
			return fakeTurn{Text: "ok"}
		}
		return fakeTurn{Calls: []fakeCall{{"run_command", `{"command":"touch ` + home + `/rail","reason":"rail test"}`}}}
	})
	home = e.host.home
	s := e.start("ask", nil)
	e.prompt(s, "touch it")
	a := e.waitApproval(s)
	if a.Risk != "change" || a.Rule != "ask" || !a.Editable {
		t.Fatalf("approval display fields: risk=%q rule=%q editable=%v", a.Risk, a.Rule, a.Editable)
	}

	code, v := e.user.aiDo("GET", "/api/mcp/active", nil)
	if code != 200 {
		t.Fatalf("active: %d %v", code, v)
	}
	pend, _ := asMap(v)["pending"].([]interface{})
	found := false
	for _, it := range pend {
		p := asMap(it)
		ap := asMap(p["approval"])
		if fmt.Sprint(ap["id"]) != a.ID {
			continue
		}
		found = true
		if ap["risk"] != "change" || ap["rule"] != "ask" || ap["editable"] != true {
			t.Fatalf("pending approval display fields: %v", ap)
		}
		if p["mode"] != "ask" || p["connection"] != "demo-api" || p["started_at"] == nil || p["started_at"] == "" {
			t.Fatalf("pending session metadata: %v", p)
		}
	}
	if !found {
		t.Fatalf("waiting approval %s not in the pending list: %v", a.ID, pend)
	}

	code, v = e.user.aiDo("GET", "/api/ai/config", nil)
	if code != 200 {
		t.Fatalf("config: %d %v", code, v)
	}
	active, _ := asMap(v)["active"].([]interface{})
	if len(active) != 1 {
		t.Fatalf("active sessions: %v", active)
	}
	sp, _ := asMap(active[0])["pending"].([]interface{})
	if len(sp) != 1 || asMap(sp[0])["risk"] != "change" || asMap(sp[0])["rule"] != "ask" {
		t.Fatalf("session pending approvals: %v", sp)
	}

	// another user must not see this approval
	other := newTestUser(t, e.user.srv, "rail-other", false)
	code, v = other.aiDo("GET", "/api/mcp/active", nil)
	if code != 200 || len(asMap(v)["pending"].([]interface{})) != 0 {
		t.Fatalf("other user pending list: %d %v", code, v)
	}

	e.decide(s, a, map[string]interface{}{"decision": "deny"})
	e.waitIdle(s)
	code, v = e.user.aiDo("GET", "/api/mcp/active", nil)
	if code != 200 || len(asMap(v)["pending"].([]interface{})) != 0 {
		t.Fatalf("pending list after decision: %d %v", code, v)
	}
}
