package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// ─── COMMANDS AND CHECKS FOR WRM ON POSTGRESQL (v14.56.0, plan A5a) ─

// openToolDB opens the database of this environment for a command, without changing its schema.
// The error is one of os.IsNotExist when there is no SQLite file.
func openToolDB(ctx context.Context, readOnly bool) (*sql.DB, error) {
	if raw := databaseURL(); raw != "" {
		return openPostgres(ctx, raw, readOnly)
	}
	dbPath := resolveDBPath()
	if _, err := os.Stat(dbPath); err != nil { // #nosec G703 -- operator-supplied DB_PATH
		return nil, fmt.Errorf("no database at %s (set DB_PATH or DB_URL, or use -env-file with the environment of the service): %w", dbPath, err)
	}
	if readOnly {
		return doctorOpenDB(dbPath)
	}
	return sql.Open("sqlite", sqliteDSN(dbPath, "busy_timeout(10000)"))
}

// databaseSize is the size of the live database in bytes, 0 when it is not known.
func databaseSize() int64 {
	if dbPostgres {
		var n int64
		db.QueryRow(`SELECT pg_database_size(current_database())`).Scan(&n)
		return n
	}
	if st, err := os.Stat(resolveDBPath()); err == nil && !st.IsDir() {
		return st.Size()
	}
	return 0
}

// ─── one server at a time ────────────────────────────
//
// Sessions, tunnels, approvals and caches live in the memory of the WRM process. Until WRM can
// share them (plan A5b), a second server on the same database would act on old state, so it does
// not start. The lock belongs to a connection of its own and ends with it.

const instanceWait = time.Minute

func tryInstanceLock(ctx context.Context, raw string) (*pgconn.PgConn, bool, error) {
	c, err := pgConfig(raw)
	if err != nil {
		return nil, false, err
	}
	cc := c.ConnConfig.Config
	cc.RuntimeParams["application_name"] = "wrm instance"
	cc.RuntimeParams["tcp_keepalives_idle"], cc.RuntimeParams["tcp_keepalives_interval"], cc.RuntimeParams["tcp_keepalives_count"] = "15", "5", "3"
	conn, err := pgconn.ConnectConfig(ctx, &cc)
	if err != nil {
		return nil, false, pgError(err)
	}
	res := conn.ExecParams(ctx, pgInstanceLock, nil, nil, nil, nil).Read()
	if res.Err == nil && len(res.Rows) == 1 && string(res.Rows[0][0]) == "t" {
		return conn, true, nil
	}
	conn.Close(ctx)
	return nil, false, pgError(res.Err)
}

// lockInstance waits for the lock: during an update the old process may still be stopping.
func lockInstance(raw string, wait time.Duration) (*pgconn.PgConn, error) {
	told := false
	for end := time.Now().Add(wait); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		conn, ok, err := tryInstanceLock(ctx, raw)
		cancel()
		if ok || err != nil {
			return conn, err
		}
		if time.Now().After(end) {
			return nil, errors.New("another WRM server uses this database; stop it first")
		}
		if !told && wait > 10*time.Second {
			log.Printf("Another WRM server uses this database; waiting up to %s until it has stopped", wait)
			told = true
		}
		time.Sleep(time.Second)
	}
}

// holdInstance takes the lock and watches it. After the connection was lost WRM takes it again;
// when another server has it by then, this one stops.
func holdInstance(raw string, wait time.Duration) (stop func(), err error) {
	conn, err := lockInstance(raw, wait)
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				conn.Close(context.Background())
				return
			case <-t.C:
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			err := conn.Ping(ctx)
			cancel()
			if err == nil {
				continue
			}
			conn.Close(context.Background())
			ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
			next, ok, err := tryInstanceLock(ctx, raw)
			cancel()
			switch {
			case ok:
				conn = next
				log.Printf("The connection to the database was lost and is back")
			case err != nil:
				log.Printf("The database is not reachable: %v", err)
			default:
				log.Fatalf("Another WRM server took over this database; this one stops")
			}
		}
	}()
	return func() { close(done) }, nil
}

// ─── doctor and posture ──────────────────────────────

