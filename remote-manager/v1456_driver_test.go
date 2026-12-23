package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
)

// The findings of the review of the PostgreSQL driver and of the start on PostgreSQL.

// ─── without a server ────────────────────────────────

func TestV1456DriverNamelessSubquery(t *testing.T) {
	for in, want := range map[string]string{
		`SELECT COUNT(*) FROM (SELECT 1 FROM t WHERE a=?)`:                         `SELECT COUNT (*) FROM (SELECT 1 FROM t WHERE a = $1) AS wrm_sub1`,
		`SELECT a FROM (SELECT a FROM t) WHERE a=1`:                                `SELECT a FROM (SELECT a FROM t) AS wrm_sub1 WHERE a = 1`,
		`SELECT 1 FROM t JOIN (SELECT a FROM (SELECT b AS a FROM u)) ON 1=1`:       `SELECT 1 FROM t JOIN (SELECT a FROM (SELECT b AS a FROM u) AS wrm_sub2) AS wrm_sub1 ON 1 = 1`,
		`SELECT a FROM (SELECT a FROM t) AS q`:                                     `SELECT a FROM (SELECT a FROM t) AS q`,
		`SELECT a FROM (SELECT a FROM t) q ORDER BY a`:                             `SELECT a FROM (SELECT a FROM t) q ORDER BY a`,
		`DELETE FROM t WHERE id IN (SELECT id FROM (SELECT id FROM t LIMIT 1) x)`:  `DELETE FROM t WHERE id IN (SELECT id FROM (SELECT id FROM t LIMIT 1) x)`,
		`SELECT a FROM t WHERE a IN (SELECT a FROM u) UNION SELECT a FROM (t) , u`: `SELECT a FROM t WHERE a IN (SELECT a FROM u) UNION SELECT a FROM (t), u`,
	} {
		got, err := translateSQL(in)
		if err != nil || len(got) != 1 || got[0].sql != want {
			t.Errorf("%s\n got %v %v\nwant %s", in, got, err, want)
		}
	}
	for q, bad := range map[string]bool{`SELECT 1 FROM (SELECT 2)`: true, `SELECT 1 FROM (SELECT 2) WHERE 1=1`: true, `SELECT 1 FROM (SELECT 2) x`: false} {
		if got := v1456NamelessSubquery(q); (got != "") != bad {
			t.Errorf("%s: %q", q, got)
		}
	}
}

func TestV1456DriverErrorsOfTheConnection(t *testing.T) {
	for _, err := range []error{
		pgconn.ErrConnClosed, io.EOF, fmt.Errorf("receive message failed: %w", io.ErrUnexpectedEOF),
		&net.OpError{Op: "read", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 5432}, Err: syscall.ECONNRESET},
		&pgconn.PgError{Code: "57P01", Message: "terminating connection"}, &pgconn.PgError{Code: "57P03", Message: "starting"}, &pgconn.PgError{Code: "08006", Message: "x"},
	} {
		for _, status := range []int{400, 500} {
			msg, code := publicDBError(pgError(err).Error(), status)
			if code != 503 || msg != databaseDownMessage {
				t.Errorf("%v (handler says %d): %d %s", err, status, code, msg)
			}
		}
		if !errors.Is(pgError(err), err) {
			t.Errorf("%v: the cause is lost", err)
		}
	}
	for _, err := range []error{context.Canceled, &pgconn.PgError{Code: "42601", Message: "syntax"}} {
		if strings.HasPrefix(pgError(err).Error(), pgConnectionFailed) {
			t.Errorf("%v is not an error of the connection", err)
		}
	}
	if msg, code := publicDBError("syntax error in t (SQLSTATE 42601)", 400); code != 400 || strings.Contains(msg, "SQLSTATE") {
		t.Errorf("%d %s", code, msg)
	}
	if msg, code := publicDBError("Bad JSON", 400); code != 400 || msg != "Bad JSON" {
		t.Errorf("%d %s", code, msg)
	}
}

