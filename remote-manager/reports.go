package main

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ─── AUDIT REPORTS (#287, v14.62.0) ──────────────────
//
// Three reports for administrators and security auditors, made from what WRM already keeps:
//
//	inventory – who has an account, where they are signed in, and what they can reach now
//	activity  – what one user did in a period
//	incident  – everything recorded about chosen connections in a period
//
// A report is a list of tables with typed columns, so the page, the CSV files and the printed
// form show the same data. No report reads a password, a key or a token: the queries name
// their columns, and the details of audit entries were redacted when they were written.
//
//	GET /api/admin/reports/options                              users and connections to choose from
//	GET /api/admin/reports/inventory
//	GET /api/admin/reports/activity?user=NAME&from=&to=
//	GET /api/admin/reports/incident?conn=1,2&from=&to=
//	    …&format=csv&section=KEY                                one table as a CSV file

const (
	reportRows    = 5000   // rows of a table on the page
	reportRowsCSV = 100000 // rows of a table in a CSV file
	reportMaxConn = 200
)

type reportColumn struct {
	Key  string `json:"key"`
	Type string `json:"type"` // text, time, duration (seconds), bytes, session (id of a recorded session)
}

type reportSection struct {
	Key       string          `json:"key"`
	Columns   []reportColumn  `json:"columns"`
	Rows      [][]interface{} `json:"rows"`
	Truncated bool            `json:"truncated"`
}

type auditReport struct {
	Kind          string          `json:"kind"`
	Subject       string          `json:"subject"`
	From          string          `json:"from"`
	To            string          `json:"to"`
	GeneratedAt   string          `json:"generated_at"`
	GeneratedBy   string          `json:"generated_by"`
	RetentionDays int             `json:"retention_days"`
	AuditEnabled  bool            `json:"audit_enabled"`
	Sections      []reportSection `json:"sections"`
}

// reportTable starts a section; a column is "key" (text) or "key:type".
func reportTable(key string, cols ...string) reportSection {
	s := reportSection{Key: key, Rows: [][]interface{}{}}
	for _, c := range cols {
		k, typ, ok := strings.Cut(c, ":")
		if !ok {
			typ = "text"
		}
		s.Columns = append(s.Columns, reportColumn{k, typ})
	}
	return s
}

// add appends a row and reports whether there is room for more.
func (s *reportSection) add(limit int, row ...interface{}) bool {
	if len(s.Rows) >= limit {
		s.Truncated = true
		return false
	}
	s.Rows = append(s.Rows, row)
	return true
}

// fill reads a query whose columns are those of the section. The query asks for one row more
// than the limit, so that a cut table says so.
func (s *reportSection) fill(limit int, query string, args ...interface{}) error {
	rows, err := db.Query(query+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		row, ptr := make([]interface{}, len(s.Columns)), make([]interface{}, len(s.Columns))
		for i, c := range s.Columns {
			if c.Type == "text" || c.Type == "time" {
				ptr[i] = new(sql.NullString)
			} else {
				ptr[i] = new(sql.NullInt64)
			}
		}
		if err := rows.Scan(ptr...); err != nil {
			return err
		}
		for i := range ptr {
			switch v := ptr[i].(type) {
			case *sql.NullString:
				row[i] = v.String
			case *sql.NullInt64:
				row[i] = v.Int64
			}
		}
		if !s.add(limit, row...) {
			break
		}
	}
	return rows.Err()
}

func apiAdminReportsHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuditRead(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	kind := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/reports/"), "/")
	if kind == "options" {
		reportOptions(w)
		return
	}
	q := r.URL.Query()
	limit := reportRows
	if q.Get("format") == "csv" {
		limit = reportRowsCSV
	}
	rep := auditReport{Kind: kind, GeneratedAt: nowRFC(), GeneratedBy: usernameOf(userID),
		RetentionDays: settingInt("audit_retention_days"), AuditEnabled: settingBool("audit_enabled")}
	if s := strings.TrimSpace(q.Get("from")); s != "" {
		rep.From = normalizeTimeBound(s, false)
	}
	if s := strings.TrimSpace(q.Get("to")); s != "" {
		rep.To = normalizeTimeBound(s, true)
	}
	for _, b := range []string{rep.From, rep.To} {
		if _, ok := parseTS(b); b != "" && !ok {
			jsonError(w, "Invalid date", 400)
			return
		}
	}
	details := map[string]interface{}{"report": kind, "from": rep.From, "to": rep.To}
	var err error
	switch kind {
	case "inventory":
		rep.From, rep.To = "", ""
		rep.Sections, err = inventoryReport(limit)
	case "activity":
		rep.Subject = strings.TrimSpace(q.Get("user"))
		if rep.Subject == "" {
			jsonError(w, "Choose a user", 400)
			return
		}
		rep.Sections, err = activityReport(rep, limit)
	case "incident":
		ids := reportConnIDs(q.Get("conn"))
		if len(ids) == 0 || len(ids) > reportMaxConn {
			jsonError(w, fmt.Sprintf("Choose 1 to %d connections", reportMaxConn), 400)
			return
		}
		names := []string{}
		for _, id := range ids {
			names = append(names, reportConnName(id))
		}
		rep.Subject = strings.Join(names, ", ")
		details["conn_ids"] = ids
		rep.Sections, err = incidentReport(rep, ids, limit)
	default:
		jsonError(w, "Not found", 404)
		return
	}
	if err != nil {
		databaseDown(w, "make the report", err)
		return
	}
	if q.Get("format") == "csv" {
		i := slices.IndexFunc(rep.Sections, func(s reportSection) bool { return s.Key == q.Get("section") })
		if i < 0 {
			jsonError(w, "Unknown part of the report", 400)
			return
		}
		details["section"], details["rows"] = rep.Sections[i].Key, len(rep.Sections[i].Rows)
		auditLog(r, userID, "admin.report_export", rep.Subject, details)
		writeReportCSV(w, rep, rep.Sections[i])
		return
	}
	auditLog(r, userID, "admin.report", rep.Subject, details)
	jsonOK(w, rep)
}

func writeReportCSV(w http.ResponseWriter, rep auditReport, s reportSection) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", attachmentHeader("wrm-"+rep.Kind+"-"+s.Key+"-"+time.Now().Format("20060102-150405")+".csv"))
	cw := csv.NewWriter(w)
	head := []string{}
	for _, c := range s.Columns {
		switch c.Type {
		case "time":
			head = append(head, c.Key+"_utc")
		case "duration":
			head = append(head, c.Key+"_seconds")
		default:
			head = append(head, c.Key)
		}
	}
	cw.Write(head)
	for _, row := range s.Rows {
		out := make([]string, len(row))
		for i, v := range row {
			out[i] = csvSafe(fmt.Sprint(v))
		}
		cw.Write(out)
	}
	cw.Flush()
}

