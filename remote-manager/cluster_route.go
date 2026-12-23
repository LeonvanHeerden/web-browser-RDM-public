package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ─── REQUESTS THAT BELONG TO ANOTHER NODE (see cluster.go) ─
//
// The node a browser reached checks where the request comes from (access mode, HTTPS) and then
// hands it to the node it belongs to. That node runs the same handlers as for its own requests,
// with the sign-in, rights, body limits and origin checks: it trusts the other node only for the
// address the request came from. A request is handed on once.

type nodeRequestKey struct{}

// nodeRequest is what the first node says about a request.
type nodeRequest struct {
	User   int    `json:"user"` // at whose home it is to be served; 0 = at the leader
	Remote string `json:"remote"`
	HTTPS  bool   `json:"https"`
	App    int    `json:"app,omitempty"` // it is for the origin of this addon app instance
	Moved  string `json:"moved"`         // what nodeMovedHeader must say; nothing behind the other node knows it
}

// handedOn: another node sent this request here.
func handedOn(r *http.Request) bool { return r.Context().Value(nodeRequestKey{}) != nil }

const (
	nodeMovedHeader = "Wrm-Node-Moved" // the user has another home by now
	nodeBusyMessage = "The WRM node for this request does not answer. Another one takes over in less than a minute; try again then."
)

// clusterRoute serves what belongs here and hands on the rest.
func clusterRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del(nodeForHeader)
		r.Header.Del(nodeCallHeader)
		c := cluster
		if c == nil || handedOn(r) {
			next.ServeHTTP(w, r)
			return
		}
		user, where, err := clusterOwner(r)
		switch {
		case err != nil:
			jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
		case where == ownerNone:
			next.ServeHTTP(w, r)
		case !c.handOn(w, r, user):
			next.ServeHTTP(w, r)
		}
	})
}

type ownerKind int

const (
	ownerNone   ownerKind = iota // any node can answer
	ownerLeader                  // one place for everybody: limits and codes of a sign-in, the server's own work
	ownerUser
)

// clusterLeaderPaths are served by the leader for everyone, signed in or not. Sign-in attempts
// are counted in one place, and a sign-in that takes several requests finds its state there.
var clusterLeaderPaths = []string{
	"/api/auth/login", "/api/auth/mfa", "/api/auth/register", "/api/auth/forgot", "/api/auth/reset", "/api/auth/activate",
	"/api/auth/verify-email", "/api/auth/webauthn/login/", "/api/auth/oidc/", "/api/auth/saml/", "/saml/", "/scim/", "/oauth/",
	"/api/mcp/authorize/", // the page where a user allows what /oauth/authorize started
	"/api/admin/backups", backupReportPath, "/api/admin/file-storage", "/api/admin/siem", "/api/admin/ldap", "/api/admin/mail",
}

// clusterOwnPaths never go to the owner of a share: the account and the password of who asks, whose
// wrong attempts are counted at one node, and AI sessions, which belong to who started them, also on
// a shared connection.
var clusterOwnPaths = []string{"/api/auth/", "/api/me/", "/api/admin/", "/api/ai/"}

// clusterAnyPaths need no state of a user.
var clusterAnyPaths = []string{"/static/", "/healthz", "/api/health", "/api/version", "/favicon.ico", "/manifest.webmanifest", "/sw.js", "/.well-known/"}

func clusterPathIn(p string, list []string) bool {
	for _, x := range list {
		if p == strings.TrimSuffix(x, "/") || strings.HasPrefix(p, x) && (strings.HasSuffix(x, "/") || p[len(x)] == '/') {
			return true
		}
	}
	return false
}

// clusterOwner says where a request belongs. An error means that the database did not answer.
func clusterOwner(r *http.Request) (user int, where ownerKind, err error) {
	p := r.URL.Path
	switch {
	case p == "/" || clusterPathIn(p, clusterAnyPaths):
		return 0, ownerNone, nil
	case clusterPathIn(p, clusterLeaderPaths):
		return 0, ownerLeader, nil
	}
	if !clusterPathIn(p, clusterOwnPaths) {
		if owner, found, err := clusterShareOwner(r); err != nil || found {
			return owner, ownerUser, err
		}
	}
	for prefix, find := range clusterOwners {
		if strings.HasPrefix(p, prefix) {
			if user, err = find(r); err != nil || user > 0 {
				return user, ownerUser, err
			}
			if user == clusterSignedIn {
				break
			}
			if user == clusterNoWork {
				return 0, ownerNone, nil
			}
			return 0, ownerLeader, nil // nobody's: the limits for guessing are at the leader
		}
	}
	s, err := lookupSession(r)
	switch {
	case err == nil:
		return s.UserID, ownerUser, nil
	case errors.Is(err, errSessionUnknown):
		return 0, ownerNone, err
	}
	return 0, ownerNone, nil
}

