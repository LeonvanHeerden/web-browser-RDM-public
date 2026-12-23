package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// v1457Pair makes this process the node "here", the leader, and starts a second node "there" in it.
// answer replaces what "there" does with calls.
func v1457Pair(t *testing.T, answer map[string]func(body []byte) interface{}) *clusterState {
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
	here, there := node("here", "127.0.0.1:1"), node("there", ln.Addr().String())
	for _, c := range []*clusterState{here, there} {
		for _, n := range []*clusterState{here, there} {
			c.nodes[n.name] = clusterNode{Name: n.name, Address: n.address, Cert: n.certText, Boot: n.boot, Version: AppVersion,
				Started: 1700000000, Age: 3, session: true, Leader: n == here, Info: n.info()}
		}
	}
	here.leader = true
	srv := &http.Server{Handler: http.HandlerFunc(there.serveNode), TLSConfig: there.serverTLS(), ReadHeaderTimeout: 10 * time.Second}
	go srv.ServeTLS(ln, "", "")
	real, was := map[string]func(*clusterState, string, []byte) (interface{}, error){}, cluster
	for name, f := range answer {
		real[name] = nodeCalls[name]
		nodeCalls[name] = func(_ *clusterState, _ string, body []byte) (interface{}, error) { return f(body), nil }
	}
	cluster = here
	t.Cleanup(func() {
		close(here.stop)
		srv.Close()
		here.peers.transport.CloseIdleConnections()
		cluster = was
		for name, f := range real {
			nodeCalls[name] = f
		}
		db.Exec(`DELETE FROM cluster_homes`)
		db.Exec(`DELETE FROM cluster_nodes`)
	})
	return here
}

type v1457NodesPage struct {
	Enabled  bool       `json:"enabled"`
	Postgres bool       `json:"postgres"`
	Node     string     `json:"node"`
	Leader   string     `json:"leader"`
	Nodes    []nodeView `json:"nodes"`
	Error    string     `json:"error"`
}

func (p v1457NodesPage) node(t *testing.T, name string) nodeView {
	t.Helper()
	for _, n := range p.Nodes {
		if n.Name == name {
			return n
		}
	}
	t.Fatalf("node %s is not in the list %+v", name, p.Nodes)
	return nodeView{}
}

func TestV1457NodesPageOfOneServer(t *testing.T) {
	srv := newTestServer(t)
	admin, user, auditor := newTestUser(t, srv, "v1457n-a1", true), newTestUser(t, srv, "v1457n-u1", false), newTestUser(t, srv, "v1457n-r1", false)
	db.Exec(`UPDATE users SET role='auditor' WHERE id=?`, auditor.userID)
	var page v1457NodesPage
	if code := admin.jsonDo("GET", "/api/admin/nodes", nil, &page); code != 200 || page.Enabled || len(page.Nodes) != 0 || page.Postgres != (testPG.base != "") {
		t.Fatalf("one server: %d %+v", code, page)
	}
	if code := auditor.jsonDo("GET", "/api/admin/nodes", nil, nil); code != 200 {
		t.Fatalf("an auditor may look: %d", code)
	}
	for who, c := range map[string]*testClient{"auditor": auditor, "user": user} {
		if code := c.jsonDo("DELETE", "/api/admin/nodes/node-1", nil, nil); code != 403 {
			t.Fatalf("%s removes a node: %d", who, code)
		}
	}
	if code := user.jsonDo("GET", "/api/admin/nodes", nil, nil); code != 403 {
		t.Fatalf("a user reads the nodes: %d", code)
	}
	if code := admin.jsonDo("DELETE", "/api/admin/nodes/node-1", nil, nil); code != 409 {
		t.Fatalf("remove a node of one server: %d", code)
	}
	var st map[string]interface{}
	if admin.jsonDo("GET", "/api/admin/status", nil, &st); st["terminals"] == nil || st["tunnels"] == nil || st["rooms"] == nil {
		t.Fatalf("overview of one server: %v", st)
	}
	for _, k := range []string{"node", "nodes_running", "nodes_silent"} {
		if _, ok := st[k]; ok {
			t.Errorf("one server names %s in the overview", k)
		}
	}
}

