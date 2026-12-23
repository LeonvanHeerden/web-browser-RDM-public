package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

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
	q := u.Query()
	if u.Host == "" && q.Get("host") == "" {
		return nil, errors.New("DB_URL names no server")
	}
	if strings.Trim(u.Path, "/") == "" && q.Get("dbname") == "" {
		return nil, errors.New("DB_URL names no database, e.g. …:5432/wrm")
	}
	if q.Get("sslmode") == "" {
		q.Set("sslmode", "verify-full") // not libpq's "prefer", nor PGSSLMODE of the environment
	}
	if q.Get("pool_max_conns") == "" {
		q.Set("pool_max_conns", strconv.Itoa(pgDefaultConns))
	}
	u.RawQuery = q.Encode()
	c, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		var pe *pgconn.ParseConfigError
		if errors.As(err, &pe) {
			return nil, fmt.Errorf("DB_URL: %w", errors.Unwrap(pe))
		}
		return nil, errors.New("DB_URL cannot be read")
	}
	if p := strings.TrimSpace(os.Getenv("DB_PASSWORD_FILE")); p != "" {
		b, err := os.ReadFile(p) // #nosec G304 G703 -- operator-supplied DB_PASSWORD_FILE
		if err != nil {
			return nil, fmt.Errorf("DB_PASSWORD_FILE: %w", err)
		}
		c.ConnConfig.Password = strings.TrimRight(string(b), "\r\n")
	}
	if weak := pgPlainHosts(c); len(weak) > 0 && !databaseInsecureAllowed() {
		return nil, fmt.Errorf("the connection to %s would not be encrypted with a checked certificate. Use sslmode=verify-full (with sslrootcert=FILE for a private CA), or set WRM_DB_INSECURE=1 to accept the risk", strings.Join(weak, ", "))
	}
	rt := c.ConnConfig.RuntimeParams
	for k, v := range map[string]string{
		"application_name": "wrm", "timezone": "UTC", "client_encoding": "UTF8", "standard_conforming_strings": "on",
		// Like SQLite's busy_timeout; and a program that dies or loses its network in the middle
		// of a transaction must not keep the write lock.
		"lock_timeout": strconv.Itoa(int(pgLockWait / time.Millisecond)), "idle_in_transaction_session_timeout": "300000",
	} {
		if rt[k] == "" || k == "client_encoding" || k == "standard_conforming_strings" {
			rt[k] = v
		}
	}
	if c.ConnConfig.ConnectTimeout == 0 {
		c.ConnConfig.ConnectTimeout = 10 * time.Second
	}
	c.MaxConns = max(c.MaxConns, 4) // a transaction, nested reads and the writer that waits
	c.PingTimeout = 5 * time.Second
	c.ConnConfig.StatementCacheCapacity, c.ConnConfig.DescriptionCacheCapacity = 0, 0
	return c, nil
}

// pgPlainHosts lists the servers of an address that would be reached without TLS or without a
// check of the certificate and its name.
func pgPlainHosts(c *pgxpool.Config) []string {
	var weak []string
	add := func(f *pgconn.FallbackConfig) {
		if strings.HasPrefix(f.Host, "/") || strings.HasPrefix(f.Host, "@") { // a Unix socket
			return
		}
		if f.TLSConfig == nil || f.TLSConfig.InsecureSkipVerify || f.TLSConfig.ServerName == "" {
			weak = append(weak, f.Host)
		}
	}
	add(&pgconn.FallbackConfig{Host: c.ConnConfig.Host, TLSConfig: c.ConnConfig.TLSConfig})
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
		c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	}
	pool, err := pgxpool.NewWithConfig(ctx, c)
	if err != nil {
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
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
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
		var pe *pgconn.PgError
		starting := errors.As(err, &pe) && pe.Code == "57P03"
		if text := err.Error(); time.Now().After(end) || !starting && !strings.Contains(text, "connection refused") && !strings.Contains(text, "no such host") && !strings.Contains(text, "server misbehaving") {
			return nil, err
		}
		log.Printf("The database is not ready yet, trying again: %v", err)
		time.Sleep(2 * time.Second)
	}
}

// pgHelpers are the functions translated statements call (pg_sql.go). They live in WRM's schema.
var pgHelpers = []string{
	// CAST(x AS INTEGER) of SQLite: the number at the beginning of a text, otherwise 0
	`CREATE OR REPLACE FUNCTION wrm_int(v text) RETURNS bigint LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
		SELECT CASE WHEN v IS NOT NULL THEN COALESCE(substring(v from '^\s*([+-]?[0-9]{1,18})')::bigint, 0) END $$`,
	`CREATE OR REPLACE FUNCTION wrm_json_valid(v text) RETURNS boolean LANGUAGE plpgsql IMMUTABLE AS $$
		BEGIN
			PERFORM v::json;
			RETURN v IS NOT NULL;
		EXCEPTION WHEN others THEN
			RETURN false;
		END $$`,
	`CREATE OR REPLACE FUNCTION wrm_json_text(v text, k text) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
		BEGIN
			RETURN v::json ->> k;
		EXCEPTION WHEN others THEN
			RETURN NULL;
		END $$`,
	// The append-only tables (audit.go). The arguments are the time column and the days for
	// which an entry cannot be deleted.
	`CREATE OR REPLACE FUNCTION wrm_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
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

// createPGTriggers makes the audit tables append-only, also against TRUNCATE.
func createPGTriggers(d *sql.DB) error {
	for _, t := range appendOnlyTables {
		name := quoteIdent(t.table)
		if err := pgExecRaw(context.Background(), d,
			`CREATE OR REPLACE TRIGGER `+t.table+`_no_update BEFORE UPDATE ON `+name+` FOR EACH ROW EXECUTE FUNCTION wrm_append_only()`,
			`CREATE OR REPLACE TRIGGER `+t.table+`_no_truncate BEFORE TRUNCATE ON `+name+` FOR EACH STATEMENT EXECUTE FUNCTION wrm_append_only()`,
			`CREATE OR REPLACE TRIGGER `+t.table+`_no_delete BEFORE DELETE ON `+name+` FOR EACH ROW EXECUTE FUNCTION wrm_append_only('`+t.tsCol+`', '`+strconv.Itoa(auditMinRetentionDays)+`')`,
		); err != nil {
			return fmt.Errorf("%s: %w", t.table, err)
		}
	}
	return nil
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
