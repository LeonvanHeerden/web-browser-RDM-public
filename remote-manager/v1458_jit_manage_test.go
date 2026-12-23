package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type a58Grants struct {
	Grants []struct {
		ID         int    `json:"id"`
		Username   string `json:"username"`
		Connection string `json:"connection"`
		Remaining  int    `json:"remaining_seconds"`
	} `json:"grants"`
}

// An approver sees the active access of other people and can end it; nobody else does.
func TestV1458JitGrantsOfOthers(t *testing.T) {
	j := newJ54(t, "a58gr")
	conn := jitTestConn(t, j.user, "a58 gr prod", j54Host(5801), "", nil)
	j.rule("connection", itoa(conn), map[string]interface{}{"approvers": "admins"})
	operator := newTestUser(t, j.user.srv, "a58-gr-operator", false)
	setRole(t, operator.userID, userRoleOperator)
	grant := j.grant(conn)
	list := func(c *testClient) (ids []int) {
		t.Helper()
		var g a58Grants
		if code := c.jsonDo("GET", "/api/access/grants?all=1", nil, &g); code != 200 {
			t.Fatalf("grants: %d", code)
		}
		for _, x := range g.Grants {
			ids = append(ids, x.ID)
			if x.ID == grant.ID && (x.Username == "" || x.Connection != "a58 gr prod" || x.Remaining <= 0) {
				t.Errorf("entry: %+v", x)
			}
		}
		return ids
	}
	if got := list(j.admin); len(got) != 1 || got[0] != grant.ID {
		t.Errorf("the approver sees %v, want [%d]", got, grant.ID)
	}
	if got := append(list(j.user), list(operator)...); len(got) != 0 {
		t.Errorf("the owner of the grant and an operator who may not decide see %v", got)
	}
	active := func() int {
		var p struct {
			Active int `json:"active_grants"`
		}
		j.admin.jsonDo("GET", "/api/access/pending", nil, &p)
		return p.Active
	}
	if n := active(); n != 1 {
		t.Errorf("number for the button: %d", n)
	}
	if code := operator.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", grant.ID), map[string]interface{}{}, nil); code != 403 {
		t.Errorf("revoked by an operator: %d", code)
	}
	if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", grant.ID), map[string]interface{}{}, nil); code != 200 {
		t.Errorf("revoked by an approver: %d", code)
	}
	if got := list(j.admin); len(got) != 0 || active() != 0 {
		t.Errorf("after the revocation: %v", got)
	}
	j.mustRefuse("after the revocation", conn)
}

// A request that nobody decides ends after a week, once, and the requester learns of it.
func TestV1458JitPendingRequestsExpire(t *testing.T) {
	j := newJ54(t, "a58exp")
	conn := jitTestConn(t, j.user, "a58 exp prod", j54Host(5802), "", nil)
	j.rule("connection", itoa(conn), nil)
	old := jitRequestAccess(t, j.user, map[string]interface{}{"conn_id": conn, "reason": "maintenance"})
	young := jitRequestAccess(t, j.user, map[string]interface{}{"conn_id": conn, "reason": "maintenance"})
	now := time.Now()
	at := func(id int, d time.Duration) {
		db.Exec(`UPDATE access_requests SET requested_at=? WHERE id=?`, now.Add(d).UTC().Format(time.RFC3339), id)
	}
	at(old.ID, -jitPendingDays*24*time.Hour-time.Minute)
	at(young.ID, -jitPendingDays*24*time.Hour+time.Minute)
	status := func(id int) string { r, _ := loadAccessRequest(id); return r.Status }
	jitExpireDue(now)
	if status(old.ID) != jitStatusExpired || status(young.ID) != jitStatusPending {
		t.Fatalf("old %s, young %s", status(old.ID), status(young.ID))
	}
	jitExpireDue(now)
	if n := a58AuditOf("access.expire", conn); n != 1 {
		t.Errorf("audit entries: %d", n)
	}
	var told int
	db.QueryRow(`SELECT COUNT(*) FROM user_events WHERE user_id=? AND title='Access request expired'`, j.user.userID).Scan(&told)
	if told != 1 {
		t.Errorf("messages to the requester: %d", told)
	}
	for action, c := range map[string]*testClient{"approve": j.admin, "cancel": j.user} {
		if code := c.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/%s", old.ID, action), map[string]interface{}{}, nil); code != 409 {
			t.Errorf("%s after the end: %d", action, code)
		}
	}
	j.mustRefuse("expired request", conn)
}

