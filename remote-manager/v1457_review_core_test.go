package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ── orders ──

// reviewOrder makes an order that only counts, and returns what "there" got.
func reviewOrder(t *testing.T, n *liveNodes, deaf *atomic.Bool) (name string, got func() []string) {
	t.Helper()
	name = "review-order"
	nodeWork[name] = func(o nodeOrder) map[string]int { return map[string]int{endedCount: 1} }
	was := orderRepeat
	orderRepeat = 20 * time.Millisecond
	var mu sync.Mutex
	var keys []string
	n.on(callDo, func(w http.ResponseWriter, _ *http.Request, in []byte) {
		if deaf.Load() { // the connection breaks
			panic(http.ErrAbortHandler)
		}
		var o nodeOrder
		json.Unmarshal(in, &o)
		mu.Lock()
		keys = append(keys, o.Key)
		mu.Unlock()
		jsonOK(w, map[string]int{endedCount: 2})
	})
	t.Cleanup(func() { delete(nodeWork, name); orderRepeat = was })
	return name, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
}

// An order that a node misses reaches it later, in the order in which they were given, and whoever
// gave it hears that a node did not answer.
func TestV1457ReviewOrderIsRepeated(t *testing.T) {
	newTestServer(t)
	n := newLiveNodes(t, true)
	var deaf atomic.Bool
	name, got := reviewOrder(t, n, &deaf)
	if res := everyNode(nodeOrder{Do: name, Key: "0"}); res[endedCount] != 3 || res[countNotReached] != 0 {
		t.Fatalf("both nodes answer: %v", res)
	}
	deaf.Store(true)
	start := time.Now()
	for i := 1; i <= 3; i++ {
		if res := everyNode(nodeOrder{Do: name, Key: strconv.Itoa(i)}); res[endedCount] != 1 || res[countNotReached] != 1 {
			t.Errorf("order %d to a node that does not answer: %v", i, res)
		}
	}
	if took := time.Since(start); took > orderWait+4*orderWaitSilent+2*time.Second {
		t.Errorf("three orders took %s", took)
	}
	deaf.Store(false)
	waitUntil(t, "the orders to arrive", func() bool { return len(got()) >= 4 })
	if list := strings.Join(got(), " "); list != "0 1 2 3" {
		t.Errorf("the orders arrived as %q", list)
	}
	waitUntil(t, "a quiet queue", func() bool { return everyNode(nodeOrder{Do: name, Key: "4"})[endedCount] == 3 })
}

// A node that lost only the database counts as gone, but it still runs what is open there.
func TestV1457ReviewOrderToANodeWithoutTheDatabase(t *testing.T) {
	newTestServer(t)
	n := newLiveNodes(t, true)
	var deaf atomic.Bool
	name, _ := reviewOrder(t, n, &deaf)
	age := func(age int64, stopped bool) {
		n.here.mu.Lock()
		defer n.here.mu.Unlock()
		x := n.here.nodes["there"]
		x.Age, x.Stopped = age, stopped
		n.here.nodes["there"] = x
	}
	age(100, false)
	if len(n.here.others()) != 0 {
		t.Fatal("a node without a heartbeat for 100 s counts as running")
	}
	if res := everyNode(nodeOrder{Do: name}); res[endedCount] != 3 {
		t.Errorf("a node that lost the database did not get the order: %v", res)
	}
	n.wasAsked("")
	for what, set := range map[string]func(){"stopped": func() { age(1, true) }, "gone for long": func() { age(int64(clusterWorkGone/time.Second), false) }} {
		set()
		if res := everyNode(nodeOrder{Do: name}); res[endedCount] != 1 || res[countNotReached] != 0 || n.wasAsked(callDo) {
			t.Errorf("a node that is %s was asked: %v", what, res)
		}
	}
}

