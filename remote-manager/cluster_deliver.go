package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"
)

// ─── ORDERS THAT ARRIVE, AND NODES THAT ARE GONE (see cluster.go) ─
//
//   - An order goes to every node that may still run something, also to one that lost only the
//     database. A node that does not answer gets the order again until it does, or until its
//     process is known to be gone, in the order in which they were given.
//   - A request that was handed to a node ends when that node is gone, so the browser can go on at
//     the next one.
//   - A node that alone lost the database ends what it has: its users have another home by then, and
//     nobody could withdraw an access there.

const (
	clusterCutOff    = 2 * time.Minute        // without the database, while other nodes do not answer
	clusterWorkGone  = 4 * time.Minute        // without a heartbeat; by then the node ended its work itself
	orderWait        = 3 * time.Second        // for the answers of all nodes
	orderWaitSilent  = 300 * time.Millisecond // for a node that did not answer the order before
	orderQueueLimit  = 1000
	nodeLogEvery     = 10 * time.Second
	countNotReached  = "nodes_not_reached" // in the result of an order: nodes that get it later
	nodeOrderWaits   = "The WRM node that has it does not answer now. It gets the order as soon as it does; look at the list again."
	orderLostMessage = "the order was dropped: too many wait for this node"
)

var orderRepeat = 2 * time.Second

// mayWork: the node may still run something, although nobody hears of it.
func (n clusterNode) mayWork() bool {
	return !n.Stopped && (n.alive() || n.Age < int64(clusterWorkGone/time.Second))
}

// workers are the other nodes that may still run something.
func (c *clusterState) workers() []clusterNode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []clusterNode
	for _, n := range c.nodes {
		if n.Name != c.name && n.mayWork() {
			out = append(out, n)
		}
	}
	return out
}

// ── orders ──

type pendingOrder struct {
	order nodeOrder
	done  chan map[string]int // gets one result
}

// orderQueue has the orders a node did not take yet. It belongs to one start of the node.
type orderQueue struct {
	node, boot string

	mu      sync.Mutex
	list    []*pendingOrder
	running bool
}

func (p *clusterPeers) ordersOf(n clusterNode) *orderQueue {
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.orders[n.Name]
	if q == nil || q.boot != n.Boot {
		q = &orderQueue{node: n.Name, boot: n.Boot}
		p.orders[n.Name] = q
	}
	return q
}

// everyNode does o here and on all other nodes, and adds up what was ended. Nodes that did not
// answer are counted in countNotReached; they get the order as soon as they do.
func everyNode(o nodeOrder) map[string]int {
	c := cluster
	if c == nil {
		return nodeWork[o.Do](o)
	}
	type asked struct {
		name string
		done chan map[string]int
		wait context.Context
	}
	long, end := context.WithTimeout(context.Background(), orderWait)
	defer end()
	short, endShort := context.WithTimeout(context.Background(), orderWaitSilent)
	defer endShort()
	var others []asked
	for _, n := range c.workers() {
		p := &pendingOrder{o, make(chan map[string]int, 1)}
		a := asked{n.Name, p.done, long}
		if c.deliver(c.peers.ordersOf(n), p) {
			a.wait = short
		}
		others = append(others, a)
	}
	out := map[string]int{}
	add := func(counts map[string]int) {
		for k, v := range counts {
			out[k] += v
		}
	}
	add(nodeWork[o.Do](o))
	for _, a := range others {
		select {
		case counts := <-a.done:
			add(counts)
		case <-a.wait.Done():
			select {
			case counts := <-a.done: // both were ready
				add(counts)
			default:
				out[countNotReached]++
				c.logOften(a.name, "order %s: node %s did not answer yet; it gets the order as soon as it does", o.Do, a.name)
			}
		}
	}
	return out
}

// withNotReached adds the number of nodes that did not answer to what is told about an order.
func withNotReached(res map[string]int, out map[string]interface{}) map[string]interface{} {
	if n := res[countNotReached]; n > 0 {
		out[countNotReached] = n
	}
	return out
}

// deliver sends an order, behind those the node has not taken yet. waiting: there are some.
func (c *clusterState) deliver(q *orderQueue, p *pendingOrder) (waiting bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.list) > 0 {
		c.keepOrder(q, p)
		return true
	}
	go func() {
		counts, err := c.order(q.node, p.order)
		if err == nil {
			p.done <- counts
			return
		}
		c.logOften(q.node, "order %s to node %s: %v", p.order.Do, q.node, err)
		q.mu.Lock()
		defer q.mu.Unlock()
		c.keepOrder(q, p)
	}()
	return false
}

// keepOrder puts an order in the queue; the caller holds its lock.
func (c *clusterState) keepOrder(q *orderQueue, p *pendingOrder) {
	if len(q.list) >= orderQueueLimit {
		c.logOften(q.node, "order %s to node %s: %s", p.order.Do, q.node, orderLostMessage)
		return
	}
	q.list = append(q.list, p)
	if !q.running {
		q.running = true
		go c.repeatOrders(q)
	}
}

func (c *clusterState) order(node string, o nodeOrder) (map[string]int, error) {
	var counts map[string]int
	err := c.call(node, callDo, o, &counts, nodeCallTimeout)
	var said *nodeAnswer
	if errors.As(err, &said) { // it took the order and could not do it; the same order would not help
		logLine("order %s at node %s: %v", o.Do, node, err)
		return nil, nil
	}
	return counts, err
}