func v1457LiveThere([]byte) interface{} {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	return nodeLive{AI: 3,
		Terminals: []*termSession{{ID: "v1457t1", User: "bea", ConnName: "demo-web", Host: "web.example.com", Node: "there", Started: at},
			{ID: "v1457d1", User: "bea", ConnName: "demo-desk", Host: "desk.example.com", Node: "there", Desktop: true, Started: at.Add(time.Minute)}},
		Tunnels: []nodeTunnel{{tunnelView{Key: "t7", ConnName: "demo-db"}, "there"}},
		Rooms:   []map[string]interface{}{{"share_id": 5, "name": "demo-room", "owner": "bea", "node": "there", "participants": []string{}}}}
}

func TestV1457NodesPageShowsEveryNode(t *testing.T) {
	c := v1457Pair(t, map[string]func([]byte) interface{}{callLive: v1457LiveThere})
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1457n-a2", true)
	bea := newTestUser(t, srv, "v1457n-bea", false)
	c.homes.set(admin.userID, "here")
	for _, h := range []struct {
		user int
		node string
	}{{admin.userID, "here"}, {bea.userID, "there"}, {1 << 30, "there"}} { // the last account was deleted
		if _, err := db.Exec(`INSERT INTO cluster_homes (user_id, node, since) VALUES (?,?,?)`, h.user, h.node, nowRFC()); err != nil {
			t.Fatal(err)
		}
	}
	mute, err := newClusterState("", "mute", "127.0.0.1:1", "127.0.0.1:1") // nothing listens there
	if err != nil {
		t.Fatal(err)
	}
	c.nodes["mute"] = clusterNode{Name: "mute", Address: mute.address, Cert: mute.certText, Age: 5, session: true, Version: AppVersion, Info: `{"config":"x","env":{"WRM_LOCKDOWN":"1"}}`}
	c.nodes["killed"] = clusterNode{Name: "killed", Age: 500, session: true, Leader: true, Info: `not json`}
	c.nodes["off"] = clusterNode{Name: "off", Age: 2, Stopped: true}
	c.foreign = map[string]clusterNode{"odd": {Name: "odd", Age: 1, session: true}}

	var page v1457NodesPage
	if code := admin.jsonDo("GET", "/api/admin/nodes", nil, &page); code != 200 || !page.Enabled || page.Node != "here" || page.Leader != "here" {
		t.Fatalf("nodes: %d %+v", code, page)
	}
	for name, state := range map[string]string{"here": nodeRuns, "there": nodeRuns, "mute": nodeSilent, "killed": nodeGone, "off": nodeStopped, "odd": nodeForeign} {
		n := page.node(t, name)
		if n.State != state || n.Leader != (name == "here") || (n.Live != nil) != (state == nodeRuns) {
			t.Errorf("%s: %+v, want %s", name, n, state)
		}
	}
	there := page.node(t, "there")
	if want := (nodeCounts{Terminals: 1, Desktops: 1, AI: 3, Tunnels: 1, Rooms: 1}); *there.Live != want || there.Users != 1 || there.Version != AppVersion || there.OS == "" || there.Age != 3 || there.Started != 1700000000 {
		t.Errorf("there: %+v %+v", there, there.Live)
	}
	if len(there.Differs) != 0 {
		t.Errorf("the same environment is shown as different: %v", there.Differs)
	}
	if d := page.node(t, "mute").Differs; len(d) == 0 || !strings.Contains(strings.Join(d, " "), "WRM_LOCKDOWN") {
		t.Errorf("the variable that differs is not named: %v", d)
	}
}

