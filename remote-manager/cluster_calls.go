package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ─── CALLS BETWEEN NODES (see cluster.go) ────────────────
//
// Every node listens on WRM_NODE_LISTEN with TLS 1.3. Both sides show the certificate they made at
// their start, and both accept only a certificate from the signed rows of cluster_nodes.

const (
	nodeCallHeader = "Wrm-Node-Call"    // the name of a call
	nodeForHeader  = "Wrm-Node-Request" // a browser's request that was handed on (cluster_route.go)

	callMessages = "messages" // []nodeMessage
	callDo       = "do"       // nodeOrder: everyNode
	callLive     = "live"     // what runs here, for the administrator's lists
	callView     = "view"     // nodeOrder: fromEveryNode (cluster_live.go)
	callBeat     = "beat"     // how many seconds ago the node had the database (cluster_deliver.go)

	nodeCallTimeout = 5 * time.Second
	nodeCallLimit   = 8 << 20
)

// serverTLS accepts the nodes in the list and nobody else: the client must have the key of a
// certificate that is in a signed row. A node that has just started is not in the list yet, so an
// unknown certificate makes this node read the list again, at most once a second.
func (c *clusterState) serverTLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{c.cert}, ClientAuth: tls.RequireAnyClientCert,
		NextProtos: []string{"http/1.1"}, SessionTicketsDisabled: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) != 1 {
				return errNotANode
			}
			if c.nodeWith(cs.PeerCertificates[0].Raw) == "" {
				c.lookAgain()
				if c.nodeWith(cs.PeerCertificates[0].Raw) == "" {
					return errNotANode
				}
			}
			return nil
		}}
}

var errNotANode = errors.New("the certificate is not one of a WRM node")

// nodeWith is the name of the other node that has this certificate, "" when none has.
func (c *clusterState) nodeWith(cert []byte) string {
	text := base64.StdEncoding.EncodeToString(cert)
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, n := range c.nodes {
		if n.Name != c.name && n.Cert == text {
			return n.Name
		}
	}
	return ""
}

func (n clusterNode) certificate() *x509.Certificate {
	der, err := base64.StdEncoding.DecodeString(n.Cert)
	if err != nil {
		return nil
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil
	}
	return cert
}

// newTransport connects to nodes: the host of an address is clusterHostName(name).
func (c *clusterState) newTransport() *http.Transport {
	return &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			name := strings.TrimSuffix(host, clusterHostName(""))
			n, _ := c.node(name)
			conn, err := c.dialNode(ctx, network, n)
			if err != nil && ctx.Err() == nil { // maybe it has started again: with a new certificate, or at a new address
				c.lookAgain()
				if now, ok := c.node(name); ok && now.Boot != n.Boot {
					return c.dialNode(ctx, network, now)
				}
			}
			return conn, err
		},
		DisableCompression:    true, // what a browser asked for is passed on as it is
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func (c *clusterState) dialNode(ctx context.Context, network string, n clusterNode) (net.Conn, error) {
	cert := n.certificate()
	if !n.mayWork() || cert == nil {
		return nil, fmt.Errorf("node %q does not run", n.Name)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 15 * time.Second},
		Config: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{c.cert}, RootCAs: roots, ServerName: clusterHostName(n.Name)}}
	return d.DialContext(ctx, network, n.Address)
}

// listenNodes serves the other nodes until the listener is closed.
func (c *clusterState) listenNodes() (*http.Server, error) {
	ln, err := net.Listen("tcp", c.listen)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", clusterListenEnv, err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(c.serveNode), TLSConfig: c.serverTLS(), ErrorLog: log.New(nodeListenerLog{}, "", 0),
		ReadHeaderTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 96 << 10}
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			clusterLost("the listener for the other nodes: " + err.Error())
		}
	}()
	return srv, nil
}

// nodeListenerLog keeps failed handshakes to one line each.
type nodeListenerLog struct{}

func (nodeListenerLog) Write(b []byte) (int, error) {
	logLine("node listener: %s", strings.TrimSpace(string(b)))
	return len(b), nil
}

func (c *clusterState) serveNode(w http.ResponseWriter, r *http.Request) {
	from := c.nodeWith(r.TLS.PeerCertificates[0].Raw)
	if from == "" { // it was removed, or started again, since it connected
		w.Header().Set("Connection", "close")
		http.Error(w, "this node is not known any more", http.StatusForbidden)
		return
	}
	name := r.Header.Get(nodeCallHeader)
	if name == "" {
		c.serveHandedOn(w, r, from)
		return
	}
	if serveNodeStream(w, r, name, from) {
		return
	}
	answer, ok := nodeCalls[name]
	if !ok {
		http.Error(w, "unknown call", http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, nodeCallLimit))
	if err != nil {
		http.Error(w, "the call could not be read", http.StatusBadRequest)
		return
	}
	defer func() {
		if p := recover(); p != nil {
			logLine("call %s of node %s: %v", name, from, p)
			http.Error(w, "failed", http.StatusInternalServerError)
		}
	}()
	out, err := answer(c, from, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	jsonOK(w, out)
}

// nodeCalls are the calls a node answers.
var nodeCalls map[string]func(c *clusterState, from string, body []byte) (interface{}, error)

func init() {
	nodeCalls = map[string]func(c *clusterState, from string, body []byte) (interface{}, error){
		callLive:     nodeTellsLive,
		callMessages: nodeTakeMessages,
		callDo:       nodeTakeOrder,
		callView:     nodeTakeView,
		callBeat:     tellBeat,
	}
}

// call asks one node and reads its answer into out.
func (c *clusterState) call(node, name string, in, out interface{}, timeout time.Duration) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+clusterHostName(node)+"/", bytes.NewReader(body)) // #nosec G704 -- the transport connects to registered nodes only
	if err != nil {
		return err
	}
	req.Header.Set(nodeCallHeader, name)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.peers.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, nodeCallLimit))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &nodeAnswer{status: resp.StatusCode, text: truncateStr(strings.TrimSpace(string(answer)), 200)}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer, out)
}

