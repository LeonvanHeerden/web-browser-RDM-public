package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Answers of AI providers that are broken, cut off or hostile.

func v14632Provider(t *testing.T, kind string, answer func(n int, w http.ResponseWriter, r *http.Request)) aiProvider {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		answer(int(n.Add(1)), w, r)
	}))
	t.Cleanup(srv.Close)
	return aiProvider{Kind: kind, BaseURL: srv.URL}
}

func v14632Request() aiLLMRequest {
	return aiLLMRequest{Model: "m", MaxTokens: 16, Messages: []aiMsg{{Role: "user", Text: "hi"}},
		Tools: []aiToolDef{{Name: "system_info", Schema: obj(map[string]interface{}{})}, {Name: "read_file", Schema: obj(map[string]interface{}{})}}}
}

func TestV14632OddAnswers(t *testing.T) {
	const text = `data: {"choices":[{"delta":{"content":"Do not run rm; first "}}]}` + "\n\n"
	const claude = `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Do not run rm; first "}}` + "\n\n"
	call := func(index, id, name, args string) string {
		return `data: {"choices":[{"delta":{"tool_calls":[{"index":` + index + `,"id":"` + id + `","function":{"name":"` + name + `","arguments":` + args + `}}]}}]}` + "\n\n"
	}
	for _, c := range []struct{ name, kind, body, err, stop, calls string }{
		{"complete", "openai_compatible", text + `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n", "", "stop", ""},
		{"complete without a reason", "openai_compatible", text + "data: [DONE]\n\n", "", "", ""},
		{"no end", "openai_compatible", text, "", aiCut, ""},
		{"an error as text", "openai_compatible", text + `data: {"error":"out of memory","error_type":"generation"}` + "\n\n", "out of memory", "", ""},
		{"an error event", "openai_compatible", text + "event: error\ndata: {\"message\":\"overloaded\"}\n\n", "overloaded", "", ""},
		{"an error in place of a stream", "openai_compatible", `{"error":{"message":"model not loaded"}}`, "model not loaded", "", ""},
		{"nothing", "openai_compatible", "", "no answer", "", ""},
		{"no error", "openai_compatible", `data: {"error":null,"choices":[{"delta":{"content":"x"},"finish_reason":"stop"}]}` + "\n\n", "", "stop", ""},
		{"a huge index", "openai_compatible", call("9000000000000000000", "a", "system_info", `"{}"`) + "data: [DONE]\n\n", "", "", "system_info {} "},
		{"two calls with one index", "openai_compatible", call("0", "a", "system_info", `"{}"`) + call("0", "b", "read_file", `"{\"path\":\"/x\"}"`) + "data: [DONE]\n\n", "", "", `system_info {} |read_file {"path":"/x"} `},
		{"a new id in each part", "openai_compatible", call("0", "a", "read_file", `"{\"path\":"`) + call("0", "b", "", `"\"/x\"}"`) + "data: [DONE]\n\n", "", "", `read_file {"path":"/x"} `},
		{"arguments as an object", "openai_compatible", call("0", "a", "read_file", `{"path":"/x"}`) + "data: [DONE]\n\n", "", "", `read_file {"path":"/x"} `},
		{"arguments cut off", "openai_compatible", call("0", "a", "read_file", `"{\"path\":"`), "", aiCut, "read_file {} the answer ended before"},
		{"arguments at the limit", "openai_compatible", call("0", "a", "read_file", `""`) + `data: {"choices":[{"delta":{},"finish_reason":"length"}]}` + "\n\n", "", "length", "read_file {} the response hit the token limit"},
		{"filtered", "openai_compatible", call("0", "a", "read_file", `"{}"`) + `data: {"choices":[{"delta":{},"finish_reason":"content_filter"}]}` + "\n\n", "", "content_filter", ""},
		{"complete", "anthropic", claude + `data: {"type":"message_stop"}` + "\n\n", "", "", ""},
		{"no end", "anthropic", claude, "", aiCut, ""},
		{"an error", "anthropic", claude + `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n", "Overloaded (overloaded_error)", "", ""},
		{"a call without its arguments", "anthropic", `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t","name":"read_file","input":{}}}` + "\n\n", "", aiCut, "read_file {} the answer ended before"},
		{"a block without its content", "anthropic", `data: {"type":"content_block_start","index":7}` + "\n\n" + `data: {"type":"content_block_delta","index":7,"delta":{"type":"text_delta","text":"x"}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n", "", "", ""},
		{"a huge index", "anthropic", `data: {"type":"content_block_start","index":4000000000000000000,"content_block":{"type":"tool_use","id":"t","name":"system_info","input":{}}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n", "", "", "system_info {} "},
	} {
		p := v14632Provider(t, c.kind, func(_ int, w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, c.body) })
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		res, err := aiComplete(ctx, p, v14632Request(), nil)
		cancel()
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s, %s: error %v", c.kind, c.name, err)
			}
			continue
		}
		var calls []string
		for _, x := range res.Calls {
			calls = append(calls, x.Name+" "+string(x.Input)+" "+x.BadInput)
		}
		if got := strings.Join(calls, "|"); err != nil || res.Stop != c.stop || !strings.HasPrefix(got, c.calls) || c.calls == "" && got != "" {
			t.Errorf("%s, %s: stop %q, calls %q, error %v", c.kind, c.name, res.Stop, got, err)
		}
		if res.Refusal != (c.name == "filtered") {
			t.Errorf("%s, %s: refusal %v", c.kind, c.name, res.Refusal)
		}
	}
}

