package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Several nodes: the live things of users, reached from another node (*_nodes.go). This process is
// the node "here"; the node "there" runs in it too, behind its real listener. A test says what
// "there" answers, or lets it answer with the memory of this process.

type liveNodes struct {
	t           *testing.T
	here, there *clusterState

	mu     sync.Mutex
	asked  []string // "<call> <question>", and "request <user> <path>" for a request that was handed on
	answer map[string]func(w http.ResponseWriter, r *http.Request, in []byte)
}

func newLiveNodes(t *testing.T, leader bool) *liveNodes {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	node := func(name, address string) *clusterState {
		c, err := newClusterState("", name, address, address)
		if err != nil {
			t.Fatal(err)
		}
		c.nodesAt = time.Now().Add(time.Hour) // the list below stays
		return c
	}
	n := &liveNodes{t: t, here: node("here", "192.0.2.10:8444"), there: node("there", ln.Addr().String()),
		answer: map[string]func(http.ResponseWriter, *http.Request, []byte){}}
	for _, c := range []*clusterState{n.here, n.there} {
		for _, o := range []*clusterState{n.here, n.there} {
			c.nodes[o.name] = clusterNode{Name: o.name, Address: o.address, Cert: o.certText, Boot: o.boot, Version: AppVersion, session: true, Leader: leader == (o == n.here)}
		}
	}
	n.here.leader, n.there.leader = leader, !leader
	srv := &http.Server{Handler: http.HandlerFunc(n.serve), TLSConfig: n.there.serverTLS(), ReadHeaderTimeout: 10 * time.Second}
	go srv.ServeTLS(ln, "", "")
	was := cluster
	cluster = n.here
	t.Cleanup(func() {
		close(n.here.stop)
		srv.Close()
		n.here.peers.transport.CloseIdleConnections()
		n.here.homes.isMine(0) // after what looked at the node: it looked at the homes too (race detector)
		cluster = was
		db.Exec(`DELETE FROM cluster_homes`)
		db.Exec(`DELETE FROM cluster_files`)
	})
	return n
}

func (n *liveNodes) serve(w http.ResponseWriter, r *http.Request) {
	call := r.Header.Get(nodeCallHeader)
	if call == "" {
		var about nodeRequest
		json.Unmarshal([]byte(r.Header.Get(nodeForHeader)), &about)
		n.note(fmt.Sprintf("request %d %s", about.User, r.URL.Path))
		n.there.serveNode(w, r)
		return
	}
	in, _ := io.ReadAll(r.Body)
	n.note(call + " " + string(in))
	n.mu.Lock()
	f := n.answer[call]
	n.mu.Unlock()
	if f != nil {
		f(w, r, in)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(in))
	n.there.serveNode(w, r)
}

func (n *liveNodes) note(s string) {
	n.mu.Lock()
	n.asked = append(n.asked, s)
	n.mu.Unlock()
}

// wasAsked reports whether "there" got a call that starts like this, and forgets all of them.
func (n *liveNodes) wasAsked(prefix string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	found := slices.ContainsFunc(n.asked, func(s string) bool { return strings.HasPrefix(s, prefix) })
	n.asked = nil
	return found
}

// on makes "there" answer a call with f, or as a node does (nil).
func (n *liveNodes) on(call string, f func(w http.ResponseWriter, r *http.Request, in []byte)) {
	n.mu.Lock()
	n.answer[call] = f
	n.mu.Unlock()
}

// says makes "there" answer views with these lists, and orders with these counts, by name. Other
// orders and views find nothing there.
func (n *liveNodes) says(what map[string]interface{}) {
	one := func(empty interface{}) func(w http.ResponseWriter, _ *http.Request, in []byte) {
		return func(w http.ResponseWriter, _ *http.Request, in []byte) {
			var o nodeOrder
			json.Unmarshal(in, &o)
			if v, ok := what[o.Do]; ok {
				jsonOK(w, v)
			} else {
				jsonOK(w, empty)
			}
		}
	}
	n.on(callView, one([]int{}))
	n.on(callDo, one(nil))
}

func (n *liveNodes) home(user int, node string) {
	n.t.Helper()
	polExec(n.t, `INSERT INTO cluster_homes (user_id, node, since) VALUES (?,?,?) ON CONFLICT(user_id) DO UPDATE SET node=excluded.node`, user, node, nowRFC())
	for _, c := range []*clusterState{n.here, n.there} {
		c.homes.forgetAll()
		c.homes.Lock()
		delete(c.homes.mine, user)
		if node == c.name {
			c.homes.mine[user] = true
		}
		c.homes.Unlock()
	}
}

// died: "there" does not run any more.
func (n *liveNodes) died() {
	n.here.mu.Lock()
	defer n.here.mu.Unlock()
	x := n.here.nodes["there"]
	x.Stopped = true
	n.here.nodes["there"] = x
}

func liveSet(t *testing.T, key, value string) {
	t.Helper()
	old := getSetting(key)
	if _, err := setSetting(key, value); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setSetting(key, old) })
}

// ── where a request belongs ──