func reportConnIDs(s string) []int {
	out := []int{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// reportConnName also finds the name of a deleted connection, in its last session.
func reportConnName(id int) string {
	var name string
	if db.QueryRow(`SELECT name FROM connections WHERE id=?`, id).Scan(&name) != nil {
		db.QueryRow(`SELECT conn_name FROM terminal_sessions WHERE conn_id=? ORDER BY id DESC LIMIT 1`, id).Scan(&name)
	}
	return firstNonEmpty(name, "#"+strconv.Itoa(id))
}

// reportOptions lists what can be chosen. Deleted users and connections are included while
// their sessions are kept: an incident can be about exactly those.
func reportOptions(w http.ResponseWriter) {
	type user struct {
		Username string `json:"username"`
		Name     string `json:"name"`
		Deleted  bool   `json:"deleted"`
	}
	type conn struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Host    string `json:"host"`
		Owner   string `json:"owner"`
		Folder  string `json:"folder"`
		Deleted bool   `json:"deleted"`
	}
	users, conns := []user{}, []conn{}
	read := func(query string, f func(rowScanner) error, args ...interface{}) bool {
		if err := eachRow(query, f, args...); err != nil {
			databaseDown(w, "read the choices of a report", err)
			return false
		}
		return true
	}
	folders := reportFolders{}
	if !read(`SELECT username, COALESCE(display_name,'') FROM users ORDER BY username COLLATE NOCASE`, func(sc rowScanner) error {
		var u user
		err := sc.Scan(&u.Username, &u.Name)
		users = append(users, u)
		return err
	}) || !read(`SELECT DISTINCT username FROM terminal_sessions WHERE username<>'' AND username NOT IN (SELECT username FROM users) ORDER BY username`, func(sc rowScanner) error {
		u := user{Deleted: true}
		err := sc.Scan(&u.Username)
		users = append(users, u)
		return err
	}) {
		return
	}
	type row struct {
		c      conn
		uid    int
		folder *int
	}
	list := []row{}
	if !read(`SELECT c.id, c.name, c.host, COALESCE(u.username,''), COALESCE(c.user_id,0), c.folder_id FROM connections c LEFT JOIN users u ON u.id=c.user_id
		ORDER BY c.name COLLATE NOCASE, c.id`, func(sc rowScanner) error {
		var x row
		err := sc.Scan(&x.c.ID, &x.c.Name, &x.c.Host, &x.c.Owner, &x.uid, &x.folder)
		list = append(list, x)
		return err
	}) {
		return
	}
	for _, x := range list {
		x.c.Folder = folders.path(x.uid, x.folder)
		conns = append(conns, x.c)
	}
	if !read(`SELECT conn_id, MAX(conn_name), MAX(host) FROM terminal_sessions WHERE conn_id IS NOT NULL AND conn_id NOT IN (SELECT id FROM connections)
		GROUP BY conn_id ORDER BY 2`, func(sc rowScanner) error {
		c := conn{Deleted: true}
		err := sc.Scan(&c.ID, &c.Name, &c.Host)
		conns = append(conns, c)
		return err
	}) {
		return
	}
	jsonOK(w, map[string]interface{}{"users": users, "connections": conns})
}

// reportFolders keeps the folder paths of each owner, so that a large installation does not
// read them once per connection.
type reportFolders map[int]map[int]string

func (f reportFolders) path(owner int, id *int) string {
	if id == nil {
		return ""
	}
	if f[owner] == nil {
		f[owner] = map[int]string{}
	}
	p, ok := f[owner][*id]
	if !ok {
		p = folderPathOf(owner, id)
		f[owner][*id] = p
	}
	return p
}

// ─── INVENTORY ───────────────────────────────────────

type reportUser struct {
	id                                      int
	username, name, role, created, last, ip string
	disabled, totp, ssoOnly                 bool
	teams                                   []string
	lockedUntil                             string
	teamIDs                                 map[int]string
}

func reportUsers() ([]reportUser, error) {
	list := []reportUser{}
	err := eachRow(`SELECT id, username, COALESCE(display_name,''), is_admin, COALESCE(role,''), disabled, totp_enabled, COALESCE(sso_only,0),
		created_at, COALESCE(last_login_at,''), COALESCE(last_login_ip,''), COALESCE(locked_until,'') FROM users ORDER BY username COLLATE NOCASE`, func(sc rowScanner) error {
		u := reportUser{teamIDs: map[int]string{}}
		var admin, disabled, totp, sso int
		err := sc.Scan(&u.id, &u.username, &u.name, &admin, &u.role, &disabled, &totp, &sso, &u.created, &u.last, &u.ip, &u.lockedUntil)
		u.role, u.disabled, u.totp, u.ssoOnly = roleOf(admin == 1, u.role), disabled == 1, totp == 1, sso == 1
		list = append(list, u)
		return err
	})
	if err != nil {
		return nil, err
	}
	at := map[int]int{}
	for i, u := range list {
		at[u.id] = i
	}
	err = eachRow(`SELECT tm.user_id, t.id, t.name FROM team_members tm JOIN teams t ON t.id=tm.team_id ORDER BY t.name COLLATE NOCASE`, func(sc rowScanner) error {
		var uid, tid int
		var name string
		err := sc.Scan(&uid, &tid, &name)
		if i, ok := at[uid]; ok {
			list[i].teams = append(list[i].teams, name)
			list[i].teamIDs[tid] = name
		}
		return err
	})
	return list, err
}

func inventoryReport(limit int) ([]reportSection, error) {
	users, err := reportUsers()
	if err != nil {
		return nil, err
	}
	signins := reportTable("signins", "user", "ip", "device", "signed_in:time", "last_active:time")
	if err := signins.fill(limit, `SELECT u.username, COALESCE(a.ip,''), COALESCE(a.user_agent,''), COALESCE(a.created_at,''), COALESCE(a.last_active_at,'')
		FROM auth_sessions a JOIN users u ON u.id=a.user_id WHERE a.expires_at > ? AND COALESCE(a.restricted,'')='' ORDER BY u.username, a.id`, nowRFC()); err != nil {
		return nil, err
	}
	open := map[string]int{}
	for _, row := range signins.Rows {
		open[row[0].(string)]++
	}
	people := reportTable("users", "user", "name", "role", "status", "sign_in", "teams", "created:time", "last_login:time", "last_ip", "open_sessions:number")
	for _, u := range users {
		status := "active"
		if t, ok := parseTS(u.lockedUntil); ok && time.Now().Before(t) {
			status = "locked"
		}
		if u.disabled {
			status = "disabled"
		}
		how := []string{}
		if !u.ssoOnly {
			how = append(how, "password")
		}
		if u.totp {
			how = append(how, "2fa")
		}
		for _, p := range userSSOProviders(u.id) {
			how = append(how, fmt.Sprint(p["name"]))
		}
		if !people.add(limit, u.username, u.name, u.role, status, strings.Join(how, ", "), strings.Join(u.teams, ", "), u.created, u.last, u.ip, open[u.username]) {
			break
		}
	}
	servers, err := reportServers(users, nil, limit)
	if err != nil {
		return nil, err
	}
	secrets, err := reportSecrets(users, limit)
	if err != nil {
		return nil, err
	}
	return []reportSection{people, signins, servers, secrets}, nil
}

// reportServers lists who can open which connection now: their own ones and those of shares.
// only limits it to some connections (nil = all). Disabled accounts and auditors open nothing;
// they are only in the list of users.
func reportServers(users []reportUser, only []int, limit int) (reportSection, error) {
	out := reportTable("access", "user", "server", "address", "protocol", "folder", "through", "role", "approval")
	folders := reportFolders{}
	names, enabled, active := map[int]string{}, map[int]bool{}, map[int]bool{}
	for _, u := range users {
		names[u.id], enabled[u.id] = u.username, !u.disabled
		active[u.id] = !u.disabled && u.role != userRoleAuditor // auditors open nothing (auditor.go)
	}
	jit, err := loadJITIndex()
	if err != nil {
		return out, err
	}
	approval := func(userID, connID int) string {
		if m, ok := jit.conns[connID]; ok && len(jit.needs(userID, m)) > 0 {
			return "required"
		}
		return ""
	}
	wanted := func(id int) bool { return only == nil || slices.Contains(only, id) }
	type own struct {
		id, uid                    int
		name, host, proto, through string
		folder                     *int
	}
	list := []own{}
	if err := eachRow(`SELECT id, COALESCE(user_id,0), name, host, protocol, folder_id FROM connections ORDER BY name COLLATE NOCASE, id`, func(sc rowScanner) error {
		var c own
		err := sc.Scan(&c.id, &c.uid, &c.name, &c.host, &c.proto, &c.folder)
		if wanted(c.id) && active[c.uid] {
			list = append(list, c)
		}
		return err
	}); err != nil {
		return out, err
	}
	for _, c := range list {
		out.Rows = append(out.Rows, []interface{}{names[c.uid], c.name, c.host, c.proto, folders.path(c.uid, c.folder), "own", RoleOwner, approval(c.uid, c.id)})
	}

	shares := []ShareLink{}
	ids := []int{}
	if err := eachRow(`SELECT id FROM share_links WHERE active=1 ORDER BY name COLLATE NOCASE, id`, func(sc rowScanner) error {
		var id int
		err := sc.Scan(&id)
		ids = append(ids, id)
		return err
	}); err != nil {
		return out, err
	}
	for _, id := range ids {
		s, err := getShareByID(id)
		if err != nil {
			return out, err
		}
		if !s.expired() && enabled[s.OwnerID] {
			shares = append(shares, s)
		}
	}
	for _, s := range shares {
		type person struct {
			id              int
			name, role, via string
		}
		people := []person{}
		label := "share: " + s.Name + " (" + names[s.OwnerID] + ")"
		seen := map[int]bool{}
		if err := eachRow(`SELECT user_id, role FROM share_members WHERE share_id=?`, func(sc rowScanner) error {
			var p person
			err := sc.Scan(&p.id, &p.role)
			if active[p.id] && p.id != s.OwnerID {
				p.name, p.via = names[p.id], label
				people, seen[p.id] = append(people, p), true
			}
			return err
		}, s.ID); err != nil {
			return out, err
		}
		if err := eachRow(`SELECT team_id, role FROM share_teams WHERE share_id=?`, func(sc rowScanner) error {
			var team int
			var role string
			err := sc.Scan(&team, &role)
			for _, u := range users {
				if t, in := u.teamIDs[team]; in && active[u.id] && u.id != s.OwnerID && !seen[u.id] {
					people = append(people, person{u.id, u.username, role, label + ", team " + t})
				}
			}
			return err
		}, s.ID); err != nil {
			return out, err
		}
		switch s.AccessMode {
		case "users":
			people = append(people, person{0, "* (every signed-in user with the link)", s.GuestRole, label})
		case "link":
			if !settingBool("allow_link_shares") && !isAdminUser(s.OwnerID) {
				break // resolveShareAccess refuses it
			}
			people = append(people, person{0, "* (anyone with the link)", s.GuestRole, label})
		}
		for _, c := range sharedConnectionsFor(s) {
			if !wanted(c.ID) {
				continue
			}
			for _, p := range people {
				if !roleCan(p.role, PermFilesRead) {
					continue // observers only watch
				}
				out.Rows = append(out.Rows, []interface{}{p.name, c.Name, c.Host, c.Protocol, folders.path(s.OwnerID, c.FolderID), p.via, p.role, approval(p.id, c.ID)})
			}
			if len(out.Rows) > 4*reportRowsCSV {
				break
			}
		}
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		return strings.ToLower(out.Rows[i][0].(string)) < strings.ToLower(out.Rows[j][0].(string))
	})
	if len(out.Rows) > limit {
		out.Rows, out.Truncated = out.Rows[:limit], true
	}
	return out, nil
}