// Orders for a process that is gone are dropped: its work ended with it.
func TestV1457ReviewOrdersEndWithTheProcess(t *testing.T) {
	newTestServer(t)
	n := newLiveNodes(t, true)
	var deaf atomic.Bool
	name, got := reviewOrder(t, n, &deaf)
	deaf.Store(true)
	there, _ := n.here.node("there")
	q := n.here.peers.ordersOf(there)
	everyNode(nodeOrder{Do: name, Key: "old"})
	n.here.mu.Lock()
	there.Boot = "the next start"
	n.here.nodes["there"] = there
	n.here.mu.Unlock()
	waitUntil(t, "the old orders to be dropped", func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		return len(q.list) == 0 && !q.running
	})
	deaf.Store(false)
	if everyNode(nodeOrder{Do: name, Key: "new"}); strings.Join(got(), " ") != "new" {
		t.Errorf("the new process got %v", got())
	}
}

func TestV1457ReviewKillSaysThatANodeIsSilent(t *testing.T) {
	srv := newTestServer(t)
	admin, user := newTestUser(t, srv, "rv-kill-admin", true), newTestUser(t, srv, "rv-kill-user", false)
	n := newLiveNodes(t, true)
	n.home(admin.userID, "here")
	sid := polExec(t, `INSERT INTO ai_sessions (user_id, username, status, started_at, node) VALUES (?,?,'active',?,'there')`, user.userID, "rv-kill-user", nowRFC())
	t.Cleanup(func() { db.Exec(`DELETE FROM ai_sessions WHERE id=?`, sid) })
	n.on(callDo, func(http.ResponseWriter, *http.Request, []byte) { panic(http.ErrAbortHandler) })
	if code, v := admin.aiDo("POST", fmt.Sprintf("/api/admin/ai/sessions/%d/kill", sid), nil); code != 409 || !strings.Contains(fmt.Sprint(v), "as soon as it does") {
		t.Errorf("end a session at a node that does not answer: %d %v", code, v)
	}
	if code, v := admin.aiDo("POST", "/api/admin/ai/kill-all", nil); code != 200 || fmt.Sprint(asMap(v)[countNotReached]) != "1" {
		t.Errorf("end all sessions: %d %v", code, v)
	}
	if code, v := admin.aiDo("POST", "/api/tunnels/t999998/stop", nil); code != 200 || fmt.Sprint(asMap(v)[countNotReached]) != "1" {
		t.Errorf("stop a tunnel: %d %v", code, v)
	}
}

// ── requests that were handed on ──

func (n *liveNodes) gone() {
	n.here.mu.Lock()
	x := n.here.nodes["there"]
	x.Age = 100
	n.here.nodes["there"] = x
	nodes := map[string]clusterNode{}
	for k, v := range n.here.nodes {
		nodes[k] = v
	}
	n.here.mu.Unlock()
	n.here.peers.followNodes(nodes)
}

// When the node of a request is taken for gone, the browser hears it at once, and can go on at the
// next node.
func TestV1457ReviewHandedOnRequestEndsWithItsNode(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-hang", false)
	n.home(u.userID, "there")
	was := clusterInner
	entered := make(chan string, 4)
	leave := make(chan struct{})
	t.Cleanup(func() { close(leave); clusterInner = was })
	clusterInner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/ssh" {
			ws, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer ws.Close()
		}
		entered <- r.URL.Path
		<-leave
	})
	type answer struct {
		code int
		body map[string]string
	}
	answers := make(chan answer, 1)
	go func() {
		var a answer
		a.code = u.jsonDo("GET", "/api/tunnels", nil, &a.body)
		answers <- a
	}()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/ssh?id=1", http.Header{"Cookie": {u.cookie.String()}, "Origin": {srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	closed := make(chan error, 1)
	go func() { _, _, err := ws.ReadMessage(); closed <- err }()
	<-entered
	<-entered
	select {
	case a := <-answers:
		t.Fatalf("answered too early: %+v", a)
	case err := <-closed:
		t.Fatalf("closed too early: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	n.gone()
	select {
	case a := <-answers:
		if a.code != 503 || a.body["reason"] != "node" {
			t.Errorf("the request was answered with %+v", a)
		}
	case <-time.After(10 * time.Second):
		t.Error("the request hangs with its node")
	}
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("the WebSocket hangs with its node")
	}
}

