package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func aiBlastReset(t *testing.T) {
	reset := func() {
		aiBlast.Lock()
		aiBlast.hits, aiBlast.alerted = map[int][]aiBlastHit{}, map[int]time.Time{}
		aiBlast.Unlock()
		setSetting("ai_kill_switch", "0")
	}
	reset()
	t.Cleanup(reset)
}

// Repeated blocked commands of one user turn AI off for that user only; several users in a
// short time throw the kill switch.
func TestV1454AIBurstBlocksOnlyTheUser(t *testing.T) {
	aiBlastReset(t)
	a, b := newMCPEnv(t), newMCPEnv(t)
	open := func(e *mcpEnv) (*mcpTestClient, string) {
		tok, _ := e.pat("read_only", []string{"run_readonly"}, nil)
		c := e.client(tok)
		c.initialize(false)
		return c, c.open("demo-api")
	}
	ca, sa := open(a)
	cb, sb := open(b)
	for i := 0; i < aiBlastLimit; i++ {
		ca.call("run_command", map[string]interface{}{"session_id": sa, "command": fmt.Sprintf("mkfs.ext4 /dev/sd%c", 'b'+i), "reason": "test"})
	}
	if settingBool("ai_kill_switch") {
		t.Fatal("one user switched AI off for everybody")
	}
	if ok, why := mcpUserAllowed(a.user.userID); ok || why != aiBlockedText || mcpSessionOf(sa) != nil {
		t.Fatalf("the user is still allowed: %v %s", ok, why)
	}
	if text, isErr := cb.call("run_command", map[string]interface{}{"session_id": sb, "command": "echo still here", "reason": "test"}); isErr || !strings.Contains(text, "still here") {
		t.Fatalf("the session of another user ended: %v %s", isErr, text)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND target='ai_destructive_burst' AND details LIKE ?`, "%"+usernameOf(a.user.userID)+"%turned off for this user%").Scan(&n)
	if n != 1 || mcpAuditCount("ai.user_blocked", fmt.Sprintf(`"user_id":%d`, a.user.userID)) != 1 {
		t.Fatalf("alerts: %d", n)
	}
	// an administrator turns it on again
	if code, v := a.admin.aiDo("PUT", fmt.Sprintf("/api/admin/ai/users/%d", a.user.userID), map[string]bool{"blocked": false}); code != 200 {
		t.Fatalf("unblock: %d %v", code, v)
	}
	if ok, why := mcpUserAllowed(a.user.userID); !ok {
		t.Fatalf("after the administrator turned it on: %s", why)
	}
	// the third user in a short time: something is wrong with AI itself
	for u := 0; u < aiBlastUsers-1; u++ {
		if settingBool("ai_kill_switch") {
			t.Fatalf("the kill switch is on after %d users", u+1)
		}
		for i := 0; i < aiBlastLimit; i++ {
			aiBlastDestructiveBlock(900001454+u, "ai-burst", 0, "mkfs", fmt.Sprintf("mkfs /dev/sd%d", i))
		}
	}
	if !settingBool("ai_kill_switch") || mcpSessionOf(sb) != nil {
		t.Fatal("several users must throw the kill switch for everybody")
	}
}

// Ending the AI connections of one user keeps the approvals other users gave for later.
func TestV1454AIShutdownKeepsOtherUsersApprovals(t *testing.T) {
	a, b := &aiSession{ID: 1454001, UserID: 900011454}, &aiSession{ID: 1454002, UserID: 900021454}
	keep := func() {
		aiLaterStore.Lock()
		defer aiLaterStore.Unlock()
		for _, s := range []*aiSession{a, b} {
			id := itoa(s.UserID)
			aiLaterStore.open["ai-"+id] = &aiLaterOpen{s: s, a: &aiApproval{ID: "ai-" + id, Expires: time.Now().Add(time.Hour)}}
			aiLaterStore.approved[aiLaterKey(7, s.UserID, 1, "ask\x00p", "k")] = time.Now().Add(time.Hour)
		}
	}
	has := func(s *aiSession) (bool, bool) {
		aiLaterStore.Lock()
		defer aiLaterStore.Unlock()
		_, approved := aiLaterStore.approved[aiLaterKey(7, s.UserID, 1, "ask\x00p", "k")]
		return aiLaterStore.open["ai-"+itoa(s.UserID)] != nil, approved
	}
	t.Cleanup(func() {
		aiLaterForget(func(uid int) bool { return uid == a.UserID || uid == b.UserID })
	})
	keep()
	mcpShutdown(0, "test", func(uid int) bool { return uid == a.UserID })
	if open, approved := has(a); open || approved {
		t.Fatal("the user's own approvals are still kept")
	}
	if open, approved := has(b); !open || !approved {
		t.Fatal("another user's approvals were dropped")
	}
	mcpShutdown(0, "test", nil)
	if open, approved := has(b); open || approved {
		t.Fatal("a shutdown for everybody must drop them all")
	}
}

// Many counters are no way to reset a limit that is in force.
func TestV1454AIRateLimitSurvivesManyKeys(t *testing.T) {
	clean := func() {
		mcpRate.Lock()
		defer mcpRate.Unlock()
		for k := range mcpRate.m {
			if strings.HasPrefix(k, "ai-v1454") {
				delete(mcpRate.m, k)
			}
		}
		mcpRate.swept = time.Time{}
	}
	clean()
	t.Cleanup(clean)
	for i := 0; i < 3; i++ {
		mcpRateOK("ai-v1454", 3, time.Hour)
	}
	mcpRate.Lock()
	old := time.Now().Add(-2 * time.Minute)
	for i := 0; i < 11000; i++ {
		mcpRate.m[fmt.Sprintf("ai-v1454-%d", i)] = &rateWindow{n: 1, start: old, per: time.Minute}
	}
	mcpRate.Unlock()
	if mcpRateOK("ai-v1454", 3, time.Hour) {
		t.Fatal("the limit was reset")
	}
	mcpRate.Lock()
	n := len(mcpRate.m)
	mcpRate.Unlock()
	if n > 10000 {
		t.Fatalf("%d windows kept, the ones that are over must go", n)
	}
}