func TestV1457LiveWhereARequestBelongs(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "live-own-owner", false)
	member := newTestUser(t, srv, "live-own-member", false)
	share := ltShare(t, owner, owner.addConnection("live-own", "192.0.2.1:22"), "members", member)
	cred := polExec(t, `INSERT INTO credentials (owner_id, name) VALUES (?,'live-own')`, owner.userID)
	hook := polExec(t, `INSERT INTO git_sources (user_id, name, hook_id) VALUES (?,'live-own','live-own-hook')`, owner.userID)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM credentials WHERE id=?`, cred)
		db.Exec(`DELETE FROM git_sources WHERE id=?`, hook)
	})
	id, token := strconv.Itoa(share.ID), share.Token
	newLiveNodes(t, true).home(owner.userID, "there") // a job of the relay is at the home of its user
	for _, tc := range []struct {
		path  string
		user  int
		where ownerKind
	}{
		{"/api/tunnels", member.userID, ownerUser},
		{"/ws/ssh?id=1&share_id=" + id, owner.userID, ownerUser},
		{"/ws/share/" + token, owner.userID, ownerUser},
		{"/api/ai/sessions?share_id=" + id, member.userID, ownerUser}, // an AI session is at the home of who started it
		{"/api/ai/sessions/7/events", member.userID, ownerUser},
		{"/api/mcp/authorize/abc", 0, ownerLeader}, // /oauth/authorize left it at the leader
		{"/api/mcp/grants", member.userID, ownerUser},
		{fmt.Sprintf("/api/credentials/%d/rotate", cred), owner.userID, ownerUser},
		{fmt.Sprintf("/api/credentials/%d/rotation", cred), owner.userID, ownerUser},
		{fmt.Sprintf("/api/credentials/%d", cred), member.userID, ownerUser},
		{"/api/hooks/git/live-own-hook", owner.userID, ownerUser},
		{"/api/hooks/git/unknown", 0, ownerLeader},
		{fmt.Sprintf("/gitlab-relay?job=%d-%s", owner.userID, randomToken(20)), owner.userID, ownerUser},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.AddCookie(member.cookie)
		if user, where, err := clusterOwner(r); err != nil || user != tc.user || where != tc.where {
			t.Errorf("%s belongs to user %d (%d), %v; want %d (%d)", tc.path, user, where, err, tc.user, tc.where)
		}
	}

	// What runs through a share is at the home of the share's owner, but not an AI session.
	l := liveAccess{UserID: member.userID, ShareID: share.ID, ShareOwner: owner.userID}
	if l.homeUser() != owner.userID {
		t.Error("a terminal in a share is not at the home of the share's owner")
	}
	if l.ownHome = true; l.homeUser() != member.userID {
		t.Error("an AI session in a share is not at the home of who started it")
	}
}

// A request is served once, at the home of its user, whatever node it reached.
func TestV1457LiveRequestIsHandedOn(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "live-hand", false)
	n.home(u.userID, "here")
	var l struct{ Policy struct{ Node string } }
	if code := u.jsonDo("GET", "/api/tunnels", nil, &l); code != 200 || l.Policy.Node != "here" || n.wasAsked("request") {
		t.Fatalf("a request of a user of this node: %d %+v", code, l)
	}
	n.home(u.userID, "there")
	if code := u.jsonDo("GET", "/api/tunnels", nil, &l); code != 200 || !n.wasAsked(fmt.Sprintf("request %d /api/tunnels", u.userID)) {
		t.Fatalf("the request of a user of the other node stayed here: %d", code)
	}
}

// ── lists and orders that reach every node ──

func TestV1457LiveEveryNodeIsAsked(t *testing.T) {
	newTestServer(t)
	nodeViews["live-test"] = func(o nodeOrder) interface{} { return []string{"mine " + o.Key} }
	t.Cleanup(func() { delete(nodeViews, "live-test") })
	ask := func() string { return strings.Join(fromEveryNode[string](nodeOrder{Do: "live-test", Key: "k"}), ", ") }
	if got := ask(); got != "mine k" {
		t.Fatalf("one server: %q", got)
	}
	n := newLiveNodes(t, true)
	n.says(map[string]interface{}{"live-test": []string{"theirs"}})
	if got := ask(); got != "mine k, theirs" {
		t.Errorf("two nodes: %q", got)
	}
	n.on(callView, func(w http.ResponseWriter, _ *http.Request, _ []byte) { http.Error(w, "broken", 500) })
	if got := ask(); got != "mine k" {
		t.Errorf("a node that does not answer: %q", got)
	}
	n.on(callView, nil)
	if got := ask(); got != "mine k, mine k" { // the real answer of a node, from the memory of this process
		t.Errorf("the answer over the wire: %q", got)
	}
}

func TestV1457LiveAIOfOtherNodes(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "live-ai-admin", true)
	user := newTestUser(t, srv, "live-ai-user", false)
	n := newLiveNodes(t, true)
	n.home(admin.userID, "here")
	n.home(user.userID, "there")
	sid := polExec(t, `INSERT INTO ai_sessions (user_id, username, status, started_at, node) VALUES (?,?,'active',?,'there')`, user.userID, "live-ai-user", nowRFC())
	t.Cleanup(func() { db.Exec(`DELETE FROM ai_sessions WHERE id=?`, sid) })
	there := map[string]interface{}{"id": sid, "busy": true, "approvals": 2}
	n.says(map[string]interface{}{viewAI: []interface{}{there}, orderAISession: map[string]int{endedCount: 1}, orderAIUser: map[string]int{endedCount: 3}})

	find := func() map[string]interface{} {
		_, v := admin.aiDo("GET", "/api/admin/ai/sessions", nil)
		for _, x := range v.([]interface{}) {
			if s := asMap(x); int(s["id"].(float64)) == sid {
				return s
			}
		}
		t.Fatalf("the session is not in the list: %v", v)
		return nil
	}
	if s := find(); s["live"] != true {
		t.Errorf("a session of the other node counts as ended: %v", s)
	}
	if _, v := admin.aiDo("GET", fmt.Sprintf("/api/admin/ai/sessions/%d", sid), nil); asMap(asMap(v)["live"])["busy"] != true {
		t.Errorf("the state of a session of the other node: %v", v)
	}
	n.wasAsked("")
	if code, v := admin.aiDo("POST", fmt.Sprintf("/api/admin/ai/sessions/%d/kill", sid), nil); code != 200 || !n.wasAsked(`do {"do":"ai_session"`) {
		t.Errorf("end a session of the other node: %d %v", code, v)
	}
	if aiEndForUser(user.userID, admin.userID, "test"); !n.wasAsked(`do {"do":"ai_user_off","user":` + strconv.Itoa(user.userID)) {
		t.Error("AI was not turned off for the user at the other node")
	}

	// Without the node nothing of it is live any more.
	n.died()
	if s := find(); s["live"] == true {
		t.Errorf("a session that runs nowhere counts as live: %v", s)
	}

	// The alarm about blocked commands is raised once, not at every node.
	msg, _ := json.Marshal([]nodeMessage{{Kind: msgAIBlast, User: user.userID}})
	if _, err := nodeTakeMessages(n.here, "there", msg); err != nil {
		t.Fatal(err)
	}
	aiBlast.Lock()
	at := aiBlast.alerted[user.userID]
	delete(aiBlast.alerted, user.userID)
	aiBlast.Unlock()
	if at.IsZero() {
		t.Error("this node does not know that the other one raised the alarm")
	}
}

func TestV1457LiveMCPConnectionsOfOtherNodes(t *testing.T) {
	e := newMCPEnv(t)
	_, grant := e.pat("read_only", []string{"read_logs"}, nil)
	n := newLiveNodes(t, true)
	n.home(e.admin.userID, "here")
	n.home(e.user.userID, "here")
	n.says(map[string]interface{}{viewMCP: []mcpUse{{Grant: grant, Clients: 2, Sessions: []map[string]interface{}{{"id": 5, "connection": "demo-api"}}}}})
	code, v := e.admin.aiDo("GET", "/api/admin/mcp/grants", nil)
	var g map[string]interface{}
	for _, x := range v.([]interface{}) {
		if int64(asMap(x)["id"].(float64)) == grant {
			g = asMap(x)
		}
	}
	if code != 200 || fmt.Sprint(g["mcp_sessions"]) != "2" || g["live"] != true || len(g["sessions"].([]interface{})) != 1 {
		t.Errorf("the administrator's list: %d %v", code, g)
	}
	sum := mcpUsesOf([]mcpUse{{Grant: 1, Clients: 1}, {Grant: 1, Clients: 2, Sessions: []map[string]interface{}{{"id": 1}}}, {Grant: 2}})
	if sum[1].Clients != 3 || len(sum[1].Sessions) != 1 || sum[2].Clients != 0 {
		t.Errorf("uses of two nodes: %+v", sum)
	}
}

func TestV1457LiveWhoIsOnline(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "live-on-admin", true)
	owner := newTestUser(t, srv, "live-on-owner", false)
	member := newTestUser(t, srv, "live-on-member", false)
	share := ltShare(t, owner, owner.addConnection("live-on", "192.0.2.1:22"), "members", member)
	n := newLiveNodes(t, true)
	n.home(admin.userID, "here")
	n.home(owner.userID, "there")
	n.says(map[string]interface{}{viewRooms: []roomPeople{{Share: share.ID, Keys: []string{fmt.Sprintf("u%d", member.userID)}}}, viewOnline: []int{member.userID}})
	if keys := roomPeopleOf(share); len(keys) != 1 {
		t.Errorf("people in a room of the other node: %v", keys)
	}
	if on := usersConnected(); !on[member.userID] || on[owner.userID] {
		t.Errorf("connected users: %v", on)
	}
	polExec(t, `UPDATE auth_sessions SET last_active_at='2020-01-01T00:00:00Z' WHERE user_id IN (?,?)`, owner.userID, member.userID)
	_, v := admin.aiDo("GET", "/api/admin/users", nil)
	b, _ := json.Marshal(v)
	var users []struct {
		ID     int  `json:"id"`
		Online bool `json:"online"`
	}
	if json.Unmarshal(b, &users) != nil {
		t.Fatalf("users: %s", b)
	}
	for _, u := range users {
		if u.ID == member.userID && !u.Online || u.ID == owner.userID && u.Online {
			t.Errorf("user %d online: %v", u.ID, u.Online)
		}
	}
	n.home(owner.userID, "here")
	if n.wasAsked(""); len(roomPeopleOf(share)) != 0 || n.wasAsked("view") {
		t.Error("the room of a user of this node was looked for elsewhere")
	}
}

// ── tunnels ──

type liveTunnel struct {
	c   *testClient
	def tunnelDef
	key string
}

func newLiveTunnel(t *testing.T, c *testClient, sshAddr, name string) liveTunnel {
	t.Helper()
	var defs []tunnelDef
	path := fmt.Sprintf("/api/connections/%d/tunnels", c.addConnection(name, sshAddr))
	if code := c.jsonDo("PUT", path, []map[string]interface{}{{"name": name, "kind": "dynamic", "bind_host": "127.0.0.1", "start_mode": "always"}}, &defs); code != 200 || len(defs) != 1 {
		t.Fatalf("save the tunnel: %d", code)
	}
	def, err := loadTunnelDef(defs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	x := liveTunnel{c, def, "t" + strconv.Itoa(def.ID)}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM connection_tunnels WHERE id=?`, def.ID)
		tunnelMgr.stop(x.key, 0, "test")
		tunnelMgr.forget(map[int]bool{c.userID: true})
	})
	if _, err := tunnelMgr.start(x.key, def, x.conn(), c.userID, "always", nil); err != nil {
		t.Fatal(err)
	}
	return x
}

