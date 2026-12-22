package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Somebody a moderator muted stays muted: by their own "unmute", in a second tab and after a
// new connection. The other browsers stop playing whoever is server_muted.
func TestV1454AIVoiceMuteHolds(t *testing.T) {
	newTestServer(t)
	rm := &room{shareID: -1454, parts: map[string]*participant{}, control: map[string]controlGrant{}, muted: map[string]bool{}}
	req := httptest.NewRequest("GET", "/", nil)
	join := func(pid, role, pkey string) *participant {
		p := &participant{pid: pid, name: pid, send: make(chan outMsg, participantQueue), done: make(chan struct{}), joined: time.Now(),
			sa: &ShareAccess{Role: role, PKey: pkey, Guest: true, Name: pid}, streams: map[string]*screenStream{}}
		rm.parts[pid] = p
		return p
	}
	// messages empties the queue of a participant and returns those of one type.
	messages := func(p *participant, typ string) []string {
		var out []string
		for {
			select {
			case m := <-p.send:
				if s := string(m.data); strings.Contains(s, `"type":"`+typ+`"`) {
					out = append(out, s)
				}
			default:
				return out
			}
		}
	}
	muted := func(pid string) (bool, bool) {
		t.Helper()
		var l []struct {
			PID         string `json:"pid"`
			Muted       bool   `json:"muted"`
			ServerMuted bool   `json:"server_muted"`
		}
		rm.mu.Lock()
		raw := jsonMarshal(rm.participantsLocked())
		rm.mu.Unlock()
		if err := json.Unmarshal(raw, &l); err != nil {
			t.Fatal(err)
		}
		for _, p := range l {
			if p.PID == pid {
				return p.Muted, p.ServerMuted
			}
		}
		t.Fatalf("%s is not in the room", pid)
		return false, false
	}
	mod, loud, tab := join("mod", RoleModerator, "g:aiv-mod"), join("loud", RoleViewer, "g:aiv-loud"), join("tab", RoleViewer, "g:aiv-loud")
	no := false
	rm.handle(loud, &inMsg{Type: "voice-join", Muted: &no}, req)
	rm.handle(mod, &inMsg{Type: "mod", Action: "mute", PID: "loud"}, req)
	for _, p := range []*participant{loud, tab} {
		if len(messages(p, "force-mute")) != 1 {
			t.Errorf("%s was not told about the mute", p.pid)
		}
	}
	check := func(when string, pids ...string) {
		t.Helper()
		for _, pid := range pids {
			if m, s := muted(pid); !m || !s {
				t.Errorf("%s: %s is not muted (%v %v)", when, pid, m, s)
			}
		}
	}
	check("after the mute", "loud", "tab")
	rm.handle(loud, &inMsg{Type: "voice-state", Muted: &no}, req)
	rm.handle(loud, &inMsg{Type: "mod", Action: "unmute", PID: "loud"}, req)
	if len(messages(loud, "error")) != 1 {
		t.Error("the refusal does not say why")
	}
	check("after unmuting themselves", "loud", "tab")
	rm.handle(loud, &inMsg{Type: "mod", Action: "unmute", PID: "tab"}, req)
	check("after unmuting from another tab", "loud", "tab")

	delete(rm.parts, "loud")
	again := join("again", RoleViewer, "g:aiv-loud")
	rm.handle(again, &inMsg{Type: "voice-join", Muted: &no}, req)
	check("after a new connection", "again")
	if len(messages(again, "force-mute")) != 1 {
		t.Error("the new connection was not told that it is muted")
	}
	rm.handle(mod, &inMsg{Type: "mod", Action: "unmute", PID: "again"}, req)
	if m, s := muted("again"); m || s {
		t.Errorf("the moderator could not lift the mute (%v %v)", m, s)
	}
}