func TestV1457NodeConfigIsComparedWithoutItsValues(t *testing.T) {
	t.Setenv("WRM_TRUSTED_PROXIES", "")
	t.Setenv("WRM_LOCKDOWN", "")
	c := &clusterState{}
	read := func() (i nodeInfo) {
		if strings.Contains(c.info(), "10.9.8.7") {
			t.Fatal("the entry of a node shows the value of a variable")
		}
		if err := json.Unmarshal([]byte(c.info()), &i); err != nil {
			t.Fatal(err)
		}
		return i
	}
	plain := read()
	t.Setenv("WRM_TRUSTED_PROXIES", "10.9.8.7")
	proxied := read()
	if plain.Config == proxied.Config || strings.Join(plain.differs(proxied), ",") != "WRM_TRUSTED_PROXIES" || strings.Join(proxied.differs(plain), ",") != "WRM_TRUSTED_PROXIES" {
		t.Fatalf("set on one node only: %v, %v", plain, proxied)
	}
	t.Setenv("WRM_TRUSTED_PROXIES", "10.9.8.8")
	if other := read(); strings.Join(other.differs(proxied), ",") != "WRM_TRUSTED_PROXIES" {
		t.Fatalf("another value: %v, %v", other, proxied)
	}
	t.Setenv("WRM_TRUSTED_PROXIES", "10.9.8.7")
	t.Setenv("WRM_TURN_PUBLIC_IP", "10.9.8.1") // every node has its own
	if same := read(); same.differs(proxied) != nil {
		t.Fatalf("the same value: %v", same.differs(proxied))
	}
}

func TestV1457AdminListsCoverAllNodes(t *testing.T) {
	orders := make(chan nodeOrder, 4)
	ended := 1
	c := v1457Pair(t, map[string]func([]byte) interface{}{callLive: v1457LiveThere, callDo: func(body []byte) interface{} {
		var o nodeOrder
		json.Unmarshal(body, &o)
		orders <- o
		return map[string]int{endedCount: ended}
	}})
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1457n-a3", true)
	killed := make(chan string, 1)
	mine := &termSession{ID: "v1457mine", User: "v1457n-a3", ConnName: "demo-api", Node: "here", Started: time.Date(2026, 12, 1, 8, 0, 30, 0, time.UTC), kill: func(why string) { killed <- why }}
	registerTerminal(mine)
	defer unregisterTerminal(mine.ID)

	type entry struct{ ID, Key, Name, Node string }
	type overview struct {
		Node                      string
		Running                   int      `json:"nodes_running"`
		Silent                    []string `json:"nodes_silent"`
		Terminals, Tunnels, Rooms []entry
	}
	var st overview
	if code := admin.jsonDo("GET", "/api/admin/status", nil, &st); code != 200 || st.Node != "here" || st.Running != 2 || len(st.Silent) != 0 {
		t.Fatalf("overview: %d %+v", code, st)
	}
	order := "" // tests that ran before can have left something at this node
	for _, x := range st.Terminals {
		if strings.HasPrefix(x.ID, "v1457") {
			order += x.ID + "@" + x.Node + " "
		}
	}
	if order != "v1457t1@there v1457mine@here v1457d1@there " {
		t.Errorf("terminals of all nodes, the oldest first: %s", order)
	}
	there := func(list []entry) (n int) {
		for _, x := range list {
			if x.Node == "there" {
				n++
			}
		}
		return n
	}
	if there(st.Tunnels) != 1 || there(st.Rooms) != 1 {
		t.Errorf("tunnels %+v, rooms %+v", st.Tunnels, st.Rooms)
	}

	if code := admin.jsonDo("POST", "/api/admin/terminals/v1457t1/kill", nil, nil); code != 200 {
		t.Fatalf("end a terminal at another node: %d", code)
	}
	if o := <-orders; o.Do != orderTerminal || o.Key != "v1457t1" || o.By != admin.userID || o.Reason == "" {
		t.Errorf("order for the other node: %+v", o)
	}
	if len(killed) != 0 {
		t.Error("a terminal of this node was ended too")
	}
	var target string
	db.QueryRow(`SELECT target || ' ' || details FROM audit_log WHERE action='admin.terminal_killed' ORDER BY id DESC LIMIT 1`).Scan(&target)
	if !strings.HasPrefix(target, "demo-web ") || !strings.Contains(target, `"node":"there"`) || !strings.Contains(target, `"user":"bea"`) || !strings.Contains(target, "web.example.com") {
		t.Errorf("audit entry: %s", target)
	}
	if code := admin.jsonDo("POST", "/api/admin/terminals/v1457mine/kill", nil, nil); code != 200 {
		t.Fatalf("end a terminal of this node: %d", code)
	}
	if why := <-killed; why == "" {
		t.Error("ended without a reason")
	}
	<-orders
	ended = 0
	var answer struct{ Error string }
	if code := admin.jsonDo("POST", "/api/admin/terminals/v1457d1/kill", nil, &answer); code != 409 || answer.Error == "" {
		t.Errorf("nothing was ended: %d %q", code, answer.Error)
	}

	// A node that does not answer is named, so nobody takes the lists for complete.
	n := c.nodes["there"]
	n.Address = "127.0.0.1:1"
	c.mu.Lock()
	c.nodes["there"] = n
	c.mu.Unlock()
	c.peers.transport.CloseIdleConnections()
	st = overview{}
	admin.jsonDo("GET", "/api/admin/status", nil, &st)
	if strings.Join(st.Silent, ",") != "there" || len(st.Terminals) != 1 {
		t.Errorf("with a silent node: %+v", st)
	}
	if code := admin.jsonDo("POST", "/api/admin/terminals/v1457t1/kill", nil, &answer); code != 404 || !strings.Contains(answer.Error, "there") {
		t.Errorf("a terminal that may be at a silent node: %d %q", code, answer.Error)
	}
}