func (x liveTunnel) conn() Connection {
	c, err := loadConnection(x.def.ConnID)
	if err != nil {
		x.c.t.Fatal(err)
	}
	return c
}

func (x liveTunnel) runs() bool {
	t := tunnelMgr.get(x.key)
	return t != nil && t.view().State == "up"
}

func (x liveTunnel) known() (waits, halted bool, retry tunnelRetry) {
	tunnelMgr.mu.Lock()
	defer tunnelMgr.mu.Unlock()
	_, waits = tunnelMgr.waiting[x.def.ID]
	return waits, tunnelMgr.halted[x.def.ID], tunnelMgr.retry[x.def.ID]
}

func TestV1457LiveAlwaysOnTunnelFollowsTheHome(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "live-tun-home", false)
	addr := startTestSSHServer(t)
	n := newLiveNodes(t, true)
	n.home(u.userID, "here")
	x := newLiveTunnel(t, u, addr, "live-tun-home")
	if v := tunnelMgr.get(x.key).view(); v.Node != "here" || v.NodeHost != "192.0.2.10" {
		t.Errorf("the node of the tunnel: %q %q", v.Node, v.NodeHost)
	}
	stop := func() {
		tunnelMgr.stop(x.key, 0, "test")
		waitUntil(t, "the end", func() bool { return tunnelMgr.get(x.key) == nil })
		tunnelMgr.halt(x.def, false)
	}
	start := func(now time.Time) bool { // a start is under way when followHomes returns
		_, _, before := x.known()
		tunnelMgr.followHomes(now)
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if x.runs() {
				return true
			}
			if _, _, r := x.known(); tunnelMgr.get(x.key) == nil && (r.fails > before.fails || !runsHere(u.userID)) {
				return false
			}
		}
		return false
	}

	n.home(u.userID, "there")
	stop()
	tunnelMgr.startAlways()
	tunnelMgr.startOneAlways(x.def)
	if start(time.Now()) {
		t.Fatal("an always-on tunnel started at a node that is not the home of its owner")
	}
	n.home(u.userID, "here")
	if !start(time.Now()) {
		t.Fatal("the new home did not start the tunnel")
	}

	// Stopped by its owner, it stays off until the next home or the next start of WRM.
	if code := u.jsonDo("POST", "/api/tunnels/"+x.key+"/stop", nil, nil); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	waitUntil(t, "the end", func() bool { return tunnelMgr.get(x.key) == nil })
	tunnelMgr.followHomes(time.Now())
	if _, halted, _ := x.known(); !halted || tunnelMgr.get(x.key) != nil {
		t.Error("a tunnel that its owner stopped came back")
	}
	leaveUsers(map[int]bool{u.userID: true}) // the home went and came back
	if _, halted, _ := x.known(); halted || !start(time.Now()) {
		t.Error("the tunnel did not start with the next home")
	}
	stop()

	// One that does not start is tried again, less and less often.
	polExec(t, `UPDATE connections SET host='127.0.0.1:1' WHERE id=?`, x.def.ConnID)
	now := time.Now()
	if start(now) {
		t.Fatal("a tunnel without a server started")
	}
	_, _, r := x.known()
	if tunnelMgr.followHomes(now); r.fails != 1 || r.at.Before(now.Add(20*time.Second)) || tunnelMgr.get(x.key) != nil {
		t.Errorf("tried again at once: %+v", r)
	}
	polExec(t, `UPDATE connections SET host=? WHERE id=?`, addr, x.def.ConnID)
	if !start(r.at.Add(time.Second)) {
		t.Error("the tunnel was not tried again")
	}
	stop()

	// One server alone does not start tunnels again by itself.
	cluster = nil
	tunnelMgr.followHomes(time.Now())
	if tunnelMgr.get(x.key) != nil {
		t.Error("a single server started a tunnel again")
	}
	cluster = n.here
}