func doctorPostgres() (doctorCheck, *sql.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := openPostgres(ctx, databaseURL(), true)
	if err != nil {
		return check("database", "fail", err.Error(), "Check DB_URL, DB_PASSWORD_FILE and that the database server accepts connections from here"), nil
	}
	var version string
	var tables int
	if err := d.QueryRowContext(ctx, `SELECT current_setting('server_version'), (SELECT COUNT(*) FROM sqlite_master WHERE type='table')`).Scan(&version, &tables); err != nil {
		d.Close()
		return check("database", "fail", err.Error(), ""), nil
	}
	detail := fmt.Sprintf("%s, version %s (%d tables)", databaseName(), version, tables)
	if tables == 0 {
		d.Close()
		return check("database", "warn", detail, "Start WRM once, or copy an existing database with wrm -migrate-to-postgres"), nil
	}
	if how := pgTransport(); how == "plain" || how == "unchecked" {
		return check("database", "warn", detail+"; the connection is not encrypted with a checked certificate", "Use sslmode=verify-full in DB_URL and remove WRM_DB_INSECURE"), d
	}
	return check("database", "ok", detail, ""), d
}

// pgTransport tells how WRM reaches the database: verified, unchecked, plain or socket.
// The answer comes from DB_URL, which has no fallback to a weaker connection, and not from the
// server: behind a proxy that ends TLS, it would report the proxy's connection.
func pgTransport() string {
	c, err := pgConfig(databaseURL())
	if err != nil {
		return "unchecked"
	}
	switch cc := c.ConnConfig; {
	case strings.HasPrefix(cc.Host, "/"):
		return "socket"
	case cc.TLSConfig == nil:
		return "plain"
	case len(pgPlainHosts(c)) > 0:
		return "unchecked"
	}
	return "verified"
}