func TestV1456DriverAddress(t *testing.T) {
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.HasPrefix(k, "PG") {
			t.Setenv(k, "") // t.Setenv restores it
			os.Unsetenv(k)
		}
	}
	t.Setenv("WRM_DB_INSECURE", "")
	t.Setenv("DB_PASSWORD_FILE", "")
	const base = "postgres://wrm:v1456-pw@db.example.com:5432/wrm"
	for _, u := range []string{base, "postgres://wrm@a.example.com,b.example.com/wrm"} {
		if c, err := pgConfig(u); err != nil || c.ConnConfig.ValidateConnect == nil {
			t.Errorf("%s: a replica would be accepted (%v)", u, err)
		}
	}
	if c, err := pgConfig(base + "?target_session_attrs=any"); err != nil || c.ConnConfig.ValidateConnect != nil {
		t.Errorf("chosen by the operator: %v", err)
	}
	if _, err := pgConfig(base + "?host=@evil&sslmode=disable"); err == nil {
		t.Error("host=@evil is dialled over TCP and was accepted without TLS")
	}
	c, err := pgConfig(base + "?options=-c%20statement_timeout%3D7s&application_name=a+b")
	if err != nil || c.ConnConfig.RuntimeParams["options"] != "-c statement_timeout=7s" || c.ConnConfig.RuntimeParams["application_name"] != "a+b" {
		t.Errorf("%v %+v", err, c)
	}
	for _, p := range []string{"lock_timeout", "idle_in_transaction_session_timeout", "tcp_user_timeout"} {
		if v := c.ConnConfig.RuntimeParams[p]; v != "" {
			t.Errorf("%s is a startup parameter, which PgBouncer refuses", p)
		}
	}
	for _, bad := range []string{"postgres://wrm:v1456-pw@db.example.com:99999/wrm", "postgres://wrm:v1456-pw@/wrm?host=a,b,c&port=1,2", base + "?sslmode=nonsense", base + "?target_session_attrs=none"} {
		if _, err := pgConfig(bad); err == nil || strings.Contains(err.Error(), "%!") || strings.Contains(err.Error(), "v1456-pw") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	file := filepath.Join(t.TempDir(), "pw")
	os.WriteFile(file, []byte("first\n"), 0o600)
	t.Setenv("DB_PASSWORD_FILE", file)
	if c, err = pgConfig("postgres://wrm@db.example.com/wrm"); err != nil {
		t.Fatal(err)
	}
	password := func() string {
		cc := &pgx.ConnConfig{Config: pgconn.Config{Password: c.ConnConfig.Password}}
		if err := c.BeforeConnect(context.Background(), cc); err != nil {
			t.Fatal(err)
		}
		return cc.Password
	}
	os.WriteFile(file, []byte("second\n"), 0o600)
	if p := password(); p != "second" {
		t.Errorf("a changed password needs a restart: %s", p)
	}
	os.Remove(file)
	if p := password(); p != "first" {
		t.Errorf("without the file: %s", p)
	}
	t.Setenv("DB_PASSWORD_FILE", "")

	t.Setenv("WRM_DB_INSECURE", "1")
	old := databaseURL
	defer func() { databaseURL = old }()
	for u, want := range map[string]string{
		"postgres://wrm@/wrm?host=/tmp,b.example.com&sslmode=disable": "plain",
		"postgres://wrm@/wrm?host=/tmp&sslmode=disable":               "socket",
		base + "?sslmode=require":                                     "unchecked", base + "?sslmode=disable": "plain", base: "verified",
	} {
		databaseURL = func() string { return u }
		if got := pgTransport(); got != want {
			t.Errorf("%s is reported as %s", u, got)
		}
	}
}

func TestV1456DriverNULNextToMark(t *testing.T) {
	entry := func(text func(string) string, user, target string) string {
		return auditHashWith([]byte("k"), "p", "t", 0, text(user), "", "auth.login_failed", text(target), "{}", 0, 0)
	}
	same := func(s string) string { return s }
	stored := entry(same, "a\x00b␀c\x00", "␀\x00")
	moved := func(user, target string) string {
		return withoutNUL(stored, func(text func(string) string) string { return entry(text, user, target) })
	}
	if moved("a␀b␀c␀", "␀␀") != stored {
		t.Error("an entry with a NUL and a real ␀ does not match its hash")
	}
	if moved("a␀b␀d␀", "␀␀") == stored || moved("a␀b␀c", "␀␀␀") == stored {
		t.Error("a changed entry matches")
	}
	many := strings.Repeat("␀", 5000) // must not take for ever
	if withoutNUL(stored, func(text func(string) string) string { return entry(text, many, "") }) == stored {
		t.Error("matches")
	}
	all := entry(same, strings.Repeat("\x00", 100), "")
	if withoutNUL(all, func(text func(string) string) string { return entry(text, strings.Repeat("␀", 100), "") }) != all {
		t.Error("an entry of many NULs does not match")
	}
}

func TestV1456DriverBuildKnowsNoDatabase(t *testing.T) {
	for _, k := range []string{"PGPASSWORD", "PGHOST", "PGSERVICEFILE", "PGSSLKEY", "PGUSER", "DB_URL", "DB_PASSWORD_FILE"} {
		t.Setenv(k, "v1456-secret")
	}
	for _, kv := range mdBuildEnv() {
		if strings.Contains(kv, "v1456-secret") {
			t.Errorf("a build sees %s", kv)
		}
	}
}

