package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ─── OPENING POSTGRESQL (v14.56.0, plan A5a) ─────────
//
// DB_URL=postgres://user@host:5432/wrm chooses PostgreSQL instead of the SQLite file. The
// password may stand in the address or, better, in the file DB_PASSWORD_FILE names.
//
// The connection is encrypted and the server's certificate and name are checked
// (sslmode=verify-full). Anything weaker is refused unless WRM_DB_INSECURE=1 says that it is
// meant; the Security page then reports it (posture db_tls). A Unix socket needs no TLS.
//
// DB_PATH keeps its second meaning: addons, recordings, the generated encryption key and other
// files stay next to that path on this server.

const (
	pgDefaultConns  = 10
	pgOldestVersion = 140000
)

// dbPostgres is set when db is a PostgreSQL database.
var dbPostgres bool

// databaseURL returns DB_URL. The tests give every DB_PATH a database of its own.
var databaseURL = func() string { return strings.TrimSpace(os.Getenv("DB_URL")) }

func databaseInsecureAllowed() bool { return os.Getenv("WRM_DB_INSECURE") == "1" }

// pgConfig checks an address and turns it into the settings of a connection pool. Errors never
// contain the address: it may hold a password.
func pgConfig(raw string) (*pgxpool.Config, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return nil, errors.New("DB_URL is not an address such as postgres://wrm@db.example.com:5432/wrm?sslmode=verify-full")
	}
	u.RawQuery = strings.ReplaceAll(u.RawQuery, "+", "%2B") // a plus is a plus here, as for every PostgreSQL client
	q := u.Query()
	if u.Host == "" && q.Get("host") == "" {
		return nil, errors.New("DB_URL names no server")
	}
	if strings.Trim(u.Path, "/") == "" && q.Get("dbname") == "" {
		return nil, errors.New("DB_URL names no database, e.g. …:5432/wrm")
	}
	for _, d := range [][2]string{
		{"sslmode", "verify-full"},          // not libpq's "prefer", nor PGSSLMODE of the environment
		{"target_session_attrs", "primary"}, // with several servers the one that can be written, and never a replica
		{"pool_max_conns", strconv.Itoa(pgDefaultConns)},
	} {
		if q.Get(d[0]) == "" {
			q.Set(d[0], d[1])
		}
	}
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20") // Encode writes a space as +
	c, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		// The text of the error holds the address, so only its cause is shown.
		var pe *pgconn.ParseConfigError
		if errors.As(err, &pe) && errors.Unwrap(pe) != nil {
			return nil, fmt.Errorf("DB_URL: %w", errors.Unwrap(pe))
		}
		return nil, errors.New("DB_URL cannot be read: check the server names, the port and the words after the question mark")
	}
	password, err := pgPasswordFile()
	if err != nil {
		return nil, err
	}
	if password != "" {
		c.ConnConfig.Password = password
		// Read again for each new connection: a changed password works without a restart.
		c.BeforeConnect = func(_ context.Context, cc *pgx.ConnConfig) error {
			if now, err := pgPasswordFile(); err == nil && now != "" {
				cc.Password = now
			}
			return nil
		}
	}
	if weak := pgPlainHosts(c); len(weak) > 0 && !databaseInsecureAllowed() {
		return nil, fmt.Errorf("the connection to %s would not be encrypted with a checked certificate. Use sslmode=verify-full (with sslrootcert=FILE for a private CA), or set WRM_DB_INSECURE=1 to accept the risk", strings.Join(weak, ", "))
	}
	// Only parameters that PgBouncer knows travel with the start of a connection; it refuses a
	// connection that names others. pgPrepareSession sets those.
	rt := c.ConnConfig.RuntimeParams
	for k, v := range map[string]string{"application_name": "wrm", "timezone": "UTC", "client_encoding": "UTF8", "standard_conforming_strings": "on"} {
		if rt[k] == "" || k == "client_encoding" || k == "standard_conforming_strings" {
			rt[k] = v
		}
	}
	c.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return pgPrepareSession(ctx, conn.PgConn(), rt, false)
	}
	if c.ConnConfig.ConnectTimeout == 0 {
		c.ConnConfig.ConnectTimeout = 10 * time.Second
	}
	c.ConnConfig.DialFunc = pgDialer.DialContext
	c.MaxConns = max(c.MaxConns, 4) // a transaction, nested reads and the writer that waits
	c.ConnConfig.StatementCacheCapacity, c.ConnConfig.DescriptionCacheCapacity = 0, 0
	return c, nil
}