func TestV1457RemoveNodeThatIsGone(t *testing.T) {
	c := v1457Pair(t, nil)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1457n-a4", true)
	bea := newTestUser(t, srv, "v1457n-bea4", false)
	for name, boot := range map[string]string{"gone": "b1", "odd/<x>": "b2", "back": "newer"} {
		if _, err := db.Exec(`INSERT INTO cluster_nodes (name, boot, mac) VALUES (?,?,'')`, name, boot); err != nil {
			t.Fatal(err)
		}
	}
	c.nodes["gone"] = clusterNode{Name: "gone", Boot: "b1", Age: 400}
	c.nodes["back"] = clusterNode{Name: "back", Boot: "older", Age: 400}
	c.foreign = map[string]clusterNode{"odd/<x>": {Name: "odd/<x>", Boot: "b2"}}
	if _, err := db.Exec(`INSERT INTO cluster_homes (user_id, node, since) VALUES (?,'gone',?)`, bea.userID, nowRFC()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO terminal_sessions (uid, user_id, username, conn_name, host, remote_user, protocol, client_ip, user_agent, started_at, status, node)
		VALUES ('v1457open',?,'bea','demo-web','web.example.com','x','ssh','','',?,'active','gone')`, bea.userID, nowRFC()); err != nil {
		t.Fatal(err)
	}

	was := getSetting("require_step_up")
	setSetting("require_step_up", "1")
	t.Cleanup(func() { setSetting("require_step_up", was) })
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID)
	var page v1457NodesPage
	if code := admin.jsonDo("DELETE", "/api/admin/nodes/gone", nil, nil); code != 403 {
		t.Fatalf("without a confirmation: %d", code)
	}
	confirmStepUp(admin)
	for name, code := range map[string]int{"here": 409, "there": 409, "back": 409, "nobody": 404} {
		if got := admin.jsonDo("DELETE", "/api/admin/nodes/"+name, nil, &page); got != code || page.Error == "" {
			t.Errorf("remove %s: %d %q, want %d", name, got, page.Error, code)
		}
	}
	if code := admin.jsonDo("DELETE", "/api/admin/nodes/gone", nil, &page); code != 200 {
		t.Fatalf("remove a node that is gone: %d", code)
	}
	for _, n := range page.Nodes {
		if n.Name == "gone" {
			t.Error("it is still in the list")
		}
	}
	var left, homes int
	var status string
	db.QueryRow(`SELECT COUNT(*) FROM cluster_nodes WHERE name='gone'`).Scan(&left)
	db.QueryRow(`SELECT COUNT(*) FROM cluster_homes WHERE node='gone'`).Scan(&homes)
	db.QueryRow(`SELECT status FROM terminal_sessions WHERE uid='v1457open'`).Scan(&status)
	if left != 0 || homes != 0 || status != "interrupted" {
		t.Errorf("left behind: %d entries, %d homes, its session is %q", left, homes, status)
	}
	var target string
	db.QueryRow(`SELECT target FROM audit_log WHERE action='cluster.node_removed' AND user_id=? ORDER BY id DESC LIMIT 1`, admin.userID).Scan(&target)
	if target != "gone" {
		t.Errorf("audit entry for %q", target)
	}
	if code := admin.jsonDo("DELETE", "/api/admin/nodes/odd%2F%3Cx%3E", nil, nil); code != 200 {
		t.Errorf("remove an entry that is not trusted: %d", code)
	}
}

func TestV1457OldHeartbeatIsNoLeader(t *testing.T) {
	c := &clusterState{leader: true, lastBeat: time.Now().Add(-clusterDeadAfter - time.Second)}
	if c.leads() {
		t.Error("a node that was frozen still thinks that it leads")
	}
	c.lastBeat = time.Now()
	if !c.leads() {
		t.Error("the leader with a fresh heartbeat does not lead")
	}
}

// v1457Start starts a node on the test database without its loops.
func v1457Start(t *testing.T, name string) (*clusterState, error) {
	t.Helper()
	if testPG.base == "" {
		t.Skip("nodes need PostgreSQL")
	}
	c, err := newClusterState(databaseURL(), name, "127.0.0.1:1", "127.0.0.1:1")
	if err == nil {
		err = c.prepare(0)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(c.stop); c.inst.close(); db.Exec(`DELETE FROM cluster_nodes`) })
	if err = c.join(); err != nil {
		c.inst.close() // the process ends here
	}
	return c, err
}

// A node that was killed starts again at once: the connection of the new process is no sign that
// the old one still runs. A second server with the same name is refused.
func TestV1457NodeStartsAgainAfterACrash(t *testing.T) {
	first, err := v1457Start(t, "again")
	if err != nil {
		t.Fatal(err)
	}
	first.beat()
	next, err := newClusterState(databaseURL(), "again", "127.0.0.1:1", "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if err := next.prepare(0); err == nil || !strings.Contains(err.Error(), "another server runs as node") {
		t.Fatalf("a second server with the name of a node: %v", err)
	}
	first.inst.close()
	if err := next.prepare(15 * time.Second); err != nil { // it wakes up every second
		t.Fatalf("after the crash: %v", err)
	}
	next.inst.close()
}

func TestV1457NodeWithAnotherKeyIsRefused(t *testing.T) {
	if _, err := v1457Start(t, "first"); err != nil {
		t.Fatal(err)
	}
	was := encryptionKey
	t.Cleanup(func() { encryptionKey = was })
	encryptionKey = []byte("another key of thirty-two bytes!")
	if _, err := v1457Start(t, "second"); err == nil || !strings.Contains(err.Error(), "encryption key") || !strings.Contains(err.Error(), "first") {
		t.Errorf("a node with another key: %v", err)
	}
	encryptionKey = was
	// After a change of the key only entries of nodes that do not run are left.
	db.Exec(`UPDATE cluster_nodes SET mac='old', stopped=1`)
	if _, err := v1457Start(t, "third"); err != nil {
		t.Errorf("an old entry stops a new node: %v", err)
	}
}

// A paused process keeps its connection, so the database must end it: otherwise nobody can sign in
// for as long as the pause lasts.
func TestV1457FrozenLeaderIsReplaced(t *testing.T) {
	was := clusterLetGo
	clusterLetGo = `set_config('idle_session_timeout', '300ms', false)`
	t.Cleanup(func() { clusterLetGo = was })
	frozen, err := v1457Start(t, "frozen")
	if err != nil {
		t.Fatal(err)
	}
	frozen.beat()
	if !frozen.leads() {
		t.Fatal("the only node does not lead")
	}
	clusterLetGo = was
	next, err := v1457Start(t, "next")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "another node to lead", func() bool { next.beat(); return next.leads() })
	frozen.beat() // it goes on, on a new connection
	if frozen.leads() || !next.leads() {
		t.Errorf("after the pause: frozen leads %v, next leads %v", frozen.leads(), next.leads())
	}
}

// After an outage of the database one node is the first that can report again. It must not take the
// others for dead: their users would lose everything they have open.
func TestV1457OutageOfTheDatabaseKillsNobody(t *testing.T) {
	first, err := v1457Start(t, "first")
	if err != nil {
		t.Fatal(err)
	}
	other, err := v1457Start(t, "other")
	if err != nil {
		t.Fatal(err)
	}
	first.beat()
	home := func() (node string) {
		db.QueryRow(`SELECT node FROM cluster_homes WHERE user_id=1457`).Scan(&node)
		return node
	}
	if _, err := db.Exec(`INSERT INTO cluster_homes (user_id, node, since) VALUES (1457,'other','')`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM cluster_homes WHERE user_id=1457`) })

	// The connections of both end, and for a minute nobody can report.
	other.inst.close()
	first.inst.close()
	db.Exec(`UPDATE cluster_nodes SET beat_at=beat_at-60`)
	first.mu.Lock()
	first.lastBeat = first.lastBeat.Add(-time.Minute)
	first.mu.Unlock()
	first.beat()
	if !first.leads() || !first.usable("other") || home() != "other" {
		t.Fatalf("right after the outage: leads %v, the other node is usable %v, home %q", first.leads(), first.usable("other"), home())
	}
	// The other one does not come back.
	first.mu.Lock()
	first.back = first.back.Add(-clusterPatience)
	first.mu.Unlock()
	first.beat()
	if first.usable("other") || home() != "" {
		t.Errorf("later: the other node is usable %v, home %q", first.usable("other"), home())
	}
}