// ─── on both databases ───────────────────────────────

// An INSERT that names the id itself moves the generated ones on, as SQLite does.
func TestV1456DriverExplicitID(t *testing.T) {
	if _, err := db.Exec(`CREATE TABLE v1456_ids (id INTEGER PRIMARY KEY AUTOINCREMENT, s TEXT)`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE v1456_ids`)
	next := func(x interface {
		Exec(string, ...any) (sql.Result, error)
	}, want int64) {
		t.Helper()
		res, err := x.Exec(`INSERT INTO v1456_ids (s) VALUES ('x')`)
		if err != nil {
			t.Fatal(err)
		}
		if id, _ := res.LastInsertId(); id != want {
			t.Errorf("the next id is %d, want %d", id, want)
		}
	}
	next(db, 1)
	if _, err := db.Exec(`INSERT INTO v1456_ids (id, s) VALUES (?, 'x'), (?, 'x')`, 7, 5); err != nil {
		t.Fatal(err)
	}
	next(db, 8)
	if _, err := db.Exec(`INSERT INTO v1456_ids (id, s) VALUES (3, 'x')`); err != nil { // never back
		t.Fatal(err)
	}
	next(db, 9)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO v1456_ids (id, s) SELECT id + 100, s FROM v1456_ids WHERE id = 9`); err != nil {
		t.Fatal(err)
	}
	next(tx, 110)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// A command such as wrm -lockdown opens the database of a running server, whose work goes on.
func TestV1456DriverCommandsEndNothing(t *testing.T) {
	replaceDB(t)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "commands.db"))
	initDB()
	for _, q := range []string{
		`INSERT INTO ai_sessions (uid, user_id, username, status, started_at) VALUES ('v1456', 1, 'ana', 'active', '2026-01-01T00:00:00Z')`,
		`INSERT INTO ai_ollama_runs (user_id, action, status) VALUES (1, 'pull', 'running')`,
		`INSERT INTO medium_activity (at, user_id, op, status) VALUES ('2026-01-01T00:00:00Z', 1, 'deploy', 'running')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		var a, b, c string
		if err := db.QueryRow(`SELECT (SELECT status FROM ai_sessions), (SELECT status FROM ai_ollama_runs), (SELECT status FROM medium_activity)`).Scan(&a, &b, &c); err != nil {
			t.Fatal(err)
		}
		return a + " " + b + " " + c
	}
	db.Close()
	initDB()
	if s := state(); s != "active running running" {
		t.Errorf("a command changed the work of the server: %s", s)
	}
	db.Close()
	release, _, err := openServerDB(0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	endInterruptedWork()
	if s := state(); s != "ended failed interrupted" {
		t.Errorf("after a start of the server: %s", s)
	}
}

// Connections of an account that is gone come first on both databases. PostgreSQL alone puts a
// missing name last. (Identities cannot be without an account there.)
func TestV1456DriverMissingNamesFirst(t *testing.T) {
	srv := newTestServer(t)
	c := newTestUser(t, srv, "v1456names", false)
	var cred int
	if err := db.QueryRow(`INSERT INTO credentials (owner_id, name, username, shared_all) VALUES (?, 'v1456', 'root', 1) RETURNING id`, c.userID).Scan(&cred); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM connections WHERE auth_method='CREDENTIAL' AND credential_id=?`, cred)
		db.Exec(`DELETE FROM credentials WHERE id=?`, cred)
	})
	for name, user := range map[string]int{"a-present": c.userID, "b-gone": 145699999} {
		if _, err := db.Exec(`INSERT INTO connections (name, host, user_id, auth_method, credential_id) VALUES (?, 'web.example.com', ?, 'CREDENTIAL', ?)`, name, user, cred); err != nil {
			t.Fatal(err)
		}
	}
	var list []struct{ Name string }
	if code := c.jsonDo("GET", fmt.Sprintf("/api/credentials/%d/usage", cred), nil, &list); code != 200 || len(list) != 2 || list[0].Name != "b-gone" {
		t.Errorf("%d %v", code, list)
	}
}

