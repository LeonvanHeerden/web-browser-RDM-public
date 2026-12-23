package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Several nodes on one database: work that must be done once, and work that must follow the home
// of a user. The nodes of these tests are entries in the list of one process.

// loopNode makes this process the node name; others run as well.
func loopNode(t *testing.T, name string, leader bool, others ...string) *clusterState {
	t.Helper()
	c, err := newClusterState("postgres://wrm@db.example.com/wrm", name, "127.0.0.1:1", "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	c.leader, c.joined, c.lastBeat = leader, true, time.Now()
	c.nodesAt = time.Now().Add(time.Hour) // the list is not read again
	for _, o := range append(others, name) {
		c.nodes[o] = clusterNode{Name: o, Boot: "boot-of-" + o, Version: AppVersion, Address: "127.0.0.1:1", Leader: o != name && !leader && o == others[0]}
	}
	c.boot = "boot-of-" + name
	old := cluster
	cluster = c
	t.Cleanup(func() { cluster = old; close(c.stop) })
	return c
}

// loopStart changes what c knows about another node; nil: it is gone.
func loopStart(c *clusterState, name string, n *clusterNode) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if delete(c.nodes, name); n != nil {
		c.nodes[name] = *n
	}
}

func loopHome(t *testing.T, user int, node string) {
	t.Helper()
	polExec(t, `INSERT INTO cluster_homes (user_id, node, since) VALUES (?,?,?) ON CONFLICT(user_id) DO UPDATE SET node=excluded.node`, user, node, nowRFC())
	if c := cluster; c != nil {
		c.homes.forgetAll()
	}
}