func TestV1457LiveTunnelsOfOtherNodes(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "live-tun-admin", true)
	u := newTestUser(t, srv, "live-tun-user", false)
	other := newTestUser(t, srv, "live-tun-other", false)
	n := newLiveNodes(t, true)
	for _, c := range []*testClient{admin, u, other} {
		n.home(c.userID, "here")
	}
	x := newLiveTunnel(t, u, startTestSSHServer(t), "live-tun-b")
	n.says(map[string]interface{}{viewTunnels: []tunnelView{{Key: "t999999", Owner: "a-user", ConnName: "a", Running: true, Node: "there", NodeHost: "192.0.2.11"}}})
	var all []tunnelView
	if code := admin.jsonDo("GET", "/api/tunnels?all=1", nil, &all); code != 200 || len(all) < 2 || !slices.ContainsFunc(all, func(v tunnelView) bool { return v.Node == "there" }) ||
		!slices.ContainsFunc(all, func(v tunnelView) bool { return v.Key == x.key && v.Node == "here" }) {
		t.Fatalf("the tunnels of all nodes: %d %+v", code, all)
	}

	n.wasAsked("")
	if code := admin.jsonDo("POST", "/api/tunnels/t999999/stop", nil, nil); code != 200 || !n.wasAsked(fmt.Sprintf(`do {"do":"tunnel_stop","by":%d,"key":"t999999"}`, admin.userID)) {
		t.Errorf("stop a tunnel of the other node: %d", code)
	}
	if code := other.jsonDo("POST", "/api/tunnels/"+x.key+"/stop", nil, nil); code != 404 || !x.runs() {
		t.Errorf("somebody else stopped a tunnel: %d", code)
	}
	// The other node asks this one: who may stop the tunnel is decided here.
	order := func(o nodeOrder) map[string]int {
		b, _ := json.Marshal(o)
		out, err := nodeTakeOrder(n.here, "there", b)
		if err != nil {
			t.Fatal(err)
		}
		return out.(map[string]int)
	}
	if got := order(nodeOrder{Do: orderTunnelStop, Key: x.key, By: other.userID}); got[countRefused] != 1 || !x.runs() {
		t.Errorf("an order for somebody without the right: %v", got)
	}
	was := tunnelMgr.get(x.key)
	order(nodeOrder{Do: orderTunnelsRestart, IDs: []int{x.def.ConnID}})
	waitUntil(t, "the restart after a changed credential", func() bool { return tunnelMgr.get(x.key) != was && x.runs() })
	if got := order(nodeOrder{Do: orderTunnelStop, Key: x.key, By: admin.userID}); got[endedCount] != 1 {
		t.Errorf("an order of an administrator: %v", got)
	}
	n.wasAsked("")
	if restartTunnels(x.def.ConnID); !n.wasAsked(`do {"do":"tunnels_restart"`) {
		t.Error("a changed connection does not restart its tunnels at the other node")
	}
}

// ── Git ──

