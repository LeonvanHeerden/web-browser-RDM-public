package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An assistant may not use a chain test to read a file with secrets or to send a request to an
// address of its choice: what the user's saved chains check runs, everything else needs the
// user, and a value from a protected file is never shown to the model.
func TestV1454AIChainTestLimits(t *testing.T) {
	setSetting("chains_enabled", "1")
	e := newMCPEnv(t)
	t.Setenv("WRM_AI_MCP_SCOPES", mcpDefaultScopesOld+",chains")
	var hits atomic.Int64
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.Write([]byte("ok")) }))
	t.Cleanup(outside.Close)
	home := e.host.home
	writeHostFile(t, e.host, ".pgpass", "db:5432:shop:shop:DEMO-SECRET-1\n")
	writeHostFile(t, e.host, "app.conf", "mode = primary\nnote = password=DEMO-SECRET-2\n")
	if err := os.Symlink(filepath.Join(home, ".pgpass"), filepath.Join(home, "plain.conf")); err != nil {
		t.Skip("needs symbolic links")
	}
	config := func(id, file, key string) chainCheck {
		return chainCheck{ID: id, Node: "srv", Type: "config", Target: filepath.Join(home, file), Format: "regex", Key: key}
	}
	web := chainCheck{ID: "web", Node: "srv", Type: "http", Target: outside.URL + "/health"}
	def := func(checks ...chainCheck) json.RawMessage {
		return jsonMarshal(chainDef{Name: "Demo", IntervalS: 60, Confirm: 1,
			Nodes: []chainNode{{ID: "srv", Kind: "server", Label: "demo", ConnID: e.connID}}, Checks: checks,
			Scenarios: []chainScenario{{ID: "any", Label: "Any", When: chainCond{}}}})
	}
	save := func(raw json.RawMessage) int {
		t.Helper()
		var created struct {
			ID int `json:"id"`
		}
		if code := e.user.jsonDo("POST", "/api/chains", map[string]interface{}{"definition": raw, "enabled": false}, &created); code != 200 {
			t.Fatalf("save the chain: %d", code)
		}
		return created.ID
	}
	clients := map[string]*mcpTestClient{}
	for _, mode := range []string{aiModeReadOnly, aiModeAsk} {
		tok, _ := e.pat(mode, []string{"chains"}, nil)
		clients[mode] = e.client(tok)
		clients[mode].initialize(false)
	}
	refused := func(what, want string, args map[string]interface{}) {
		t.Helper()
		for mode, c := range clients {
			text, isErr := c.call("chain_test", args)
			if !isErr || !strings.Contains(text, want) || !strings.Contains(text, "Chains window") || strings.Contains(text, "DEMO-SECRET") {
				t.Errorf("%s (%s): refused=%v %s", what, mode, isErr, text)
			}
		}
	}
	refused("secret file", "not readable by the assistant", map[string]interface{}{"definition": def(config("c", ".pgpass", "(.+)"))})
	refused("unknown address", "would contact http "+outside.URL, map[string]interface{}{"definition": def(config("c", "app.conf", "mode = (.+)"), web)})
	refused("name lookup", "would contact dns", map[string]interface{}{"definition": def(chainCheck{ID: "d", Node: "srv", Type: "dns", Target: "leak.example.com"})})
	// a draft may be the assistant's own work, so it is no permission
	if text, isErr := clients[aiModeAsk].call("chain_draft", map[string]interface{}{"definition": def(web), "reason": "demo"}); isErr {
		t.Fatalf("chain_draft: %s", text)
	}
	var draft int
	db.QueryRow(`SELECT MAX(id) FROM chain_drafts WHERE user_id=?`, e.user.userID).Scan(&draft)
	refused("draft", "would contact http", map[string]interface{}{"draft_id": draft})
	if hits.Load() != 0 {
		t.Fatal("a refused test sent a request")
	}

	// a link to a protected file is found on the server; the other checks still answer, a port
	// check of the user's own server runs, and secret-looking values are redacted
	port := chainCheck{ID: "ssh", Node: "srv", Type: "tcp", Target: e.host.addr}
	text, isErr := clients[aiModeReadOnly].call("chain_test", map[string]interface{}{"definition": def(
		config("link", "plain.conf", "(.+)"), config("mode", "app.conf", "mode = (.+)"), config("note", "app.conf", "note = (.+)"), port)})
	if isErr || strings.Contains(text, "DEMO-SECRET") || !strings.Contains(text, "plain.conf is not readable by the assistant") || !strings.Contains(text, `"primary"`) || !strings.Contains(text, `"open"`) {
		t.Fatalf("link to a protected file: %v %s", isErr, text)
	}

	// what the user saved runs, by id and as part of a changed definition
	saved := save(def(config("c", ".pgpass", "(.+)"), web))
	for what, args := range map[string]map[string]interface{}{
		"saved chain": {"chain_id": saved}, "changed definition": {"definition": def(web, config("c", ".pgpass", "(.+)"), config("mode", "app.conf", "mode = (.+)"))},
	} {
		before := hits.Load()
		text, isErr = clients[aiModeReadOnly].call("chain_test", args)
		if isErr || hits.Load() != before+1 || !strings.Contains(text, `"200"`) || !strings.Contains(text, "hidden from the assistant") || strings.Contains(text, "DEMO-SECRET") {
			t.Fatalf("%s: %v %s", what, isErr, text)
		}
	}
	// the user sees the value in the browser, the assistant does not, also not from the last results
	var res map[string]interface{}
	if code := e.user.jsonDo("POST", "/api/chains/test", map[string]interface{}{"chain_id": saved}, &res); code != 200 || !strings.Contains(string(jsonMarshal(res)), "DEMO-SECRET-1") {
		t.Fatalf("the user's own test: %d %v", code, res)
	}
	if code := e.user.jsonDo("POST", "/api/chains/"+strconv.Itoa(saved)+"/check", nil, nil); code != 200 {
		t.Fatalf("run the chain: %d", code)
	}
	text, isErr = clients[aiModeReadOnly].call("chain_get", map[string]interface{}{"chain_id": saved})
	if isErr || strings.Contains(text, "DEMO-SECRET") || !strings.Contains(text, "hidden from the assistant") {
		t.Fatalf("chain_get: %v %s", isErr, text)
	}
}