func loopText(t *testing.T, q string, args ...interface{}) string {
	t.Helper()
	var s string
	if err := db.QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

// loopList is the first column of all rows, separated by commas.
func loopList(t *testing.T, q string, args ...interface{}) string {
	t.Helper()
	var out []string
	if err := eachRow(q, func(r rowScanner) error {
		var s string
		err := r.Scan(&s)
		out = append(out, s)
		return err
	}, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return strings.Join(out, ",")
}

func TestV1457LoopsPlace(t *testing.T) {
	newV1454DB(t)
	a, b := polUser(t, "loops-a", false), polUser(t, "loops-b", false)
	list := []int{a, b, a, 0}
	self := func(id int) int { return id }
	if got := keepHere(list, self); len(got) != 4 || !isLeader() || workHolder() != "" || heldElsewhere("node-9/x") {
		t.Fatalf("one server does everything itself: %v", got)
	}
	loopNode(t, "node-1", false, "node-2")
	loopHome(t, a, "node-1")
	loopHome(t, b, "node-2")
	if got := keepHere(list, self); fmt.Sprint(got) != fmt.Sprint([]int{a, a}) {
		t.Errorf("node-1 works for %v, want only the user at home here", got)
	}
	// Nobody's home yet: only the leader chooses one.
	polExec(t, `DELETE FROM cluster_homes`)
	cluster.homes.forgetAll()
	if got := keepHere(list, self); len(got) != 0 {
		t.Errorf("a node that is not the leader took %v", got)
	}
	cluster.setLeader(true)
	got := keepHere(list, self)
	homes := map[int]string{}
	eachRow(`SELECT user_id, node FROM cluster_homes`, func(r rowScanner) error {
		var id int
		var node string
		err := r.Scan(&id, &node)
		homes[id] = node
		return err
	})
	if homes[a] == "" || homes[b] == "" || homes[0] != "" {
		t.Errorf("the leader gave the homes %v", homes)
	}
	want := 1 // what belongs to nobody
	for _, id := range []int{a, b, a} {
		if homes[id] == "node-1" {
			want++
		}
	}
	if len(got) != want {
		t.Errorf("the leader works for %v with the homes %v", got, homes)
	}
	if !heldElsewhere("node-2/boot-of-node-2") || heldElsewhere("node-2/an-older-start") || heldElsewhere(workHolder()) || heldElsewhere("") {
		t.Error("a claim counts while the process that made it runs, and no longer")
	}
}

func TestV1457LoopsInternalValues(t *testing.T) {
	newV1454DB(t)
	done := make(chan error)
	for i := 0; i < 8; i++ {
		go func() {
			done <- changeInternal("v1457_count", func(old string) (string, error) {
				n, _ := strconv.Atoi(old)
				return strconv.Itoa(n + 1), nil
			})
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if got := getInternal("v1457_count"); got != "8" {
		t.Errorf("%s of 8 changes are stored", got)
	}
	first, err := internalOnce("v1457_once", "one")
	second, err2 := internalOnce("v1457_once", "two")
	if err != nil || err2 != nil || first != "one" || second != "one" {
		t.Errorf("%q %v, %q %v: the first value stays", first, err, second, err2)
	}
}

func TestV1457LoopsMailOnce(t *testing.T) {
	newV1454DB(t)
	smtp := newFakeSMTP(t, "", "")
	host, port, _ := net.SplitHostPort(smtp.addr)
	polExec(t, `INSERT INTO mail_settings (id, enabled, host, port, security, from_addr) VALUES (1,1,?,?,'none','wrm@example.com')`, host, port)
	if mailQueue(0, "one@example.com", "test", "Hello", "text") == 0 {
		t.Fatal("not queued")
	}
	// Two processes read the outbox at the same time.
	mine, theirs := mailItems(0), mailItems(0)
	if len(mine) != 1 || len(theirs) != 1 {
		t.Fatalf("due: %v %v", mine, theirs)
	}
	if !mailDeliver(mine[0]) || mailDeliver(theirs[0]) {
		t.Error("exactly the first one sends the message")
	}
	if n := len(smtp.messages()); n != 1 {
		t.Errorf("%d messages arrived, want 1", n)
	}
	// Whoever claimed a message and died: it goes out again.
	id := mailQueue(0, "two@example.com", "test", "Hello", "text")
	polExec(t, `UPDATE mail_outbox SET next_at=? WHERE id=?`, time.Now().UTC().Add(mailClaim).Format(time.RFC3339), id)
	if n := len(mailItems(0)); n != 0 {
		t.Errorf("a message that is being sent is due: %d", n)
	}
	polExec(t, `UPDATE mail_outbox SET next_at=? WHERE id=?`, time.Now().UTC().Add(-time.Second).Format(time.RFC3339), id)
	if n := mailDeliverDue(0); n != 1 {
		t.Errorf("%d messages sent after the claim ended, want 1", n)
	}
}

func TestV1457LoopsNotifyOnce(t *testing.T) {
	newV1454DB(t)
	uid := polUser(t, "loops-notify", false)
	entered, leave := make(chan struct{}, 10), make(chan struct{})
	var calls atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		<-leave
	}))
	defer hook.Close()
	cfg := string(jsonMarshal(map[string]string{"url": hook.URL}))
	ch := polExec(t, `INSERT INTO notify_channels (name, kind, config, enabled) VALUES ('loops','webhook',?,1)`, cfg)
	pending := func(holder string) {
		polExec(t, `INSERT INTO notify_pending (user_id, channel_id, event, title, created_at, holder) VALUES (?,?,'status.down','x',?,?)`, uid, ch, nowRFC(), holder)
	}
	newDispatcher := func() *notifyDispatcher {
		return &notifyDispatcher{lastSent: map[notifyGroupKey]time.Time{}, retryAt: map[notifyGroupKey]time.Time{}, attempts: map[notifyGroupKey]int{}}
	}
	c := loopNode(t, "node-1", true, "node-2")
	pending("")
	first := make(chan int)
	go func() { first <- newDispatcher().dispatch(time.Now(), true) }()
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("nothing was sent")
	}
	// The other node became the leader while the first one is still sending.
	c.boot = "boot-of-node-2"
	c.name = "node-2"
	loopStart(c, "node-1", &clusterNode{Name: "node-1", Boot: "boot-of-node-1"})
	if n := newDispatcher().dispatch(time.Now(), true); n != 0 {
		t.Errorf("the new leader sent %d messages the old one was sending", n)
	}
	close(leave)
	if n := <-first; n != 1 {
		t.Errorf("the old leader sent %d, want 1", n)
	}
	// A node that is gone does not hold anything back.
	pending("node-3/boot-of-node-3")
	pending("node-1/an-older-start")
	if n := newDispatcher().dispatch(time.Now(), true); n != 1 || calls.Load() != 2 {
		t.Errorf("sent %d groups in %d calls; want one group with both messages", n, calls.Load()-1)
	}
	if n := loopText(t, `SELECT COUNT(*) FROM notify_pending`); n != "0" {
		t.Errorf("%s messages wait", n)
	}
	// After a failure anybody may try again.
	hook.Close()
	pending("")
	newDispatcher().dispatch(time.Now(), true)
	if h := loopText(t, `SELECT holder FROM notify_pending`); h != "" {
		t.Errorf("a message that could not be sent is still held by %q", h)
	}
}

