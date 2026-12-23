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

	nodeCallTimeout = 5 * time.Second
	nodeCallLimit   = 8 << 20
)

// clusterServerTLS accepts the running nodes and nobody else.
func (c *clusterState) serverTLS() *tls.Config {
	base := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{c.cert}, ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs: x509.NewCertPool(), NextProtos: []string{"http/1.1"}, SessionTicketsDisabled: true}
	base.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		c.lookAgain()
		cfg := base.Clone()
		cfg.GetConfigForClient = nil
		cfg.ClientCAs = x509.NewCertPool()
		for _, n := range c.others() {
			if cert := n.certificate(); cert != nil {
				cfg.ClientCAs.AddCert(cert)
			}
		}
		return cfg, nil
	}
	return base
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
			n, ok := c.node(strings.TrimSuffix(host, clusterHostName("")))
			cert := n.certificate()
			if !ok || !n.alive() || cert == nil {
				return nil, fmt.Errorf("node %s does not run", host)
			}
			roots := x509.NewCertPool()
			roots.AddCert(cert)
			d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 15 * time.Second},
				Config: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{c.cert}, RootCAs: roots, ServerName: host}}
			return d.DialContext(ctx, network, n.Address)
		},
		DisableCompression:    true, // what a browser asked for is passed on as it is
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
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
	from := strings.TrimSuffix(r.TLS.PeerCertificates[0].DNSNames[0], clusterHostName(""))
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+clusterHostName(node)+"/", bytes.NewReader(body))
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
		return fmt.Errorf("status %d: %s", resp.StatusCode, truncateStr(strings.TrimSpace(string(answer)), 200))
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
// counts what was ended.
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

// everyNode does o here and on all other nodes, and adds up what was ended. A node that does not
// answer checks by itself within 30 seconds (liveRecheck).
func everyNode(o nodeOrder) map[string]int {
	c := cluster
	if c == nil {
		return nodeWork[o.Do](o)
	}
	var others map[string]json.RawMessage
	done := make(chan struct{})
	go func() {
		defer close(done)
		others = c.callOthers(callDo, o, nodeCallTimeout)
	}()
	out := nodeWork[o.Do](o)
	<-done
	for _, raw := range others {
		var n map[string]int
		if json.Unmarshal(raw, &n) == nil {
			for k, v := range n {
				if out == nil {
					out = map[string]int{}
				}
				out[k] += v
			}
		}
	}
	return out
}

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

	mu    sync.Mutex
	queue map[string]chan nodeMessage
}

func (p *clusterPeers) init(c *clusterState) {
	p.c, p.transport, p.beatNow, p.queue = c, c.newTransport(), make(chan struct{}, 1), map[string]chan nodeMessage{}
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
			logLine("messages to node %s: %v", node, err)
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
			select {
			case c.peers.beatNow <- struct{}{}:
			default:
			}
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
