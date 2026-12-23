package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ─── ADMIN → NODES, AND WHAT RUNS ON EVERY NODE (see cluster.go) ─

// nodeLive is what runs on one node now, for the lists of the administrator.
type nodeLive struct {
	Terminals []*termSession           `json:"terminals"`
	Rooms     []map[string]interface{} `json:"rooms"`
	Tunnels   []nodeTunnel             `json:"tunnels"`
	AI        int                      `json:"ai_sessions"`
}

type nodeTunnel struct {
	tunnelView
	Node string `json:"node,omitempty"`
}

func liveHere() nodeLive {
	name := clusterNodeName()
	l := nodeLive{Terminals: []*termSession{}, Rooms: roomsSummary(), Tunnels: []nodeTunnel{}, AI: len(aiActiveSessions(nil))}
	terms.Lock()
	for _, t := range terms.m {
		l.Terminals = append(l.Terminals, t)
	}
	terms.Unlock()
	for _, v := range tunnelMgr.runsWhere(func(*tunnelRun) bool { return true }) {
		l.Tunnels = append(l.Tunnels, nodeTunnel{v, name})
	}
	if name != "" {
		for _, rm := range l.Rooms {
			rm["node"] = name
		}
	}
	return l
}

func nodeTellsLive(*clusterState, string, []byte) (interface{}, error) { return liveHere(), nil }

// liveOnNodes asks every running node what runs there. silent are the nodes that did not answer.
func liveOnNodes() (byNode map[string]nodeLive, silent []string) {
	byNode, silent = map[string]nodeLive{}, []string{}
	c := cluster
	if c == nil {
		byNode[""] = liveHere()
		return byNode, silent
	}
	asked := c.others()
	for name, raw := range c.callOthers(callLive, nil, nodeCallTimeout) {
		var l nodeLive
		if err := json.Unmarshal(raw, &l); err != nil {
			logLine("what runs on node %s: %v", name, err)
			continue
		}
		byNode[name] = l
	}
	byNode[c.name] = liveHere()
	for _, n := range asked {
		if _, ok := byNode[n.Name]; !ok {
			silent = append(silent, n.Name)
		}
	}
	return byNode, silent
}

// liveEverywhere is what runs on all nodes together.
func liveEverywhere() (all nodeLive, silent []string) {
	byNode, silent := liveOnNodes()
	all = nodeLive{Terminals: []*termSession{}, Rooms: []map[string]interface{}{}, Tunnels: []nodeTunnel{}}
	for _, l := range byNode {
		all.Terminals = append(all.Terminals, l.Terminals...)
		all.Rooms = append(all.Rooms, l.Rooms...)
		all.Tunnels = append(all.Tunnels, l.Tunnels...)
		all.AI += l.AI
	}
	sort.Slice(all.Terminals, func(i, k int) bool { return all.Terminals[i].Started.Before(all.Terminals[k].Started) })
	sort.Slice(all.Rooms, func(i, k int) bool { return fmt.Sprint(all.Rooms[i]["name"]) < fmt.Sprint(all.Rooms[k]["name"]) })
	sort.Slice(all.Tunnels, func(i, k int) bool {
		if a, b := all.Tunnels[i], all.Tunnels[k]; a.ConnName != b.ConnName {
			return a.ConnName < b.ConnName
		}
		return all.Tunnels[i].Key < all.Tunnels[k].Key
	})
	return all, silent
}

// ── the nodes ──

// nodeInfo is what a node writes about itself (clusterState.info).
type nodeInfo struct {
	Host   string            `json:"host"`
	OS     string            `json:"os"`
	Key    string            `json:"key"`    // where its encryption key comes from
	Config string            `json:"config"` // clusterConfigPrint
	Env    map[string]string `json:"env"`    // the same for each variable
}

// States of a node under Admin → Nodes.
const (
	nodeRuns    = "running"
	nodeSilent  = "silent"  // its heartbeat is fresh, but it does not answer this node
	nodeStopped = "stopped" // stopped as it should be
	nodeGone    = "gone"    // no heartbeat: killed, or cut off from the database
	nodeForeign = "foreign" // its entry was not made with the key of this installation
)

type nodeCounts struct {
	Terminals int `json:"terminals"`
	Desktops  int `json:"desktops"`
	AI        int `json:"ai_sessions"`
	Tunnels   int `json:"tunnels"`
	Rooms     int `json:"rooms"`
}

type nodeView struct {
	clusterNode
	State   string      `json:"state"`
	Host    string      `json:"host"`
	OS      string      `json:"os"`
	Key     string      `json:"key"`
	Users   int         `json:"users"`             // whose home it is
	Live    *nodeCounts `json:"live,omitempty"`    // missing when it does not run or answer
	Differs []string    `json:"differs,omitempty"` // variables that are not the same as at the leader
}

func (l nodeLive) counts() *nodeCounts {
	n := &nodeCounts{AI: l.AI, Tunnels: len(l.Tunnels), Rooms: len(l.Rooms)}
	for _, t := range l.Terminals {
		if t.Desktop {
			n.Desktops++
		} else {
			n.Terminals++
		}
	}
	return n
}