// An outage is not an empty list of connections, and not an empty directory for SCIM.
func TestV1456DriverListsDuringAnOutage(t *testing.T) {
	d := newV1454DB(t)
	if _, err := db.Exec(`INSERT INTO connections (name, host, user_id) VALUES ('web', 'web.example.com', 1)`); err != nil {
		t.Fatal(err)
	}
	if conns, err := readUserConnections(1); err != nil || len(conns) != 1 {
		t.Fatalf("%v %v", conns, err)
	}
	r := v1456SCIMList(t, "/Users")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"totalResults":0`) {
		t.Errorf("SCIM: %d %s", r.Code, r.Body)
	}
	d.failOn(func(q string) bool {
		return strings.Contains(q, "FROM connections") || strings.Contains(q, "FROM scim_")
	})
	if _, err := readUserConnections(1); err == nil {
		t.Error("no error")
	}
	for _, what := range []string{"/Users", "/Groups"} {
		if r := v1456SCIMList(t, what); r.Code != 503 {
			t.Errorf("SCIM %s during an outage: %d %s", what, r.Code, r.Body)
		}
	}
}

// ─── with a server ───────────────────────────────────

func v1456DriverOf(t *testing.T, d *sql.DB) (p *pgDB) {
	t.Helper()
	c, err := d.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Raw(func(x any) error { p = x.(*pgSession).d; return nil })
	return p
}

// within fails the test when f does not come back, which is how these defects show.
func v1456Within(t *testing.T, limit time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s: still waiting after %s", what, limit)
	}
}

// Large results that ask for something else at each row: more of them than connections.
func TestV1456DriverLargeResultsLeaveConnections(t *testing.T) {
	v1456DB(t)
	d := v1456Open(t, databaseURL()+"&pool_max_conns=4")
	v1456Within(t, 60*time.Second, "nested queries", func() {
		var wg, open sync.WaitGroup
		for range 8 {
			wg.Add(1)
			open.Add(1)
			go func() {
				defer wg.Done()
				rows, err := d.Query(`SELECT i, repeat('x', 1000) FROM generate_series(1, 10000) i`)
				open.Done()
				if err != nil {
					t.Error(err)
					return
				}
				defer rows.Close()
				open.Wait()
				n := 0
				for rows.Next() {
					var one int
					if n++; n%2500 == 0 {
						if err := d.QueryRow(`SELECT 1`).Scan(&one); err != nil {
							t.Error(err)
						}
					}
				}
				if n != 10000 || rows.Err() != nil {
					t.Errorf("%d rows, %v", n, rows.Err())
				}
			}()
		}
		wg.Wait()
	})
	if n := len(v1456DriverOf(t, d).streams); n != 0 {
		t.Errorf("%d results still count as open", n)
	}
}

func TestV1456DriverNoFreeConnection(t *testing.T) {
	v1456DB(t)
	d := v1456Open(t, databaseURL()+"&pool_max_conns=4")
	v1456DriverOf(t, d).wait = 300 * time.Millisecond
	for range 4 {
		tx, err := d.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
	}
	v1456Within(t, 30*time.Second, "a query without a free connection", func() {
		err := d.QueryRow(`SELECT 1`).Scan(new(int))
		if err == nil || !strings.Contains(err.Error(), "no free connection") {
			t.Errorf("%v", err)
		} else if _, code := publicDBError(err.Error(), 500); code != 503 {
			t.Errorf("status %d", code)
		}
	})
}

// A backup or pg_dump reads the tables while WRM starts or a command runs.
func TestV1456DriverStartDuringABackup(t *testing.T) {
	v1456DB(t)
	replaceDB(t)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "backup.db"))
	initDB()
	raw := databaseURL()
	backup := v1456Open(t, raw)
	tx, err := backup.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	tables, err := queryStrings(context.Background(), backup, `SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil || len(tables) < 50 {
		t.Fatalf("%d tables, %v", len(tables), err)
	}
	for _, name := range tables {
		if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + quoteIdent(name)).Scan(new(int)); err != nil {
			t.Fatal(err)
		}
	}
	triggers := func() (s string) {
		if err := backup.QueryRow(`SELECT string_agg(tgname::text || xmin::text, ' ' ORDER BY tgname) FROM pg_trigger WHERE NOT tgisinternal`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := triggers()

	start := func() error {
		db.Close()
		db = v1456Open(t, raw+"&lock_timeout=200") // whatever wants a lock on a table fails soon
		createSchema()
		return schemaFailure(db)
	}
	if err := start(); err != nil {
		t.Errorf("a start that changes nothing waits for the backup: %v", err)
	}
	if triggers() != before {
		t.Error("the triggers were made again")
	}

	// A column that this version needs
	tx.Rollback()
	if err := pgExecRaw(context.Background(), backup, `ALTER TABLE users DROP COLUMN last_login_ip`); err != nil {
		t.Fatal(err)
	}
	if tx, err = backup.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(new(int)); err != nil {
		t.Fatal(err)
	}
	if err := start(); err == nil || !strings.Contains(err.Error(), "last_login_ip") || !strings.Contains(err.Error(), "backup") {
		t.Errorf("WRM would run without a column it needs: %v", err)
	}
	tx.Rollback()
	if err := start(); err != nil {
		t.Errorf("after the backup: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(last_login_ip) FROM users`).Scan(new(int)); err != nil {
		t.Error(err)
	}

	// Triggers that are not as they should be are made again.
	for _, q := range []string{`ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_delete`, `DROP TRIGGER audit_log_no_update ON audit_log`,
		`CREATE OR REPLACE TRIGGER file_edits_no_delete BEFORE DELETE ON file_edits FOR EACH ROW EXECUTE FUNCTION wrm_append_only('ts', '0')`} {
		if err := pgExecRaw(context.Background(), db, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := createPGTriggers(db); err != nil {
		t.Fatal(err)
	}
	var on int
	var args string
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM pg_trigger WHERE NOT tgisinternal AND tgenabled::text = 'O'), (SELECT encode(tgargs, 'escape') FROM pg_trigger WHERE tgname::text = 'file_edits_no_delete')`).Scan(&on, &args); err != nil || on != 3*len(appendOnlyTables) || strings.HasSuffix(args, `\0000\000`) {
		t.Errorf("%d triggers, %s, %v", on, args, err)
	}
}

func TestV1456DriverBadParameterKeepsTransaction(t *testing.T) {
	v1456DB(t)
	if _, err := db.Exec(`CREATE TABLE v1456_param (id INTEGER PRIMARY KEY, b BLOB)`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE v1456_param`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	const q = `INSERT INTO v1456_param (id, b) VALUES (?,?)`
	for i, b := range []any{5, []byte("x"), 5, []byte("x")} { // the first time the statement is not prepared yet
		_, err := tx.Exec(q, i, b)
		if _, bad := b.(int); bad != (err != nil) {
			t.Errorf("row %d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM v1456_param`).Scan(&n); n != 2 {
		t.Errorf("%d rows", n)
	}
}

// The functions of the append-only triggers must not find another clock in front of the real one.
func TestV1456DriverTriggerSearchPath(t *testing.T) {
	v1456DB(t)
	ctx := context.Background()
	auditLogAs(nil, 0, "v1456", "admin.test", "x", nil)
	defer pgExecRaw(ctx, db, `DROP SCHEMA IF EXISTS v1456_shadow CASCADE`)
	if err := pgExecRaw(ctx, db, `CREATE SCHEMA v1456_shadow`,
		`CREATE FUNCTION v1456_shadow.clock_timestamp() RETURNS timestamptz LANGUAGE sql AS $$ SELECT timestamptz '2999-01-01' $$`); err != nil {
		t.Fatal(err)
	}
	if err := pgExecRaw(ctx, db, `DO $$ BEGIN PERFORM set_config('search_path', 'v1456_shadow, pg_catalog, public', true); DELETE FROM public.audit_log WHERE id = (SELECT MAX(id) FROM public.audit_log); END $$`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("a fresh entry was deleted: %v", err)
	}
}

// ─── a network that breaks ───────────────────────────

// v1456Proxy forwards TCP connections to the test server. It can stop doing so without a word,
// as a firewall does, or reset them.
type v1456Proxy struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []*v1456Link
}

type v1456Link struct {
	client, server net.Conn
	hole           chan struct{} // closed: nothing gets through any more
}

func newV1456Proxy(t *testing.T) *v1456Proxy {
	t.Helper()
	v1456DB(t)
	c, err := pgConfig(testPG.base)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRM_DB_INSECURE", "1")
	network, addr := pgconn.NetworkAddress(c.ConnConfig.Host, c.ConnConfig.Port)
	p := &v1456Proxy{ln: ln}
	t.Cleanup(func() {
		ln.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, l := range p.conns {
			l.client.Close()
			l.server.Close()
		}
	})
	pump := func(l *v1456Link, dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			select {
			case <-l.hole:
				if err != nil {
					return
				}
				continue
			default:
			}
			dst.Write(buf[:n])
			if err != nil {
				dst.Close()
				return
			}
		}
	}
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial(network, addr)
			if err != nil {
				client.Close()
				continue
			}
			l := &v1456Link{client, server, make(chan struct{})}
			p.mu.Lock()
			p.conns = append(p.conns, l)
			p.mu.Unlock()
			go pump(l, server, client)
			go pump(l, client, server)
		}
	}()
	return p
}

// drop lets the connections of now fall silent; later ones work.
func (p *v1456Proxy) drop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.conns {
		select {
		case <-l.hole:
		default:
			close(l.hole)
		}
	}
}