// A browser can name headers that a proxy must not pass on. The ones that carry its address count.
func TestV1457ReviewAddressHeadersArrive(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-headers", false)
	n.home(u.userID, "there")
	was := clusterInner
	t.Cleanup(func() { clusterInner = was })
	var got http.Header
	clusterInner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Clone(); jsonOK(w, 1) })
	names := []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP"}
	r, _ := http.NewRequest("GET", srv.URL+"/api/tunnels", nil)
	r.AddCookie(u.cookie)
	r.Header.Set("Connection", "keep-alive, "+strings.Join(names, ", "))
	for _, h := range names {
		r.Header.Set(h, "198.51.100.7")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, h := range names {
		if got.Get(h) != "198.51.100.7" {
			t.Errorf("%s did not arrive: %q", h, got.Get(h))
		}
	}
}

// Only a node can say that a request belongs elsewhere, not a program behind it.
func TestV1457ReviewMovedIsSaidByNodesOnly(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-moved", false)
	n.home(u.userID, "there")
	was := clusterInner
	t.Cleanup(func() { clusterInner = was })
	asked := 0
	clusterInner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set(nodeMovedHeader, "1")
		w.WriteHeader(http.StatusMisdirectedRequest)
	})
	if code := u.jsonDo("GET", "/api/tunnels", nil, nil); code != http.StatusMisdirectedRequest || asked != 1 {
		t.Errorf("answered with %d after %d requests", code, asked)
	}
}

func TestV1457ReviewWhoChoosesTheNode(t *testing.T) {
	srv := newTestServer(t)
	owner, member := newTestUser(t, srv, "rv-choose-owner", false), newTestUser(t, srv, "rv-choose-member", false)
	share := ltShare(t, owner, owner.addConnection("rv-choose", "192.0.2.1:22"), "members", member)
	n := newLiveNodes(t, true)
	belongs := func(path string, signedIn bool) (int, ownerKind) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if signedIn {
			r.AddCookie(member.cookie)
		}
		user, where, err := clusterOwner(r)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return user, where
	}
	id := "?share_id=" + strconv.Itoa(share.ID)
	for _, path := range []string{"/api/auth/step-up", "/api/auth/lock/verify", "/api/auth/password", "/api/me/email", "/api/admin/lockdown"} {
		if user, where := belongs(path+id, true); user != member.userID || where != ownerUser {
			t.Errorf("%s%s goes to user %d (%d): wrong passwords would count at two nodes", path, id, user, where)
		}
	}
	// Somebody who is not signed in gives nobody a home.
	for _, path := range []string{"/api/remote/list" + id, fmt.Sprintf("/gitlab-relay?job=%d-x", owner.userID), fmt.Sprintf("%s%d.1.x/", addonPanelPath, owner.userID)} {
		if user, where := belongs(path, false); user != 0 || where != ownerNone {
			t.Errorf("%s of nobody goes to user %d (%d)", path, user, where)
		}
	}
	if node, err := n.here.readHome(owner.userID); node != "" || err != nil {
		t.Errorf("the owner has the home %q (%v) now", node, err)
	}
	if user, _ := belongs("/ws/share/"+share.Token, false); user != owner.userID {
		t.Errorf("a guest with the link goes to user %d", user)
	}
	// A guest exchanges the link for a cookie; the page then uses the number of the share. It must
	// lead to the same room.
	guest := func(cookie *http.Cookie, path string) (int, ownerKind) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		user, where, err := clusterOwner(r)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return user, where
	}
	until := time.Now().Add(time.Hour).Unix()
	number := strconv.Itoa(share.ID)
	for _, path := range []string{"/ws/share/" + number, "/api/share/" + number, "/api/remote/list" + id} {
		if user, _ := guest(&http.Cookie{Name: shareAccessCookieName(share.ID), Value: shareAccessCookieValue(share, until)}, path); user != owner.userID {
			t.Errorf("a guest who opened the link: %s goes to user %d", path, user)
		}
		if user, where := guest(&http.Cookie{Name: shareAccessCookieName(share.ID), Value: strconv.FormatInt(until, 10) + ".x"}, path); user != 0 || where != ownerNone {
			t.Errorf("a made-up cookie: %s goes to user %d (%d)", path, user, where)
		}
	}
}

