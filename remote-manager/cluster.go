package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// ─── SEVERAL WRM NODES ON ONE DATABASE (v14.57.0, plan A5b) ─
//
// WRM keeps what runs now (terminals, desktops, tunnels, AI sessions, jobs, rooms of a share) in
// the memory of its process. Several servers can still share one PostgreSQL database, because
// everything of one user stays together:
//
//   - Home. Every user has one node where their things run (cluster_homes). A request that arrives
//     at another node is handed to the home node (cluster_route.go), so any load balancer works.
//     What runs in a share is at the home of the share's owner.
//   - Leader. Work that belongs to no user (backups, SIEM export, mail, directory sync, clean-up)
//     and requests without a user (sign-in) belong to one node, the holder of a PostgreSQL
//     advisory lock. Background work for a user runs at the user's home (runsHere).
//   - Calls. Nodes talk to each other over mutual TLS (cluster_calls.go): what ends or changes
//     something in the memory of a node is done on every node, and a message for somebody's
//     browser finds it at any node. What a call did not reach, the node finds by itself: it reads
//     the settings and checks everything that is open again every 30 seconds.
//   - A node that has not written its heartbeat for clusterDeadAfter is gone. Its users get another
//     home with their next request; what ran there is marked as interrupted, as after a restart.
//
// A server without WRM_NODE works as before and holds the instance lock alone. Nodes share that
// lock, so the two kinds never run on one database at the same time.

const (
	clusterBeat       = 10 * time.Second
	clusterDeadAfter  = 45 * time.Second
	clusterQuietAfter = 18 * time.Second // without a connection to the database
	clusterPatience   = 25 * time.Second // after an outage of the database: until all nodes had time to report again

	clusterShareLock  = `SELECT pg_try_advisory_lock_shared(1465011458)` // the instance lock, held by every node
	clusterLeaderLock = `SELECT pg_try_advisory_lock(1465011459)`
	clusterLeaderFree = `SELECT pg_advisory_unlock(1465011459)`
	clusterStartLock  = `SELECT pg_try_advisory_lock(1465011460)` // one node at a time prepares the database
	clusterStartFree  = `SELECT pg_advisory_unlock(1465011460)`
	clusterNow        = `CAST(EXTRACT(EPOCH FROM clock_timestamp()) AS bigint)` // the clock of the database, never of a node
)

// clusterNode is a row of cluster_nodes that this node checked: its mac is made with the data key,
// so only somebody who has the key can name a node that requests are handed to.
type clusterNode struct {
	Name    string `json:"name"`
	Address string `json:"address"` // where the other nodes reach it
	Cert    string `json:"-"`       // its certificate (base64 of DER); the key never leaves its memory
	Boot    string `json:"-"`       // changes with every start
	Version string `json:"version"`
	Started int64  `json:"started_at"`
	Age     int64  `json:"age_s"` // seconds since its last heartbeat
	Leader  bool   `json:"leader"`
	Stopped bool   `json:"stopped"`
	Info    string `json:"-"`
	session bool   // the database has a connection of it
	mac     string
}

// alive: a node that was killed loses its connection at once, one that lost its network after
// clusterDeadAfter. In between it may just be connecting again.
func (n clusterNode) alive() bool {
	limit := clusterQuietAfter
	if n.session {
		limit = clusterDeadAfter
	}
	return !n.Stopped && n.Age <= int64(limit/time.Second)
}

func (n clusterNode) sign(key []byte) string {
	return clusterMAC(key, "node", n.Name, n.Address, n.Cert, n.Boot, n.Version, n.Info)
}

// trusted: the entry was made with the key of this installation.
func (n clusterNode) trusted() bool {
	return hmac.Equal([]byte(n.mac), []byte(n.sign(encryptionKey)))
}

