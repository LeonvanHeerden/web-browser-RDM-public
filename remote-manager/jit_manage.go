package main

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ─── JUST-IN-TIME ACCESS IN THE PAGE (v14.58.0) ──────
//
// What the pages need besides jit.go: the active access of other people that an approver may
// revoke, the end of requests nobody decides, and names instead of numbers in the rule form.

// jitPendingDays is how long a request waits for an approver before it expires.
const jitPendingDays = 7

// readAccessRequests reads all rows before anything else asks the database.
func readAccessRequests(where string, args ...interface{}) ([]accessRequest, error) {
	var out []accessRequest
	err := eachRow(`SELECT `+accessRequestCols+` FROM access_requests WHERE `+where, func(sc rowScanner) error {
		req, err := scanAccessRequest(sc)
		out = append(out, req)
		return err
	}, args...)
	return out, err
}

// jitRevocable returns the active access of other people that the person may revoke, the one
// that ends first on top.
func jitRevocable(userID int) ([]accessRequest, error) {
	active, err := readAccessRequests(`status='approved' AND expires_at > ? AND user_id<>? ORDER BY expires_at, id`, nowRFC(), userID)
	if err != nil {
		return nil, err
	}
	out := []accessRequest{}
	for _, req := range active {
		if jitApproverAllowed(userID, req) {
			out = append(out, req)
		}
	}
	return out, nil
}

// apiAccessOthersGrants: GET /api/access/grants?all=1
func apiAccessOthersGrants(w http.ResponseWriter, userID int) {
	grants, err := jitRevocable(userID)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	list := []map[string]interface{}{}
	for _, req := range grants {
		jitEnrichRequest(&req)
		if ex, ok := parseTS(req.ExpiresAt); ok {
			req.RemainingSeconds = max(0, int(time.Until(ex).Seconds()))
		}
		list = append(list, accessRequestView(req))
	}
	jsonOK(w, map[string]interface{}{"grants": list, "jit_enabled": settingBool("jit_enabled")})
}

// jitExpirePending ends the requests that nobody decided for jitPendingDays. The leader calls it
// every 30 seconds (jitLoop).
func jitExpirePending(now time.Time) int {
	if !settingBool("jit_enabled") {
		return 0
	}
	old, err := readAccessRequests(`status=? AND requested_at<>'' AND requested_at <= ? ORDER BY id`, jitStatusPending, now.UTC().AddDate(0, 0, -jitPendingDays).Format(time.RFC3339))
	if err != nil {
		return 0
	}
	n := 0
	for _, req := range old {
		res, err := db.Exec(`UPDATE access_requests SET status=? WHERE id=? AND status=?`, jitStatusExpired, req.ID, jitStatusPending)
		if err != nil {
			continue
		}
		if changed, _ := res.RowsAffected(); changed <= 0 {
			continue
		}
		n++
		target := jitRequestTarget(req)
		auditLogRef(nil, req.UserID, usernameOf(req.UserID), "access.expire", target, map[string]interface{}{"request_id": req.ID, "conn_id": req.ConnID,
			"scope_kind": req.ScopeKind, "scope_value": req.ScopeValue, "undecided_days": jitPendingDays}, auditRef{ConnID: req.ConnID})
		days := strconv.Itoa(jitPendingDays)
		jitNotifyRequester(req, "Access request expired", "Nobody decided your request for just-in-time access to "+target+" within "+days+" days. Ask again if you still need it.",
			"Zahtjev za pristup je istekao", "Nitko u roku od "+days+" dana nije odlučio o tvom zahtjevu za just-in-time pristup za "+target+". Zatraži ponovno ako ga još trebaš.")
	}
	return n
}

// ── names for the rule form ──