func (c *clusterState) repeatOrders(q *orderQueue) {
	for {
		q.mu.Lock()
		if len(q.list) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		first, left := q.list[0], len(q.list)
		q.mu.Unlock()
		if n, ok := c.node(q.node); !ok || n.Boot != q.boot || !n.mayWork() {
			logLine("Node %s is gone, and what ran there; %d order(s) for it are not needed any more", q.node, left)
			q.mu.Lock()
			q.list, q.running = nil, false
			q.mu.Unlock()
			return
		}
		counts, err := c.order(q.node, first.order)
		if err != nil {
			select {
			case <-c.stop:
				return
			case <-time.After(orderRepeat):
			}
			continue
		}
		first.done <- counts
		q.mu.Lock()
		q.list = q.list[1:]
		q.mu.Unlock()
	}
}

// ── a request ends with its node ──

type nodeLife struct {
	boot string
	ctx  context.Context
	end  context.CancelFunc
}

var errNodeGone = errors.New("the node is gone")

// lifeOf ends when the node is taken for gone, or started again.
func (p *clusterPeers) lifeOf(node string) context.Context {
	n, ok := p.c.node(node)
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.lives[node]
	if l == nil || l.boot != n.Boot {
		if l != nil {
			l.end()
		}
		l = &nodeLife{boot: n.Boot}
		l.ctx, l.end = context.WithCancel(context.Background())
		p.lives[node] = l
	}
	if !ok || !n.alive() {
		l.end()
		delete(p.lives, node)
	}
	return l.ctx
}

// withLife is ctx, but it ends with the node too.
func (p *clusterPeers) withLife(ctx context.Context, node string) (context.Context, context.CancelFunc) {
	out, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(p.lifeOf(node), func() { cancel(errNodeGone) })
	return out, func() { stop(); cancel(nil) }
}

// followNodes ends the lives of the nodes that are gone.
func (p *clusterPeers) followNodes(nodes map[string]clusterNode) {
	p.mu.Lock()
	ended := false
	for name, l := range p.lives {
		if n, ok := nodes[name]; !ok || n.Boot != l.boot || !n.alive() {
			l.end()
			delete(p.lives, name)
			ended = true
		}
	}
	p.mu.Unlock()
	if ended {
		p.transport.CloseIdleConnections()
	}
}

// ── a node without the database ──

// checkCutOff runs after a heartbeat that failed.
func (c *clusterState) checkCutOff() {
	c.mu.RLock()
	quiet, ended := time.Since(c.lastBeat), c.cutOff
	c.mu.RUnlock()
	if ended || quiet < clusterDeadAfter {
		return
	}
	others := c.others() // those that ran when this node last saw the list
	if len(others) == 0 {
		return // like one server: an outage of the database ends nobody's work
	}
	why := ""
	answers := c.callOthers(callBeat, nil, nodeCallTimeout)
	for name, raw := range answers {
		var age int
		if json.Unmarshal(raw, &age) == nil && age < int(clusterDeadAfter/time.Second) {
			why = "node " + name + " still has it"
		}
	}
	if why == "" && len(answers) == len(others) {
		return // it is away for all of them
	}
	if why == "" && quiet >= clusterCutOff {
		why = "the other nodes do not answer either"
	}
	if why == "" {
		return
	}
	c.mu.Lock()
	c.cutOff = true
	c.mu.Unlock()
	users := map[int]bool{}
	c.homes.Lock()
	for id := range c.homes.mine {
		users[id] = true
	}
	c.homes.Unlock()
	n := endHere(0, func(l liveAccess) string {
		users[l.homeUser()] = true
		return reasonHomeMoved
	})
	delete(users, 0)
	clusterLeftUsers(users)
	logLine("Node %s has had no connection to the database for %s, and %s. It ended what ran here: %v", c.name, quiet.Round(time.Second), why, n)
}

// tellBeat answers how long ago this node had the database, in seconds.
func tellBeat(c *clusterState, _ string, _ []byte) (interface{}, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return int(time.Since(c.lastBeat) / time.Second), nil
}

// ── log ──

// logOften writes at most one line about a node in nodeLogEvery.
func (c *clusterState) logOften(node, format string, args ...interface{}) {
	p := &c.peers
	p.mu.Lock()
	quiet := time.Since(p.logged[node]) < nodeLogEvery
	if !quiet {
		p.logged[node] = time.Now()
	}
	p.mu.Unlock()
	if !quiet {
		logLine(format, args...)
	}
}

// ── why something ended that goes on elsewhere ──

const (
	reasonHomeMoved = "This WRM node lost its connection for a while; your work goes on at another one"
	reasonWRMStops  = "WRM is stopping"

	wsCloseElsewhere = 1012 // "service restart": the page connects again by itself
)

// goesOnElsewhere: another node takes over at once, so the page should connect again.
func goesOnElsewhere(reason string) bool {
	c := cluster
	return c != nil && slices.Contains([]string{reasonHomeMoved, reasonWRMStops}, reason) && (reason != reasonWRMStops || len(c.others()) > 0)
}