// databasePosture reports on the connection to PostgreSQL and the rights of its account.
func databasePosture(ctx context.Context, li int) []postureCheck {
	if !dbPostgres {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	link := postureCheck{ID: "db_tls", Kind: "check", Status: "ok", Value: pgTransport()}
	if link.Value == "plain" || link.Value == "unchecked" {
		link.Status = "bad"
	}
	role := postureCheck{ID: "db_superuser", Kind: "check", Status: "ok", Value: "limited"}
	var super, more bool
	switch err := db.QueryRowContext(ctx, `SELECT rolsuper, rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&super, &more); {
	case err != nil:
		role.Status, role.Value = "warn", "unknown"
	case super:
		role.Status, role.Value = map[bool]string{true: "bad", false: "warn"}[li > 0], "superuser"
	case more:
		role.Status, role.Value = "warn", "more"
	}
	return []postureCheck{link, role}
}

// ─── wrm -rotate-encryption-key ──────────────────────

func lockPostgresForRotation(ctx context.Context, raw string) (*sql.DB, *sql.Conn, func(), error) {
	inst, err := lockInstance(raw, 2*time.Second)
	if err != nil {
		return nil, nil, nil, err
	}
	free := func() { inst.Close(context.Background()) }
	d, err := openPostgres(ctx, raw, false)
	if err != nil {
		free()
		return nil, nil, nil, err
	}
	conn, err := d.Conn(ctx)
	if err == nil {
		if err = noRecentHeartbeat(ctx, conn); err == nil {
			return d, conn, free, nil
		}
		conn.Close()
	}
	d.Close()
	free()
	return nil, nil, nil, err
}

// ─── wrm -migrate-to-postgres ────────────────────────

func migrateToPostgresCLI(file, address string, out io.Writer) error {
	ctx := context.Background()
	if address == "" {
		address = strings.TrimSpace(os.Getenv("DB_URL"))
	}
	if address == "" {
		return errors.New("name the PostgreSQL database with DB_URL (or -db-url)")
	}
	if file == "" {
		file = resolveDBPath()
	}
	file, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	if _, err := os.Stat(file); err != nil { // #nosec G703 -- the database file the operator named
		return fmt.Errorf("no SQLite database at %s: %w", file, err)
	}
	// The rest of this process works on the new database; the key and other files stay next to
	// the old one.
	os.Setenv("DB_PATH", file)
	os.Setenv("DB_URL", address)

	d, src, err := lockDatabaseForRotation(ctx, file)
	if err != nil {
		return err
	}
	defer d.Close()
	defer src.Close()
	if err := pgTargetIsEmpty(ctx, address); err != nil {
		return err
	}
	inst, err := lockInstance(address, 2*time.Second)
	if err != nil {
		return err
	}
	defer inst.Close(ctx)

	// The key is only needed to check the signatures of the audit log.
	check, err := readInternalSetting(ctx, src, keyCheckSetting)
	if err != nil {
		return err
	}
	var key []byte
	if k, err := loadDataKey(check, keyLoadOptions{readOnly: true, attempts: keystoreAttempts}); err != nil {
		return fmt.Errorf("the encryption key of this database is needed to compare the audit log: %w", err)
	} else if k != nil {
		key = k.Key
	}
	before := verifyAuditChainIn(ctx, src, key)
	if key == nil && (check != "" || before.Keyed > 0) {
		return errors.New("the encryption key of this database is needed to compare the audit log, and there is none; run the command with the environment of the service (wrm -env-file FILE -migrate-to-postgres)")
	}

	fmt.Fprintf(out, "Creating the schema in %s\n", databaseName())
	initDB()
	defer db.Close()
	res, err := copyToPostgres(ctx, src, db, func(tx dbHandle) error {
		after := verifyAuditChainIn(ctx, tx, key)
		if after.OK != before.OK || after.Checked != before.Checked || after.Head != before.Head || after.BrokenAt != before.BrokenAt {
			return fmt.Errorf("the audit log of the copy does not match the original (%d entries checked, %s; original: %d, %s)", after.Checked, firstNonEmpty(after.Reason, "intact"), before.Checked, firstNonEmpty(before.Reason, "intact"))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("nothing was copied: %w", err)
	}
	fmt.Fprintf(out, "Copied %d rows in %d tables. Row counts and checksums of every table match.\n", res.Rows, res.Tables)
	if before.OK {
		fmt.Fprintf(out, "The audit log is intact: %d entries, last hash %s\n", before.Checked, before.Head)
	} else {
		fmt.Fprintf(out, "WARNING: the audit log was already damaged in the old database (%s) and is the same in the copy.\n", before.Reason)
	}
	for _, n := range res.Notes.lines() {
		fmt.Fprintf(out, "NOTE: %s\n", n)
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(out, "NOTE: not part of WRM's current schema and not copied: %s\n", strings.Join(res.Skipped, ", "))
	}
	fmt.Fprintf(out, `
Next: put DB_URL (and DB_PASSWORD_FILE) into the environment of WRM, keep DB_PATH=%s
(the encryption key, addons and recordings stay next to it), start WRM and check
Admin → Security. %s was not changed and
is no longer used: keep it until you trust the new database, then delete it, because it
holds the same secrets.
`, file, file)
	return nil
}

// pgTargetIsEmpty refuses a database that WRM already uses. The empty schema of an earlier,
// interrupted attempt is fine.
func pgTargetIsEmpty(ctx context.Context, address string) error {
	d, err := openPostgres(ctx, address, true)
	if err != nil {
		return err
	}
	defer d.Close()
	for _, t := range []string{"users", "connections", "audit_log"} {
		ok, err := hasTable(ctx, d, t)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		var n int
		// #nosec G202 -- table names from the list above
		if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("the PostgreSQL database already holds data of WRM (%d rows in %s); use an empty database", n, t)
		}
	}
	return nil
}

// ─── wrm -export-db ──────────────────────────────────

func exportDBCLI(file string, out io.Writer) error {
	if databaseURL() == "" {
		return errors.New("DB_URL is not set. A SQLite database is a file already; for backups see Admin → Backups")
	}
	initDB()
	defer db.Close()
	res, err := exportToSQLite(context.Background(), db, file)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Copied %d rows in %d tables to %s. Row counts and checksums of every table match.\n"+
		"The file holds every secret of this WRM, encrypted with its key: keep it private. To run WRM on it, set DB_PATH to it and remove DB_URL.\n", res.Rows, res.Tables, file)
	return nil
}