func TestV1457LoopsReminderOnce(t *testing.T) {
	newV1454DB(t)
	uid := polUser(t, "loops-remind", false)
	polExec(t, `INSERT INTO credentials (owner_id,name,username,password,rotate_days,rotated_at,created_at,updated_at) VALUES (?,'db','root','',30,?,?,?)`,
		uid, "2020-01-01T00:00:00Z", "2020-01-01T00:00:00Z", "2020-01-01T00:00:00Z")
	ch := polExec(t, `INSERT INTO notify_channels (name, kind, config, enabled) VALUES ('loops','webhook','',1)`)
	count := func() string {
		return loopText(t, `SELECT COUNT(*) FROM notify_pending WHERE event='credential.rotation_due'`)
	}
	loopNode(t, "node-1", true, "node-2")
	checkCredentialReminders() // nobody subscribed: the state stays as it was
	polExec(t, `INSERT INTO notify_subscriptions (user_id, event, channel_id) VALUES (?,'credential.rotation_due',?)`, uid, ch)
	checkCredentialReminders()
	checkCredentialReminders()
	if n := count(); n != "1" {
		t.Errorf("%s reminders, want 1", n)
	}
}

func TestV1457LoopsOIDCOnce(t *testing.T) {
	keepRoleSettings(t)
	srv := newTestServer(t)
	f := newFakeIdP(t)
	useFakeIdP(t, f)
	admin := newTestUser(t, srv, "loops-oidc-admin", true)
	ssoTeam(t, admin)
	pid := newOIDCProvider(t, admin, f, nil)
	f.next(map[string]interface{}{"sub": "loops-sso", "preferred_username": "loops-sso", "groups": []string{"g-ops"}})
	newBrowser(t, srv, f).get(fmt.Sprintf("%s/api/auth/oidc/start?provider=%d", srv.URL, pid))
	loopNode(t, "node-1", true, "node-2")
	polExec(t, `UPDATE user_identities SET last_check_at='2000-01-01T00:00:00Z' WHERE user_id=(SELECT id FROM users WHERE username='loops-sso')`)
	f.mu.Lock() // the provider does not answer for now
	before := len(f.refresh)
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() { oidcRevalidateOnce(); done <- struct{}{} }()
	}
	select {
	case <-done: // it saw that the other node is asking
	case <-time.After(20 * time.Second):
		t.Error("both nodes use the refresh token")
		done <- struct{}{}
	}
	f.mu.Unlock()
	<-done
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.refresh) - before; n != 1 {
		t.Errorf("the refresh token was used %d times", n)
	}
}