// jitScopeName names what the scope of a rule or request stands for ("" = it is gone, or a tag
// that names itself).
func jitScopeName(kind, value string) (name string) {
	id := atoiOr(strings.TrimSpace(value), 0)
	switch {
	case id <= 0:
	case kind == jitScopeConnection:
		db.QueryRow(`SELECT COALESCE(name,'') FROM connections WHERE id=?`, id).Scan(&name)
	case kind == jitScopeFolder:
		db.QueryRow(`SELECT COALESCE(name,'') FROM folders WHERE id=?`, id).Scan(&name)
	}
	return name
}

type jitChoice struct {
	ID    int    `json:"id"`
	Name  string `json:"name"` // of a folder: its path
	Host  string `json:"host,omitempty"`
	Owner string `json:"owner,omitempty"`
}

// jitRuleChoices lists what a rule can name: every connection, folder and tag, and the accounts
// that have connections.
func jitRuleChoices() (map[string]interface{}, error) {
	users := map[int]string{}
	if err := eachRow(`SELECT id, username FROM users`, func(sc rowScanner) error {
		var id int
		var name string
		if err := sc.Scan(&id, &name); err != nil {
			return err
		}
		users[id] = name
		return nil
	}); err != nil {
		return nil, err
	}
	conns, owners, seen, tags := []jitChoice{}, []jitChoice{}, map[int]bool{}, map[string]bool{}
	if err := eachRow(`SELECT id, COALESCE(name,''), COALESCE(host,''), COALESCE(user_id,0), COALESCE(tags,'') FROM connections ORDER BY name, id`, func(sc rowScanner) error {
		var c jitChoice
		var owner int
		var tagged string
		if err := sc.Scan(&c.ID, &c.Name, &c.Host, &owner, &tagged); err != nil {
			return err
		}
		for _, x := range parseTags(tagged) {
			tags[x] = true
		}
		c.Owner = users[owner]
		conns = append(conns, c)
		if !seen[owner] && c.Owner != "" {
			seen[owner] = true
			owners = append(owners, jitChoice{ID: owner, Name: c.Owner})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	type folder struct {
		id, parent, owner int
		name              string
	}
	all, order := map[int]folder{}, []int{}
	if err := eachRow(`SELECT id, COALESCE(parent_id,0), COALESCE(user_id,0), COALESCE(name,'') FROM folders ORDER BY name, id`, func(sc rowScanner) error {
		var f folder
		if err := sc.Scan(&f.id, &f.parent, &f.owner, &f.name); err != nil {
			return err
		}
		all[f.id] = f
		order = append(order, f.id)
		return nil
	}); err != nil {
		return nil, err
	}
	folders := []jitChoice{}
	for _, id := range order {
		path, cur := all[id].name, all[id].parent
		for n := 0; n < 64 && cur > 0; n++ {
			up, ok := all[cur]
			if !ok {
				break
			}
			path, cur = up.name+" / "+path, up.parent
		}
		folders = append(folders, jitChoice{ID: id, Name: path, Owner: users[all[id].owner]})
	}
	return map[string]interface{}{"connections": conns, "folders": folders, "owners": owners, "tags": slices.Sorted(maps.Keys(tags))}, nil
}

// alsoCovers: the rule does not name the connection, but it needs the access too, because it
// reaches a server the rule covers (see jit_scope.go). near comes from ix.reaches.
func (ix *jitIndex) alsoCovers(rule accessRule, m jitConnMeta, near []jitReach) bool {
	if ix.covers(rule, m) {
		return false
	}
	for _, n := range near {
		if ix.covers(rule, n.conn) && (n.direct || ix.bindsOthers(m.UserID, rule, n.conn, m)) {
			return true
		}
	}
	return false
}

// jitReach is a connection whose server another one reaches: direct = as a hop of its route.
type jitReach struct {
	conn   jitConnMeta
	direct bool
}

func (ix *jitIndex) reaches(m jitConnMeta) []jitReach {
	var out []jitReach
	for _, hop := range ix.route(m) {
		for _, c := range ix.sameServer(hop) {
			if c.ID > 0 && c.ID != m.ID {
				out = append(out, jitReach{c, c.ID == hop.ID})
			}
		}
	}
	return out
}