func (p *v1456Proxy) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.conns {
		l.client.(*net.TCPConn).SetLinger(0)
		l.client.Close()
		l.server.Close()
	}
}

func (p *v1456Proxy) url(t *testing.T, address string) string {
	t.Helper()
	c, err := pgConfig(address)
	if err != nil {
		t.Fatal(err)
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.ConnConfig.User, c.ConnConfig.Password), Host: p.ln.Addr().String(), Path: "/" + c.ConnConfig.Database, RawQuery: "sslmode=disable"}
	return u.String()
}

// A write is under way when the network drops its packets. It ends, and the others go on.
func TestV1456DriverSilentServer(t *testing.T) {
	p := newV1456Proxy(t)
	d := v1456Open(t, p.url(t, databaseURL()))
	drv := v1456DriverOf(t, d)
	drv.limit = time.Second
	if _, err := db.Exec(`CREATE TABLE v1456_silent (id INTEGER PRIMARY KEY, n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE v1456_silent`)
	d.Exec(`INSERT INTO v1456_silent (id, n) VALUES (1, 0)`)
	stream, err := d.Query(`SELECT repeat('x', 10000) FROM generate_series(1, 5000)`)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	p.drop()
	v1456Within(t, 45*time.Second, "a write on a silent connection", func() {
		if _, err := d.Exec(`UPDATE v1456_silent SET n=n+1 WHERE id=1`); err != nil && !strings.HasPrefix(err.Error(), pgConnectionFailed) {
			t.Errorf("the hanging write: %v", err)
		}
		if _, err := d.Exec(`UPDATE v1456_silent SET n=100 WHERE id=1`); err != nil {
			t.Errorf("the next write: %v", err)
		}
		for stream.Next() {
		}
		if err := stream.Err(); err == nil || !strings.HasPrefix(err.Error(), pgConnectionFailed) {
			t.Errorf("a result that stops looks complete: %v", err)
		}
	})
	if len(drv.streams) != 0 || len(drv.writer) != 0 {
		t.Error("something is still held")
	}
}