// An alarm goes on where the last home of the user left it: no second message for a server that is
// still down, and one when it is back.
func TestV1457LoopsStatusMoves(t *testing.T) {
	newV1454DB(t)
	uid, other := polUser(t, "loops-status", false), polUser(t, "loops-status2", false)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serve := func(ln net.Listener) {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}
	go serve(ln)
	addr := ln.Addr().String()
	id := polExec(t, `INSERT INTO connections (name, protocol, host, username, user_id) VALUES ('web','HTTP',?,'',?)`, addr, uid)
	theirs := polExec(t, `INSERT INTO connections (name, protocol, host, username, user_id) VALUES ('web2','HTTP',?,'',?)`, addr, other)
	events := func() string {
		return loopList(t, `SELECT event FROM user_events WHERE user_id=? ORDER BY id`, uid)
	}
	newMonitor := func() *statusMonitor {
		return &statusMonitor{hosts: map[string]*hostStatus{}, conns: map[int]string{}, lastConn: map[int]string{}, downAt: map[int]time.Time{}}
	}
	c := loopNode(t, "node-1", false, "node-2")
	loopHome(t, uid, "node-1")
	loopHome(t, other, "node-2")
	first := newMonitor()
	first.round()
	if s := first.snapshot([]int{id, theirs}); len(s) != 1 || s[strconv.Itoa(id)].State != "up" {
		t.Fatalf("node-1 checks what belongs to its user: %+v", s)
	}
	ln.Close()
	first.round()
	first.round()
	if got := events(); got != "status.down" {
		t.Fatalf("events: %q", got)
	}
	loopHome(t, uid, "node-2")
	first.round()
	if s := first.snapshot([]int{id}); len(s) != 0 {
		t.Errorf("node-1 still checks: %+v", s)
	}
	c.name, c.homes.self = "node-2", "node-2"
	second := newMonitor()
	second.round()
	if got := events(); got != "status.down" {
		t.Errorf("a second alarm after the user moved: %q", got)
	}
	ln2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("cannot listen on %s again: %v", addr, err)
	}
	defer ln2.Close()
	go serve(ln2)
	second.round()
	if got := events(); got != "status.down,status.up" {
		t.Errorf("events after the server came back: %q", got)
	}
	polExec(t, `DELETE FROM connections WHERE id=?`, id)
	forgetKeptStates()
	if n := loopText(t, `SELECT COUNT(*) FROM notify_state WHERE key LIKE 'conn_state:%'`); n != "1" {
		t.Errorf("%s states are kept, want the one of the connection that exists", n)
	}
}

// Only the home of the owner knows whether a quick connection is in use.
func TestV1457LoopsQuickConnections(t *testing.T) {
	newV1454DB(t)
	uid, other := polUser(t, "loops-quick", false), polUser(t, "loops-quick2", false)
	for _, u := range []int{uid, other} {
		polExec(t, `INSERT INTO connections (name, protocol, host, username, user_id, temp_until) VALUES ('q','SSH','q.example.com','root',?,'2020-01-01T00:00:00Z')`, u)
	}
	loopNode(t, "node-1", true, "node-2")
	loopHome(t, uid, "node-1")
	loopHome(t, other, "node-2")
	cleanupQuickConnections()
	if got := loopList(t, `SELECT user_id FROM connections`); got != strconv.Itoa(other) {
		t.Errorf("left are the connections of %q, want those of %d", got, other)
	}
}

func TestV1457LoopsStorageMoves(t *testing.T) {
	newV1454DB(t)
	uid := polUser(t, "loops-storage", false)
	id := polExec(t, `INSERT INTO storages (user_id, name, endpoint, region, bucket, prefix, access_key, secret, created_at) VALUES (?,'media','http://127.0.0.1:1','us-east-1','bucket','','demo',?,?)`,
		uid, encryptValue("demo-secret"), nowRFC())
	reset := func() {
		storageStatus.Lock()
		clear(storageStatus.m)
		storageStatus.Unlock()
	}
	t.Cleanup(reset)
	reset()
	loopNode(t, "node-1", false, "node-2")
	loopHome(t, uid, "node-1")
	events := func() string {
		return loopText(t, `SELECT COUNT(*) FROM user_events WHERE user_id=? AND event='storage.down'`, uid)
	}
	refreshStorageStatus()
	if _, _, at := storageStatusFor(id); at == "" || events() != "1" {
		t.Fatalf("not asked, or %s alarms", events())
	}
	loopHome(t, uid, "node-2")
	refreshStorageStatus()
	if _, _, at := storageStatusFor(id); at != "" {
		t.Error("node-1 keeps a state it does not look after any more")
	}
	loopHome(t, uid, "node-1") // as if this were the next home
	askStorages(true)
	if _, _, at := storageStatusFor(id); at == "" || events() != "1" {
		t.Errorf("asked: %v, alarms: %s, want 1", at != "", events())
	}
	if strings.TrimSpace(keptState(keptStorage, id)) != "down" {
		t.Errorf("kept: %q", keptState(keptStorage, id))
	}
}
