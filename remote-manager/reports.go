package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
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
//	GET /api/admin/reports/activity?user=ID&from=&to=
//	GET /api/admin/reports/incident?conn=1,2&from=&to=
//	    …&format=csv&section=KEY                                one table as a CSV file

const (
	reportRows    = 5000   // rows of a table on the page
	reportRowsCSV = 100000 // rows of a table in a CSV file
	reportMaxConn = 200
)

type reportColumn struct {
	Key  string `json:"key"`
	Type string `json:"type"` // text, time, number, duration (seconds), bytes, session (id of a recorded session)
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
	AIDays        int             `json:"ai_retention_days"`
	AuditEnabled  bool            `json:"audit_enabled"`
	Lockdown      bool            `json:"lockdown"` // on: only break-glass administrators can use WRM
	Sections      []reportSection `json:"sections"`
}

// reportPart is one table that is made when it is asked for: a CSV file needs only its own.
type reportPart struct {
	key  string
	make func(limit int) (reportSection, error)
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
	rep.AIDays, rep.Lockdown = settingInt("ai_transcript_retention_days"), lockdownActive()
	details := map[string]interface{}{"report": kind, "from": rep.From, "to": rep.To}
	var parts []reportPart
	switch kind {
	case "inventory":
		rep.From, rep.To = "", ""
		parts = inventoryReport()
	case "activity":
		id, _ := strconv.Atoi(q.Get("user"))
		if id <= 0 {
			jsonError(w, "Choose a user", 400)
			return
		}
		rep.Subject = reportUserName(id)
		details["user_id"] = id
		parts = activityReport(rep, id)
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
		parts = incidentReport(rep, ids)
	default:
		jsonError(w, "Not found", 404)
		return
	}
	csvFile := q.Get("format") == "csv"
	if csvFile {
		i := slices.IndexFunc(parts, func(p reportPart) bool { return p.key == q.Get("section") })
		if i < 0 {
			jsonError(w, "Unknown part of the report", 400)
			return
		}
		parts = parts[i : i+1]
	}
	for _, p := range parts {
		s, err := p.make(limit)
		if err != nil {
			databaseDown(w, "make the report", err)
			return
		}
		rep.Sections = append(rep.Sections, s)
	}
	if csvFile {
		s := rep.Sections[0]
		details["section"], details["rows"] = s.Key, len(s.Rows)
		auditLog(r, userID, "admin.report_export", rep.Subject, details)
		writeReportCSV(w, rep, s)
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

// The tables that still name a deleted connection or user, with the columns that do.
var (
	reportConnSources = []string{
		`SELECT conn_id AS id, conn_name AS name, host FROM terminal_sessions`,
		`SELECT conn_id, conn_name, '' FROM file_edits`,
		`SELECT conn_id, conn_name, '' FROM ai_sessions`,
		`SELECT src_conn_id, '', src_host FROM file_transfers`,
		`SELECT dst_conn_id, '', dst_host FROM file_transfers`,
		`SELECT conn_id, target, '' FROM audit_log WHERE action IN ('connection.created', 'connection.updated', 'connection.deleted')`,
	}
	reportUserSources = []string{
		`SELECT user_id AS id, username AS name FROM terminal_sessions`, `SELECT user_id, username FROM file_edits`,
		`SELECT user_id, username FROM ai_sessions`, `SELECT user_id, username FROM file_transfers`, `SELECT user_id, username FROM audit_log`,
	}
)

// reportConnName also finds the name of a deleted connection in what is kept about it.
func reportConnName(id int) string {
	var name, host string
	if db.QueryRow(`SELECT name FROM connections WHERE id=?`, id).Scan(&name) != nil {
		db.QueryRow(`SELECT MAX(name), MAX(host) FROM (`+strings.Join(reportConnSources, " UNION ALL ")+`) x WHERE id=?`, id).Scan(&name, &host)
	}
	return firstNonEmpty(name, host, "#"+strconv.Itoa(id))
}

func reportUserName(id int) string {
	var name string
	if db.QueryRow(`SELECT username FROM users WHERE id=?`, id).Scan(&name) != nil {
		db.QueryRow(`SELECT MAX(name) FROM (`+strings.Join(reportUserSources, " UNION ALL ")+`) x WHERE id=?`, id).Scan(&name)
	}
	return firstNonEmpty(name, "#"+strconv.Itoa(id))
}

// reportOptions lists what can be chosen. Deleted users and connections are included while
// something about them is kept: an incident can be about exactly those.
func reportOptions(w http.ResponseWriter) {
	type user struct {
		ID       int    `json:"id"`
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
		uid     int
		folder  *int
	}
	users, conns, gone := []user{}, []conn{}, []conn{}
	var err error
	read := func(query string, f func(rowScanner) error) {
		if err == nil {
			err = eachRow(query, f)
		}
	}
	read(`SELECT id, username, COALESCE(display_name,'') FROM users ORDER BY username COLLATE NOCASE`, func(sc rowScanner) error {
		var u user
		err := sc.Scan(&u.ID, &u.Username, &u.Name)
		users = append(users, u)
		return err
	})
	read(`SELECT id, MAX(name) FROM (`+strings.Join(reportUserSources, " UNION ALL ")+`) x WHERE id > 0 AND id NOT IN (SELECT id FROM users) GROUP BY id ORDER BY 2`, func(sc rowScanner) error {
		u := user{Deleted: true}
		err := sc.Scan(&u.ID, &u.Username)
		users = append(users, u)
		return err
	})
	read(`SELECT c.id, c.name, c.host, COALESCE(u.username,''), COALESCE(c.user_id,0), c.folder_id FROM connections c LEFT JOIN users u ON u.id=c.user_id
		ORDER BY c.name COLLATE NOCASE, c.id`, func(sc rowScanner) error {
		var c conn
		err := sc.Scan(&c.ID, &c.Name, &c.Host, &c.Owner, &c.uid, &c.folder)
		conns = append(conns, c)
		return err
	})
	read(`SELECT id, MAX(name), MAX(host) FROM (`+strings.Join(reportConnSources, " UNION ALL ")+`) x WHERE id > 0 AND id NOT IN (SELECT id FROM connections) GROUP BY id ORDER BY 2`, func(sc rowScanner) error {
		c := conn{Deleted: true}
		err := sc.Scan(&c.ID, &c.Name, &c.Host)
		c.Name = firstNonEmpty(c.Name, c.Host, "#"+strconv.Itoa(c.ID))
		gone = append(gone, c)
		return err
	})
	if err != nil {
		databaseDown(w, "read the choices of a report", err)
		return
	}
	folders := reportFolders{}
	for i, c := range conns {
		conns[i].Folder = folders.path(c.uid, c.folder)
	}
	jsonOK(w, map[string]interface{}{"users": users, "connections": append(conns, gone...)})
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
	disabled, totp, ssoOnly, stopped        bool
	teams, signIn                           []string
	lockedUntil                             string
	teamIDs                                 map[int]string
}

func reportUsers() ([]reportUser, error) {
	list := []reportUser{}
	err := eachRow(`SELECT id, username, COALESCE(display_name,''), is_admin, COALESCE(role,''), disabled, totp_enabled, COALESCE(sso_only,0),
		created_at, COALESCE(last_login_at,''), COALESCE(last_login_ip,''), COALESCE(locked_until,''), `+accountStoppedSQL+` FROM users u ORDER BY username COLLATE NOCASE`, func(sc rowScanner) error {
		u := reportUser{teamIDs: map[int]string{}}
		var admin, disabled, totp, sso, stopped int
		err := sc.Scan(&u.id, &u.username, &u.name, &admin, &u.role, &disabled, &totp, &sso, &u.created, &u.last, &u.ip, &u.lockedUntil, &stopped)
		u.role, u.disabled, u.totp, u.ssoOnly = roleOf(admin == 1, u.role), disabled == 1, totp == 1, sso == 1
		u.stopped = stopped == 1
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
	if err != nil {
		return nil, err
	}
	return list, eachRow(`SELECT i.user_id, p.name FROM user_identities i JOIN oidc_providers p ON p.id=i.provider_id WHERE i.revoked=0 AND p.enabled=1
		UNION SELECT user_id, 'passkey' FROM passkeys
		UNION SELECT i.user_id, d.name FROM ldap_identities i JOIN ldap_directories d ON d.id=i.directory_id WHERE i.revoked=0 AND d.enabled=1 ORDER BY 2`, func(sc rowScanner) error {
		var uid int
		var name string
		err := sc.Scan(&uid, &name)
		if i, ok := at[uid]; ok {
			list[i].signIn = append(list[i].signIn, name)
		}
		return err
	})
}

func inventoryReport() []reportPart {
	withUsers := func(f func(users []reportUser, limit int) (reportSection, error)) func(int) (reportSection, error) {
		return func(limit int) (reportSection, error) {
			users, err := reportUsers()
			if err != nil {
				return reportSection{}, err
			}
			return f(users, limit)
		}
	}
	return []reportPart{
		{"users", withUsers(reportAccounts)},
		{"signins", func(limit int) (reportSection, error) {
			s := reportTable("signins", "user", "ip", "device", "signed_in:time", "last_active:time")
			where, args := reportSignedIn()
			err := s.fill(limit, `SELECT u.username, COALESCE(a.ip,''), COALESCE(a.user_agent,''), COALESCE(a.created_at,''), COALESCE(a.last_active_at,'')`+where+` ORDER BY u.username, a.id`, args...)
			return s, err
		}},
		{"access", withUsers(func(users []reportUser, limit int) (reportSection, error) { return reportServers(users, nil, limit) })},
		{"secrets", withUsers(reportSecrets)},
	}
}

// reportSignedIn finds the sign-ins that lookupSession still accepts.
func reportSignedIn() (string, []interface{}) {
	idle := time.Now().Add(-time.Duration(settingInt("session_idle_hours")) * time.Hour).UTC().Format(time.RFC3339)
	return ` FROM auth_sessions a JOIN users u ON u.id=a.user_id WHERE a.expires_at > ? AND COALESCE(a.restricted,'')='' AND u.disabled=0
		AND (COALESCE(a.last_active_at,'')='' OR a.last_active_at >= ?)`, []interface{}{nowRFC(), idle}
}

func reportAccounts(users []reportUser, limit int) (reportSection, error) {
	out := reportTable("users", "user", "name", "role", "status", "sign_in", "teams", "created:time", "last_login:time", "last_ip", "open_sessions:number")
	open := map[int]int{}
	where, args := reportSignedIn()
	if err := eachRow(`SELECT a.user_id, COUNT(*)`+where+` GROUP BY a.user_id`, func(sc rowScanner) error {
		var id, n int
		err := sc.Scan(&id, &n)
		open[id] = n
		return err
	}, args...); err != nil {
		return out, err
	}
	for _, u := range users {
		status := "active"
		if t, ok := parseTS(u.lockedUntil); ok && time.Now().Before(t) {
			status = "locked"
		}
		if u.disabled {
			status = "disabled"
		} else if u.stopped {
			status = "stopped (no sign-in left)"
		}
		how := []string{}
		if !u.ssoOnly {
			how = append(how, "password")
		}
		if u.totp {
			how = append(how, "2fa")
		}
		how = append(how, u.signIn...)
		if !out.add(limit, u.username, u.name, u.role, status, strings.Join(how, ", "), strings.Join(u.teams, ", "), u.created, u.last, u.ip, open[u.id]) {
			break
		}
	}
	return out, nil
}

// reportServers lists who can open which connection now: their own ones and those of shares.
// only limits it to some connections (nil = all). Accounts that are disabled or stopped and
// auditors open nothing; they are only in the list of users.
func reportServers(users []reportUser, only []int, limit int) (reportSection, error) {
	out := reportTable("access", "user", "server", "address", "protocol", "folder", "through", "role", "approval")
	folders := reportFolders{}
	names, enabled, active := map[int]string{}, map[int]bool{}, map[int]bool{}
	for _, u := range users {
		names[u.id], enabled[u.id] = u.username, !u.stopped
		active[u.id] = !u.stopped && u.role != userRoleAuditor // auditors open nothing (auditor.go)
	}
	jit, err := loadJITIndex()
	if err != nil {
		return out, err
	}
	approvals := settingBool("jit_enabled")
	var jitErr error
	approval := func(userID, connID int) string {
		m, ok := jit.conns[connID]
		if !approvals || !ok {
			return ""
		}
		_, grant, missing, err := jit.check(userID, m)
		switch {
		case err != nil:
			jitErr = err
		case missing:
			return "required"
		case grant.ID > 0:
			return "approved until " + grant.ExpiresAt
		}
		return ""
	}
	wanted := func(id int) bool { return only == nil || slices.Contains(only, id) }
	type own struct {
		id, uid           int
		name, host, proto string
		folder            *int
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
		people, err := reportSharePeople(s, users, active)
		if err != nil {
			return out, err
		}
		conns, err := readSharedConnections(s)
		if err != nil {
			return out, err
		}
		label := "share: " + s.Name + " (" + names[s.OwnerID] + ")"
		for _, c := range conns {
			if !wanted(c.ID) {
				continue
			}
			for _, p := range people {
				if !roleCan(p.role, PermFilesRead) {
					continue // observers only watch
				}
				out.Rows = append(out.Rows, []interface{}{p.name, c.Name, c.Host, c.Protocol, folders.path(s.OwnerID, c.FolderID), label + p.via, p.role, approval(p.id, c.ID)})
			}
		}
		if len(out.Rows) > 4*reportRowsCSV {
			break
		}
	}
	if jitErr != nil {
		return out, jitErr
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		return strings.ToLower(out.Rows[i][0].(string)) < strings.ToLower(out.Rows[j][0].(string))
	})
	if len(out.Rows) > limit {
		out.Rows, out.Truncated = out.Rows[:limit], true
	}
	return out, nil
}

type reportPerson struct {
	id              int // 0: everybody, name says who
	name, role, via string
}

// reportSharePeople lists who a share lets in and with which role. It follows
// resolveShareAccessCtx, and TestReportAccessMatchesShares compares the two: the higher of the
// direct role and the best team role, then the role or ban set for one person.
func reportSharePeople(s ShareLink, users []reportUser, active map[int]bool) ([]reportPerson, error) {
	direct, teams := map[int]string{}, map[int]string{}
	if err := eachRow(`SELECT user_id, role FROM share_members WHERE share_id=?`, func(sc rowScanner) error {
		var id int
		var role string
		err := sc.Scan(&id, &role)
		if _, ok := roleRank[role]; !ok || role == RoleOwner {
			role = RoleOperator
		}
		direct[id] = role
		return err
	}, s.ID); err != nil {
		return nil, err
	}
	if err := eachRow(`SELECT team_id, role FROM share_teams WHERE share_id=?`, func(sc rowScanner) error {
		var id int
		var role string
		err := sc.Scan(&id, &role)
		if !validAssignableRole(role, roleRank[RoleModerator]) {
			role = RoleOperator
		}
		teams[id] = role
		return err
	}, s.ID); err != nil {
		return nil, err
	}
	banned, set := map[int]bool{}, map[int]string{}
	if err := eachRow(`SELECT pkey, role, banned FROM share_participants WHERE share_id=?`, func(sc rowScanner) error {
		var key, role string
		var ban int
		err := sc.Scan(&key, &role, &ban)
		id, _ := strconv.Atoi(strings.TrimPrefix(key, "u:"))
		if strings.HasPrefix(key, "u:") && id > 0 {
			banned[id] = ban == 1
			if validAssignableRole(role, roleRank[RoleModerator]) {
				set[id] = role
			}
		}
		return err
	}, s.ID); err != nil {
		return nil, err
	}

	guest := s.GuestRole
	if !validAssignableRole(guest, roleRank[RoleOperator]) {
		guest = RoleViewer
	}
	open := s.AccessMode != "members"
	if s.AccessMode == "link" && !settingBool("allow_link_shares") {
		byAdmin, err := readIsAdmin(s.OwnerID)
		if err != nil {
			return nil, err
		}
		open = byAdmin
	}
	out, removed := []reportPerson{}, 0
	for _, u := range users {
		if !active[u.id] || u.id == s.OwnerID {
			continue
		}
		p := reportPerson{id: u.id, name: u.username, role: direct[u.id]}
		for id, team := range u.teamIDs {
			if role := teams[id]; roleRank[role] > roleRank[p.role] {
				p.role, p.via = role, ", team "+team
			}
		}
		member := p.role != ""
		if role := set[u.id]; role != "" && direct[u.id] == "" {
			p.role = role
		}
		switch {
		case banned[u.id]:
			if open {
				removed++
			}
		case member, open && set[u.id] != "":
			out = append(out, p)
		}
	}
	if open {
		who := "* (anyone with the link"
		if s.AccessMode == "users" {
			who = "* (every signed-in user with the link"
		}
		if s.PasswordHash != "" {
			who += " and its password"
		}
		if removed > 0 {
			who += fmt.Sprintf(", except %d removed", removed)
		}
		out = append(out, reportPerson{name: who + ")", role: guest})
	}
	return out, nil
}

// reportSecrets names the keys, vault credentials and proxies each user may use, never their content.
func reportSecrets(users []reportUser, limit int) (reportSection, error) {
	out := reportTable("secrets", "user", "kind", "name", "details", "through", "last_used:time")
	names, proxies := map[int]string{}, map[int]bool{} // who may use anything
	owners := map[int]string{}
	for _, u := range users {
		owners[u.id] = u.username
		if !u.stopped && u.role != userRoleAuditor {
			names[u.id], proxies[u.id] = u.username, proxiesAllowed(u.id)
		}
	}
	add := func(uid int, kind, name, details, through, used string) {
		if names[uid] != "" && (kind != "proxy" || proxies[uid]) {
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
					add(u.id, kind, all[id].name, all[id].details, "shared with everyone ("+owners[all[id].owner]+")", "")
				}
			}
		}
		return eachRow(grants, func(sc rowScanner) error {
			var id, uid int
			err := sc.Scan(&id, &uid)
			if it, ok := all[id]; ok && uid != it.owner && !slices.Contains(shared, id) {
				add(uid, kind, it.name, it.details, "shared ("+owners[it.owner]+")", "")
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
func reportRecords(rep auditReport, files, edits, ai string, args func(n int) []interface{}, events func(limit int) (reportSection, error)) []reportPart {
	table := func(what, from, started, ended string, s reportSection) reportPart {
		return reportPart{s.Key, func(limit int) (reportSection, error) {
			where, a := reportWhere(what, args(strings.Count(what, "?")), rep, started, ended)
			err := s.fill(limit, from+where+` ORDER BY id DESC`, a...)
			return s, err
		}}
	}
	return []reportPart{
		table(files, `SELECT ts, username, direction, src_host, src_path, dst_host, dst_path, size_bytes, status, client_ip, sha256 FROM file_transfers`, "ts", "",
			reportTable("files", "time:time", "user", "direction", "from_server", "from_path", "to_server", "to_path", "size:bytes", "status", "ip", "sha256")),
		table(edits, `SELECT ts, username, conn_name, path, added, removed, source, client_ip FROM file_edits`, "ts", "",
			reportTable("edits", "time:time", "user", "server", "path", "added:number", "removed:number", "source", "ip")),
		table(ai, `SELECT started_at, ended_at, username, conn_name, model, mode, tool_calls, denials, status FROM ai_sessions`, "started_at", "ended_at",
			reportTable("ai", "started:time", "ended:time", "user", "server", "model", "mode", "tool_calls:number", "denials:number", "status")),
		{"events", events},
	}
}

// reportEvents reads audit entries; keep (nil = all) sees the entries that the condition
// cannot decide, those without a connection of their own.
func reportEvents(rep auditReport, limit int, what string, args []interface{}, keep func(action, target, details string) bool) (reportSection, error) {
	s := reportTable("events", "time:time", "user", "event", "target", "details", "ip")
	where, args := reportWhere(what, args, rep, "ts", "")
	rows, err := db.Query(`SELECT ts, username, action, target, details, ip, COALESCE(conn_id,0) FROM audit_log`+where+` ORDER BY id DESC`, args...)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var ts, user, action, target, details, ip string
		var conn int
		if err := rows.Scan(&ts, &user, &action, &target, &details, &ip, &conn); err != nil {
			return s, err
		}
		if conn == 0 && keep != nil && !keep(action, target, details) {
			continue
		}
		if action == "web.open" { // written with the whole address before v14.62.0
			var d map[string]interface{}
			if json.Unmarshal([]byte(details), &d) == nil {
				if u, ok := d["url"].(string); ok {
					d["url"] = withoutQuery(u)
					details = string(jsonMarshal(d))
				}
			}
		}
		if !s.add(limit, ts, user, action, target, details, ip) {
			break
		}
	}
	return s, rows.Err()
}

// withoutQuery cuts ?… and #… off an address: they can hold a token.
func withoutQuery(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

// activityReport is about one account. Rows without an account (a refused sign-in) count when
// they have its name; a later account with the same name is somebody else.
func activityReport(rep auditReport, userID int) []reportPart {
	const what = "user_id=? OR (COALESCE(user_id,0)=0 AND username=?)"
	args := func(int) []interface{} { return []interface{}{userID, rep.Subject} }
	sessions := func(limit int) (reportSection, error) { return reportSessions(rep, what, args(2), limit) }
	return append([]reportPart{
		{"servers", func(limit int) (reportSection, error) {
			s, err := sessions(limit)
			return reportPerServer(s), err
		}},
		{"sessions", sessions},
	}, reportRecords(rep, what, what, what, args, func(limit int) (reportSection, error) {
		return reportEvents(rep, limit, what, args(2), nil)
	})...)
}

// reportConnActions are the entries about connections that name them only in their details
// (several at once) or by their address.
var reportConnActions = []string{"connection.deleted", "connection.created", "connection.moved", "connection.tagged", "ai.session_refused", "ssh_ca.test_login",
	"access.rule_set", "access.rule_delete", "hostkey.trusted", "hostkey.mismatch", "hostkey.accepted", "hostkey.removed"}

func incidentReport(rep auditReport, ids []int) []reportPart {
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
	return append([]reportPart{
		{"access", func(limit int) (reportSection, error) {
			users, err := reportUsers()
			if err != nil {
				return reportSection{}, err
			}
			return reportServers(users, ids, limit)
		}},
		{"sessions", func(limit int) (reportSection, error) {
			return reportSessions(rep, "conn_id"+in, args(len(ids)), limit)
		}},
	}, reportRecords(rep, "src_conn_id"+in+" OR dst_conn_id"+in, "conn_id"+in, "conn_id"+in, args, func(limit int) (reportSection, error) {
		// The addresses of the servers, now and in what is kept: host keys are known by address.
		hosts := map[string]bool{}
		if err := eachRow(`SELECT host, protocol FROM connections WHERE id`+in+` UNION SELECT host, protocol FROM terminal_sessions WHERE conn_id`+in, func(sc rowScanner) error {
			var host, proto string
			err := sc.Scan(&host, &proto)
			if host != "" {
				hosts[strings.ToLower(ensurePort(host, proto))] = true
			}
			return err
		}, args(2*len(ids))...); err != nil {
			return reportSection{}, err
		}
		if err := eachRow(`SELECT COALESCE(conn_id,0), details FROM audit_log WHERE action='connection.deleted' OR action='connection.created' AND conn_id`+in, func(sc rowScanner) error {
			var conn int
			var details string
			err := sc.Scan(&conn, &details)
			var d struct {
				ID             int
				Host, Protocol string
			}
			json.Unmarshal([]byte(details), &d)
			if d.Host != "" && (slices.Contains(ids, conn) || slices.Contains(ids, d.ID)) {
				hosts[strings.ToLower(ensurePort(d.Host, d.Protocol))] = true
			}
			return err
		}, args(len(ids))...); err != nil {
			return reportSection{}, err
		}
		what, a := "conn_id"+in+" OR (COALESCE(conn_id,0)=0 AND action IN (?"+strings.Repeat(",?", len(reportConnActions)-1)+"))", args(len(ids))
		for _, action := range reportConnActions {
			a = append(a, action)
		}
		return reportEvents(rep, limit, what, a, func(action, target, details string) bool {
			if strings.HasPrefix(action, "hostkey.") {
				return hosts[strings.ToLower(target)]
			}
			if kind, id, ok := strings.Cut(target, ":"); ok && kind == "connection" && strings.HasPrefix(action, "access.") {
				n, _ := strconv.Atoi(id)
				return slices.Contains(ids, n)
			}
			var d struct {
				ID     int   `json:"id"`
				ConnID int   `json:"conn_id"`
				From   int   `json:"duplicate_of"`
				IDs    []int `json:"ids"`
			}
			if json.Unmarshal([]byte(details), &d) != nil {
				return false
			}
			for _, id := range append(d.IDs, d.ID, d.ConnID, d.From) {
				if id > 0 && slices.Contains(ids, id) {
					return true
				}
			}
			return false
		})
	})...)
}
