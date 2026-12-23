package main

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"sync"
	"time"
)

// ─── THE HOME NODE OF A USER (see cluster.go) ────────────

const (
	clusterHomeFresh = 5 * time.Second  // how long a home that was read counts
	clusterHomeIdle  = 30 * time.Minute // without a request and without anything open the home is given back
)

type clusterHome struct {
	node string
	read time.Time
}

type clusterHomes struct {
	sync.Mutex
	self  string
	known map[int]clusterHome
	mine  map[int]bool      // users whose home was this node at the last heartbeat
	seen  map[int]time.Time // the last request of a user at this node
}

func (h *clusterHomes) init(self string) {
	h.self, h.known, h.mine, h.seen = self, map[int]clusterHome{}, map[int]bool{}, map[int]time.Time{}
}

func (h *clusterHomes) set(user int, node string) {
	h.Lock()
	defer h.Unlock()
	h.known[user] = clusterHome{node, time.Now()}
	if node == h.self {
		h.mine[user] = true
	}
}

// isMine: the home of user was this node a moment ago.
func (h *clusterHomes) isMine(user int) bool {
	h.Lock()
	defer h.Unlock()
	return h.mine[user]
}

func (h *clusterHomes) forget(user int) {
	h.Lock()
	delete(h.known, user)
	h.Unlock()
}

func (h *clusterHomes) forgetAll() {
	h.Lock()
	h.known = map[int]clusterHome{}
	h.Unlock()
}

func (h *clusterHomes) touch(user int) {
	h.Lock()
	h.seen[user] = time.Now()
	h.Unlock()
}

// idle: the user sent no request to this node for a while. The caller holds the lock.
func (h *clusterHomes) idle(user int) bool { return time.Since(h.seen[user]) > clusterHomeIdle }

// errNoHome: no node can serve the user now.
var errNoHome = errors.New("no WRM node is ready for this user")

// home is the node where the things of user run. A user without one gets this node.
func (c *clusterState) home(user int) (string, error) { return c.homeOr(user, c.name) }

// homeOr gives a user without a home the node want ("" = none).
func (c *clusterState) homeOr(user int, want string) (string, error) {
	c.homes.Lock()
	h, ok := c.homes.known[user]
	c.homes.Unlock()
	if ok && time.Since(h.read) < clusterHomeFresh && c.usable(h.node) {
		return h.node, nil
	}
	node, err := c.readHome(user)
	if err != nil {
		return "", err
	}
	if node != "" && !c.usable(node) { // before its users are taken away: it may have come back a moment ago
		c.lookAgain()
	}
	if !c.usable(node) {
		if want == "" {
			return "", nil
		}
		if want = c.preferred(user, want); !c.usable(want) { // this node stops
			want = c.choose(user)
		}
		if node, err = c.takeHome(user, node, want); err != nil {
			return "", err
		}
		if !c.usable(node) { // somebody else was faster, for a node this one does not know yet
			c.lookAgain()
			if !c.usable(node) {
				return "", errNoHome
			}
		}
	}
	c.homes.set(user, node)
	return node, nil
}

// usable: this node, or another one that runs. A node that stops is not, unless it is the only one.
func (c *clusterState) usable(node string) bool {
	if node == c.name {
		return !c.leaves()
	}
	n, ok := c.node(node)
	return ok && n.alive()
}

// leaves: this node stops, and another one can go on.
func (c *clusterState) leaves() bool {
	c.mu.RLock()
	leaving := c.leaving
	c.mu.RUnlock()
	return leaving && len(c.others()) > 0
}

func (c *clusterState) readHome(user int) (string, error) {
	var node string
	err := db.QueryRow(`SELECT node FROM cluster_homes WHERE user_id=?`, user).Scan(&node)
	return node, noRow(err)
}

// takeHome moves the home of a user from the node from ("" = none) to the node to, unless
// another node did that in the meantime. It returns the home the user has now.
func (c *clusterState) takeHome(user int, from, to string) (string, error) {
	var node string
	err := db.QueryRow(`INSERT INTO cluster_homes (user_id, node, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET node=excluded.node, since=excluded.since WHERE cluster_homes.node=? RETURNING node`,
		user, to, nowRFC(), from).Scan(&node)
	if errors.Is(err, sql.ErrNoRows) {
		return c.readHome(user)
	}
	return node, err
}

// runsHere tells whether this server does the background work for a user. For a user without a
// home the leader chooses one, so that the work is spread over the nodes.
func runsHere(user int) bool {
	c := cluster
	if c == nil {
		return true
	}
	if user <= 0 { // left behind by a deleted user
		return c.leads()
	}
	want := ""
	if c.leads() {
		want = c.choose(user)
	}
	node, err := c.homeOr(user, want)
	return err == nil && node == c.name
}

// choose picks a running node for a user; the same one as long as the same nodes run.
func (c *clusterState) choose(user int) string {
	best, most := c.name, uint32(0)
	nodes := c.others()
	if !c.leaves() {
		nodes = append(nodes, clusterNode{Name: c.name})
	}
	for _, n := range nodes {
		h := fnv.New32a()
		fmt.Fprintf(h, "%d/%s", user, n.Name)
		if v := h.Sum32(); v >= most {
			best, most = n.Name, v
		}
	}
	return best
}