// clusterMAC signs what one node tells the others, with a key made from the data key.
func clusterMAC(key []byte, parts ...string) string {
	k := hmac.New(sha256.New, key)
	k.Write([]byte("wrm-cluster"))
	h := hmac.New(sha256.New, k.Sum(nil))
	b, _ := json.Marshal(parts)
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

type clusterState struct {
	name, listen, address, boot, raw string
	cert                             tls.Certificate
	certText                         string

	connMu sync.Mutex // one question at a time on the connection of this node
	inst   *pgInstance

	mu       sync.RWMutex
	nodes    map[string]clusterNode
	foreign  map[string]clusterNode // entries that were not made with the key of this installation
	nodesAt  time.Time              // when this node last asked for the list
	leader   bool
	joined   bool              // the row of this node is in the table
	lastBeat time.Time         // when the database last took a heartbeat of this node
	back     time.Time         // when this node had to connect to the database again
	away     time.Duration     // since its last heartbeat before that
	cutOff   bool              // it alone lost the database, and ended what it had (checkCutOff)
	leaving  bool              // it stops: its users get another home
	tidied   map[string]string // nodes that are gone, by name: the start whose work was closed

	homes clusterHomes
	peers clusterPeers

	retired sync.Once
	quiet   chan struct{} // no heartbeat any more
	stop    chan struct{}
	ended   sync.WaitGroup
}

// cluster is nil when WRM runs as one server.
var cluster *clusterState

func clusterOn() bool { return cluster != nil }

// isLeader tells whether this server does the work that belongs to no user.
func isLeader() bool {
	c := cluster
	return c == nil || c.leads()
}

func clusterNodeName() string {
	if cluster == nil {
		return ""
	}
	return cluster.name
}

// ── configuration ──

const (
	clusterNodeEnv    = "WRM_NODE"
	clusterListenEnv  = "WRM_NODE_LISTEN"
	clusterAddressEnv = "WRM_NODE_ADDRESS"
)

var clusterNameOK = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// clusterFromEnv reads the configuration of this node; nil without WRM_NODE.
func clusterFromEnv() (*clusterState, error) {
	name := strings.TrimSpace(os.Getenv(clusterNodeEnv))
	if name == "" {
		if os.Getenv(clusterListenEnv)+os.Getenv(clusterAddressEnv) != "" {
			return nil, fmt.Errorf("%s and %s need %s, the name of this node", clusterListenEnv, clusterAddressEnv, clusterNodeEnv)
		}
		return nil, nil
	}
	if !clusterNameOK.MatchString(name) {
		return nil, fmt.Errorf("%s=%q: use up to 32 small letters, digits and hyphens, e.g. node-1", clusterNodeEnv, name)
	}
	if databaseURL() == "" {
		return nil, fmt.Errorf("%s is set, but several nodes need a PostgreSQL database (DB_URL)", clusterNodeEnv)
	}
	if !keystoreEnabled() && os.Getenv("ENCRYPTION_KEY") == "" && os.Getenv("ENCRYPTION_KEY_FILE") == "" {
		return nil, fmt.Errorf("%s is set, but this node would use a key file of its own next to its data. All nodes need the same key: use a key store (WRM_KEYSTORE), or give every node the same ENCRYPTION_KEY_FILE", clusterNodeEnv)
	}
	listen := strings.TrimSpace(os.Getenv(clusterListenEnv))
	host, port, err := net.SplitHostPort(listen)
	if n, e := strconv.Atoi(port); err != nil || e != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("%s=%q: name the address on which the other nodes reach this one, e.g. 10.0.0.11:8444", clusterListenEnv, listen)
	}
	address := strings.TrimSpace(os.Getenv(clusterAddressEnv))
	if address == "" {
		if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
			return nil, fmt.Errorf("%s=%q listens on every address; name the one the other nodes use in %s", clusterListenEnv, listen, clusterAddressEnv)
		}
		address = listen
	}
	if h, p, err := net.SplitHostPort(address); err != nil || h == "" || p == "" {
		return nil, fmt.Errorf("%s=%q is not an address such as 10.0.0.11:8444", clusterAddressEnv, address)
	}
	return newClusterState(databaseURL(), name, listen, address)
}

func newClusterState(raw, name, listen, address string) (*clusterState, error) {
	cert, err := clusterCertificate(name)
	if err != nil {
		return nil, err
	}
	c := &clusterState{name: name, listen: listen, address: address, raw: raw, boot: randomToken(12), cert: cert,
		certText: base64.StdEncoding.EncodeToString(cert.Certificate[0]), nodes: map[string]clusterNode{}, tidied: map[string]string{}, quiet: make(chan struct{}), stop: make(chan struct{})}
	c.homes.init(name)
	c.peers.init(c)
	return c, nil
}