// A run is started once, by the node that is the home of its user.
func TestV1457LiveGitRunStartsOnce(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "live-git", true)
	n := newLiveNodes(t, true)
	add := func(state, at string) int {
		id := polExec(t, `INSERT INTO git_runs (user_id, kind, state, label, params, created_at, scheduled_at) VALUES (?,'restart',?,'live','{}',?,?)`, u.userID, state, nowStamp(), at)
		t.Cleanup(func() { db.Exec(`DELETE FROM git_runs WHERE id=?`, id) })
		return id
	}
	row := func(id int) (state, node string) {
		if err := db.QueryRow(`SELECT state, node FROM git_runs WHERE id=?`, id).Scan(&state, &node); err != nil {
			t.Fatal(err)
		}
		return
	}
	id := add("scheduled", time.Now().UTC().Add(-time.Second).Format(time.RFC3339))
	n.home(u.userID, "there")
	gitSchedulerTick(time.Now())
	if state, _ := row(id); state != "scheduled" {
		t.Fatalf("a node that is not the home of the user took the run: %s", state)
	}
	n.home(u.userID, "here")
	gitSchedulerTick(time.Now())
	waitUntil(t, "the run", func() bool {
		state, _ := row(id)
		return state != "scheduled" && state != "running" && state != "starting"
	})
	if _, node := row(id); node != "here" {
		t.Errorf("the run is at node %q", node)
	}
	waitUntil(t, "the messages about the end of the run", func() bool {
		stacks := make([]byte, 1<<20)
		return !bytes.Contains(stacks[:runtime.Stack(stacks, true)], []byte("executeGitRun"))
	})

	for _, state := range []string{"cancelled", "running", "done"} { // changed since it was read
		id := add(state, "")
		if err := startGitRun(u.userID, id, nil); err == nil {
			t.Errorf("a run that is %s was started", state)
		}
		if got, node := row(id); got != state || node != "" {
			t.Errorf("a run that is %s became %s at node %q", state, got, node)
		}
		gitLive.Lock()
		if gitLive.busy[u.userID] != 0 || gitLive.runs[id] != nil {
			t.Error("the refused run is still in the memory")
		}
		gitLive.Unlock()
	}

	// What a node left behind is closed with its name, and nothing of another node.
	mine, theirs := add("running", ""), add("running", "")
	polExec(t, `UPDATE git_runs SET node='there' WHERE id=?`, theirs)
	polExec(t, `UPDATE git_runs SET node='here' WHERE id=?`, mine)
	if err := closeWorkOf("there"); err != nil {
		t.Fatal(err)
	}
	if a, _ := row(mine); a != "running" {
		t.Errorf("the run of a node that runs: %s", a)
	}
	if b, _ := row(theirs); b != "interrupted" {
		t.Errorf("the run of a node that is gone: %s", b)
	}
}

