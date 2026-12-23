package main

import (
	"log"
	"net"
	"strconv"
	"time"
)

// ─── SSH TUNNELS WITH SEVERAL NODES ──────────────────────
//
// A tunnel runs at the home of the owner of its connection (cluster.go), and its port is open on
// that machine: the lists name the node and its address. An always-on tunnel belongs to the home
// too. When the home moves, the node that had it stops the tunnel (checkHomes) and the new one
// starts it (followHomes). A SOCKS tunnel behind a "WRM SOCKS tunnel" proxy runs at every node
// that connects through the proxy.

const (
	orderTunnelStop     = "tunnel_stop"     // By stops the tunnel Key
	orderTunnelsRestart = "tunnels_restart" // the settings of the connections IDs changed
	viewTunnels         = "tunnels"         // []tunnelView: every running tunnel

	countRefused = "refused"
)

func init() {
	nodeWork[orderTunnelStop] = func(o nodeOrder) map[string]int { return stopTunnelHere(o.Key, o.By) }
	nodeWork[orderTunnelsRestart] = func(o nodeOrder) map[string]int {
		for _, id := range o.IDs {
			tunnelMgr.restartConn(id)
		}
		return nil
	}
	nodeViews[viewTunnels] = func(nodeOrder) interface{} {
		return tunnelMgr.runsWhere(func(*tunnelRun) bool { return true })
	}
}

// stopTunnelHere stops a tunnel of this node for its owner or an administrator.
func stopTunnelHere(key string, by int) map[string]int {
	t := tunnelMgr.get(key)
	if t == nil {
		return nil
	}
	reason := "stopped by the user"
	if t.ownerID != by {
		if !isAdminUser(by) {
			return map[string]int{countRefused: 1}
		}
		reason = "stopped by an administrator"
	}
	tunnelMgr.halt(t.def, true)
	tunnelMgr.stop(key, by, reason)
	return map[string]int{endedCount: 1}
}

// restartTunnels restarts the running tunnels of connections whose settings changed. With a shared
// credential or proxy they can belong to anybody.
func restartTunnels(connIDs ...int) {
	if len(connIDs) > 0 {
		everyNode(nodeOrder{Do: orderTunnelsRestart, IDs: connIDs})
	}
}

// halt remembers that somebody stopped an always-on tunnel, so that followHomes leaves it alone.
// As on one server, it starts again with WRM, or with its next home.
func (m *tunnelManager) halt(d tunnelDef, on bool) {
	if d.ID == 0 || d.StartMode != "always" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.retry, d.ID)
	if on {
		m.halted[d.ID] = true
	} else {
		delete(m.halted, d.ID)
	}
}

type tunnelRetry struct {
	fails int
	at    time.Time
}

// failed plans the next try of an always-on tunnel that did not start: at a new home the port on
// the SSH server can still be taken by the old one for a while.
func (m *tunnelManager) failed(d tunnelDef, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.retry[d.ID]
	r.at = now.Add(min(30*time.Second<<min(r.fails, 5), 15*time.Minute))
	r.fails++
	m.retry[d.ID] = r
}

// followHomes starts the always-on tunnels of the users whose home this node has become, and
// tries again what did not start.
func (m *tunnelManager) followHomes(now time.Time) {
	if !clusterOn() || !settingBool("tunnels_enabled") {
		return
	}
	defs, err := readTunnelDefs("start_mode='always'")
	if err != nil {
		logLine("tunnels: %v", err)
		return
	}
	here := map[int]bool{}
	for _, d := range defs {
		m.mu.Lock()
		_, waits := m.waiting[d.ID]
		due := !waits && !m.halted[d.ID] && m.runs["t"+strconv.Itoa(d.ID)] == nil && !now.Before(m.retry[d.ID].at)
		m.mu.Unlock()
		if !due {
			continue
		}
		if _, asked := here[d.UserID]; !asked {
			here[d.UserID] = runsHere(d.UserID)
		}
		if valid := d; !here[d.UserID] || validateTunnelDef(&valid, d.UserID) != nil { // stopped by a policy (applyPolicy)
			continue
		} else if tunnelsAllowedFor(d.UserID) == nil {
			log.Printf("Starting the always-on tunnel %q at this node", d.Name)
			m.startOneAlways(d)
		}
	}
}

// forget drops what is remembered about tunnels of users who have another home now.
func (m *tunnelManager) forget(users map[int]bool) {
	defs := loadTunnelDefs("start_mode='always'")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range defs {
		if users[d.UserID] {
			delete(m.waiting, d.ID)
			delete(m.halted, d.ID)
			delete(m.retry, d.ID)
		}
	}
}

// clusterNodeHost is the address under which this node is known to the others; a tunnel that
// listens on every address is reached there. "" without nodes: the address in the browser.
func clusterNodeHost() string {
	if cluster == nil {
		return ""
	}
	host, _, _ := net.SplitHostPort(cluster.address)
	return host
}

// allTunnels lists the running tunnels of every node.
func allTunnels() []tunnelView {
	out := fromEveryNode[tunnelView](nodeOrder{Do: viewTunnels})
	sortTunnelViews(out)
	return out
}