// entries are the rows of cluster_nodes as this node knows them, also those it does not trust.
func (c *clusterState) entries() []clusterNode {
	c.lookAgain()
	c.mu.RLock()
	defer c.mu.RUnlock()
	passed := int64(max(0, time.Since(c.nodesAt)) / time.Second)
	out := make([]clusterNode, 0, len(c.nodes)+len(c.foreign))
	for _, set := range []map[string]clusterNode{c.nodes, c.foreign} {
		for _, n := range set {
			n.Age += passed
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Name < out[k].Name })
	return out
}

func (c *clusterState) isForeign(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.foreign[name]
	return ok
}

// views describes every node. leader is "" when no node leads now.
func (c *clusterState) views() (list []nodeView, leader string, err error) {
	entries := c.entries()
	leader = c.leaderName()
	live, _ := liveOnNodes()
	users := map[string]int{}
	rows, err := db.Query(`SELECT h.node, COUNT(*) FROM cluster_homes h JOIN users u ON u.id=h.user_id GROUP BY h.node`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var node string
		var n int
		if err := rows.Scan(&node, &n); err != nil {
			return nil, "", err
		}
		users[node] = n
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	infos := map[string]nodeInfo{}
	for _, n := range entries {
		var i nodeInfo
		json.Unmarshal([]byte(n.Info), &i) // an entry that cannot be read shows no host
		infos[n.Name] = i
	}
	list = []nodeView{}
	for _, n := range entries {
		i, l := infos[n.Name], live[n.Name]
		v := nodeView{clusterNode: n, Host: i.Host, OS: i.OS, Key: i.Key, Users: users[n.Name]}
		_, answered := live[n.Name]
		switch {
		case c.isForeign(n.Name):
			v.State = nodeForeign
		case n.Name == c.name || n.alive() && answered:
			v.State, v.Live = nodeRuns, l.counts()
		case n.alive():
			v.State = nodeSilent
		case n.Stopped:
			v.State = nodeStopped
		default:
			v.State = nodeGone
		}
		v.Leader = n.Name == leader
		if lead, ok := infos[leader]; ok && (v.State == nodeRuns || v.State == nodeSilent) {
			v.Differs = i.differs(lead)
		}
		list = append(list, v)
	}
	return list, leader, nil
}

// differs names the variables that are set differently on two nodes.
func (i nodeInfo) differs(other nodeInfo) []string {
	if i.Config == other.Config {
		return nil
	}
	out := []string{}
	for name, v := range i.Env {
		if other.Env[name] != v {
			out = append(out, name)
		}
	}
	for name := range other.Env {
		if _, ok := i.Env[name]; !ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// removeNode deletes the entry of a node that does not run any more, with everything it left open.
func (c *clusterState) removeNode(name string) (status int, err error) {
	var n clusterNode
	for _, e := range c.entries() {
		if e.Name == name {
			n = e
		}
	}
	switch {
	case n.Name == "":
		return http.StatusNotFound, fmt.Errorf("There is no node %q", truncateStr(name, 60))
	case n.Name == c.name || n.alive() && !c.isForeign(name):
		return http.StatusConflict, fmt.Errorf("Node %s runs. Stop WRM there first.", name)
	}
	// The leader does this too, but it looks only at nodes that have an entry.
	if err := freeNode(name); err != nil {
		return http.StatusInternalServerError, err
	}
	res, err := db.Exec(`DELETE FROM cluster_nodes WHERE name=? AND boot=?`, name, n.Boot)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return http.StatusConflict, fmt.Errorf("Node %s has just started again.", name)
	}
	c.forgetEntry(name)
	c.tell(msgNodes, 0, nil)
	return http.StatusOK, nil
}

func (c *clusterState) forgetEntry(name string) {
	c.mu.Lock()
	delete(c.nodes, name)
	delete(c.foreign, name)
	c.mu.Unlock()
}

// GET    /api/admin/nodes        → the nodes, who leads, what runs where
// DELETE /api/admin/nodes/{name} → forget a node that is gone
func apiAdminNodesHandler(w http.ResponseWriter, r *http.Request) {
	name, err := url.PathUnescape(strings.Trim(strings.TrimPrefix(r.URL.EscapedPath(), "/api/admin/nodes"), "/"))
	switch {
	case err != nil:
		jsonError(w, "Not found", http.StatusNotFound)
	case r.Method == http.MethodGet && name == "":
		if _, ok := requireAuditRead(w, r); ok {
			writeNodes(w)
		}
	case r.Method == http.MethodDelete && name != "":
		adminID, ok := requireAdmin(w, r)
		if !ok {
			return
		}
		if cluster == nil {
			jsonError(w, "WRM runs as one server here", http.StatusConflict)
			return
		}
		if !requireStepUp(w, r, "cluster.node_removed") {
			return
		}
		if status, err := cluster.removeNode(name); err != nil {
			if status == http.StatusInternalServerError {
				databaseDown(w, "remove a node", err)
				return
			}
			jsonError(w, err.Error(), status)
			return
		}
		auditLog(r, adminID, "cluster.node_removed", name, nil)
		writeNodes(w)
	default:
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func writeNodes(w http.ResponseWriter) {
	c := cluster
	if c == nil {
		jsonOK(w, map[string]interface{}{"enabled": false, "postgres": databaseURL() != "", "nodes": []nodeView{}})
		return
	}
	list, leader, err := c.views()
	if err != nil {
		databaseDown(w, "read the nodes", err)
		return
	}
	jsonOK(w, map[string]interface{}{"enabled": true, "node": c.name, "leader": leader, "nodes": list})
}