// checkHomes ends what users have open here whose home is another node now: this node was away
// for so long that the others took it for dead.
func (c *clusterState) checkHomes() {
	mine := map[int]bool{}
	start := time.Now()
	ids, err := deletedIDs(db, `SELECT user_id FROM cluster_homes WHERE node=?`, c.name)
	if err != nil {
		logLine("node %s: read the users of this node: %v", c.name, err)
		return
	}
	lost := map[int]bool{}
	c.homes.Lock()
	for id := range ids {
		mine[id] = true
	}
	for id := range c.homes.mine {
		if h := c.homes.known[id]; !mine[id] && h.read.After(start) && h.node == c.name {
			mine[id] = true // since the query
		} else if !mine[id] {
			lost[id] = true
			delete(c.homes.known, id)
			delete(c.homes.seen, id)
		}
	}
	c.homes.mine = mine
	c.homes.Unlock()
	if len(lost) == 0 {
		return
	}
	n := endHere(0, func(l liveAccess) string {
		if lost[l.homeUser()] {
			return reasonHomeMoved
		}
		return ""
	})
	clusterLeftUsers(lost)
	logLine("Node %s: %d user(s) have another home now; ended here: %v", c.name, len(lost), n)
}

// clusterLeftUsers clears what else this node keeps in memory for users it no longer serves.
var clusterLeftUsers = func(users map[int]bool) {}

// homeUser is the user at whose home the thing runs.
func (l liveAccess) homeUser() int {
	if l.ShareOwner > 0 && !l.ownHome {
		return l.ShareOwner
	}
	return l.UserID
}

// giveBackHomes frees the homes of users who have nothing here any more, so that a node that was
// started later gets its share. Background work asks for the home all the time; it alone keeps a
// home only where the leader would put it.
func (c *clusterState) giveBackHomes() {
	busy := clusterBusyUsers()
	var idle []int
	c.homes.Lock()
	for id := range c.homes.mine {
		if !busy[id] && c.homes.idle(id) && (time.Since(c.homes.known[id].read) > clusterHomeIdle || c.choose(id) != c.name) {
			idle = append(idle, id)
		}
	}
	c.homes.Unlock()
	var gone []int
	for _, id := range idle {
		if c.preferred(id, "") == c.name { // the user's files are here
			continue
		}
		if _, err := db.Exec(`DELETE FROM cluster_homes WHERE user_id=? AND node=?`, id, c.name); err != nil {
			break
		}
		c.homes.forget(id)
		gone = append(gone, id)
	}
	if len(gone) == 0 {
		return
	}
	busy = clusterBusyUsers() // something may have been opened since the first look
	for _, id := range gone {
		c.homes.Lock()
		stays := busy[id] || !c.homes.idle(id)
		if !stays {
			delete(c.homes.mine, id) // else checkHomes ends what is open if another node was faster
			delete(c.homes.seen, id)
		}
		c.homes.Unlock()
		if stays {
			if _, err := c.home(id); err != nil {
				logLine("node %s: keep the home of a user: %v", c.name, err)
			}
		}
	}
}

// clusterBusyUsers are the users for whom something runs here.
var clusterBusyUsers = func() map[int]bool {
	busy := map[int]bool{}
	for _, t := range liveThings() {
		busy[t.access.homeUser()] = true
	}
	return busy
}

// ── work a node left behind ──

// clusterWork are the tables of work that ends with the process that does it. Their column node
// names the node (empty: a server that was no node).
var clusterWork = []struct{ table, open, close string }{
	{"terminal_sessions", `status IN ('connecting','active')`, `status='interrupted', ended_at=?`},
	{"ai_sessions", `status='active'`, `status='ended', end_reason='the WRM node stopped', ended_at=?`},
	{"ai_ollama_runs", `status='running'`, `status='failed', output=output || ' [the WRM node stopped]', ended_at=?`},
	{"medium_activity", `status='running'`, `status='interrupted'`},
	{"git_runs", `state IN ('running','starting')`, `state='interrupted', message='the WRM node stopped during the run', ended_at=?`},
}

func addNodeColumn(table string) {
	db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN node TEXT NOT NULL DEFAULT ''`) // #nosec G701 -- fixed names of tables (v14.57.0)
}

// closeWorkOf marks the work of a node that is gone as interrupted.
func closeWorkOf(node string) error { return closeWork(`node=?`, node) }

// closeWorkOfAllNodes is for a server without nodes: none can run next to it.
func closeWorkOfAllNodes() error { return closeWork(`node<>''`) }

func closeWork(where string, args ...interface{}) error {
	for _, w := range clusterWork {
		all := args
		if w.table != "medium_activity" {
			all = append([]interface{}{nowRFC()}, args...)
		}
		if _, err := db.Exec(`UPDATE `+w.table+` SET `+w.close+` WHERE `+where+` AND `+w.open, all...); err != nil { // #nosec G202 -- fixed texts
			return err
		}
	}
	return nil
}

// freeNode closes what a node that is gone had open, and its users get another home.
func freeNode(name string) error {
	if err := closeWorkOf(name); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM cluster_homes WHERE node=?`, name)
	return err
}

// tidy is done by the leader at every heartbeat: it frees the users of nodes that are gone and
// closes what they had open.
func (c *clusterState) tidy() {
	c.mu.Lock()
	var gone []clusterNode
	for _, n := range c.nodes {
		if n.alive() {
			delete(c.tidied, n.Name) // it was away, came back, and can be lost again
		} else if n.Name != c.name && c.tidied[n.Name] != n.Boot {
			gone = append(gone, n)
		}
	}
	c.mu.Unlock()
	for _, n := range gone {
		name := n.Name
		if err := freeNode(name); err != nil {
			logLine("take over from node %q: %v", name, err)
			continue
		}
		c.mu.Lock()
		c.tidied[name] = n.Boot
		c.mu.Unlock()
	}
}