// ── a node that stops ──

func TestV1457ReviewStoppingNodeGivesItsUsersAway(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-stops", false)
	n.home(u.userID, "here")
	n.here.mu.Lock()
	n.here.leaving = true
	n.here.mu.Unlock()
	if node, err := n.here.home(u.userID); err != nil || node != "there" {
		t.Errorf("the home while this node stops: %q %v", node, err)
	}
	if n.here.choose(u.userID) != "there" || runsHere(u.userID) {
		t.Error("this node still takes work")
	}
	if !goesOnElsewhere(reasonWRMStops) || goesOnElsewhere("Your access ended") {
		t.Error("the page must connect again after a stop, and only then")
	}
	n.died()
	if n.here.leaves() || goesOnElsewhere(reasonWRMStops) {
		t.Error("the last node has nobody to give its users to")
	}
	if node, err := n.here.home(u.userID); err != nil || node != "here" {
		t.Errorf("the home at the last node: %q %v", node, err)
	}
}

// What a stopping node still sends is not sent by the next leader as well.
func TestV1457ReviewClaimOfAStoppingNode(t *testing.T) {
	newV1454DB(t)
	c := loopNode(t, "node-2", true, "node-1")
	held := func(n clusterNode) bool {
		n.Name, n.Boot = "node-1", "b"
		loopStart(c, "node-1", &n)
		return heldElsewhere("node-1/b")
	}
	if !held(clusterNode{Age: 1}) || !held(clusterNode{Stopped: true, Age: 3}) {
		t.Error("a node that runs, or has just begun to stop, keeps its claims")
	}
	if held(clusterNode{Stopped: true, Age: 60}) || held(clusterNode{Age: 100}) {
		t.Error("a node that is gone keeps its claims")
	}
}

// ── a node without the database ──

func TestV1457ReviewNodeThatAloneLostTheDatabase(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-cut", false)
	n.home(u.userID, "here")
	n.here.homes.set(u.userID, "here")
	ended := 0
	done := trackLive(liveTransfers, liveAccess{UserID: u.userID}, func(string) { ended++ })
	defer done()
	left := map[int]bool{}
	wasLeft := clusterLeftUsers
	clusterLeftUsers = func(users map[int]bool) { left = users }
	t.Cleanup(func() { clusterLeftUsers = wasLeft })
	quiet := func(d time.Duration, answer interface{}) int {
		n.here.mu.Lock()
		n.here.lastBeat, n.here.cutOff = time.Now().Add(-d), false
		n.here.mu.Unlock()
		n.on(callBeat, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			if answer == nil {
				panic(http.ErrAbortHandler)
			}
			jsonOK(w, answer)
		})
		before := ended
		n.here.checkCutOff()
		return ended - before
	}
	if quiet(clusterDeadAfter-5*time.Second, 1) != 0 {
		t.Error("a short outage ended what runs")
	}
	if quiet(time.Hour, 3600) != 0 {
		t.Error("the database is away for all nodes: that ends nobody's work")
	}
	if quiet(clusterDeadAfter+time.Second, nil) != 0 {
		t.Error("the other node may answer in a moment")
	}
	if quiet(clusterCutOff+time.Second, nil) != 1 {
		t.Error("a node that hears nobody goes on for ever")
	}
	if quiet(clusterDeadAfter+time.Second, 3) != 1 || !left[u.userID] {
		t.Errorf("the other node has the database, and this one goes on (left: %v)", left)
	}
	n.died()
	if quiet(time.Hour, 3) != 0 {
		t.Error("the only node is like one server")
	}
}