// Another member's home reaches the GitLab client that is connected to the first member's home.
func TestV1457LiveGitLabClientOfAnotherNode(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "live-relay", false)
	src := gitSource{ID: polExec(t, `INSERT INTO git_sources (user_id, kind, name, url) VALUES (?,'gitlab','live relay','https://gitlab.example.com')`, u.userID)}
	t.Cleanup(func() { db.Exec(`DELETE FROM git_sources WHERE id=?`, src.ID) })
	saveGitWorkspace(u.userID, &gitCatalog{Apps: []gitCatalogApp{{Name: "demo-api", Project: "demo/demo-api", Ref: "main", Include: []string{"**"}}}, FallbackBranches: []string{"main"}},
		&gitSettings{SourceID: src.ID, Mode: "live", RefMode: "catalog"})
	if code := u.jsonDo("PUT", fmt.Sprintf("/api/git/client/%d", src.ID), map[string]interface{}{"enabled": true}, nil); code != 200 {
		t.Fatalf("client access: %d", code)
	}
	src, _ = loadGitSource(u.userID, src.ID)
	n := newLiveNodes(t, true)
	api, err := gitAPIBase("gitlab", src.URL)
	if err != nil {
		t.Fatal(err)
	}
	refresh, _, err := newGitRelayJob(src, u.userID)
	if err != nil {
		t.Fatal(err)
	}
	refresh.cancel()
	if id, _, _ := strings.Cut(refresh.ID, "-"); id != strconv.Itoa(u.userID) {
		t.Errorf("the job %q does not name its user", refresh.ID)
	}
	// A client that stays connected after its snapshot is published.
	ctx, cancel := context.WithCancel(context.Background())
	job := &gitRelayJob{ID: "live-relay", Source: src, UserID: u.userID, Generation: refresh.Generation + 1, ctx: ctx, cancel: cancel, Created: time.Now(),
		State: "refreshing", Pending: map[int]*gitRelayRequest{}, Stage: map[string]gitRelayResponse{}, Projects: []string{"demo/demo-api"}}
	gitRelayJobs.Lock()
	gitRelayJobs.m[job.ID] = job
	gitRelayJobs.Unlock()
	t.Cleanup(func() {
		cancel()
		gitRelayJobs.Lock()
		delete(gitRelayJobs.m, job.ID)
		delete(gitRelayJobs.m, refresh.ID)
		gitRelayJobs.Unlock()
	})
	ask := func() (*http.Response, error) {
		req, _ := http.NewRequest("GET", api+"/projects/"+"demo%2Fdemo-api"+"/repository/branches", nil)
		return (&gitRelayTransport{Source: src.ID, UserID: u.userID, API: api}).askOtherRelays(req, job.Generation)
	}
	if resp, err := ask(); resp != nil || err != nil {
		t.Fatalf("no client is connected yet: %v %v", resp, err)
	}
	job.mu.Lock()
	job.State, job.LastSeen = "cached", time.Now().Add(time.Hour)
	job.mu.Unlock()
	go func() { // the client
		for job.ctx.Err() == nil {
			job.mu.Lock()
			for _, p := range job.Pending {
				select {
				case p.response <- gitRelayResponse{Status: 200, Type: "application/json", Next: "2", Body: []byte(`[{"name":"main"}]`)}:
				default:
				}
			}
			job.mu.Unlock()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	resp, err := ask()
	if err != nil || resp == nil {
		t.Fatalf("the client of the other node: %v %v", resp, err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != `[{"name":"main"}]` || resp.Header.Get("X-Next-Page") != "2" || !n.wasAsked("git_relay") {
		t.Errorf("the answer through the other node: %d %s %v", resp.StatusCode, body, resp.Header)
	}

	job.cancel()
	if relayConnected(src.ID, job.Generation) {
		t.Error("a client that is gone counts as connected")
	}
	n.says(map[string]interface{}{viewRelays: []relayThere{{src.ID, job.Generation}}})
	if !relayConnected(src.ID, job.Generation) || relayConnected(src.ID, job.Generation+1) {
		t.Error("the client at the other node is not seen")
	}
}

// ── recordings ──

func TestV1457LiveRecordingOfAnotherNode(t *testing.T) {
	e := newFileEnv(t, "live-rec")
	n := newLiveNodes(t, true)
	n.home(e.admin.userID, "here")
	r := e.record("recorded elsewhere")
	at := func(node string) {
		polExec(t, `UPDATE terminal_sessions SET node=? WHERE id=?`, node, r.session)
	}
	at("there")
	resp, err := n.here.nodeOpen(context.Background(), "there", streamRecording, recordingAsk{Path: r.rel}, false) // what a node sends
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(resp.Body); !bytes.Equal(b, r.file) {
		t.Errorf("%d bytes of the recording came, not %d", len(b), len(r.file))
	}
	resp.Body.Close()
	for _, bad := range []string{"../wrm.db", "", "/etc/hostname", "v1455/01/none.cast.gz"} {
		_, err := n.here.nodeOpen(context.Background(), "there", streamRecording, recordingAsk{Path: bad}, false)
		if no := (*nodeAnswer)(nil); !errors.As(err, &no) || no.status != 404 {
			t.Errorf("a node sends the file %q: %v", bad, err)
		}
	}

	if err := os.Remove(r.local()); err != nil {
		t.Fatal(err)
	}
	sends := func(f func(w http.ResponseWriter, r *http.Request, in []byte)) { n.on(streamRecording, f) }
	sends(func(w http.ResponseWriter, _ *http.Request, in []byte) {
		if !strings.Contains(string(in), r.rel) {
			http.Error(w, "none", 404)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(r.file)))
		w.Write(r.file)
	})
	e.wantPlays("the file at the other node", r)
	at("") // from the time before there were nodes
	e.wantPlays("the file at an unknown node", r)
	at("there")

	sends(func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set("Content-Length", strconv.Itoa(len(r.file)))
		w.Write(r.file[:len(r.file)-9]) // its end is missing: the connection breaks
	})
	broken := func() (string, error) {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/recordings/%d/cast", e.admin.srv.URL, r.session), nil)
		req.AddCookie(e.admin.cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	if body, err := broken(); err == nil {
		t.Errorf("a part was taken for the whole recording: %s", body)
	}
	sends(func(w http.ResponseWriter, _ *http.Request, _ []byte) { http.Error(w, "none", 404) })
	if code, body := e.play(r); code != 404 {
		t.Errorf("the other node does not have the file: %d %s", code, body)
	}
	n.died()
	if code, body := e.play(r); code != 503 || !strings.Contains(body, "node there") {
		t.Errorf("the node with the file is gone: %d %s", code, body)
	}
	at("removed")
	if code, body := e.play(r); code != 404 {
		t.Errorf("the file was at a node that nobody knows: %d %s", code, body)
	}
}

// ── addons ──

// The home of the user who is signed in to an app serves the app, also when it is not the home of
// the administrator who configured the instance.
func TestV1457LiveAppIsServedAtTheHomeOfItsUser(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "live-app-admin", true)
	u := newTestUser(t, srv, "live-app-user", false)
	n := newLiveNodes(t, true)
	n.home(admin.userID, "here")
	n.home(u.userID, "there")
	app := newLTApp(t, admin, "live.app", admin.addConnection("live-app", startTestSSHServer(t)), true, "user:live-app-user")
	t.Cleanup(func() { addonReq(admin, "DELETE", "/api/addons/live.app", "") })
	n.wasAsked("")
	ws, code := app.socket(u)
	if ws == nil || !ltEcho(ws, "through two nodes") {
		t.Fatalf("no WebSocket: %d", code)
	}
	for _, path := range []string{"/__wrm/enter", "/ws"} {
		n.mu.Lock()
		found := slices.Contains(n.asked, fmt.Sprintf("request %d %s", u.userID, path))
		n.mu.Unlock()
		if !found {
			t.Errorf("%s was not handed to the home of the user: %q", path, n.asked)
		}
	}
	n.wasAsked("")
	if ws, code := app.socket(admin); ws == nil || !ltEcho(ws, "here") || n.wasAsked("request") {
		t.Errorf("the app of a user of this node: %d", code)
	}

	// The end of an instance reaches every node.
	if addonAppStop(app.iid, "changed"); !n.wasAsked(`do {"do":"app_stop"`) {
		t.Error("the other node keeps the connections of a changed instance")
	}

	// A request without a sign-in to the app finds no user in what it says.
	for _, tc := range []struct{ path, cookie string }{{"/", ""}, {"/", "1.2.3"}, {"/", fmt.Sprintf("%d.1.1.9999999999.x.y", u.userID)}, {"/__wrm/enter?t=x", ""}} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.AddCookie(&http.Cookie{Name: addonAppCookieName + strconv.Itoa(app.iid), Value: tc.cookie})
		if uid := addonAppUserOf(r, app.iid); uid != 0 {
			t.Errorf("%s with the cookie %q belongs to user %d", tc.path, tc.cookie, uid)
		}
	}
}

// Every node listens on the port that was chosen for an instance, and on no other.
func TestV1457LivePortOfAnApp(t *testing.T) {
	newTestServer(t)
	newLiveNodes(t, true)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	liveSet(t, "addon_app_ports", fmt.Sprintf("%d-%d", port, port+1))
	const iid = 570001
	t.Cleanup(func() { addonAppStopHere(iid, "") })
	addonAppOpenPort(iid, addonAppConf{Port: port}) // taken by another program: no other port is right
	if addonAppRT(iid).listening() {
		t.Fatal("the app got another port")
	}
	ln.Close()
	addonAppOpenPort(iid, addonAppConf{Port: port})
	if rt := addonAppRT(iid); !rt.listening() || int(rt.port.Load()) != port {
		t.Fatalf("the app is not on port %d", port)
	}
	addonAppRT(iid).rest() // nobody uses it: requests can still arrive here
	if !addonAppRT(iid).listening() {
		t.Error("the port was closed")
	}
	addonAppStopHere(iid, "")
	if _, err := addonAppListen(iid, &addonAppConf{Port: port + 2}, true); err == nil {
		t.Error("a port outside the range was opened")
	}
}

// A program on "this computer" is reached through the node it is on.
func TestV1457LiveProgramOfAnotherNode(t *testing.T) {
	newTestServer(t)
	n := newLiveNodes(t, true)
	prog, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer prog.Close()
	go func() {
		for {
			c, err := prog.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	conf := addonAppConf{Local: true, Node: "there", LocalPort: 28700}
	if addonLocalAway(conf) != "there" || addonLocalAway(addonAppConf{Local: true, Node: "here"}) != "" || addonLocalAway(addonAppConf{ConnID: 1}) != "" {
		t.Error("the node of a program")
	}
	// The node with the program checks it for itself; this process has no such instance.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if c, err := addonLocalDialAway(ctx, 570002, "there", 28700); err == nil || !strings.Contains(err.Error(), "node there") {
		t.Errorf("a program that is not there: %v %v", c, err)
	}
	n.on(streamAddonLocal, func(w http.ResponseWriter, r *http.Request, in []byte) {
		if string(in) != `{"instance":570002,"port":28700}` {
			t.Errorf("asked for %s", in)
		}
		c, err := net.Dial("tcp", prog.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		nodePipe(w, r, c)
	})

	conn, err := addonLocalDialAway(ctx, 570002, "there", 28700)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<14)
	go conn.Write(big)
	got := make([]byte, len(big))
	if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, big) {
		t.Errorf("the connection through the other node: %v", err)
	}
	cancel() // limited only the opening
	if _, err := conn.Write([]byte("more")); err != nil {
		t.Errorf("the connection ended with the context of its start: %v", err)
	} else if _, err := io.ReadFull(conn, got[:4]); err != nil || string(got[:4]) != "more" {
		t.Errorf("the connection ended with the context of its start: %q %v", got[:4], err)
	}
	read := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(io.LimitReader(conn, 1<<20))
		read <- err
	}()
	conn.Close()
	<-read // a waiting read ends with the connection
	n.died()
	if _, err := addonLocalDialAway(context.Background(), 570002, "there", 28700); err == nil {
		t.Error("a program at a node that is gone was reached")
	}
}

