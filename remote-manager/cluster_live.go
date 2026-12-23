package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// ─── THINGS OF ONE USER, SEEN FROM ANOTHER NODE (see cluster.go) ─
//
//   - A view is a list a node makes from its memory (nodeViews); fromEveryNode puts the lists of all
//     nodes together, for an administrator or for a member of somebody's share.
//   - A stream is a call whose answer is too long for the memory (a recording, the files of an
//     addon), or a connection in both directions (nodeOpen, nodeDial).
//
// What a node clears when a user gets another home, and what keeps a home busy: cluster_users.go.

// ── views ──

// nodeViews are the lists; each is made from the memory of one node and must become JSON.
// Filled by the files that have the things (init functions).
var nodeViews = map[string]func(nodeOrder) interface{}{}

func nodeTakeView(c *clusterState, from string, body []byte) (interface{}, error) {
	var o nodeOrder
	if err := json.Unmarshal(body, &o); err != nil {
		return nil, err
	}
	view := nodeViews[o.Do]
	if view == nil {
		return nil, fmt.Errorf("unknown view %q", o.Do)
	}
	return view(o), nil
}

// fromEveryNode puts the lists of all running nodes together. A node that does not answer is
// missing; callOthers logs that.
func fromEveryNode[T any](o nodeOrder) []T {
	out, _ := nodeViews[o.Do](o).([]T)
	if c := cluster; c != nil {
		for name, raw := range c.callOthers(callView, o, nodeCallTimeout) {
			var list []T
			if err := json.Unmarshal(raw, &list); err != nil {
				logLine("view %s of node %s: %v", o.Do, name, err)
				continue
			}
			out = append(out, list...)
		}
	}
	return out
}

// runsAtNode tells whether the node that is named in a row of the database still runs, so that what
// the row says about running work is true. A server that was no node has no name there.
func runsAtNode(name string) bool {
	c := cluster
	return c != nil && name != "" && name != c.name && c.usable(name)
}

// ── streams ──

// nodeStreams answer a call by themselves. in is the question of the caller, as JSON.
var nodeStreams = map[string]func(w http.ResponseWriter, r *http.Request, in []byte){}

const nodeStreamProtocol = "wrm-node-stream"

// serveNodeStream answers a call of nodeStreams; false when name is none of them.
func serveNodeStream(w http.ResponseWriter, r *http.Request, name, from string) bool {
	answer := nodeStreams[name]
	if answer == nil {
		return false
	}
	in, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "the call could not be read", http.StatusBadRequest)
		return true
	}
	defer func() {
		if p := recover(); p != nil && p != http.ErrAbortHandler { //nolint:errorlint
			logLine("call %s of node %s: %v", name, from, p)
			panic(http.ErrAbortHandler) // the caller must not take half an answer for a whole one
		} else if p != nil {
			panic(p)
		}
	}()
	answer(w, r, in)
	return true
}

// nodeOpen asks a node for a stream. The caller closes the body.
func (c *clusterState) nodeOpen(ctx context.Context, node, name string, in interface{}, upgrade bool) (*http.Response, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+clusterHostName(node)+"/", bytes.NewReader(body)) // #nosec G704 -- the transport connects to registered nodes only
	if err != nil {
		return nil, err
	}
	req.Header.Set(nodeCallHeader, name)
	req.Header.Set("Content-Type", "application/json")
	want := http.StatusOK
	if upgrade {
		want = http.StatusSwitchingProtocols
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", nodeStreamProtocol)
	}
	resp, err := c.peers.transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != want {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		resp.Body.Close()
		return nil, &nodeAnswer{status: resp.StatusCode, text: strings.TrimSpace(string(text))}
	}
	return resp, nil
}

// nodeAnswer is an answer of another node that is no success.
type nodeAnswer struct {
	status int
	text   string
}

func (e *nodeAnswer) Error() string { return nonEmpty(e.text, fmt.Sprintf("status %d", e.status)) }

// nodeDial opens a connection that ends at the other node, in a function of nodeStreams that calls
// nodePipe.
func (c *clusterState) nodeDial(ctx context.Context, node, name string, in interface{}) (net.Conn, error) {
	life, end := context.WithCancel(context.WithoutCancel(ctx)) // ctx limits only the opening
	stop := context.AfterFunc(ctx, end)
	resp, err := c.nodeOpen(life, node, name, in, true)
	if !stop() && err == nil {
		resp.Body.Close()
		err = ctx.Err()
	}
	if err != nil {
		end()
		return nil, err
	}
	rwc, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		resp.Body.Close()
		end()
		return nil, errors.New("the other node opened no connection")
	}
	return &nodeConn{ReadWriteCloser: rwc, end: end, node: node}, nil
}

// nodeConn is a connection through another node. TLS and HTTP clients set deadlines; here the end
// of the connection ends a waiting read.
type nodeConn struct {
	io.ReadWriteCloser
	end  context.CancelFunc
	node string
}

type nodeAddr string

func (nodeAddr) Network() string  { return "node" }
func (a nodeAddr) String() string { return string(a) }

func (c *nodeConn) Close() error                     { c.end(); return c.ReadWriteCloser.Close() }
func (c *nodeConn) LocalAddr() net.Addr              { return nodeAddr(clusterNodeName()) }
func (c *nodeConn) RemoteAddr() net.Addr             { return nodeAddr(c.node) }
func (c *nodeConn) SetDeadline(time.Time) error      { return nil }
func (c *nodeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *nodeConn) SetWriteDeadline(time.Time) error { return nil }

// nodePipe connects the call w, r of nodeDial with out until one side ends.
func nodePipe(w http.ResponseWriter, r *http.Request, out net.Conn) {
	defer out.Close()
	if !strings.EqualFold(r.Header.Get("Upgrade"), nodeStreamProtocol) {
		http.Error(w, "this call is a connection", http.StatusBadRequest)
		return
	}
	in, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "this call is a connection", http.StatusInternalServerError)
		return
	}
	defer in.Close()
	_ = in.SetDeadline(time.Time{})
	if _, err := io.WriteString(in, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+nodeStreamProtocol+"\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	copyTo := func(to net.Conn, from io.Reader) {
		_, _ = io.Copy(to, from)
		if half, ok := to.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
		done <- struct{}{}
	}
	go copyTo(out, readRest(in, buf))
	go copyTo(in, out)
	<-done
	select {
	case <-done:
	case <-time.After(time.Minute):
	}
}

// readRest reads from conn after what a hijack had already read.
func readRest(conn net.Conn, buf *bufio.ReadWriter) io.Reader {
	if n := buf.Reader.Buffered(); n > 0 {
		return io.MultiReader(io.LimitReader(buf.Reader, int64(n)), conn)
	}
	return conn
}