// An endless answer ends with an error, and WRM keeps only a part of it.
func TestV14632EndlessAnswer(t *testing.T) {
	part := strings.Repeat("a", 1<<20)
	for name, line := range map[string]string{"text": `data: {"choices":[{"delta":{"content":"` + part + `"}}]}` + "\n\n", "one event": "data: " + part + "\n"} {
		sent := 0
		p := v14632Provider(t, "openai_compatible", func(_ int, w http.ResponseWriter, _ *http.Request) {
			for ; sent < 200; sent++ {
				if _, err := fmt.Fprint(w, line); err != nil {
					return
				}
			}
		})
		res, err := aiComplete(t.Context(), p, v14632Request(), nil)
		if err == nil || !strings.Contains(err.Error(), "too long") || len(res.Text) > aiAnswerMax {
			t.Errorf("%s: %d bytes, %v", name, len(res.Text), err)
		}
	}
}

// The request for a title runs next to the session: a broken answer must not end WRM.
func TestV14632BrokenTitle(t *testing.T) {
	asked := make(chan bool, 1)
	p := v14632Provider(t, "anthropic", func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			fmt.Fprint(w, `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"fine"}}`+"\n\n"+`data: {"type":"message_stop"}`+"\n\n")
			return
		}
		fmt.Fprint(w, `data: {"type":"content_block_start","index":0,"content_block":null}`+"\n\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"x"}}`+"\n\n")
		asked <- true
	})
	e := newAIEnv(t, nil)
	t.Setenv("WRM_AI_AUTO_TITLES", "1")
	if _, err := db.Exec(`UPDATE ai_providers SET base_url=? WHERE id=?`, p.BaseURL, e.provID); err != nil {
		t.Fatal(err)
	}
	s := e.start("ask", nil)
	e.prompt(s, "hello")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("WRM did not ask for a title")
	}
	aiWaitUntil(t, "the title", 10*time.Second, func() bool {
		var title string
		db.QueryRow(`SELECT title FROM ai_sessions WHERE id=?`, s.ID).Scan(&title)
		return title != ""
	})
}