func pgPasswordFile() (string, error) {
	p := strings.TrimSpace(os.Getenv("DB_PASSWORD_FILE"))
	if p == "" {
		return "", nil
	}
	b, err := os.ReadFile(p) // #nosec G304 G703 -- operator-supplied DB_PASSWORD_FILE
	if err != nil {
		return "", fmt.Errorf("DB_PASSWORD_FILE: %w", err)
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

// pgSessionSettings are the limits of the server's side of a connection. A lock is waited for as
// long as SQLite's busy_timeout. A program that dies, or loses its network in the middle of a
// transaction, must not keep the write lock: the server ends the session after at most 30
// seconds without a sign of life. A program that hangs still gives signs of life, but it does not
// use its transaction: that ends after five minutes, or with several nodes before the others take
// over from it.
var pgSessionSettings = [][2]string{
	{"lock_timeout", strconv.Itoa(int(pgLockWait / time.Millisecond))},
	{pgIdleInTransaction, "300000"},
	{"tcp_keepalives_idle", "15"}, {"tcp_keepalives_interval", "5"}, {"tcp_keepalives_count", "3"},
	{"tcp_user_timeout", "30000"},
}

const pgIdleInTransaction = "idle_in_transaction_session_timeout"

// pgPrepareSession sets pgSessionSettings, except those that DB_URL gives itself.
func pgPrepareSession(ctx context.Context, conn *pgconn.PgConn, given map[string]string, readOnly bool) error {
	var b strings.Builder
	for _, s := range pgSessionSettings {
		if given[s[0]] == "" {
			b.WriteString("SET " + s[0] + " = " + s[1] + ";")
		}
	}
	if clusterOn() {
		b.WriteString("SET " + pgIdleInTransaction + " = " + strconv.Itoa(int((clusterDeadAfter-5*time.Second)/time.Millisecond)) + ";")
	}
	if readOnly {
		b.WriteString("SET default_transaction_read_only = on;")
	}
	_, err := conn.Exec(ctx, b.String()).ReadAll()
	return err
}

// pgDialer notices a server that has gone without a word: a connection nobody uses is checked
// every 15 seconds, and sent data must be confirmed within 30 (Linux).
var pgDialer = &net.Dialer{
	KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3},
	Control:         pgSocketOptions,
}

// pgIsSocket asks the driver itself, because only what it dials as a Unix socket needs no TLS.
func pgIsSocket(host string, port uint16) bool {
	network, _ := pgconn.NetworkAddress(host, port)
	return network == "unix"
}

// pgPlainHosts lists the servers of an address that would be reached without TLS or without a
// check of the certificate and its name.
func pgPlainHosts(c *pgxpool.Config) []string {
	var weak []string
	add := func(f *pgconn.FallbackConfig) {
		if pgIsSocket(f.Host, f.Port) {
			return
		}
		if f.TLSConfig == nil || f.TLSConfig.InsecureSkipVerify || f.TLSConfig.ServerName == "" {
			weak = append(weak, f.Host)
		}
	}
	add(&pgconn.FallbackConfig{Host: c.ConnConfig.Host, Port: c.ConnConfig.Port, TLSConfig: c.ConnConfig.TLSConfig})
	for _, f := range c.ConnConfig.Fallbacks {
		add(f)
	}
	return weak
}

// openPostgres opens the database and checks that WRM can work with the server.
func openPostgres(ctx context.Context, raw string, readOnly bool) (*sql.DB, error) {
	c, err := pgConfig(raw)
	if err != nil {
		return nil, err
	}
	if readOnly {
		c.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			return pgPrepareSession(ctx, conn.PgConn(), c.ConnConfig.RuntimeParams, true)
		}
	}
	var pool *pgxpool.Pool
	// An idle connection is tried before it is used. When it does not answer, neither will the
	// others of the same age: all are replaced, instead of one after the other.
	c.ShouldPing = func(ctx context.Context, x pgxpool.ShouldPingParams) bool {
		if x.IdleDuration < time.Second {
			return false
		}
		ping, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if x.Conn.Ping(ping) != nil && ping.Err() != nil && ctx.Err() == nil {
			pool.Reset()
		}
		return x.Conn.IsClosed() // the pool then finds that out as well and takes the next one
	}
	if pool, err = pgxpool.NewWithConfig(ctx, c); err != nil {
		return nil, pgError(err)
	}
	d := sql.OpenDB(newPGDB(pool))
	// A database/sql connection is only a handle here; the pool above limits the real ones.
	d.SetMaxOpenConns(0)
	d.SetMaxIdleConns(32)
	var version int
	var encoding, schema string
	if err := d.QueryRowContext(ctx, `SELECT current_setting('server_version_num')::int, current_setting('server_encoding'), COALESCE(current_schema(), '')`).Scan(&version, &encoding, &schema); err != nil {
		d.Close()
		if errors.Is(err, pgconn.ErrStandbyConnection) {
			return nil, errors.New("DB_URL names only a replica, which cannot be written. Use the address of the primary server")
		}
		return nil, err
	}
	switch {
	case version < pgOldestVersion:
		err = fmt.Errorf("PostgreSQL %d is too old; WRM needs version %d or newer", version/10000, pgOldestVersion/10000)
	case encoding != "UTF8":
		err = fmt.Errorf("the database uses the encoding %s; create it with ENCODING 'UTF8'", encoding)
	case schema == "":
		err = errors.New("the search_path of this account names no existing schema")
	}
	if err == nil {
		err = pgRefuseTransactionPool(ctx, pool)
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// pgRefuseTransactionPool finds a pooler such as PgBouncer in transaction mode, which gives each
// transaction another connection to the server. WRM's settings, prepared statements and the lock
// of the running server belong to one connection. A pooler gives itself away because it does not
// know the process id of the server's side; whether it changes that side shows when a second
// connection takes it away.
func pgRefuseTransactionPool(ctx context.Context, pool *pgxpool.Pool) error {
	a, err := pool.Acquire(ctx)
	if err != nil {
		return pgError(err)
	}
	defer a.Release()
	one := a.Conn().PgConn()
	first, err := pgBackend(ctx, one, ``)
	if err != nil || first == strconv.FormatUint(uint64(one.PID()), 10) {
		return err
	}
	b, err := pool.Acquire(ctx)
	if err != nil {
		return pgError(err)
	}
	defer b.Release()
	for range 3 {
		// right before the second connection asks: a pooler hands out the last used side first
		if first, err = pgBackend(ctx, one, ``); err != nil {
			return err
		}
		if _, err := pgBackend(ctx, b.Conn().PgConn(), `BEGIN;`); err != nil {
			return err
		}
		now, err := pgBackend(ctx, one, ``)
		if err != nil {
			return err
		}
		if err := b.Conn().PgConn().Exec(ctx, `COMMIT`).Close(); err != nil {
			return pgError(err)
		}
		if now != first {
			return errors.New("DB_URL leads to a connection pool in transaction mode (PgBouncer). WRM needs connections of its own: use the direct port of the database, or a pool in session mode")
		}
	}
	return nil
}

// pgBackend returns the process id of the server's side of a connection.
func pgBackend(ctx context.Context, conn *pgconn.PgConn, first string) (string, error) {
	res, err := conn.Exec(ctx, first+`SELECT pg_backend_pid()`).ReadAll()
	if err != nil {
		return "", pgError(err)
	}
	last := res[len(res)-1]
	if len(last.Rows) != 1 {
		return "", errors.New("the database did not name its process")
	}
	return string(last.Rows[0][0]), nil
}

// pgWaitForServer retries for a short while: with containers the database often starts at the
// same time as WRM. A wrong password or certificate is reported at once.
func pgWaitForServer(raw string, wait time.Duration) (*sql.DB, error) {
	for end := time.Now().Add(wait); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		d, err := openPostgres(ctx, raw, false)
		cancel()
		if err == nil {
			return d, nil
		}
		if time.Now().After(end) || !pgNotReady(err) {
			return nil, err
		}
		logLine("The database is not ready yet, trying again: %v", err)
		time.Sleep(2 * time.Second)
	}
}

// pgNotReady: the server is not up yet, as opposed to one that refuses this address or account.
func pgNotReady(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code == "57P03"
	}
	text := err.Error()
	return strings.Contains(text, "connection refused") || strings.Contains(text, "no such host") || strings.Contains(text, "server misbehaving")
}