// clusterHostName is the name of a node in its certificate.
func clusterHostName(node string) string { return node + ".node.wrm" }

// clusterCertificate makes the certificate of this start. Its key stays in memory; the other nodes
// read the certificate from the database.
func clusterCertificate(name string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "wrm node " + name}, DNSNames: []string{clusterHostName(name)},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

// ── schema ──

func initClusterSchema() {
	ensureTable("cluster_nodes", `CREATE TABLE IF NOT EXISTS cluster_nodes (
		name TEXT PRIMARY KEY,
		address TEXT NOT NULL DEFAULT '',
		cert TEXT NOT NULL DEFAULT '',
		boot TEXT NOT NULL DEFAULT '',
		version TEXT NOT NULL DEFAULT '',
		started_at INTEGER NOT NULL DEFAULT 0,
		beat_at INTEGER NOT NULL DEFAULT 0,
		leader INTEGER NOT NULL DEFAULT 0,
		stopped INTEGER NOT NULL DEFAULT 0,
		info TEXT NOT NULL DEFAULT '',
		mac TEXT NOT NULL DEFAULT ''
	)`, "name", "address", "cert", "boot", "version", "started_at", "beat_at", "leader", "stopped", "info", "mac")
	ensureTable("cluster_homes", `CREATE TABLE IF NOT EXISTS cluster_homes (
		user_id INTEGER PRIMARY KEY,
		node TEXT NOT NULL DEFAULT '',
		since TEXT NOT NULL DEFAULT ''
	)`, "user_id", "node", "since")
	initClusterFilesSchema()
}

// ── the connection of this node ──
//
// The heartbeat, the locks and the list of nodes have a connection of their own. They do not wait
// for the writes of the server, and they end with this process.

func clusterQuery(ctx context.Context, conn *pgconn.PgConn, q string, args ...string) ([][]string, error) {
	params := make([][]byte, len(args))
	for i, a := range args {
		params[i] = []byte(a)
	}
	res := conn.ExecParams(ctx, q, params, nil, nil, nil).Read()
	if res.Err != nil {
		return nil, pgError(res.Err)
	}
	out := make([][]string, len(res.Rows))
	for i, row := range res.Rows {
		out[i] = make([]string, len(row))
		for k, v := range row {
			out[i][k] = string(v)
		}
	}
	return out, nil
}

// connect opens the connection of this node and takes the shared lock. It returns errClusterTaken
// when a server that is no node has the database.
func (c *clusterState) connect(ctx context.Context) (*pgInstance, error) {
	cfg, err := pgConfig(c.raw)
	if err != nil {
		return nil, err
	}
	cc := cfg.ConnConfig.Config
	cc.RuntimeParams["application_name"] = clusterApp + c.name
	conn, err := pgconn.ConnectConfig(ctx, &cc)
	if err != nil {
		return nil, pgError(err)
	}
	inst := &pgInstance{conn: conn}
	err = pgError(pgPrepareSession(ctx, conn, cc.RuntimeParams, false))
	got := ""
	if err == nil {
		got, err = pgOne(ctx, conn, clusterShareLock)
	}
	if err == nil && got != "t" {
		err = errClusterTaken
	}
	if err != nil {
		inst.close()
		return nil, err
	}
	return inst, nil
}

var errClusterTaken = errors.New("a WRM server without " + clusterNodeEnv + " uses this database; stop it first")

const clusterApp = "wrm node " // application_name of the connections of the nodes

const clusterNodeColumns = `name, address, cert, boot, version, started_at, ` + clusterNow + ` - beat_at, leader, stopped, info, mac,
	EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datname = current_database() AND a.application_name = '` + clusterApp + `' || name AND a.pid <> pg_backend_pid())`

