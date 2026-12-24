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
		for _, p := range []string{"options", "inventory", "activity?user=x", "incident?conn=" + itoa(conn)} {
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

	act := report(admin, "activity?user="+opName+"&from=2026-03-02&to=2026-03-02")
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
	for _, bad := range []string{"incident", "incident?conn=x", "activity", "activity?user=x&from=yesterday", "inventory?format=csv&section=x"} {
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