// After an answer that a provider declined or that is only half there, the next question works.
func TestV14632HistoryAfterARefusal(t *testing.T) {
	p := v14632Provider(t, "anthropic", func(_ int, w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`+"\n\n"+
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hm"}}`+"\n\n"+
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"system_info","input":{}}}`+"\n\n"+
			`data: {"type":"message_delta","delta":{"stop_reason":"refusal"}}`+"\n\n"+`data: {"type":"message_stop"}`+"\n\n")
	})
	res, err := aiComplete(t.Context(), p, v14632Request(), nil)
	if err != nil || !res.Refusal || len(res.Calls) > 0 || len(res.Raw) > 0 {
		t.Fatalf("a refusal keeps %d calls and %s: %v", len(res.Calls), res.Raw, err)
	}
	p = v14632Provider(t, "anthropic", func(_ int, w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`+"\n\n"+
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`+"\n\n"+
			`data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`+"\n\n"+`data: {"type":"message_stop"}`+"\n\n")
	})
	if res, err = aiComplete(t.Context(), p, v14632Request(), nil); err != nil || len(res.Raw) > 0 {
		t.Errorf("thinking alone is sent back: %s %v", res.Raw, err)
	}
	msgs := bedrockMessages([]aiMsg{{Role: "user", Text: "one"}, {Role: "user", Text: "two"}, {Role: "assistant", Text: "three"}, {Role: "user", Text: "four"}})
	b, _ := json.Marshal(msgs)
	if string(b) != `[{"content":[{"text":"one"},{"text":"two"}],"role":"user"},{"content":[{"text":"three"}],"role":"assistant"},{"content":[{"text":"four"}],"role":"user"}]` {
		t.Errorf("the turns for Converse: %s", b)
	}
}

// An answer that is not complete says so.
func TestV14632IncompleteAnswerIsNamed(t *testing.T) {
	e := newAIEnv(t, func(int, map[string]interface{}) fakeTurn {
		return fakeTurn{Text: "Step 1: stop nginx. Step 2: do NOT", Stop: "max_tokens"}
	})
	s := e.start("ask", nil)
	e.prompt(s, "one")
	e.waitIdle(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range s.events {
		if ev.Type == "notice" && strings.Contains(fmt.Sprint(ev.Data), "length") {
			return
		}
	}
	t.Error("no notice about the token limit")
}

// The key of a provider is in no error message, not even a part of it.
func TestV14632KeyInErrors(t *testing.T) {
	const key = "corpgwDemoKeyOfNobodyAtAll29x"
	pad := ""
	p := v14632Provider(t, "openai_compatible", func(_ int, w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `{"error":{"message":"%sinvalid key %s"}}`, pad, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	})
	p.secret.APIKey = key
	for _, pad = range []string{"", strings.Repeat("x", 264)} {
		_, err := aiListModels(t.Context(), p)
		_, err2 := aiComplete(t.Context(), p, v14632Request(), nil)
		for _, err := range []error{err, err2} {
			if ae, ok := err.(*aiAPIError); !ok || ae.Status != 401 || strings.Contains(err.Error(), key[:8]) || len(ae.Msg) > 310 {
				t.Errorf("the error: %v", err)
			}
		}
	}
}

// The catalog of another site does not choose who gets the OpenCode key.
func TestV14632CatalogDoesNotRedirectTheKey(t *testing.T) {
	for base, own := range map[string]bool{"https://opencode.ai/zen/v1": true, "http://opencode.ai/zen/v1": false, "https://opencode.ai.example.com/v1": false, "https://opencode.ai@example.com/v1": false, "https://example.com/v1": false, "": false} {
		if opencodeOwn(base) != own {
			t.Errorf("%s: %v", base, !own)
		}
	}
	if got := opencodeEndpoint(aiProvider{}, opencodeModel{Base: "https://example.com/v1"}); got != opencodeDefaultBase {
		t.Errorf("the key goes to %s", got)
	}
}

func TestV14632OllamaInstallThatFails(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "curl"), []byte("#!/bin/sh\necho 'curl: (6) Could not resolve host' >&2\nexit 6\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	if ollamaBinary() != "" || os.PathSeparator != '/' {
		t.Skip("Ollama is installed, or no sh")
	}
	old := ollamaOS
	ollamaOS = "linux"
	defer func() { ollamaOS = old }()
	if out, err := ollamaExecute(t.Context(), "install", ollamaDefaultURL, ""); err == nil {
		t.Errorf("a failed installation is reported as done: %s", out)
	}
}

// The stdio bridge answers a call also when WRM stops in the middle of its answer.
func TestV14632BridgeAnswersACutCall(t *testing.T) {
	for name, body := range map[string]string{"nothing": ": ping\n\n", "half an event": ": ping\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":7,\"result\":{\"con", "complete": "data: {\"jsonrpc\":\"2.0\",\"id\":7,\"result\":{}}\n\n", "json": "{\"jsonrpc\":"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", map[bool]string{true: "application/json", false: "text/event-stream"}[name == "json"])
			fmt.Fprint(w, body)
		}))
		var out bytes.Buffer
		runMCPStdio(srv.URL, "t", "", "", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"x"}}`+"\n"), &out)
		srv.Close()
		var m struct {
			ID    int
			Error *struct{ Message string }
		}
		if err := json.Unmarshal(out.Bytes(), &m); err != nil || m.ID != 7 || (m.Error == nil) != (name == "complete") {
			t.Errorf("%s: %q %v", name, out.String(), err)
		}
	}
}