// ── after a lost connection ──

func TestV1457ReviewNodeThatNoLongerFits(t *testing.T) {
	was := clusterLost
	why := ""
	clusterLost = func(s string) { why = s }
	c, err := v1457Start(t, "stays")
	if err != nil {
		t.Fatal(err)
	}
	stored := getInternal(keyCheckSetting)
	t.Cleanup(func() {
		clusterLost = was
		setInternal(keyCheckSetting, stored)
	})
	again := func() string {
		why = ""
		c.inst.close()
		c.beat()
		return why
	}
	setInternal(keyCheckSetting, keyCheckValue(encryptionKey))
	if s := again(); s != "" {
		t.Fatalf("nothing changed, and the node stops: %s", s)
	}
	setInternal(keyCheckSetting, keyCheckValue([]byte("the key after a rotation, 32 byte")))
	if s := again(); !strings.Contains(s, "encryption key") {
		t.Errorf("the key was changed meanwhile: %q", s)
	}
	setInternal(keyCheckSetting, keyCheckValue(encryptionKey))
	next := clusterNode{Name: "newer", Address: "127.0.0.1:1", Boot: "b", Version: "v99.1.0"}
	polExec(t, `INSERT INTO cluster_nodes (name, address, boot, version, beat_at, mac) VALUES ('newer','127.0.0.1:1','b','v99.1.0',?,?)`, time.Now().Unix(), next.sign(encryptionKey))
	if s := again(); !strings.Contains(s, "v99.1.0") {
		t.Errorf("another version runs by now: %q", s)
	}
}

// A process that hangs in a transaction holds the only write lock of all nodes.
func TestV1457ReviewTransactionOfAHangingNode(t *testing.T) {
	if testPG.base == "" {
		t.Skip("nodes need PostgreSQL")
	}
	limit := func() string {
		d, err := openPostgres(context.Background(), databaseURL(), false)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		var v string
		if err := d.QueryRow(`SELECT current_setting('idle_in_transaction_session_timeout')`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := limit(); v != "5min" {
		t.Errorf("one server: %s", v)
	}
	was := cluster
	cluster = &clusterState{name: "x"}
	defer func() { cluster = was }()
	if v := limit(); v != "40s" {
		t.Errorf("a node: %s; the others take over after %s", v, clusterDeadAfter)
	}
}

// ── claims that cannot be given back ──

func TestV1457ReviewClaimIsGivenBackAfterAnOutage(t *testing.T) {
	d := newV1454DB(t)
	loopNode(t, "node-1", true, "node-2")
	release, ok := holdWork("review")
	if !ok {
		t.Fatal("no claim")
	}
	d.failOn(func(string) bool { return true })
	release()
	d.failOn(func(string) bool { return false })
	waitUntil(t, "the claim to be given back", func() bool {
		return loopText(t, `SELECT value FROM app_settings WHERE key='_holder_review'`) == ""
	})
	polExec(t, `DELETE FROM app_settings WHERE key='_holder_review'`)
}

func TestV1457ReviewNotificationsAfterAnOutage(t *testing.T) {
	d := newV1454DB(t)
	uid := polUser(t, "rv-notify", false)
	status, calls := 502, 0
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		d.failOn(func(q string) bool { return strings.Contains(q, "notify_pending") }) // the database goes away now
		w.WriteHeader(status)
	}))
	defer hook.Close()
	ch := polExec(t, `INSERT INTO notify_channels (name, kind, config, enabled) VALUES ('rv','webhook',?,1)`, string(jsonMarshal(map[string]string{"url": hook.URL})))
	disp := &notifyDispatcher{lastSent: map[notifyGroupKey]time.Time{}, retryAt: map[notifyGroupKey]time.Time{}, attempts: map[notifyGroupKey]int{}}
	loopNode(t, "node-1", true, "node-2")
	polExec(t, `INSERT INTO notify_pending (user_id, channel_id, event, title, created_at) VALUES (?,?,'status.down','x',?)`, uid, ch, nowRFC())
	disp.dispatch(time.Now(), true)
	d.failOn(func(string) bool { return false })
	waitUntil(t, "the claim to be given back", func() bool { return loopText(t, `SELECT holder FROM notify_pending`) == "" })
	// It is sent, and the database cannot take that: it is not sent again.
	status = 200
	disp.dispatch(time.Now(), true)
	d.failOn(func(q string) bool { return strings.HasPrefix(strings.TrimSpace(q), "DELETE FROM notify_pending") })
	disp.dispatch(time.Now(), true)
	d.failOn(func(string) bool { return false })
	if calls != 2 {
		t.Errorf("the message was sent %d times, want one failure and one success", calls)
	}
	waitUntil(t, "the end of the message", func() bool { return loopText(t, `SELECT COUNT(*) FROM notify_pending`) == "0" })
}