// reportSecrets names the keys, vault credentials and proxies each user may use, never their content.
func reportSecrets(users []reportUser, limit int) (reportSection, error) {
	out := reportTable("secrets", "user", "kind", "name", "details", "through", "last_used:time")
	names := map[int]string{}
	for _, u := range users {
		if !u.disabled {
			names[u.id] = u.username
		}
	}
	add := func(uid int, kind, name, details, through, used string) {
		if names[uid] != "" {
			out.Rows = append(out.Rows, []interface{}{names[uid], kind, name, details, through, used})
		}
	}
	if err := eachRow(`SELECT user_id, name, key_type, fingerprint, last_used_at FROM ssh_keys ORDER BY name COLLATE NOCASE, id`, func(sc rowScanner) error {
		var uid int
		var name, typ, fp, used string
		err := sc.Scan(&uid, &name, &typ, &fp, &used)
		add(uid, "ssh key", name, strings.TrimSpace(typ+" "+fp), "own", used)
		return err
	}); err != nil {
		return out, err
	}
	type item struct {
		kind, name, details string
		owner               int
	}
	granted := func(kind, items, grants string) error {
		all := map[int]item{}
		shared := []int{}
		order := []int{}
		if err := eachRow(items, func(sc rowScanner) error {
			var id, sharedAll int
			it := item{kind: kind}
			err := sc.Scan(&id, &it.owner, &it.name, &it.details, &sharedAll)
			all[id], order = it, append(order, id)
			if sharedAll == 1 {
				shared = append(shared, id)
			}
			return err
		}); err != nil {
			return err
		}
		for _, id := range order {
			add(all[id].owner, kind, all[id].name, all[id].details, "own", "")
		}
		for _, id := range shared {
			for _, u := range users {
				if u.id != all[id].owner {
					add(u.id, kind, all[id].name, all[id].details, "shared with everyone ("+usernameOf(all[id].owner)+")", "")
				}
			}
		}
		return eachRow(grants, func(sc rowScanner) error {
			var id, uid int
			err := sc.Scan(&id, &uid)
			if it, ok := all[id]; ok && uid != it.owner && !slices.Contains(shared, id) {
				add(uid, kind, it.name, it.details, "shared ("+names[it.owner]+")", "")
			}
			return err
		})
	}
	if err := granted("credential", `SELECT id, owner_id, name, username, shared_all FROM credentials ORDER BY name COLLATE NOCASE, id`, `SELECT credential_id, user_id FROM credential_grants`); err != nil {
		return out, err
	}
	if err := granted("proxy", `SELECT id, owner_id, name, kind, shared_all FROM proxies ORDER BY name COLLATE NOCASE, id`, `SELECT proxy_id, user_id FROM proxy_grants`); err != nil {
		return out, err
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		return strings.ToLower(out.Rows[i][0].(string)) < strings.ToLower(out.Rows[j][0].(string))
	})
	if len(out.Rows) > limit {
		out.Rows, out.Truncated = out.Rows[:limit], true
	}
	return out, nil
}