func TestV1457LiveAddonFilesOfAnotherNode(t *testing.T) {
	e := newFileEnv(t, "live-files")
	n := newLiveNodes(t, true)
	n.home(e.admin.userID, "here")
	const id = "live.files"
	e.install(id, "1.0.0", "first version")
	if r := addonReq(e.admin, "POST", "/api/addons/"+id+"/enable", ""); r.Code != 200 {
		t.Fatal(r.Code, r.Raw)
	}
	body, _, err := packInstalled("0/" + id)
	if err != nil {
		t.Fatal(err)
	}
	send := func(b []byte) {
		n.on(streamAddonFiles, func(w http.ResponseWriter, _ *http.Request, _ []byte) { w.Write(b) })
	}
	// What a node sends, and that it sends only the version it is asked for.
	ref := addonRef{ID: id}
	rec, _ := addonGetRef(ref)
	want := addonTreeHash(rec.files)
	for _, tc := range []struct {
		want string
		ok   bool
	}{{want, true}, {"", false}, {"0" + want, false}} {
		resp, err := n.here.nodeOpen(context.Background(), "there", streamAddonFiles, addonFilesAsk{"0/" + id, tc.want}, false)
		if (err == nil) != tc.ok {
			t.Errorf("the files with the sum %q: %v", tc.want, err)
		}
		if err == nil {
			resp.Body.Close()
		}
	}

	e.on("b")
	send(body)
	e.wantAddon("fetched from the other node", id, "first version")
	n.wasAsked("")
	if e.wantAddon("the copy", id, "first version"); n.wasAsked("addon_files") {
		t.Error("the files were fetched again")
	}
	e.on("c")
	bad := bytes.Clone(body)
	bad[len(bad)/2] ^= 1
	send(bad)
	if r := addonReq(e.admin, "GET", "/api/addons/"+id+"/asset/ui/panel.html", ""); r.Code == 200 {
		t.Errorf("damaged files were used: %s", r.Raw)
	}
	send(body)
	forgetNode()
	e.wantAddon("the next try", id, "first version")

	n.wasAsked("")
	if r := addonReq(e.admin, "DELETE", "/api/addons/"+id, ""); r.Code != 200 {
		t.Fatal(r.Code, r.Raw)
	}
	if !n.wasAsked(`do {"do":"addon_files"`) {
		t.Error("the other node keeps the files of a removed addon")
	}
	if exists(addonDir(id)) {
		t.Error("this node keeps the files of a removed addon")
	}
}