// ── the rest ──

func TestV1457ReviewMediumJobOfADisabledUser(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "rv-medium", false)
	j := &mdJob{}
	mdJobs.Lock()
	mdJobs.active[u.userID] = j
	mdJobs.Unlock()
	t.Cleanup(func() { mdJobs.Lock(); delete(mdJobs.active, u.userID); mdJobs.Unlock() })
	stopped := func() string {
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.cancelled
	}
	if mdRecheckJobs(); stopped() != "" {
		t.Fatalf("a job of somebody with access was stopped: %s", stopped())
	}
	polExec(t, `UPDATE users SET disabled=1 WHERE id=?`, u.userID)
	if mdRecheckJobs(); stopped() == "" {
		t.Error("the job of a disabled user goes on")
	}
}

// Something is opened while the home is being given back.
func TestV1457ReviewHomeIsNotGivenBackUnderWork(t *testing.T) {
	srv := newTestServer(t)
	n := newLiveNodes(t, true)
	u := newTestUser(t, srv, "rv-giveback", false)
	n.home(u.userID, "here")
	n.here.homes.set(u.userID, "here")
	n.here.homes.Lock()
	n.here.homes.known[u.userID] = clusterHome{"here", time.Now().Add(-time.Hour)}
	n.here.homes.Unlock()
	was, looks := clusterBusyUsers, 0
	t.Cleanup(func() { clusterBusyUsers = was })
	clusterBusyUsers = func() map[int]bool { looks++; return map[int]bool{u.userID: looks > 1} }
	n.here.giveBackHomes()
	if node, _ := n.here.readHome(u.userID); node != "here" || !n.here.homes.isMine(u.userID) {
		t.Errorf("the user works here and has the home %q", node)
	}
	clusterBusyUsers = func() map[int]bool { return map[int]bool{} }
	n.here.homes.Lock()
	n.here.homes.known[u.userID] = clusterHome{"here", time.Now().Add(-time.Hour)}
	n.here.homes.Unlock()
	n.here.giveBackHomes()
	if node, _ := n.here.readHome(u.userID); node != "" {
		t.Errorf("without any work the home stays at %q", node)
	}
}

// The first heartbeat of others can be ten seconds away: a certificate nobody knows makes this node
// look again, and one that is in no row is refused.
func TestV1457ReviewUnknownCertificate(t *testing.T) {
	n := newLiveNodes(t, true)
	stranger, err := newClusterState("", "stranger", "127.0.0.1:1", "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	there, _ := n.here.node("there")
	conn, err := stranger.dialNode(context.Background(), "tcp", there)
	if err == nil { // TLS 1.3 tells the client with the first read
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err = conn.Read(make([]byte, 1))
		conn.Close()
	}
	if err == nil || errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout") {
		t.Errorf("a server that is no node was let in: %v", err)
	}
	if conn, err = n.here.dialNode(context.Background(), "tcp", there); err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
