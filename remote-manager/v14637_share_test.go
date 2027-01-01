package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func v14637Role(t *testing.T, c *testClient, share ShareLink) string {
	t.Helper()
	var v struct {
		Me struct {
			Role string `json:"role"`
		} `json:"me"`
	}
	if code := c.jsonDo("GET", "/api/share/"+share.Token, nil, &v); code != 200 {
		t.Fatalf("open the share: %d", code)
	}
	return v.Me.Role
}

// A role given to somebody in a share ends when they become a member with a role of their own.
func TestV14637MemberRoleReplacesOverride(t *testing.T) {
	srv := newTestServer(t)
	owner, mate := newTestUser(t, srv, "v14637-owner", false), newTestUser(t, srv, "v14637-mate", false)
	pkey := "u:" + strconv.Itoa(mate.userID)
	sshAddr := startTestSSHServer(t)
	connID := owner.addConnection("v14637 share", sshAddr)
	for name, lower := range map[string]func(base string, pid int) int{
		"the share dialog": func(base string, _ int) int {
			return owner.jsonDo("PUT", base, map[string]interface{}{"members": []map[string]interface{}{{"user_id": mate.userID, "role": RoleObserver}}}, nil)
		},
		"a new member": func(base string, _ int) int {
			return owner.jsonDo("POST", base+"/members", map[string]interface{}{"user_id": mate.userID, "role": RoleObserver}, nil)
		},
	} {
		share := mustShare(t, owner.userID, "users", RoleViewer, "")
		polExec(t, `INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, share.ID, connID)
		base := "/api/shares/" + itoa(share.ID)
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/share/"+share.Token,
			http.Header{"Origin": {srv.URL}, "Cookie": {mate.cookie.Name + "=" + mate.cookie.Value}})
		if err != nil {
			t.Fatal(err)
		}
		defer ws.Close()
		var pid int
		waitUntil(t, "the seat", func() bool {
			db.QueryRow(`SELECT id FROM share_participants WHERE share_id=? AND pkey=?`, share.ID, pkey).Scan(&pid)
			return pid > 0
		})
		if code := owner.jsonDo("PUT", base+"/participants/"+itoa(pid), map[string]interface{}{"role": RoleModerator}, nil); code != 200 {
			t.Fatalf("%s: moderator: %d", name, code)
		}
		if r := v14637Role(t, mate, share); r != RoleModerator {
			t.Fatalf("%s: a role for somebody who is no member: %s", name, r)
		}
		terminal := mate.openTerminalQ(connID, "&share_token="+share.Token)
		terminal.waitFor("$ ")

		if code := lower(base, pid); code != 200 {
			t.Fatalf("%s: %d", name, code)
		}
		if r := v14637Role(t, mate, share); r != RoleObserver {
			t.Errorf("%s: added as an observer, but %s", name, r)
		}
		ltEnded(t, name, terminal)
		for { // the room says it at once
			var m map[string]interface{}
			if err := ws.ReadJSON(&m); err != nil {
				t.Fatalf("%s: no new role in the room: %v", name, err)
			}
			if m["type"] == "role" && m["role"] == RoleObserver {
				break
			}
		}
		// a role chosen for the participant is now the member's role, up and down
		for _, role := range []string{RoleOperator, RoleViewer} {
			if code := owner.jsonDo("PUT", base+"/participants/"+itoa(pid), map[string]interface{}{"role": role}, nil); code != 200 || v14637Role(t, mate, share) != role {
				t.Errorf("%s: participant to %s: %d", name, role, code)
			}
		}
	}
}

// Overrides of members that are in the database already have no effect, and the start clears them.
func TestV14637OldOverrides(t *testing.T) {
	srv := newTestServer(t)
	owner, mate, guest := newTestUser(t, srv, "v14637-owner2", false), newTestUser(t, srv, "v14637-mate2", false), newTestUser(t, srv, "v14637-guest2", false)
	share := mustShare(t, owner.userID, "users", RoleViewer, "")
	old := func() {
		for _, c := range []*testClient{mate, guest} {
			polExec(t, `INSERT INTO share_participants (share_id, pkey, user_id, name, role, first_seen, last_seen) VALUES (?,?,?,'x','moderator','x','x')
				ON CONFLICT(share_id, pkey) DO UPDATE SET role='moderator'`, share.ID, "u:"+strconv.Itoa(c.userID), c.userID)
		}
	}
	polExec(t, `INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, mate.userID, RoleObserver)
	override := func(c *testClient) (role string) {
		db.QueryRow(`SELECT role FROM share_participants WHERE share_id=? AND pkey=?`, share.ID, "u:"+strconv.Itoa(c.userID)).Scan(&role)
		return role
	}
	old()
	if r := v14637Role(t, mate, share); r != RoleObserver {
		t.Errorf("a member with an old override: %s", r)
	}
	if r := v14637Role(t, guest, share); r != RoleModerator {
		t.Errorf("somebody who is no member keeps the role they got: %s", r)
	}
	for _, p := range shareParticipants(share) {
		if want := map[bool]string{true: RoleObserver, false: RoleModerator}[p["member"] == true]; p["role"] != want {
			t.Errorf("the list shows %v, want %s", p, want)
		}
	}
	if code := owner.jsonDo("PUT", "/api/shares/"+itoa(share.ID)+"/members/"+itoa(mate.userID), map[string]interface{}{"role": RoleViewer}, nil); code != 200 ||
		v14637Role(t, mate, share) != RoleViewer || override(mate) != "" {
		t.Errorf("role of a member: %d, override %q", code, override(mate))
	}
	old()
	for i := 0; i < 2; i++ {
		mustExec(clearMemberRoleOverrides)
		if override(mate) != "" || override(guest) != RoleModerator {
			t.Errorf("start %d: member %q, other %q", i, override(mate), override(guest))
		}
	}
}

func TestV14637CredentialForMorePeopleIsConfirmed(t *testing.T) {
	keepJIT(t)
	setSetting("require_step_up", "0") // it asks whatever the policy says
	srv := newTestServer(t)
	a, b, c := newTestUser(t, srv, "v14637-cred-a", true), newTestUser(t, srv, "v14637-cred-b", false), newTestUser(t, srv, "v14637-cred-c", false)
	var key struct {
		ID int `json:"id"`
	}
	if code := a.jsonDo("POST", "/api/keys", map[string]interface{}{"name": "v14637", "generate": map[string]interface{}{"type": "ed25519"}}, &key); key.ID == 0 {
		t.Fatalf("key: %d", code)
	}
	for _, login := range []map[string]interface{}{{"password": "vault-pw-14637"}, {"key_id": key.ID}} {
		put := func(id int, more map[string]interface{}) (int, string) {
			body := map[string]interface{}{"name": "v14637 cred", "username": "root", "hosts": "10.1.2.3"}
			if k, ok := login["key_id"]; ok {
				body["key_id"] = k
			}
			for k, v := range more {
				body[k] = v
			}
			var out struct {
				StepUp bool   `json:"step_up"`
				Action string `json:"action"`
			}
			polExec(t, `UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, a.userID)
			code := a.jsonDo("PUT", "/api/credentials/"+itoa(id), body, &out)
			if out.StepUp && out.Action != "saved_secret_share" {
				t.Errorf("the dialog is for %q", out.Action)
			}
			return code, out.Action
		}
		body := map[string]interface{}{"name": "v14637 cred", "username": "root", "hosts": "10.1.2.3", "grants": []int{b.userID}}
		for k, v := range login {
			body[k] = v
		}
		var cr struct {
			ID int `json:"id"`
		}
		if code := a.jsonDo("POST", "/api/credentials", body, &cr); code != 200 {
			t.Fatalf("new credential: %d", code)
		}
		want := func(what string, code int, grants int, more map[string]interface{}) {
			t.Helper()
			if got, _ := put(cr.ID, more); got != code {
				t.Errorf("%v, %s: %d, want %d", login, what, got, code)
			}
			var n int
			db.QueryRow(`SELECT COUNT(*)+(SELECT 10*shared_all FROM credentials WHERE id=?1) FROM credential_grants WHERE credential_id=?1`, cr.ID).Scan(&n)
			if n != grants {
				t.Errorf("%v, %s: shared with %d, want %d", login, what, n, grants)
			}
		}
		want("another name", 200, 1, map[string]interface{}{"name": "renamed", "grants": []int{b.userID}})
		want("one more person", 403, 1, map[string]interface{}{"grants": []int{b.userID, c.userID}})
		want("everybody", 403, 1, map[string]interface{}{"shared_all": true})
		want("nobody", 200, 0, map[string]interface{}{"grants": []int{}})
		want("a person again", 403, 0, map[string]interface{}{"grants": []int{b.userID}})
		if login["password"] != nil {
			want("with the password", 200, 1, map[string]interface{}{"grants": []int{b.userID}, "password": "vault-pw-14637"})
		}
		confirmStepUp(a)
		body["grants"] = []int{b.userID, c.userID}
		delete(body, "password")
		if code := a.jsonDo("PUT", "/api/credentials/"+itoa(cr.ID), body, nil); code != 200 {
			t.Errorf("confirmed: %d", code)
		}
	}
}

func TestV14637FolderDepthOfShareMembers(t *testing.T) {
	srv := newTestServer(t)
	owner, op := newTestUser(t, srv, "v14637-fo", false), newTestUser(t, srv, "v14637-fop", false)
	res, err := db.Exec(`INSERT INTO folders (name, user_id) VALUES ('root', ?)`, owner.userID)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := res.LastInsertId()
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	polExec(t, `INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, f)
	polExec(t, `INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, op.userID, RoleOperator)
	polExec(t, `UPDATE share_links SET allow_edit=1 WHERE id=?`, share.ID)
	p, depth, code := int(f), 1, 0
	for ; depth < 2*folderMaxDepth; depth++ {
		var v struct{ ID int }
		if code = op.jsonDo("POST", "/api/share-team/"+share.Token+"/folders", map[string]interface{}{"name": "d", "parent_id": p}, &v); code != 201 {
			break
		}
		p = v.ID
	}
	if depth != folderMaxDepth || code != 400 {
		t.Errorf("%d nested folders, then %d; the limit is %d", depth, code, folderMaxDepth)
	}
	// a folder beside the deep ones is still possible
	if code := op.jsonDo("POST", "/api/share-team/"+share.Token+"/folders", map[string]interface{}{"name": "beside", "parent_id": f}, nil); code != 201 {
		t.Errorf("another folder: %d", code)
	}
}