func TestV1456DriverResetDuringAStatement(t *testing.T) {
	p := newV1456Proxy(t)
	d := v1456Open(t, p.url(t, databaseURL()))
	for what, run := range map[string]func(q string) error{
		"write": func(q string) error { _, err := d.Exec(`UPDATE users SET username=username WHERE ` + q); return err },
		"transaction": func(q string) error {
			tx, err := d.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			tx.Exec(`UPDATE users SET username=username WHERE ` + q)
			return tx.Commit()
		},
	} {
		mark := "v1456 " + what
		failed := make(chan error, 1)
		go func() { failed <- run(`(SELECT 1 FROM pg_sleep(20) WHERE '` + mark + `' <> '') = 2`) }()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE wait_event = 'PgSleep' AND query LIKE ? AND pid <> pg_backend_pid()`, "%"+mark+"%").Scan(&n)
			if n > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the statement does not run", what)
			}
		}
		p.reset()
		err := <-failed
		if err == nil {
			t.Fatalf("%s: no error", what)
		}
		if msg, code := publicDBError(err.Error(), 500); code != 503 || strings.Contains(msg, "127.0.0.1") {
			t.Errorf("%s: %v is answered with %d %s", what, err, code, msg)
		}
	}
	if err := d.QueryRow(`SELECT 1`).Scan(new(int)); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

// The server's own old session keeps the lock after the network broke. That is not another
// server; a real one still ends this one.
func TestV1456DriverOwnInstanceLock(t *testing.T) {
	p := newV1456Proxy(t)
	address := testPGDatabase(filepath.Join(t.TempDir(), "instance.db"))
	direct := v1456Open(t, address)
	holder := func() (s string) {
		direct.QueryRow(`SELECT l.pid FROM pg_locks l WHERE l.locktype = 'advisory' AND l.granted AND l.objid = 1465011458 AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&s)
		return s
	}
	taken := make(chan struct{}, 1)
	oldCheck, oldTaken := instanceCheck, instanceTaken
	instanceCheck, instanceTaken = 500*time.Millisecond, func() { taken <- struct{}{} }
	defer func() { instanceCheck, instanceTaken = oldCheck, oldTaken }()
	stop, err := holdInstance(p.url(t, address), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	first := holder()
	if first == "" {
		t.Fatal("nobody holds the lock")
	}
	p.drop()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if h := holder(); h != "" && h != first {
			break
		}
		select {
		case <-taken:
			t.Fatal("WRM takes its own old session for another server and would stop")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the lock did not come back")
		}
	}
	// Another server, which gets the lock when the first one has really lost it
	var other *pgInstance
	for deadline := time.Now().Add(60 * time.Second); other == nil; {
		if _, err := direct.Exec(`DELETE FROM wrm_no_table`); err == nil || time.Now().After(deadline) {
			t.Fatal("the other server got no lock")
		}
		direct.QueryRow(`SELECT pg_terminate_backend(?)`, holder()).Scan(new(any))
		other, _, err = tryInstanceLock(context.Background(), address, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
	}
	defer other.close()
	select {
	case <-taken:
	case <-time.After(60 * time.Second):
		t.Error("two servers run on the same database")
	}
}