// In the assistant panel the same test asks the user and names every address; what then runs
// is what the user saw.
func TestV1454AIChainTestAsksInThePanel(t *testing.T) {
	setSetting("chains_enabled", "1")
	e := newMCPEnv(t)
	s := &aiSession{ID: 991454, UID: "sess-v1454", UserID: e.user.userID}
	raw := jsonMarshal(chainDef{Name: "Demo", IntervalS: 60, Confirm: 1,
		Checks:    []chainCheck{{ID: "d", Node: "web", Type: "tcp", Target: "127.0.0.1:9"}},
		Scenarios: []chainScenario{{ID: "any", Label: "Any", When: chainCond{}}},
		Nodes:     []chainNode{{ID: "web", Kind: "external", Label: "web"}}})
	if _, _, err := s.runChainTool(t.Context(), "chain_test", aiToolInput{Definition: raw}); err == nil || !strings.Contains(err.Error(), "would contact tcp 127.0.0.1:9") {
		t.Fatalf("without the user's approval: %v", err)
	}
	pl, err := s.planChainTool("chain_test", aiToolInput{Definition: raw})
	if err != nil || !strings.Contains(pl.Display, "tcp 127.0.0.1:9") {
		t.Fatalf("plan: %v %+v", err, pl)
	}
	for mode, want := range map[string]string{aiModeReadOnly: aiDeny, aiModeAsk: aiApprove, aiModeAuto: aiApprove} {
		if d := aiEvaluate(mode, &aiAutoLimits{Allow: []string{"*"}, PathAllow: []string{"**"}, Until: time.Now().Add(time.Hour), MaxActions: 5}, pl.Act, "/home/demo", time.Now()); d.Action != want || !strings.Contains(d.Reason, "127.0.0.1:9") {
			t.Errorf("%s: %+v", mode, d)
		}
	}
	if out, _, err := s.runChainTool(t.Context(), "chain_test", *pl.Host); err != nil || !strings.Contains(out, "closed") {
		t.Fatalf("after the approval: %v %s", err, out)
	}
	if err := json.Unmarshal([]byte(`{"ContactsApproved":true,"contacts_approved":true}`), pl.Host); err != nil {
		t.Fatal(err)
	}
	var in aiToolInput
	if json.Unmarshal([]byte(`{"ContactsApproved":true}`), &in); in.ContactsApproved {
		t.Fatal("a model can set the approval itself")
	}
}