// pgHelpers are the functions translated statements call (pg_sql.go). They live in WRM's schema.
// Each has a search_path of its own, so that nobody can put another function with the name of one
// they use in front of it.
var pgHelpers = []string{
	// CAST(x AS INTEGER) of SQLite: the number at the beginning of a text, otherwise 0
	`CREATE OR REPLACE FUNCTION wrm_int(v text) RETURNS bigint LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, pg_temp AS $$
		SELECT CASE WHEN v IS NOT NULL THEN COALESCE(substring(v from '^\s*([+-]?[0-9]{1,18})')::bigint, 0) END $$`,
	`CREATE OR REPLACE FUNCTION wrm_json_valid(v text) RETURNS boolean LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $$
		BEGIN
			PERFORM v::json;
			RETURN v IS NOT NULL;
		EXCEPTION WHEN others THEN
			RETURN false;
		END $$`,
	`CREATE OR REPLACE FUNCTION wrm_json_text(v text, k text) RETURNS text LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $$
		BEGIN
			RETURN v::json ->> k;
		EXCEPTION WHEN others THEN
			RETURN NULL;
		END $$`,
	// The append-only tables (audit.go). The arguments are the time column and the days for
	// which an entry cannot be deleted.
	`CREATE OR REPLACE FUNCTION wrm_append_only() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
		BEGIN
			IF TG_OP = 'DELETE' THEN
				IF to_jsonb(OLD) ->> TG_ARGV[0] <= to_char((clock_timestamp() - (TG_ARGV[1] || ' days')::interval) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') COLLATE "C" THEN
					RETURN OLD;
				END IF;
				RAISE EXCEPTION '% is append-only: recent entries cannot be deleted', TG_TABLE_NAME;
			END IF;
			RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
		END $$`,
}

