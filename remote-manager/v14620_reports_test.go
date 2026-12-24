package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// TestAuditReports covers #287: inventory, activity and incident for administrators and
// auditors only, complete, limited to what was asked for and without secrets.
func TestAuditReports(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "rep-admin", true)
	aud := newTestUser(t, srv, "rep-auditor", false)
	owner := newTestUser(t, srv, "rep-owner", false)
	op := newTestUser(t, srv, "rep-operator", false)
	gone := newTestUser(t, srv, "rep-disabled", false)
	setRole(t, aud.userID, userRoleAuditor)
	exec := func(q string, args ...interface{}) int {
		t.Helper()
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	exec(`UPDATE users SET disabled=1 WHERE id=?`, gone.userID)
	const secret = "TOP-SECRET-VALUE"
	conn, other := owner.addConnection("rep-api", "rep-api.example.com"), owner.addConnection("rep-db", "rep-db.example.com")
	exec(`UPDATE connections SET password=?, notes=? WHERE id=?`, encryptValue(secret), secret, conn)
	exec(`INSERT INTO ssh_keys (user_id, name, key_type, private_key, fingerprint) VALUES (?,'rep-key','ed25519',?,'SHA256:demo')`, owner.userID, secret)
	cred := exec(`INSERT INTO credentials (owner_id, name, username, password) VALUES (?,'rep-cred','svc',?)`, owner.userID, secret)
	exec(`INSERT INTO credential_grants (credential_id, user_id) VALUES (?,?)`, cred, op.userID)
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	exec(`INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, share.ID, conn)
	exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, op.userID, RoleOperator)
	exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, gone.userID, RoleOperator)
	at := func(day, hour int) string {
		return time.Date(2026, 3, day, hour, 0, 0, 0, time.UTC).Format(time.RFC3339)
	}
	session := func(uid, start, end string, user *testClient, id int) int {
		return exec(`INSERT INTO terminal_sessions (uid, user_id, username, conn_id, conn_name, host, protocol, started_at, ended_at, status) VALUES (?,?,?,?,'rep-api','rep-api.example.com','ssh',?,?,'closed')`,
			uid, user.userID, usernameOf(user.userID), id, start, end)
	}
	rec := session("rep-1", at(2, 8), at(2, 10), op, conn)
	session("rep-2", at(1, 23), at(2, 1), op, conn) // started the day before, still open on day 2
	session("rep-3", at(5, 8), at(5, 9), op, conn)
	session("rep-4", at(2, 8), at(2, 9), op, other)
	session("rep-5", at(2, 8), at(2, 9), owner, 999999) // a connection that was deleted
	exec(`INSERT INTO session_recordings (session_id, format, path, created_at) VALUES (?,'asciicast','/private/path.cast',?)`, rec, at(2, 10))
	exec(`INSERT INTO file_transfers (ts, user_id, username, direction, dst_conn_id, dst_host, dst_path, size_bytes) VALUES (?,?,?,'upload',?,'rep-api.example.com','=cmd()',12)`, at(2, 9), op.userID, usernameOf(op.userID), conn)
	exec(`INSERT INTO file_edits (ts, user_id, username, conn_id, conn_name, path, added, diff) VALUES (?,?,?,?,'rep-api','/etc/demo.conf',3,?)`, at(2, 9), op.userID, usernameOf(op.userID), conn, secret)
	exec(`INSERT INTO audit_log (ts, user_id, username, action, target, conn_id) VALUES (?,?,?,'connection.updated','rep-api',?)`, at(2, 9), op.userID, usernameOf(op.userID), conn)

	base := "/api/admin/reports/"
	for _, u := range []*testClient{owner, op} {
		for _, p := range []string{"options", "inventory", "activity?user=1", "incident?conn=" + itoa(conn)} {
			if code := u.jsonDo("GET", base+p, nil, nil); code != 403 {
				t.Fatalf("a user read %s: %d", p, code)
			}
		}
	}
	report := func(c *testClient, path string) map[string][]map[string]interface{} {
		t.Helper()
		var rep auditReport
		if code := c.jsonDo("GET", base+path, nil, &rep); code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
		if strings.Contains(string(jsonMarshal(rep)), secret) || strings.Contains(string(jsonMarshal(rep)), "/private/path") {
			t.Fatalf("%s holds a secret", path)
		}
		out := map[string][]map[string]interface{}{}
		for _, s := range rep.Sections {
			out[s.Key] = []map[string]interface{}{}
			for _, row := range s.Rows {
				if len(row) != len(s.Columns) {
					t.Fatalf("%s: %d cells for %d columns", s.Key, len(row), len(s.Columns))
				}
				m := map[string]interface{}{}
				for i, c := range s.Columns {
					m[c.Key] = row[i]
				}
				out[s.Key] = append(out[s.Key], m)
			}
		}
		return out
	}
	find := func(rows []map[string]interface{}, want map[string]interface{}) int {
		n := 0
		for _, r := range rows {
			ok := true
			for k, v := range want {
				ok = ok && fmt.Sprint(r[k]) == fmt.Sprint(v)
			}
			if ok {
				n++
			}
		}
		return n
	}
	type m = map[string]interface{}
	opName, ownerName, goneName := usernameOf(op.userID), usernameOf(owner.userID), usernameOf(gone.userID)

	inv := report(aud, "inventory")
	if find(inv["users"], m{"user": goneName, "status": "disabled"}) != 1 || find(inv["signins"], m{"user": opName}) == 0 {
		t.Fatalf("accounts: %v", inv["users"])
	}
	if find(inv["access"], m{"user": ownerName, "server": "rep-db", "through": "own"}) != 1 ||
		find(inv["access"], m{"user": opName, "server": "rep-api", "role": RoleOperator}) != 1 ||
		find(inv["access"], m{"user": opName, "server": "rep-db"}) != 0 || find(inv["access"], m{"user": goneName}) != 0 {
		t.Fatalf("access: %v", inv["access"])
	}
	if find(inv["secrets"], m{"user": ownerName, "name": "rep-key", "kind": "ssh key"}) != 1 || find(inv["secrets"], m{"user": opName, "name": "rep-cred"}) != 1 {
		t.Fatalf("keys: %v", inv["secrets"])
	}

	act := report(admin, "activity?user="+itoa(op.userID)+"&from=2026-03-02&to=2026-03-02")
	if len(act["sessions"]) != 3 || find(act["sessions"], m{"duration": 7200, "recording": rec}) != 1 || find(act["files"], m{"direction": "upload"}) != 1 ||
		find(act["edits"], m{"path": "/etc/demo.conf"}) != 1 || find(act["events"], m{"event": "connection.updated"}) != 1 {
		t.Fatalf("activity: %v", act)
	}
	if find(act["servers"], m{"server": "rep-api", "sessions": 3, "total": 7200 + 7200 + 3600}) != 1 {
		t.Fatalf("time per server: %v", act["servers"])
	}

	inc := report(aud, "incident?conn="+itoa(conn)+"&from=2026-03-02&to=2026-03-02")
	if len(inc["sessions"]) != 2 || len(inc["files"]) != 1 || len(inc["edits"]) != 1 || len(inc["events"]) != 1 {
		t.Fatalf("incident: %v", inc)
	}
	if find(inc["access"], m{"user": opName}) != 1 || find(inc["access"], m{"server": "rep-db"}) != 0 {
		t.Fatalf("incident access: %v", inc["access"])
	}
	if two := report(aud, "incident?conn="+itoa(conn)+","+itoa(other)+"&from=2026-03-02&to=2026-03-02"); len(two["sessions"]) != 3 || len(two["files"]) != 1 {
		t.Fatalf("two servers: %v", two)
	}
	if del := report(aud, "incident?conn=999999"); len(del["sessions"]) != 1 {
		t.Fatalf("deleted connection: %v", del)
	}
	for _, bad := range []string{"incident", "incident?conn=x", "activity", "activity?user=x", "activity?user=1&from=yesterday", "inventory?format=csv&section=x"} {
		if code := admin.jsonDo("GET", base+bad, nil, nil); code != 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}

	// CSV: one table, formulas neutralised, and every report is in the audit log.
	res := admin.do("GET", base+"incident?conn="+itoa(conn)+"&format=csv&section=files", nil, "")
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(string(raw), "time_utc,user,direction") || !strings.Contains(string(raw), "'=cmd()") {
		t.Fatalf("CSV: %d %s", res.StatusCode, raw)
	}
	var made, exported int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='admin.report' AND user_id=?`, aud.userID).Scan(&made)
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='admin.report_export' AND user_id=?`, admin.userID).Scan(&exported)
	if made != 4 || exported != 1 {
		t.Fatalf("audit entries: %d %d", made, exported)
	}

	var opts struct {
		Users       []struct{ Username string }
		Connections []struct {
			ID      int
			Deleted bool
		}
	}
	if code := aud.jsonDo("GET", base+"options", nil, &opts); code != 200 {
		t.Fatal(code)
	}
	deleted := false
	for _, c := range opts.Connections {
		deleted = deleted || c.ID == 999999 && c.Deleted
	}
	if !deleted || len(opts.Users) < 5 {
		t.Fatalf("options: %+v", opts)
	}
}

// TestReportAccessMatchesShares compares the access list with what resolveShareAccessCtx
// decides, for every kind of share, role, team, ban and account.
func TestReportAccessMatchesShares(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "rac-admin", true)
	owner := newTestUser(t, srv, "rac-owner", false)
	names := []string{"direct", "both", "observer", "raised", "banned", "badrole", "teamban", "teamrole", "twoteams", "outsider", "auditor", "off", "stopped"}
	users := map[string]int{}
	exec := func(q string, args ...interface{}) int {
		t.Helper()
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	for _, n := range names {
		users[n] = newTestUser(t, srv, "rac-"+n, false).userID
	}
	setRole(t, users["auditor"], userRoleAuditor)
	exec(`UPDATE users SET disabled=1 WHERE id=?`, users["off"])
	exec(`UPDATE users SET sso_only=1 WHERE id=?`, users["stopped"])
	ops := exec(`INSERT INTO teams (name, created_at) VALUES ('rac-ops',?)`, nowRFC())
	watch := exec(`INSERT INTO teams (name, created_at) VALUES ('rac-watch',?)`, nowRFC())
	for _, n := range []string{"both", "observer", "teamban", "teamrole", "twoteams", "stopped"} {
		exec(`INSERT INTO team_members (team_id, user_id, added_at) VALUES (?,?,?)`, ops, users[n], nowRFC())
	}
	exec(`INSERT INTO team_members (team_id, user_id, added_at) VALUES (?,?,?)`, watch, users["twoteams"], nowRFC())

	conns := map[int]ShareLink{}
	for _, mode := range []string{"members", "users", "link"} {
		for _, guest := range []string{RoleObserver, RoleViewer, RoleModerator, "nonsense"} {
			for _, state := range []string{"", "paused", "expired"} {
				sh := mustShare(t, owner.userID, mode, RoleViewer, "")
				exec(`UPDATE share_links SET guest_role=? WHERE id=?`, guest, sh.ID)
				switch state {
				case "paused":
					exec(`UPDATE share_links SET active=0 WHERE id=?`, sh.ID)
				case "expired":
					exec(`UPDATE share_links SET expires_at=? WHERE id=?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), sh.ID)
				}
				id := owner.addConnection("rac-"+itoa(sh.ID), "rac.example.com")
				exec(`INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, sh.ID, id)
				for n, role := range map[string]string{"direct": RoleViewer, "both": RoleViewer, "observer": RoleObserver, "banned": RoleOperator, "badrole": "nonsense", "auditor": RoleOperator, "off": RoleOperator, "stopped": RoleOperator} {
					exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, sh.ID, users[n], role)
				}
				exec(`INSERT INTO share_teams (share_id, team_id, role) VALUES (?,?,?)`, sh.ID, ops, RoleOperator)
				exec(`INSERT INTO share_teams (share_id, team_id, role) VALUES (?,?,?)`, sh.ID, watch, RoleObserver)
				for n, role := range map[string]string{"raised": RoleModerator, "teamrole": RoleObserver, "outsider": ""} {
					exec(`INSERT INTO share_participants (share_id, pkey, role) VALUES (?,?,?)`, sh.ID, "u:"+itoa(users[n]), role)
				}
				for _, n := range []string{"banned", "teamban"} {
					exec(`INSERT INTO share_participants (share_id, pkey, banned) VALUES (?,?,1)`, sh.ID, "u:"+itoa(users[n]))
				}
				sh, err := getShareByID(sh.ID)
				if err != nil {
					t.Fatal(err)
				}
				conns[id] = sh
			}
		}
	}

	compare := func(when string) {
		t.Helper()
		list, err := reportUsers()
		if err != nil {
			t.Fatal(err)
		}
		for id, sh := range conns {
			s, err := reportServers(list, []int{id}, reportRowsCSV)
			if err != nil {
				t.Fatal(err)
			}
			listed, everybody := map[string]string{}, ""
			for _, row := range s.Rows {
				if name := row[0].(string); strings.HasPrefix(name, "*") {
					everybody = row[6].(string)
				} else if listed[name] != "" {
					t.Fatalf("%s: %s is listed twice", when, name)
				} else {
					listed[name] = row[6].(string)
				}
			}
			for _, n := range names {
				want := ""
				stopped, err := readAccountStopped(users[n])
				if err != nil {
					t.Fatal(err)
				}
				if a, no := resolveShareAccessCtx(sh, accessCtx{UserID: users[n]}); no == nil && a.UserID > 0 && !stopped && n != "auditor" && roleCan(a.Role, PermFilesRead) {
					want = a.Role
				}
				got := listed["rac-"+n]
				if got == "" && n != "banned" && n != "teamban" && n != "auditor" && !stopped && want == everybody {
					got = everybody // in the row for everybody
				}
				if got != want {
					t.Errorf("%s, mode %s, guest %s, active %v: %s is %q in the report and %q for the server", when, sh.AccessMode, sh.GuestRole, sh.Active, n, got, want)
				}
			}
		}
	}
	compare("normal")
	reportSetting(t, "allow_link_shares", "0")
	compare("without links")
	exec(`UPDATE users SET sso_only=1 WHERE id=?`, owner.userID)
	compare("owner stopped")

	// Just-in-time rules count only while they are switched on.
	exec(`UPDATE users SET sso_only=0 WHERE id=?`, owner.userID)
	conn := admin.addConnection("rac-jit", "rac-jit.example.com")
	exec(`INSERT INTO access_rules (scope_kind, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner, created_by, created_at) VALUES ('connection',?,0,'operators',60,60,0,1,?,?)`, itoa(conn), admin.userID, nowRFC())
	for value, want := range map[string]string{"0": "", "1": "required"} {
		reportSetting(t, "jit_enabled", value)
		list, _ := reportUsers()
		s, err := reportServers(list, []int{conn}, 10)
		if err != nil || len(s.Rows) != 1 || s.Rows[0][7] != want {
			t.Fatalf("jit_enabled=%s: %v %v", value, s.Rows, err)
		}
	}
}

// TestReportIncidentAfterDelete: what is recorded about a connection stays in the report when
// it is gone, also entries about several connections and about its host key. A new account
// with an old name does not take over the old one's history.
func TestReportIncidentAfterDelete(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "rid-admin", true)
	id, other := admin.addConnection("rid-one", "rid-one.example.com:2200"), admin.addConnection("rid-two", "rid-two.example.com:2200")
	auditLog(nil, admin.userID, "hostkey.mismatch", "rid-one.example.com:2200", nil)
	auditLog(nil, admin.userID, "hostkey.mismatch", "rid-two.example.com:2200", nil)
	auditLogRef(nil, admin.userID, "rid-admin", "web.open", "rid-one", map[string]string{"url": "https://rid-one.example.com/?token=TOP-SECRET"}, auditRef{ConnID: id})
	events := func(path string) map[string]int {
		t.Helper()
		var rep auditReport
		if code := admin.jsonDo("GET", "/api/admin/reports/"+path, nil, &rep); code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
		if strings.Contains(string(jsonMarshal(rep)), "TOP-SECRET") {
			t.Fatal("the token of a web address is in the report")
		}
		out := map[string]int{}
		for _, s := range rep.Sections {
			if s.Key == "events" {
				for _, r := range s.Rows {
					out[r[2].(string)]++
				}
			}
		}
		return out
	}
	if got := events("incident?conn=" + itoa(id)); got["hostkey.mismatch"] != 1 || got["web.open"] != 1 {
		t.Fatalf("before: %v", got)
	}
	if code := admin.jsonDo("DELETE", "/api/connections/"+itoa(id), nil, nil); code != 200 {
		t.Fatal(code)
	}
	if got := events("incident?conn=" + itoa(id)); got["connection.deleted"] != 1 || got["hostkey.mismatch"] != 1 {
		t.Fatalf("after: %v", got)
	}
	if got := events("incident?conn=" + itoa(other)); got["connection.deleted"] != 0 {
		t.Fatalf("another connection: %v", got)
	}
	var opts struct {
		Users []struct {
			ID      int
			Deleted bool
		}
		Connections []struct {
			ID      int
			Name    string
			Deleted bool
		}
	}
	old := newTestUser(t, srv, "rid-same", false)
	auditLog(nil, old.userID, "demo.old", "", nil)
	name := usernameOf(old.userID)
	if _, err := db.Exec(`DELETE FROM users WHERE id=?`, old.userID); err != nil {
		t.Fatal(err)
	}
	fresh := newTestUser(t, srv, "rid-new", false)
	if _, err := db.Exec(`UPDATE users SET username=? WHERE id=?`, name, fresh.userID); err != nil {
		t.Fatal(err)
	}
	if fresh.userID != old.userID && events("activity?user=" + itoa(fresh.userID))["demo.old"] != 0 || events("activity?user=" + itoa(old.userID))["demo.old"] != 1 {
		t.Fatal("the history of two accounts with one name is mixed")
	}
	if code := admin.jsonDo("GET", "/api/admin/reports/options", nil, &opts); code != 200 {
		t.Fatal(code)
	}
	found := 0
	for _, c := range opts.Connections {
		if c.ID == id && c.Deleted && c.Name == "rid-one" {
			found++
		}
	}
	for _, u := range opts.Users {
		if u.ID == old.userID && u.Deleted {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("deleted choices: %d", found)
	}
}

func reportSetting(t *testing.T, key, value string) {
	t.Helper()
	old := getSetting(key)
	if _, err := setSetting(key, value); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting(key, old) })
}