// clusterSignedIn: the request belongs to the user of its sign-in session after all.
const clusterSignedIn = -1

// clusterNoWork: the user has no home, so there is nothing the request could be about.
const clusterNoWork = -2

// clusterOwners find the user of requests that do not carry a sign-in session, or that work on
// something of another user. 0 = unknown.
var clusterOwners = map[string]func(r *http.Request) (int, error){
	"/mcp": func(r *http.Request) (int, error) {
		scheme, tok, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if tok = strings.TrimSpace(tok); !strings.EqualFold(scheme, "bearer") || tok == "" || len(tok) > 200 {
			return 0, nil
		}
		return clusterOneID(`SELECT user_id FROM mcp_tokens WHERE token_hash=?`, sha256Hex(tok))
	},
	"/api/hooks/git/": func(r *http.Request) (int, error) {
		id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/hooks/git/"), "/")
		if id == "" || len(id) > 100 {
			return 0, nil
		}
		return clusterOneID(`SELECT user_id FROM git_sources WHERE hook_id=? AND hook_id<>''`, id)
	},
	addonPanelPath: func(r *http.Request) (int, error) { // <user>.<session>.<signature>/…
		id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, addonPanelPath), ".")
		return clusterWorkOf(id)
	},
	"/api/credentials/": func(r *http.Request) (int, error) { // one change of a password at a time (rotationJobs)
		id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/credentials/"), "/")
		if n, err := strconv.Atoi(id); err == nil && (action == "rotate" || action == "rotation") {
			return clusterOneID(`SELECT owner_id FROM credentials WHERE id=?`, n)
		}
		return clusterSignedIn, nil
	},
	"/gitlab-relay": func(r *http.Request) (int, error) { // the job is <user>-<random>
		id, _, _ := strings.Cut(r.URL.Query().Get("job"), "-")
		return clusterWorkOf(id)
	},
}

func clusterOneID(q string, args ...interface{}) (int, error) {
	var id int
	err := db.QueryRow(q, args...).Scan(&id)
	return id, noRow(err)
}

// clusterWorkOf is the user a request names by number, if the user has a home. Whoever sends the
// request must not give one to somebody.
func clusterWorkOf(s string) (int, error) {
	id, err := clusterUserID(s)
	if err != nil || id == 0 {
		return clusterNoWork, err
	}
	home, err := cluster.readHome(id)
	if err != nil || home == "" {
		return clusterNoWork, err
	}
	return id, nil
}

// clusterUserID is the user a request names by number, if there is one.
func clusterUserID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil || id <= 0 {
		return 0, nil
	}
	return clusterOneID(`SELECT id FROM users WHERE id=?`, id)
}

// clusterShareOwner finds the owner of the share a request goes through: everything in a share
// runs at the home of its owner.
func clusterShareOwner(r *http.Request) (owner int, found bool, err error) {
	q := r.URL.Query()
	name := nonEmpty(strings.TrimSpace(q.Get("share_id")), strings.TrimSpace(q.Get("share_token")))
	for _, prefix := range []string{"/ws/share/", "/api/share/", "/api/share-team/"} {
		if rest, ok := strings.CutPrefix(r.URL.Path, prefix); ok {
			name, _, _ = strings.Cut(rest, "/")
		}
	}
	if name == "" || len(name) > 200 {
		return 0, false, nil
	}
	if id, e := strconv.Atoi(name); e == nil && id > 0 {
		// A number is no secret: only members use it, and guests who opened the link (its cookie).
		if _, err := lookupSession(r); err != nil {
			if errors.Is(err, errSessionUnknown) {
				return 0, false, err
			}
			if len(r.Cookies()) == 0 {
				return 0, false, nil
			}
			share, err := shareFromRequest(r, name)
			return share.OwnerID, share.OwnerID > 0, noRow(err)
		}
		owner, err = clusterOneID(`SELECT owner_id FROM share_links WHERE id=?`, id)
	} else {
		owner, err = clusterOneID(`SELECT owner_id FROM share_links WHERE token=?`, name)
	}
	return owner, owner > 0, err
}

// handOn gives the request to the home of user (0 = to the leader) and reports whether it was
// answered. false: it belongs here.
func (c *clusterState) handOn(w http.ResponseWriter, r *http.Request, user int) bool {
	return c.handOver(w, r, nodeRequest{User: user})
}