// The checks of addons are done by the leader; the others show what it found.
func TestV1457LiveAddonChecksOfTheLeader(t *testing.T) {
	newTestServer(t)
	const iid = 570003
	key := addonJobKey(iid, "health")
	set := func(run *addonJobRun) {
		addonJobRuns.Lock()
		if run == nil {
			delete(addonJobRuns.m, key)
		} else {
			addonJobRuns.m[key] = run
		}
		addonJobRuns.Unlock()
	}
	t.Cleanup(func() { set(nil) })
	at := time.Now().Truncate(time.Second)

	n := newLiveNodes(t, false)
	n.says(map[string]interface{}{viewAddonJobs: []addonJobThere{{Key: key, Run: addonJobRun{LastAt: at, LastErr: "HTTP 500", Failures: 4, Paused: true}}}})
	set(&addonJobRun{Failures: 1})
	if got := addonJobsOf(iid)[key]; !got.LastAt.Equal(at) || got.Failures != 4 || !got.Paused {
		t.Errorf("the state of a check of the leader: %+v", got)
	}
	addonJobsTick() // not the leader: nothing is done, and nothing old stays
	addonJobRuns.Lock()
	left := len(addonJobRuns.m)
	addonJobRuns.Unlock()
	if left != 0 {
		t.Errorf("%d checks at a node that is not the leader", left)
	}
	set(&addonJobRun{Failures: 5, Paused: true, NextAt: at.Add(time.Hour)})
	b, _ := json.Marshal(nodeOrder{Do: orderJobResume, IDs: []int{iid}, Key: "health"})
	if _, err := nodeTakeOrder(n.here, "there", b); err != nil {
		t.Fatal(err)
	}
	if got := addonJobsHere([]int{iid}); len(got) != 1 || got[0].Run.Paused || got[0].Run.Failures != 0 || !got[0].Run.NextAt.IsZero() {
		t.Errorf("a check that was resumed at another node: %+v", got)
	}
}

// ── users who come and go ──

func TestV1457LiveUsersWithWorkKeepTheHome(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "live-busy", false)
	n := newLiveNodes(t, true)
	n.home(u.userID, "here")
	home := func() string {
		var node string
		db.QueryRow(`SELECT node FROM cluster_homes WHERE user_id=?`, u.userID).Scan(&node)
		return node
	}
	run := &gitRun{ID: 570004, UserID: u.userID, State: "running"}
	gitLive.Lock()
	gitLive.busy[u.userID], gitLive.runs[run.ID] = run.ID, run
	gitLive.Unlock()
	t.Cleanup(run.leave)
	if n.here.giveBackHomes(); home() != "here" {
		t.Fatal("a user with a run lost the home")
	}
	addonApps.Lock()
	addonApps.tickets["live-ticket"] = addonAppTicket{uid: u.userID}
	addonApps.Unlock()

	leaveUsers(map[int]bool{u.userID: true}) // the node was away and the user has another home now
	run.mu.Lock()
	cancelled := run.cancel
	run.mu.Unlock()
	addonApps.Lock()
	_, ticket := addonApps.tickets["live-ticket"]
	addonApps.Unlock()
	if !cancelled || ticket {
		t.Errorf("left at the old home: run cancelled %v, ticket kept %v", cancelled, ticket)
	}
	run.leave()
	if n.here.giveBackHomes(); home() != "" {
		t.Error("the home of a user with nothing open was kept")
	}
}

// Files on the disk of a node bring their user back to it.
func TestV1457LiveUsersFollowTheirFiles(t *testing.T) {
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "wrm.db"))
	srv := newTestServer(t)
	mine, theirs := newTestUser(t, srv, "live-files-a", false), newTestUser(t, srv, "live-files-b", false)
	n := newLiveNodes(t, true)
	dir := mediumUserDir(mine.userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	n.home(mine.userID, "here")
	if usersWithFiles()[mine.userID] {
		t.Error("an empty folder counts as files")
	}
	if err := os.WriteFile(filepath.Join(dir, "config.zip"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n.here.giveBackHomes(); !usersWithFiles()[mine.userID] {
		t.Error("the files do not keep the home")
	}
	if node, _ := userFilesNode(mine.userID); node != "here" || userFilesAway(mine.userID) != "" {
		t.Errorf("the files are at node %q", node)
	}

	polExec(t, `INSERT INTO cluster_files (user_id, node, since) VALUES (?,'there',?)`, theirs.userID, nowRFC())
	if node, err := n.here.home(theirs.userID); err != nil || node != "there" {
		t.Errorf("a user with files at the other node gets the home %q %v", node, err)
	}
	polExec(t, `DELETE FROM cluster_homes WHERE user_id=?`, theirs.userID)
	n.here.homes.forgetAll()
	n.died()
	if node, err := n.here.home(theirs.userID); err != nil || node != "here" {
		t.Errorf("without that node the home is %q %v", node, err)
	}
	if text := userFilesAway(theirs.userID); !strings.Contains(text, "node there") {
		t.Errorf("the page of Medium does not say where the files are: %q", text)
	}

	// The first node that has files from the time before the nodes claims them, and only then.
	polExec(t, `DELETE FROM cluster_files`)
	n.here.claimUserFiles()
	polExec(t, `UPDATE cluster_files SET node='there'`)
	n.here.claimUserFiles()
	if node, _ := userFilesNode(mine.userID); node != "there" {
		t.Errorf("a start took the files from node there: %q", node)
	}
}

// A changed host key is accepted at another node than the one that met it.
func TestV1457LiveHostKeyOfAnotherNode(t *testing.T) {
	newTestServer(t)
	n := newLiveNodes(t, true)
	const name = "192.0.2.7:22|SHA256:demo"
	if _, found := pendingKeyOf(name); found {
		t.Fatal("a key that nobody met")
	}
	n.says(map[string]interface{}{viewHostKey: []pendingKeyThere{{Key: []byte("key"), Kind: "ssh-ed25519", User: 7, Own: true, Route: "via demo"}}})
	if k, found := pendingKeyOf(name); !found || string(k.key) != "key" || k.kind != "ssh-ed25519" || k.userID != 7 || !k.own || k.route != "via demo" {
		t.Errorf("the key the other node met: %v %+v", found, k)
	}
	pendingHostKeys.Lock()
	pendingHostKeys.m[name] = pendingHostKey{key: []byte("mine"), userID: 8}
	pendingHostKeys.Unlock()
	defer func() { pendingHostKeys.Lock(); delete(pendingHostKeys.m, name); pendingHostKeys.Unlock() }()
	if k, _ := pendingKeyOf(name); string(k.key) != "mine" {
		t.Errorf("the key this node met: %+v", k)
	}
	b, _ := json.Marshal(nodeOrder{Do: viewHostKey, Key: name})
	if out, err := nodeTakeView(n.here, "there", b); err != nil || string(out.([]pendingKeyThere)[0].Key) != "mine" {
		t.Errorf("what this node tells: %v %v", out, err)
	}
}