// What the approver writes, and the shorter time, reach the requester.
func TestV1458JitNoteToRequester(t *testing.T) {
	j := newJ54(t, "a58note")
	conn := jitTestConn(t, j.user, "a58 note prod", j54Host(5805), "", nil)
	j.rule("connection", itoa(conn), nil)
	for action, want := range map[string]string{
		"approve": "active for 7 minutes. Note: only the restart",
		"deny":    "was denied. Note: only the restart",
	} {
		req := jitRequestAccess(t, j.user, map[string]interface{}{"conn_id": conn, "minutes": 30, "reason": "maintenance"})
		in := map[string]interface{}{"note": " only the restart "}
		if action == "approve" {
			in["minutes"] = 7
		}
		if code := j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/%s", req.ID, action), in, nil); code != 200 {
			t.Fatalf("%s: %d", action, code)
		}
		var body string
		db.QueryRow(`SELECT body FROM user_events WHERE user_id=? ORDER BY id DESC LIMIT 1`, j.user.userID).Scan(&body)
		if !strings.HasSuffix(body, want) {
			t.Errorf("%s: message %q", action, body)
		}
	}
}

// The rule form offers names, and says what a rule protects besides the connections it names.
func TestV1458JitRuleFormNames(t *testing.T) {
	j := newJ54(t, "a58names")
	folder := func(name string, parent interface{}) int {
		t.Helper()
		var f struct {
			ID int `json:"id"`
		}
		if code := j.user.jsonDo("POST", "/api/folders", map[string]interface{}{"name": name, "parent_id": parent}, &f); code != 200 && code != 201 || f.ID == 0 {
			t.Fatalf("folder: %d", code)
		}
		return f.ID
	}
	top := folder("a58 sites", nil)
	sub := folder("a58 north", top)
	prod := jitTestConn(t, j.user, "a58 names prod", j54Host(5803), "", &sub)
	second := jitTestConn(t, j.user, "a58 names same server", j54Host(5803), "a58-names-tag", nil)
	behind := jitTestConn(t, j.user, "a58 names behind", j54Host(5804), "", nil)
	db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, prod, behind)

	var choices struct {
		Connections, Folders, Owners []jitChoice
		Tags                         []string
	}
	if code := j.user.jsonDo("GET", "/api/admin/access-rules/choices", nil, nil); code != 403 {
		t.Errorf("choices for a user: %d", code)
	}
	if code := j.admin.jsonDo("GET", "/api/admin/access-rules/choices", nil, &choices); code != 200 {
		t.Fatalf("choices: %d", code)
	}
	find := func(list []jitChoice, id int) (c jitChoice) {
		for _, x := range list {
			if x.ID == id {
				return x
			}
		}
		return c
	}
	owner := usernameOf(j.user.userID)
	if c := find(choices.Connections, prod); c.Name != "a58 names prod" || c.Host != j54Host(5803) || c.Owner != owner {
		t.Errorf("connection: %+v", c)
	}
	if f := find(choices.Folders, sub); f.Name != "a58 sites / a58 north" || f.Owner != owner {
		t.Errorf("folder: %+v", f)
	}
	if o := find(choices.Owners, j.user.userID); o.Name != owner || find(choices.Owners, j.admin.userID).ID != 0 {
		t.Errorf("owners: %+v", choices.Owners)
	}

	if !slices.Contains(choices.Tags, "a58-names-tag") {
		t.Errorf("tags: %v", choices.Tags)
	}

	rule := j.rule("folder", itoa(top), nil)
	var preview struct {
		Connections, Also []jitChoice
	}
	if code := j.admin.jsonDo("GET", fmt.Sprintf("/api/admin/access-rules/preview?scope_kind=folder&scope_value=%d", top), nil, &preview); code != 200 {
		t.Fatalf("preview: %d", code)
	}
	if len(preview.Connections) != 1 || preview.Connections[0].ID != prod {
		t.Errorf("covered: %+v", preview.Connections)
	}
	if len(preview.Also) != 2 || find(preview.Also, second).ID == 0 || find(preview.Also, behind).ID == 0 {
		t.Errorf("also protected: %+v", preview.Also)
	}
	j.mustRefuse("another connection to the server", second)
	j.mustRefuse("a connection behind it", behind)
	var rules []accessRule
	j.admin.jsonDo("GET", "/api/admin/access-rules", nil, &rules)
	at := slices.IndexFunc(rules, func(r accessRule) bool { return r.ID == rule.ID })
	if at < 0 || rules[at].ScopeName != "a58 sites" || rules[at].Covered != 1 || rules[at].CoveredAlso != 2 {
		t.Errorf("rule in the list: %d of %+v", at, rules)
	}
	if got := jitRequestTarget(accessRequest{ScopeKind: jitScopeFolder, ScopeValue: itoa(top)}); !strings.Contains(got, "a58 sites") {
		t.Errorf("name in messages: %q", got)
	}
}