func (c *clusterState) handOver(w http.ResponseWriter, r *http.Request, about nodeRequest) bool {
	user := about.User
	about.Remote, about.HTTPS, about.Moved = r.RemoteAddr, r.TLS != nil, randomToken(12)
	if r.Host == "" { // HTTP/1.0; the other node would see its own name instead
		jsonError(w, "The request names no host", http.StatusBadRequest)
		return true
	}
	for try := 0; ; try++ {
		node, err := c.nodeFor(user)
		if err != nil {
			nodeUnavailable(w, err)
			return true
		}
		if node == c.name {
			c.homes.touch(user)
			return false
		}
		moved := c.proxy(w, r, node, about)
		if !moved {
			return true
		}
		c.homes.forget(user)
		c.lookAgain()
		if try > 0 || r.ContentLength != 0 { // its body is gone
			nodeUnavailable(w, errNoHome)
			return true
		}
	}
}

func (c *clusterState) nodeFor(user int) (string, error) {
	if user > 0 {
		return c.home(user)
	}
	if name := c.leaderName(); name != "" {
		return name, nil
	}
	c.lookAgain()
	if name := c.leaderName(); name != "" {
		return name, nil
	}
	return "", errNoHome
}

func nodeUnavailable(w http.ResponseWriter, err error) {
	if !errors.Is(err, errNoHome) {
		logLine("find the node for a request: %v", err)
	}
	w.Header().Set("Retry-After", "5")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	w.Write(jsonMarshal(map[string]string{"error": nodeBusyMessage, "reason": "node"})) // the page says it in its language
}

// proxy sends the request to node. It returns true, with nothing written, when that node says
// that the request belongs elsewhere.
func (c *clusterState) proxy(w http.ResponseWriter, r *http.Request, node string, req nodeRequest) (moved bool) {
	about, _ := json.Marshal(req)
	browser := r.Context()
	ctx, done := c.peers.withLife(browser, node)
	defer done()
	r = r.WithContext(ctx)
	p := &httputil.ReverseProxy{
		Transport:     c.peers.transport,
		FlushInterval: -1,
		ErrorLog:      nil,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "https", Host: clusterHostName(node)})
			pr.Out.URL.Path, pr.Out.URL.RawPath, pr.Out.URL.RawQuery = pr.In.URL.Path, pr.In.URL.RawPath, pr.In.URL.RawQuery
			pr.Out.Host = pr.In.Host
			for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip"} {
				if v, ok := pr.In.Header[h]; ok { // who may set them is decided from the address, at the other node
					pr.Out.Header[h] = v
				}
			}
			pr.Out.Header.Del(nodeCallHeader)
			pr.Out.Header.Set(nodeForHeader, string(about))
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusMisdirectedRequest && resp.Header.Get(nodeMovedHeader) == req.Moved {
				return errNodeMoved
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			switch {
			case errors.Is(err, errNodeMoved):
				moved = true
			case browser.Err() != nil: // the browser went away
				w.WriteHeader(http.StatusBadGateway)
			default:
				c.logOften(node, "hand a request to node %s: %v", node, err)
				nodeUnavailable(w, errNoHome)
			}
		},
	}
	p.ServeHTTP(w, r)
	return moved
}

var errNodeMoved = errors.New("the user has another home")

// clusterInner are the handlers behind the checks of the first node; set by newRouter.
var clusterInner http.Handler

// serveHandedOn serves a request that another node sent.
func (c *clusterState) serveHandedOn(w http.ResponseWriter, r *http.Request, from string) {
	var about nodeRequest
	if err := json.Unmarshal([]byte(r.Header.Get(nodeForHeader)), &about); err != nil || about.Remote == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	here := false
	if about.User > 0 {
		if node, err := c.home(about.User); err == nil && node == c.name {
			here = true
		} else if err != nil {
			nodeUnavailable(w, err)
			return
		}
	} else {
		here = c.leads()
	}
	if !here {
		c.homes.forget(about.User)
		w.Header().Set(nodeMovedHeader, about.Moved)
		http.Error(w, "this node does not serve the request any more", http.StatusMisdirectedRequest)
		return
	}
	c.homes.touch(about.User)
	r = r.WithContext(context.WithValue(r.Context(), nodeRequestKey{}, from))
	r.Header.Del(nodeForHeader)
	r.RemoteAddr = about.Remote
	r.TLS = nil
	if about.HTTPS {
		r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13}
	}
	if about.App > 0 {
		addonAppServe(w, r, about.App)
		return
	}
	clusterInner.ServeHTTP(w, r)
}

// clusterStart brings this node up; see serve.
func (c *clusterState) start() (stop func(), err error) {
	srv, err := c.listenNodes()
	if err != nil {
		return nil, err
	}
	if err := c.join(); err != nil {
		srv.Close()
		return nil, err
	}
	c.claimUserFiles()
	c.tell(msgNodes, 0, nil) // until they know it, the others would give its users another home
	c.ended.Add(1)
	go c.heartbeatLoop()
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-c.quiet:
				return
			case <-t.C:
				c.giveBackHomes()
			}
		}
	}()
	return func() {
		c.leave()
		srv.Close()
	}, nil
}