// callOthers asks every other running node at the same time. The result has no entry for a node
// that did not answer.
func (c *clusterState) callOthers(name string, in interface{}, timeout time.Duration) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range c.others() {
		wg.Go(func() {
			var answer json.RawMessage
			if err := c.call(n.Name, name, in, &answer, timeout); err != nil {
				logLine("call %s to node %s: %v", name, n.Name, err)
				return
			}
			mu.Lock()
			out[n.Name] = answer
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

// ── orders: the same work in the memory of every node ──

// nodeOrder is work that ends or changes something in the memory of the process. Its result
// counts what was ended. everyNode (cluster_deliver.go) gives it.
type nodeOrder struct {
	Do     string `json:"do"`
	User   int    `json:"user,omitempty"`
	By     int    `json:"by,omitempty"`
	IDs    []int  `json:"ids,omitempty"`
	Key    string `json:"key,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// nodeWork is filled by the files that have the work (init functions).
var nodeWork = map[string]func(nodeOrder) map[string]int{}

func nodeTakeOrder(c *clusterState, from string, body []byte) (interface{}, error) {
	var o nodeOrder
	if err := json.Unmarshal(body, &o); err != nil {
		return nil, err
	}
	do := nodeWork[o.Do]
	if do == nil {
		return nil, fmt.Errorf("unknown order %q", o.Do)
	}
	return do(o), nil
}

// ── messages: in order, without an answer ──

const (
	msgUser     = "user"     // Data goes to the open pages of User
	msgAll      = "all"      // Data goes to every open page
	msgSettings = "settings" // read the settings again
	msgNodes    = "nodes"    // a node came, went or became the leader
)

type nodeMessage struct {
	Kind string          `json:"kind"`
	User int             `json:"user,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

type clusterPeers struct {
	c         *clusterState
	transport *http.Transport
	beatNow   chan struct{}

	mu     sync.Mutex
	queue  map[string]chan nodeMessage
	orders map[string]*orderQueue // this one and the next two: cluster_deliver.go
	lives  map[string]*nodeLife
	logged map[string]time.Time
}

func (p *clusterPeers) init(c *clusterState) {
	p.c, p.transport, p.beatNow, p.queue = c, c.newTransport(), make(chan struct{}, 1), map[string]chan nodeMessage{}
	p.orders, p.lives, p.logged = map[string]*orderQueue{}, map[string]*nodeLife{}, map[string]time.Time{}
}

// askBeat makes the next heartbeat come now.
func (p *clusterPeers) askBeat() {
	select {
	case p.beatNow <- struct{}{}:
	default:
	}
}

// tell sends a message to every other node and does not wait for it.
func (c *clusterState) tell(kind string, user int, data []byte) {
	m := nodeMessage{Kind: kind, User: user, Data: data}
	for _, n := range c.others() {
		select {
		case c.peers.queueOf(n.Name) <- m:
		default:
			logLine("node %s does not take messages; one of the kind %s was dropped", n.Name, kind)
		}
	}
}

func (p *clusterPeers) queueOf(node string) chan nodeMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	q := p.queue[node]
	if q == nil {
		q = make(chan nodeMessage, 1000)
		p.queue[node] = q
		go p.send(node, q)
	}
	return q
}

func (p *clusterPeers) send(node string, q chan nodeMessage) {
	for {
		var list []nodeMessage
		select {
		case <-p.c.stop:
			return
		case m := <-q:
			list = append(list, m)
		}
		for more := true; more && len(list) < 100; {
			select {
			case m := <-q:
				list = append(list, m)
			default:
				more = false
			}
		}
		if err := p.c.call(node, callMessages, list, nil, nodeCallTimeout); err != nil {
			p.c.logOften(node, "messages to node %s: %v", node, err)
		}
	}
}

func nodeTakeMessages(c *clusterState, from string, body []byte) (interface{}, error) {
	var list []nodeMessage
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	for _, m := range list {
		switch m.Kind {
		case msgUser:
			hub.sendHere(m.User, m.Data)
		case msgAll:
			hub.sendAllHere(m.Data)
		case msgNodes:
			c.peers.askBeat()
		default:
			if f := nodeMessages[m.Kind]; f != nil {
				f(m)
			}
		}
	}
	return map[string]bool{"ok": true}, nil
}

// nodeMessages handles the other kinds; filled by the files they belong to.
var nodeMessages = map[string]func(nodeMessage){}

// tellNodes sends a message to the other nodes, if there are any.
func tellNodes(kind string, user int, data []byte) {
	if c := cluster; c != nil {
		c.tell(kind, user, data)
	}
}