// ─── ACTIVITY AND INCIDENT ───────────────────────────

// reportWhere builds the conditions of one table: what (a condition with its arguments) and the
// period. A session belongs to the period when any part of it does.
func reportWhere(what string, args []interface{}, rep auditReport, started, ended string) (string, []interface{}) {
	where := []string{"(" + what + ")"}
	args = slices.Clone(args)
	if rep.From != "" {
		if ended != "" {
			where = append(where, "("+started+" >= ? OR "+ended+" >= ? OR "+ended+" = '')")
			args = append(args, rep.From, rep.From)
		} else {
			where = append(where, started+" >= ?")
			args = append(args, rep.From)
		}
	}
	if rep.To != "" {
		where = append(where, started+" <= ?")
		args = append(args, rep.To)
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

func reportSessions(rep auditReport, what string, args []interface{}, limit int) (reportSection, error) {
	s := reportTable("sessions", "started:time", "ended:time", "duration:duration", "user", "server", "address", "protocol", "login", "ip", "share", "status", "recording:session")
	where, args := reportWhere(what, args, rep, "started_at", "ended_at")
	rows, err := db.Query(`SELECT started_at, ended_at, username, conn_name, host, protocol, remote_user, client_ip, share_name, status,
		COALESCE((SELECT MAX(x.session_id) FROM session_recordings x WHERE x.session_id=terminal_sessions.id),0) FROM terminal_sessions`+where+` ORDER BY id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var start, end, user, name, host, proto, login, ip, share, status string
		var rec int
		if err := rows.Scan(&start, &end, &user, &name, &host, &proto, &login, &ip, &share, &status, &rec); err != nil {
			return s, err
		}
		if !s.add(limit, start, end, reportSeconds(start, end), user, name, host, strings.ToUpper(proto), login, ip, share, status, rec) {
			break
		}
	}
	return s, rows.Err()
}

// reportSeconds is how long a session took; one that is still open counts until now.
func reportSeconds(start, end string) int64 {
	a, ok := parseTS(start)
	if !ok {
		return 0
	}
	b, ok := parseTS(end)
	if !ok {
		b = time.Now()
	}
	return max(0, int64(b.Sub(a)/time.Second))
}

// reportPerServer adds up the sessions of each server.
func reportPerServer(sessions reportSection) reportSection {
	out := reportTable("servers", "server", "address", "sessions:number", "total:duration", "first:time", "last:time")
	type sum struct {
		n           int
		sec         int64
		first, last string
	}
	sums, order := map[[2]string]*sum{}, [][2]string{}
	for _, r := range sessions.Rows {
		k := [2]string{r[4].(string), r[5].(string)}
		if sums[k] == nil {
			sums[k], order = &sum{last: r[0].(string)}, append(order, k)
		}
		x := sums[k]
		x.n, x.sec, x.first = x.n+1, x.sec+r[2].(int64), r[0].(string) // newest first
	}
	sort.SliceStable(order, func(i, j int) bool { return sums[order[i]].sec > sums[order[j]].sec })
	for _, k := range order {
		x := sums[k]
		out.Rows = append(out.Rows, []interface{}{k[0], k[1], x.n, x.sec, x.first, x.last})
	}
	out.Truncated = sessions.Truncated
	return out
}

// reportRecords are the tables both reports share. The conditions name the columns of each table.
func reportRecords(rep auditReport, limit int, files, edits, ai, events string, args func(n int) []interface{}) ([]reportSection, error) {
	count := func(s string) []interface{} { return args(strings.Count(s, "?")) }
	fileT := reportTable("files", "time:time", "user", "direction", "from_server", "from_path", "to_server", "to_path", "size:bytes", "status", "ip", "sha256")
	where, a := reportWhere(files, count(files), rep, "ts", "")
	if err := fileT.fill(limit, `SELECT ts, username, direction, src_host, src_path, dst_host, dst_path, size_bytes, status, client_ip, sha256 FROM file_transfers`+where+` ORDER BY id DESC`, a...); err != nil {
		return nil, err
	}
	editT := reportTable("edits", "time:time", "user", "server", "path", "added:number", "removed:number", "source", "ip")
	where, a = reportWhere(edits, count(edits), rep, "ts", "")
	if err := editT.fill(limit, `SELECT ts, username, conn_name, path, added, removed, source, client_ip FROM file_edits`+where+` ORDER BY id DESC`, a...); err != nil {
		return nil, err
	}
	aiT := reportTable("ai", "started:time", "ended:time", "user", "server", "model", "mode", "tool_calls:number", "denials:number", "status")
	where, a = reportWhere(ai, count(ai), rep, "started_at", "ended_at")
	if err := aiT.fill(limit, `SELECT started_at, ended_at, username, conn_name, model, mode, tool_calls, denials, status FROM ai_sessions`+where+` ORDER BY id DESC`, a...); err != nil {
		return nil, err
	}
	eventT := reportTable("events", "time:time", "user", "event", "target", "details", "ip")
	where, a = reportWhere(events, count(events), rep, "ts", "")
	if err := eventT.fill(limit, `SELECT ts, username, action, target, details, ip FROM audit_log`+where+` ORDER BY id DESC`, a...); err != nil {
		return nil, err
	}
	return []reportSection{fileT, editT, aiT, eventT}, nil
}

func activityReport(rep auditReport, limit int) ([]reportSection, error) {
	args := func(n int) []interface{} { return slices.Repeat([]interface{}{rep.Subject}, n) }
	sessions, err := reportSessions(rep, "username=?", args(1), limit)
	if err != nil {
		return nil, err
	}
	rest, err := reportRecords(rep, limit, "username=?", "username=?", "username=?", "username=?", args)
	return append([]reportSection{reportPerServer(sessions), sessions}, rest...), err
}

func incidentReport(rep auditReport, ids []int, limit int) ([]reportSection, error) {
	in := " IN (?" + strings.Repeat(",?", len(ids)-1) + ")"
	args := func(n int) []interface{} {
		out := []interface{}{}
		for len(out) < n {
			for _, id := range ids {
				out = append(out, id)
			}
		}
		return out
	}
	users, err := reportUsers()
	if err != nil {
		return nil, err
	}
	access, err := reportServers(users, ids, limit)
	if err != nil {
		return nil, err
	}
	sessions, err := reportSessions(rep, "conn_id"+in, args(len(ids)), limit)
	if err != nil {
		return nil, err
	}
	rest, err := reportRecords(rep, limit, "src_conn_id"+in+" OR dst_conn_id"+in, "conn_id"+in, "conn_id"+in, "conn_id"+in, args)
	return append([]reportSection{access, sessions}, rest...), err
}