func clusterReadNodes(ctx context.Context, conn *pgconn.PgConn) ([]clusterNode, error) {
	rows, err := clusterQuery(ctx, conn, `SELECT `+clusterNodeColumns+` FROM cluster_nodes ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make([]clusterNode, 0, len(rows))
	for _, r := range rows {
		started, _ := strconv.ParseInt(r[5], 10, 64)
		age, err := strconv.ParseInt(r[6], 10, 64)
		if err != nil {
			age = 1 << 40
		}
		out = append(out, clusterNode{Name: r[0], Address: r[1], Cert: r[2], Boot: r[3], Version: r[4], Started: started, Age: age,
			Leader: r[7] == "1", Stopped: r[8] == "1", Info: r[9], mac: r[10], session: r[11] == "t"})
	}
	return out, nil
}

// clusterMayJoin says why this node cannot start next to the ones that run.
func (c *clusterState) mayJoin(nodes []clusterNode) error {
	for _, n := range nodes {
		switch {
		case !n.alive() || n.Boot == c.boot:
		case n.Name == c.name && n.session: // without one it is the process before this one, which has ended
			return fmt.Errorf("another server runs as node %q (%s). Every node needs a name of its own", n.Name, n.Address)
		case n.Name != c.name && !clusterVersionFits(AppVersion, n.Version):
			return fmt.Errorf("node %q runs WRM %s, this is %s. Nodes with different versions could change the database under each other: stop all nodes, then start the new version", n.Name, n.Version, AppVersion)
		}
	}
	return nil
}

// clusterVersionFits: a patch version never changes the database.
func clusterVersionFits(a, b string) bool {
	minor := func(v string) string {
		if p := strings.SplitN(v, ".", 3); len(p) == 3 {
			return p[0] + "." + p[1]
		}
		return v
	}
	return minor(a) == minor(b)
}

// prepare takes the shared lock and waits until this node may touch the database. Only one node at
// a time creates tables and reads the first settings; finish ends that phase.
func (c *clusterState) prepare(wait time.Duration) error {
	told := ""
	for end := time.Now().Add(wait); ; time.Sleep(time.Second) {
		err := c.tryPrepare()
		if err == nil {
			return nil
		}
		var busy clusterBusy
		if time.Now().After(end) || !errors.As(err, &busy) && !errors.Is(err, errClusterTaken) && !pgNotReady(err) {
			return err
		}
		if told != err.Error() {
			told = err.Error()
			logLine("Node %s waits up to %s: %v", c.name, wait, err)
		}
	}
}

// clusterBusy is a reason that can pass: the old process of this node is still stopping, or
// another node is starting.
type clusterBusy struct{ error }

func (c *clusterState) tryPrepare() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	inst, err := c.connect(ctx)
	if err != nil {
		return err
	}
	fail := func(err error) error { inst.close(); return err }
	if got, err := pgOne(ctx, inst.conn, clusterStartLock); err != nil {
		return fail(err)
	} else if got != "t" {
		return fail(clusterBusy{errors.New("another node is starting")})
	}
	there, err := pgOne(ctx, inst.conn, `SELECT to_regclass('cluster_nodes') IS NOT NULL`)
	if err != nil {
		return fail(err)
	}
	if there == "t" {
		nodes, err := clusterReadNodes(ctx, inst.conn)
		if err != nil {
			return fail(err)
		}
		if err := c.mayJoin(nodes); err != nil {
			return fail(clusterBusy{err})
		}
	}
	c.inst = inst
	return nil
}

// join writes the row of this node. The data key is loaded and checked by then.
func (c *clusterState) join() error {
	if len(encryptionKey) == 0 {
		return errors.New("a node needs the encryption key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c.connMu.Lock()
	defer c.connMu.Unlock()
	if err := c.sameKey(ctx); err != nil {
		return err
	}
	if err := c.register(ctx); err != nil {
		return err
	}
	_, err := pgOne(ctx, c.inst.conn, clusterStartFree)
	return err
}

// sameKey refuses a node whose key is not the one of the nodes that run. They would not trust each
// other's entries, and each would take the users of the other.
func (c *clusterState) sameKey(ctx context.Context) error {
	nodes, err := clusterReadNodes(ctx, c.inst.conn)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.Name != c.name && n.alive() && !n.trusted() {
			return fmt.Errorf("node %q runs with another encryption key. Give all nodes the same key (key store, ENCRYPTION_KEY_FILE or ENCRYPTION_KEY)", n.Name)
		}
	}
	return nil
}

// register writes the row anew; the caller holds connMu.
func (c *clusterState) register(ctx context.Context) error {
	me := clusterNode{Name: c.name, Address: c.address, Cert: c.certText, Boot: c.boot, Version: AppVersion, Info: c.info()}
	_, err := clusterQuery(ctx, c.inst.conn, `INSERT INTO cluster_nodes (name, address, cert, boot, version, started_at, beat_at, leader, stopped, info, mac)
		VALUES ($1,$2,$3,$4,$5,`+clusterNow+`,`+clusterNow+`,0,0,$6,$7)
		ON CONFLICT (name) DO UPDATE SET address=excluded.address, cert=excluded.cert, boot=excluded.boot, version=excluded.version,
			started_at=excluded.started_at, beat_at=excluded.beat_at, leader=0, stopped=0, info=excluded.info, mac=excluded.mac`,
		me.Name, me.Address, me.Cert, me.Boot, me.Version, me.Info, me.sign(encryptionKey))
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.joined, c.lastBeat = true, time.Now()
	c.mu.Unlock()
	return c.refreshNodes(ctx)
}

// info is shown under Admin → Nodes.
func (c *clusterState) info() string {
	host, _ := os.Hostname()
	return string(jsonMarshal(map[string]interface{}{"host": host, "os": runtime.GOOS + "/" + runtime.GOARCH,
		"config": clusterConfigPrint(), "env": clusterConfigEnv(), "key": encryptionKeySource, "lockdown": lockdownFromEnv()}))
}

// refreshNodes reads the list; the caller holds connMu.
func (c *clusterState) refreshNodes(ctx context.Context) error {
	c.mu.Lock()
	if now := time.Now(); now.After(c.nodesAt) {
		c.nodesAt = now
	}
	c.mu.Unlock()
	list, err := clusterReadNodes(ctx, c.inst.conn)
	if err != nil {
		return err
	}
	nodes, foreign := map[string]clusterNode{}, map[string]clusterNode{}
	for _, n := range list {
		if n.trusted() {
			nodes[n.Name] = n
		} else {
			foreign[n.Name] = n
		}
	}
	c.mu.Lock()
	if time.Since(c.back) < clusterPatience {
		// Maybe the database was away for all nodes. What they have open goes on, and they have to
		// connect again too, so their heartbeats count as if the outage had not been.
		for name, n := range nodes {
			n.Age, n.session = max(0, n.Age-int64(c.away/time.Second)), true
			nodes[name] = n
		}
	}
	known, before := c.foreign, c.nodes
	c.nodes, c.foreign = nodes, foreign
	c.mu.Unlock()
	c.peers.followNodes(nodes)
	for name, n := range nodes {
		if was := before[name]; n.Stopped && was.Leader && !was.Stopped && name != c.name {
			c.peers.askBeat() // the leader has stopped: somebody takes over now
		}
	}
	for name, n := range foreign {
		if !n.Stopped && known[name].mac != n.mac {
			logLine("The entry of node %q in the database is not signed with the key of this installation; it is ignored", name)
		}
	}
	return nil
}

// lookAgain makes sure that the list of nodes is not older than this call: a node that has just
// started is not in it yet. The database is asked at most once a second, whoever waits.
func (c *clusterState) lookAgain() {
	asked := time.Now()
	c.connMu.Lock()
	defer c.connMu.Unlock()
	c.mu.RLock()
	last := c.nodesAt
	c.mu.RUnlock()
	if last.After(asked) {
		return
	}
	time.Sleep(time.Second - time.Since(last))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.refreshNodes(ctx); err != nil {
		logLine("node %s: read the list of nodes: %v", c.name, err)
	}
}

// ── heartbeat and leader ──

// clusterLost runs when another server has the name of this node, or when a server without
// WRM_NODE took the database.
var clusterLost = func(why string) { log.Fatalf("This node stops: %s", why) }

func (c *clusterState) heartbeatLoop() {
	defer c.ended.Done()
	t := time.NewTicker(clusterBeat)
	defer t.Stop()
	for {
		c.beat()
		select {
		case <-c.quiet:
			return
		case <-t.C:
		case <-c.peers.beatNow:
		}
	}
}

// beat writes the heartbeat, asks for the leader's lock, reads the list of nodes, and finds out
// which users have another home now.
func (c *clusterState) beat() {
	was, again := c.leads(), false
	c.connMu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), clusterBeat*4/5)
	err := c.beatOn(ctx)
	if err != nil {
		// The lock belongs to the connection: without an answer this node is no leader. The
		// database lets go of the lock when it notices the end of the connection.
		c.setLeader(false)
		c.inst.close()
		if inst, e := c.connect(ctx); e == nil {
			c.inst = inst
			c.mu.Lock()
			c.back, c.away = time.Now(), time.Since(c.lastBeat)
			c.mu.Unlock()
			if err = c.stillFits(ctx); err == nil {
				err, again = c.beatOn(ctx), true
			}
		} else if errors.Is(e, errClusterTaken) {
			err = e
		}
	}
	cancel()
	c.connMu.Unlock()
	switch {
	case errors.Is(err, errClusterTaken), errors.Is(err, errNodeReplaced), errors.As(err, &clusterUnfit{}):
		clusterLost(err.Error())
		return
	case err != nil:
		logLine("node %s: heartbeat: %v", c.name, err)
		c.checkCutOff()
	default:
		c.checkHomes()
		if again { // the others may still take this node for gone
			c.tell(msgNodes, 0, nil)
		}
	}
	now := c.leads()
	if now {
		c.tidy()
	}
	if now == was {
		return
	}
	if now {
		log.Printf("Node %s is the leader now: it does the work that belongs to no user", c.name)
		auditLogAs(nil, 0, "system", "cluster.leader", c.name, nil)
	} else {
		log.Printf("Node %s is not the leader any more", c.name)
	}
	c.tell(msgNodes, 0, nil)
}

// clusterUnfit: this node must not go on with the database.
type clusterUnfit struct{ error }

// stillFits checks after a lost connection what the start of a node checks: meanwhile the others
// may have been started with a new encryption key or another version. The caller holds connMu.
func (c *clusterState) stillFits(ctx context.Context) error {
	check, err := pgOne(ctx, c.inst.conn, `SELECT value FROM app_settings WHERE key='_`+keyCheckSetting+`'`)
	if err != nil {
		return err
	}
	if check != "" && check != keyCheckValue(encryptionKey) {
		return clusterUnfit{errors.New("the encryption key of the installation was changed while this node had no connection to the database. Give it the new key and start it again")}
	}
	nodes, err := clusterReadNodes(ctx, c.inst.conn)
	if err != nil {
		return err
	}
	if err := c.mayJoin(nodes); err != nil {
		return clusterUnfit{err}
	}
	return nil
}

// leads is false as soon as the last heartbeat is too old: a node that was frozen for a while may
// have lost the lock without knowing it.
func (c *clusterState) leads() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.leader && (c.lastBeat.IsZero() || time.Since(c.lastBeat) < clusterDeadAfter)
}

func (c *clusterState) setLeader(on bool) {
	c.mu.Lock()
	c.leader = on
	c.mu.Unlock()
}

var errNodeReplaced = errors.New("another server has started with the name of this node")

// clusterLetGo ends the connection of a node that sends nothing for clusterDeadAfter. A server that
// is down loses it anyway; a process that hangs, or that somebody paused, would keep the lock of the
// leader for as long as it hangs.
var clusterLetGo = fmt.Sprintf(`set_config('idle_session_timeout', '%ds', false)`, clusterDeadAfter/time.Second)

// beatOn does one round on the present connection; the caller holds connMu.
func (c *clusterState) beatOn(ctx context.Context) error {
	conn, leader := c.inst.conn, c.leads()
	if !leader {
		got, err := pgOne(ctx, conn, clusterLeaderLock)
		if err != nil {
			return err
		}
		leader = got == "t"
	}
	rows, err := clusterQuery(ctx, conn, `UPDATE cluster_nodes SET beat_at=`+clusterNow+`, leader=$3, stopped=0 WHERE name=$1 AND boot=$2 RETURNING `+clusterLetGo,
		c.name, c.boot, strconv.Itoa(boolToInt(leader)))
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		there, err := clusterQuery(ctx, conn, `SELECT 1 FROM cluster_nodes WHERE name=$1`, c.name)
		if err != nil {
			return err
		}
		if len(there) > 0 {
			return errNodeReplaced
		}
		if err := c.register(ctx); err != nil { // an administrator removed the row
			return err
		}
	}
	if err := c.refreshNodes(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	c.leader, c.lastBeat, c.cutOff = leader, time.Now(), false
	c.mu.Unlock()
	return nil
}

// retire comes first when this node stops: the others take over its users and its work at once,
// and requests that still arrive here go to them (home).
func (c *clusterState) retire() {
	c.retired.Do(func() {
		c.mu.Lock()
		c.leaving, c.leader = true, false
		c.mu.Unlock()
		close(c.quiet)
		done := make(chan struct{})
		go func() { c.ended.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c.connMu.Lock()
		_, err := clusterQuery(ctx, c.inst.conn, `UPDATE cluster_nodes SET stopped=1, leader=0, beat_at=`+clusterNow+` WHERE name=$1 AND boot=$2`, c.name, c.boot)
		if err == nil {
			_, err = pgOne(ctx, c.inst.conn, clusterLeaderFree)
		}
		c.connMu.Unlock()
		c.setLeader(false) // a last heartbeat may have come in between
		if err != nil {
			logLine("node %s: stop: %v", c.name, err)
		}
		c.callOthers(callMessages, []nodeMessage{{Kind: msgNodes}}, 2*time.Second)
	})
}

// leave ends the connection of this node, after everything else has stopped.
func (c *clusterState) leave() {
	c.retire()
	close(c.stop)
	c.connMu.Lock()
	defer c.connMu.Unlock()
	c.inst.close()
}

// ── the other nodes ──

func (c *clusterState) node(name string) (clusterNode, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n, ok := c.nodes[name]
	return n, ok
}

// others returns the running nodes besides this one.
func (c *clusterState) others() []clusterNode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []clusterNode
	for _, n := range c.nodes {
		if n.Name != c.name && n.alive() {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Name < out[k].Name })
	return out
}

// leaderName is the node that serves requests without a user; "" when none is known.
func (c *clusterState) leaderName() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.leader {
		return c.name
	}
	for _, n := range c.nodes {
		if n.Leader && n.alive() && n.Name != c.name {
			return n.Name
		}
	}
	return ""
}

// clusterConfigEnv has a fingerprint of every variable that must be equal on all nodes and is set
// here. The others see which one differs, and nobody sees its value.
func clusterConfigEnv() map[string]string {
	out := map[string]string{}
	add := func(name, v string) {
		if v != "" {
			out[name] = clusterMAC(encryptionKey, "env", name, v)[:16]
		}
	}
	for _, name := range clusterSameEnv {
		add(name, os.Getenv(name))
	}
	for _, s := range settingSpecs {
		if v, name := settingEnv(s.Key); !clusterOwnSettings[s.Key] {
			add(name, v)
		}
	}
	return out
}

// clusterOwnSettings name an address of the node itself, so each node may set its own.
var clusterOwnSettings = map[string]bool{"turn_bind": true, "turn_public_ip": true, "turn_host": true, "guacd_address": true, "desktop_tunnel_bind": true,
	"turn_port": true, "turn_relay_ports": true, "share_listen_addr": true, "serial_ports": true, "ai_opencode_path": true, "medium_ca_file": true}

// clusterConfigPrint is one fingerprint of all of them.
func clusterConfigPrint() string {
	return clusterMAC(encryptionKey, "config", string(jsonMarshal(clusterConfigEnv())))[:16]
}

// clusterSameEnv are variables outside the settings that decide about access.
var clusterSameEnv = []string{"WRM_TRUSTED_PROXIES", "WRM_TRUST_PROXY", "WRM_ALLOW_ANY_ORIGIN", "WRM_ALLOWED_ORIGINS", "WRM_LOCKDOWN", "WRM_FILE_STORAGE"}