// ─── start and commands ──────────────────────────────

// A second server is refused before it reads or changes anything.
func TestV1456DriverSecondServerChangesNothing(t *testing.T) {
	v1456DB(t)
	replaceDB(t)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "second.db"))
	raw := databaseURL()
	first, err := lockInstance(raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openServerDB(0); err == nil || !strings.Contains(err.Error(), "another WRM server") {
		t.Fatalf("%v", err)
	}
	if ok, err := hasTable(context.Background(), v1456Open(t, raw), "users"); ok || err != nil {
		t.Errorf("the refused server created its schema: %v", err)
	}
	first.close()
	release, _, err := openServerDB(0)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

// wrm -export-db reads the database of a running server.
func TestV1456DriverExportOnlyReads(t *testing.T) {
	v1456DB(t)
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	address := testPGDatabase(e.db)
	pg := "DB_URL=" + address
	e.start(pg)
	p := v1456Open(t, address)
	for _, q := range []string{
		`INSERT INTO ai_sessions (uid, user_id, username, status, started_at) VALUES ('v1456', 1, 'ana', 'active', '2026-01-01T00:00:00Z')`,
		`INSERT INTO connections (id, name, host) VALUES (7, 'web', 'web.example.com')`,
		`ALTER TABLE users DROP COLUMN last_login_ip`, // as in the database of an earlier version
		`CREATE TABLE of_a_later_version (id INTEGER PRIMARY KEY, s TEXT)`,
		`INSERT INTO of_a_later_version (id, s) VALUES (1, 'kept')`,
	} {
		if _, err := p.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (s string) {
		if err := p.QueryRow(`SELECT (SELECT status FROM ai_sessions) || ' ' || (SELECT COUNT(*) FROM audit_log) || ' ' || (SELECT string_agg(attrelid::regclass::text || attname::text, ' ' ORDER BY attrelid, attnum) FROM pg_attribute WHERE attrelid > 16383 AND attnum > 0)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	inst, err := lockInstance(address, 0) // the running server
	if err != nil {
		t.Fatal(err)
	}
	defer inst.close()
	out := filepath.Join(t.TempDir(), "copy.db")
	if code, s := e.main("-export-db "+out, pg); code != 0 {
		t.Fatalf("%d\n%s", code, s)
	}
	if state() != before {
		t.Errorf("-export-db changed the live database:\n%s\n%s", before, state())
	}
	d, err := sql.Open("sqlite", out)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var name, kept, ddl string
	if err := d.QueryRow(`SELECT (SELECT name FROM connections WHERE id=7), (SELECT s FROM of_a_later_version), (SELECT sql FROM sqlite_master WHERE name='connections')`).Scan(&name, &kept, &ddl); err != nil || name != "web" || kept != "kept" || !strings.Contains(ddl, "AUTOINCREMENT") {
		t.Errorf("%s %s %s %v", name, kept, ddl, err)
	}
	if err := d.QueryRow(`SELECT COUNT(last_login_ip) FROM users`).Scan(new(int)); err != nil {
		t.Errorf("the file has not the schema of this version: %v", err)
	}
	if code, s := e.main("-export-db "+out+"2", "DB_URL="+testPGDatabase(e.db+".empty")); code == 0 || !strings.Contains(s, "no WRM data") {
		t.Errorf("an empty database: %d\n%s", code, s)
	}
	if _, err := os.Stat(out + "2"); err == nil {
		t.Error("a file was left behind")
	}
}

// A text that is too long for an index of PostgreSQL is named before anything is copied.
func TestV1456DriverMigrationNamesLongTexts(t *testing.T) {
	v1456DB(t)
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	d := e.open()
	d.SetMaxOpenConns(1)
	var noise strings.Builder // does not compress
	for i := range 90 {
		noise.WriteString(sha256Hex(strconv.Itoa(i)))
	}
	v1452Exec(t, d, `INSERT INTO connections (id, name, host, user_id, ext_id) VALUES (805, 'web', 'w', 1, ?), (806, 'long but fits', 'w', 1, ?)`, noise.String(), strings.Repeat("ab", 5000))
	v1452Exec(t, d, `INSERT INTO users (id, username, password_hash, created_at) VALUES (9, ?, 'x', '')`, noise.String()+"U")
	d.Close()
	pg := "DB_URL=" + testPGDatabase(e.db)
	code, out := e.main("-migrate-to-postgres", pg)
	if code == 0 || !strings.Contains(out, "connections, id 805: ext_id (5760 bytes)") || !strings.Contains(out, "users, id 9: username (5761 bytes)") || strings.Contains(out, "id 806") {
		t.Fatalf("%d\n%s", code, out)
	}
	d = e.open()
	v1452Exec(t, d, `UPDATE connections SET ext_id='' WHERE id=805`)
	v1452Exec(t, d, `DELETE FROM users WHERE id=9`)
	d.Close()
	if code, out := e.main("-migrate-to-postgres", pg); code != 0 {
		t.Errorf("after they were shortened: %d\n%s", code, out)
	}
}

// ─── a connection pooler ─────────────────────────────

// v1456Pooler does what PgBouncer does with a connection: it refuses startup parameters it does
// not know, and in transaction mode it gives each transaction the connection used last. As a
// replica it says that it is one.
func v1456Pooler(t *testing.T, mode string) (address string) {
	t.Helper()
	v1456DB(t)
	c, err := pgConfig(databaseURL())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("WRM_DB_INSECURE", "1")
	var mu sync.Mutex
	var free []net.Conn
	take := func() (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if n := len(free); n > 0 {
			s := free[n-1]
			free = free[:n-1]
			return s, nil
		}
		conn, err := pgconn.ConnectConfig(context.Background(), &c.ConnConfig.Config)
		if err != nil {
			return nil, err
		}
		h, err := conn.Hijack()
		if err != nil {
			return nil, err
		}
		return h.Conn, nil
	}
	message := func(r io.Reader) ([]byte, error) { // one message as it came
		head := make([]byte, 5)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, err
		}
		m := append(head, make([]byte, binary.BigEndian.Uint32(head[1:])-4)...)
		_, err := io.ReadFull(r, m[5:])
		return m, err
	}
	serve := func(client net.Conn) {
		defer client.Close()
		b := pgproto3.NewBackend(client, client)
		first, err := b.ReceiveStartupMessage()
		start, ok := first.(*pgproto3.StartupMessage)
		if err != nil || !ok {
			return
		}
		for k := range start.Parameters {
			switch k {
			case "user", "database", "client_encoding", "datestyle", "timezone", "standard_conforming_strings", "application_name":
			default:
				b.Send(&pgproto3.ErrorResponse{Severity: "FATAL", Code: "08P01", Message: "unsupported startup parameter: " + k})
				b.Flush()
				return
			}
		}
		b.Send(&pgproto3.AuthenticationOk{})
		b.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
		b.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
		b.Send(&pgproto3.BackendKeyData{ProcessID: 4000000000, SecretKey: []byte{1, 2, 3, 4}})
		b.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		if b.Flush() != nil {
			return
		}
		var server net.Conn
		defer func() {
			if server != nil {
				server.Close()
			}
		}()
		for {
			m, err := message(client)
			if err != nil || m[0] == 'X' {
				return
			}
			if mode == "replica" && strings.Contains(string(m), "pg_is_in_recovery()") {
				b.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("r"), DataTypeOID: oidBool, DataTypeSize: 1, TypeModifier: -1}}})
				b.Send(&pgproto3.DataRow{Values: [][]byte{[]byte("t")}})
				b.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
				b.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				b.Flush()
				continue
			}
			if server == nil {
				if server, err = take(); err != nil {
					return
				}
			}
			server.Write(m)
			if m[0] != 'Q' && m[0] != 'S' {
				continue
			}
			for {
				m, err := message(server)
				if err != nil {
					return
				}
				// as in PgBouncer the server is free again before the client can send more
				done := m[0] == 'Z'
				if done && m[5] == 'I' && mode == "transaction" {
					mu.Lock()
					free = append(free, server)
					mu.Unlock()
					server = nil
				}
				client.Write(m)
				if done {
					break
				}
			}
		}
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range free {
			s.Close()
		}
	})
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(client)
		}
	}()
	u := url.URL{Scheme: "postgres", User: url.User(c.ConnConfig.User), Host: ln.Addr().String(), Path: "/" + c.ConnConfig.Database, RawQuery: "sslmode=disable"}
	return u.String()
}

func TestV1456DriverPooler(t *testing.T) {
	d := v1456Open(t, v1456Pooler(t, "session"))
	var lock string
	if err := d.QueryRow(`SELECT current_setting('lock_timeout')`).Scan(&lock); err != nil || lock != "10s" {
		t.Errorf("session mode: lock_timeout %s, %v", lock, err)
	}
	for mode, want := range map[string]string{"transaction": "transaction mode", "replica": "only a replica"} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		d, err := openPostgres(ctx, v1456Pooler(t, mode), false)
		cancel()
		if err == nil {
			d.Close()
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func v1456SCIMList(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/scim/v2"+path, nil)
	if path == "/Users" {
		scimUsers(w, r, &scimClient{ID: 1}, "")
	} else {
		scimGroups(w, r, &scimClient{ID: 1}, "")
	}
	return w
}
