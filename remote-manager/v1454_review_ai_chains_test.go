package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// The value in a protected file stays hidden from an assistant; a test with another expected
// value, or with a scenario that looks at the value, must not answer yes or no about it.
func TestV1454ReviewChainOracle(t *testing.T) {
	setSetting("chains_enabled", "1")
	e := newMCPEnv(t)
	t.Setenv("WRM_AI_MCP_SCOPES", mcpDefaultScopesOld+",chains")
	writeHostFile(t, e.host, ".pgpass", "db:5432:shop:shop:demo-1\n")
	writeHostFile(t, e.host, "app.conf", "mode = primary\n")
	config := func(id, file, key string, expect *chainCond) chainCheck {
		return chainCheck{ID: id, Node: "srv", Type: "config", Target: filepath.Join(e.host.home, file), Format: "regex", Key: key, Expect: expect}
	}
	is := func(v string) *chainCond { return &chainCond{Op: "==", Value: v} }
	has := func(v string) *chainCond { return &chainCond{Op: "contains", Value: v} }
	def := func(scenarios []chainScenario, checks ...chainCheck) json.RawMessage {
		return jsonMarshal(chainDef{Name: "Demo", IntervalS: 60, Confirm: 1,
			Nodes: []chainNode{{ID: "srv", Kind: "server", Label: "demo", ConnID: e.connID}}, Checks: checks, Scenarios: scenarios})
	}
	when := func(value string) []chainScenario {
		return []chainScenario{{ID: "hit", Label: "Guess is right", When: chainCond{Check: "c", Op: "==", Value: value}}, {ID: "any", Label: "Guess is wrong", When: chainCond{}}}
	}
	var created struct {
		ID int `json:"id"`
	}
	const key = "shop:shop:(.+)"
	if code := e.user.jsonDo("POST", "/api/chains", map[string]interface{}{"definition": def(when("demo-1"), config("c", ".pgpass", key, is("demo-1"))), "enabled": false}, &created); code != 200 {
		t.Fatalf("save the chain: %d", code)
	}
	tok, _ := e.pat(aiModeAsk, []string{"chains"}, nil)
	c := e.client(tok)
	c.initialize(false)
	test := func(args map[string]interface{}) map[string]interface{} {
		t.Helper()
		text, isErr := c.call("chain_test", args)
		if isErr || strings.Contains(text, "demo-1") {
			t.Fatalf("chain_test: %v %s", isErr, text)
		}
		var out map[string]interface{}
		if i := strings.Index(text, "{"); i < 0 || json.NewDecoder(strings.NewReader(text[i:])).Decode(&out) != nil {
			t.Fatalf("not a report: %s", text)
		}
		delete(out, "at")
		return out
	}
	// what the user saved answers as before
	r := test(map[string]interface{}{"chain_id": created.ID})
	if r["checks_ok"] != 1.0 || r["scenario"] != "Guess is right" {
		t.Fatalf("the saved chain: %v", r)
	}
	// right and wrong guesses look the same
	for what, defs := range map[string][2]json.RawMessage{
		"expected value": {def(nil, config("c", ".pgpass", key, has("demo")), config("m", "app.conf", "mode = (.+)", is("primary"))), def(nil, config("c", ".pgpass", key, has("wrong")), config("m", "app.conf", "mode = (.+)", is("primary")))},
		"scenario":       {def(when("demo-1"), config("c", ".pgpass", key, nil)), def(when("wrong"), config("c", ".pgpass", key, nil))},
		"rules only":     {def(append(when("demo-1"), when("x")[1]), config("c", ".pgpass", key, is("demo-1"))), def(when("wrong"), config("c", ".pgpass", key, is("demo-1")))},
	} {
		if what == "rules only" { // unique ids
			var d chainDef
			json.Unmarshal(defs[0], &d)
			d.Scenarios[2].ID = "last"
			defs[0] = jsonMarshal(d)
		}
		right, wrong := test(map[string]interface{}{"definition": defs[0]}), test(map[string]interface{}{"definition": defs[1]})
		if a, b := string(jsonMarshal(right)), string(jsonMarshal(wrong)); a != b {
			t.Errorf("%s: the answers differ:\n%s\n%s", what, a, b)
		}
		if !strings.HasPrefix(right["scenario"].(string), "hidden") {
			t.Errorf("%s: the scenario is shown: %v", what, right["scenario"])
		}
		if what == "expected value" && (right["checks_ok"] != 1.0 || right["checks_hidden"] != 1.0 || right["checks_failed"] != 0.0) {
			t.Errorf("the other checks do not count: %v", right)
		}
	}
}