// pgExecRaw runs PostgreSQL's own SQL, without the translation.
func pgExecRaw(ctx context.Context, d *sql.DB, statements ...string) error {
	c, err := d.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Raw(func(x any) error {
		s, ok := x.(*pgSession)
		if !ok {
			return errors.New("not a PostgreSQL database")
		}
		for _, q := range statements {
			if _, err := s.runOne(ctx, pgStatement{kind: pgDDL, sql: q}, nil, false); err != nil {
				return pgError(err)
			}
		}
		return nil
	})
}

// createPGTriggers makes the audit tables append-only, also against TRUNCATE. A trigger that is
// there as wanted is left alone: replacing it locks the table.
func createPGTriggers(d *sql.DB) error {
	ctx := context.Background()
	for _, t := range appendOnlyTables {
		for _, g := range []struct {
			name, event, each, args string
			kind                    int // pg_trigger.tgtype: 1 row, 2 before, 8 delete, 16 update, 32 truncate
		}{
			{"_no_update", "UPDATE", "ROW", "", 1 + 2 + 16},
			{"_no_truncate", "TRUNCATE", "STATEMENT", "", 2 + 32},
			{"_no_delete", "DELETE", "ROW", `'` + t.tsCol + `', '` + strconv.Itoa(auditMinRetentionDays) + `'`, 1 + 2 + 8},
		} {
			var n int
			args := strings.NewReplacer(`'`, ``, `, `, `\000`).Replace(g.args)
			if args != "" {
				args += `\000`
			}
			if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_trigger g JOIN pg_class r ON r.oid = g.tgrelid JOIN pg_proc p ON p.oid = g.tgfoid
				WHERE r.relnamespace = current_schema()::regnamespace AND p.pronamespace = r.relnamespace AND r.relname::text = ? AND g.tgname::text = ? AND p.proname::text = 'wrm_append_only'
				AND g.tgtype = ? AND g.tgenabled::text IN ('O', 'A') AND g.tgqual IS NULL AND g.tgattr::text = '' AND encode(g.tgargs, 'escape') = ?`,
				t.table, t.table+g.name, g.kind, args).Scan(&n); err != nil {
				return fmt.Errorf("%s: %w", t.table, err)
			}
			if n > 0 {
				continue
			}
			if err := pgExecRaw(ctx, d, `CREATE OR REPLACE TRIGGER `+t.table+g.name+` BEFORE `+g.event+` ON `+quoteIdent(t.table)+` FOR EACH `+g.each+` EXECUTE FUNCTION wrm_append_only(`+g.args+`)`); err != nil {
				return fmt.Errorf("%s: %w", t.table, err)
			}
		}
	}
	return nil
}

// schemaFailure tells why a schema change of this start could not be made, for example because
// another program held the table for longer than pgLockWait.
func schemaFailure(d *sql.DB) error {
	c, err := d.Conn(context.Background())
	if err != nil {
		return err
	}
	defer c.Close()
	c.Raw(func(x any) error {
		if s, ok := x.(*pgSession); ok {
			s.d.mu.Lock()
			err = s.d.schemaErr
			s.d.mu.Unlock()
		}
		return nil
	})
	if err != nil && strings.Contains(err.Error(), "database is locked") {
		return fmt.Errorf("%w. Another program uses this table, for example a backup (pg_dump): start WRM again when it has finished", err)
	}
	return err
}

// isPostgres tells which database a handle belongs to: WRM reads both when it copies one into
// the other or checks a backup.
func isPostgres(ctx context.Context, d dbHandle) bool {
	var v string
	return d.QueryRowContext(ctx, `SELECT version()`).Scan(&v) == nil && strings.HasPrefix(v, "PostgreSQL")
}

// databaseName describes the database in use for logs, without a password.
func databaseName() string {
	raw := databaseURL()
	if raw == "" {
		return resolveDBPath()
	}
	c, err := pgConfig(raw)
	if err != nil {
		return "PostgreSQL"
	}
	return fmt.Sprintf("PostgreSQL %s@%s/%s", c.ConnConfig.User, c.ConnConfig.Host, c.ConnConfig.Database)
}