// Back to one server: what a killed node left open is closed at the start, also without that node.
// A node can lose its network, come back, and be lost for good later, all in one start.
func TestV1457NodeThatIsLostTwiceIsClosedTwice(t *testing.T) {
	c := &clusterState{name: "leader", tidied: map[string]string{}}
	seen := func(age int64) {
		c.nodes = map[string]clusterNode{"twice": {Name: "twice", Boot: "same", Age: age}}
		c.tidy()
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM terminal_sessions WHERE uid LIKE 'v1457twice%'`) })
	for _, uid := range []string{"v1457twice1", "v1457twice2"} {
		seen(5)
		if _, err := db.Exec(`INSERT INTO terminal_sessions (uid, username, conn_name, host, remote_user, protocol, client_ip, user_agent, started_at, status, node)
			VALUES (?,'bea','demo-web','web.example.com','x','ssh','','',?,'active','twice')`, uid, nowRFC()); err != nil {
			t.Fatal(err)
		}
		seen(1000)
		var status string
		if db.QueryRow(`SELECT status FROM terminal_sessions WHERE uid=?`, uid).Scan(&status); status != "interrupted" {
			t.Errorf("%s after its node was lost: %q", uid, status)
		}
	}
}

func TestV1457OneServerClosesTheWorkOfNodes(t *testing.T) {
	for uid, node := range map[string]string{"v1457left": "gone-node", "v1457own": ""} {
		if _, err := db.Exec(`INSERT INTO terminal_sessions (uid, username, conn_name, host, remote_user, protocol, client_ip, user_agent, started_at, status, node)
			VALUES (?,'bea','demo-web','web.example.com','x','ssh','','',?,'active',?)`, uid, nowRFC(), node); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM terminal_sessions WHERE uid IN ('v1457left','v1457own')`) })
	endInterruptedWork()
	state := func(uid string) (status string) {
		db.QueryRow(`SELECT status || CASE WHEN COALESCE(ended_at,'')='' THEN '' ELSE ' at a time' END FROM terminal_sessions WHERE uid=?`, uid).Scan(&status)
		return status
	}
	if got := state("v1457left"); got != "interrupted at a time" {
		t.Errorf("the session of the node: %q", got)
	}
	if got := state("v1457own"); got != "active" { // recoverTerminalSessions closes it, with its recording
		t.Errorf("the session of this server: %q", got)
	}
}
