package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ─── DATABASE/SQL ON POSTGRESQL (v14.56.0, plan A5a) ─
//
// A database/sql driver for WRM's statements on top of pgx's protocol code. It keeps the
// promises of SQLite that WRM's code was written for:
//
//   - One writer at a time. Every transaction and every single INSERT, UPDATE or DELETE takes
//     the same advisory lock, so "read, decide, write" inside a transaction cannot race with
//     another request or another program (wrm -lockdown). A writer that waits longer than ten
//     seconds gets "database is locked", as with SQLite's busy_timeout.
//   - An error undoes one statement, not the transaction (a savepoint around each).
//   - A query inside the loop over another query's rows works, also in a transaction: rows are
//     read into memory. Outside a transaction no connection is held while the caller works on
//     the rows (up to pgBufferLimit), so nested queries cannot use up the pool.
//   - Error texts name the same things: "UNIQUE constraint failed: users.username".

const (
	pgLockWait       = 10 * time.Second
	pgBufferLimit    = 8 << 20
	pgStatementCache = 400
)

// pgDB is the connector of one PostgreSQL database.
type pgDB struct {
	pool   *pgxpool.Pool
	writer chan struct{} // one writer of this process at a time, so waiting writers hold no connection

	mu     sync.Mutex
	hasID  map[string]bool // tables with a generated id; nil: not read yet
	schema []string        // the statements that made the schema, in SQLite's form (exportToSQLite)
	seen   map[string]bool
	closed sync.Once
}

func newPGDB(pool *pgxpool.Pool) *pgDB {
	return &pgDB{pool: pool, writer: make(chan struct{}, 1)}
}

// recordSchema keeps the CREATE and ADD COLUMN statements of this process.
func (d *pgDB) recordSchema(q string) {
	f := strings.Fields(q)
	if len(f) < 4 || !strings.EqualFold(f[0], "CREATE") && !strings.EqualFold(f[0], "ALTER") || strings.EqualFold(f[1], "TRIGGER") ||
		strings.EqualFold(f[0], "ALTER") && !strings.EqualFold(f[3], "ADD") {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	if !d.seen[q] {
		d.seen[q] = true
		d.schema = append(d.schema, q)
	}
}

func (d *pgDB) recordedSchema() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.schema...)
}

func (d *pgDB) Connect(context.Context) (driver.Conn, error) { return &pgSession{d: d}, nil }

func (d *pgDB) Driver() driver.Driver { return pgSQLDriver{} }

type pgSQLDriver struct{}

func (pgSQLDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("PostgreSQL is opened with openPostgres")
}

// Close is called by sql.DB.Close.
func (d *pgDB) Close() error {
	d.closed.Do(func() {
		done := make(chan struct{})
		go func() { d.pool.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second): // somebody still reads rows
		}
	})
	return nil
}

// ─── connections ─────────────────────────────────────

// pgPhys is one connection to the server, taken from the pool.
type pgPhys struct {
	pooled *pgxpool.Conn
	conn   *pgconn.PgConn
	stmts  map[string]*pgconn.StatementDescription
}

func (d *pgDB) acquire(ctx context.Context) (*pgPhys, error) {
	c, err := d.pool.Acquire(ctx)
	if err != nil {
		return nil, pgError(err)
	}
	p := &pgPhys{pooled: c, conn: c.Conn().PgConn()}
	data := p.conn.CustomData()
	if p.stmts, _ = data["wrm"].(map[string]*pgconn.StatementDescription); p.stmts == nil {
		p.stmts = map[string]*pgconn.StatementDescription{}
		data["wrm"] = p.stmts
	}
	return p, nil
}

func (p *pgPhys) release() { p.pooled.Release() } // closes it when it is broken or in a transaction

func (p *pgPhys) simple(ctx context.Context, q string) error {
	_, err := p.conn.Exec(ctx, q).ReadAll()
	return err
}

func (p *pgPhys) prepare(ctx context.Context, q string) (*pgconn.StatementDescription, error) {
	if sd := p.stmts[q]; sd != nil {
		return sd, nil
	}
	if len(p.stmts) >= pgStatementCache {
		if err := p.simple(ctx, `DEALLOCATE ALL`); err != nil {
			return nil, err
		}
		clear(p.stmts)
	}
	sd, err := p.conn.Prepare(ctx, "wrm"+strconv.Itoa(len(p.stmts)+1)+"_"+strconv.FormatInt(time.Now().UnixNano(), 36), q, nil)
	if err == nil {
		p.stmts[q] = sd
	}
	return sd, err
}

// stale: the schema changed under a prepared statement, which then fails before it runs.
func (p *pgPhys) stale(err error) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && (e.Code == "0A000" || e.Code == "26000")
}

func (p *pgPhys) forget(ctx context.Context) {
	clear(p.stmts)
	p.simple(ctx, `DEALLOCATE ALL`)
}

// lockWriter waits until no other request of this process writes.
func (d *pgDB) lockWriter(ctx context.Context) error {
	select {
	case d.writer <- struct{}{}:
		return nil
	default:
	}
	t := time.NewTimer(pgLockWait)
	defer t.Stop()
	select {
	case d.writer <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return errPGLocked
	}
}

func (d *pgDB) unlockWriter() { <-d.writer }

var errPGLocked = errors.New("database is locked: another write is taking too long")

// The keys of WRM's advisory locks: "WRM" and a number.
const (
	pgTakeWriteLock = `SELECT pg_advisory_xact_lock(1465011457)`
	pgInstanceLock  = `SELECT pg_try_advisory_lock(1465011458)`
)

// ─── session (what database/sql calls a connection) ──

type pgSession struct {
	d  *pgDB
	tx *pgTx
}

type pgTx struct {
	s        *pgSession
	p        *pgPhys
	readOnly bool
}

func (s *pgSession) Prepare(q string) (driver.Stmt, error) { return &pgStmt{s, q}, nil }

func (s *pgSession) Close() error {
	if s.tx != nil {
		return s.tx.Rollback()
	}
	return nil
}

func (s *pgSession) Begin() (driver.Tx, error) {
	return s.BeginTx(context.Background(), driver.TxOptions{})
}

func (s *pgSession) Ping(ctx context.Context) error {
	p, err := s.d.acquire(ctx)
	if err != nil {
		return err
	}
	defer p.release()
	return pgError(p.simple(ctx, `SELECT 1`))
}

// BeginTx opens a transaction that holds the write lock from the start. What it reads
// therefore stays true until it writes. A read-only transaction sees one state of the
// database and locks nothing.
func (s *pgSession) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if s.tx != nil {
		return nil, errors.New("a transaction is already open")
	}
	if !opts.ReadOnly {
		if err := s.d.lockWriter(ctx); err != nil {
			return nil, err
		}
	}
	tx := &pgTx{s: s, readOnly: opts.ReadOnly}
	begin := `BEGIN; ` + pgTakeWriteLock
	if opts.ReadOnly {
		begin = `BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY`
	}
	var err error
	for range 2 { // a connection the server closed meanwhile is replaced once
		if tx.p, err = s.d.acquire(ctx); err != nil {
			break
		}
		if err = tx.p.simple(ctx, begin); err == nil {
			s.tx = tx
			return tx, nil
		}
		gone := tx.p.conn.IsClosed()
		if !gone {
			tx.p.simple(context.Background(), `ROLLBACK`)
		}
		tx.p.release()
		if !gone || ctx.Err() != nil {
			break
		}
	}
	if !opts.ReadOnly {
		s.d.unlockWriter()
	}
	return nil, pgError(err)
}

func (t *pgTx) finish(q string) error {
	if t.s.tx != t {
		return errors.New("the transaction is already finished")
	}
	t.s.tx = nil
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := t.p.simple(ctx, q)
	t.p.release()
	if !t.readOnly {
		t.s.d.unlockWriter()
	}
	return pgError(err)
}

func (t *pgTx) Commit() error {
	if t.p.conn.TxStatus() != 'T' {
		t.finish(`ROLLBACK`)
		return errors.New("the transaction was undone because its connection or one of its statements failed")
	}
	return t.finish(`COMMIT`)
}

func (t *pgTx) Rollback() error {
	if t.p.conn.IsClosed() {
		t.finish(`ROLLBACK`)
		return nil // the server undid it
	}
	return t.finish(`ROLLBACK`)
}

type pgStmt struct {
	s *pgSession
	q string
}

func (st *pgStmt) Close() error  { return nil }
func (st *pgStmt) NumInput() int { return -1 }
func (st *pgStmt) Exec(args []driver.Value) (driver.Result, error) {
	return st.s.ExecContext(context.Background(), st.q, namedValues(args))
}
func (st *pgStmt) Query(args []driver.Value) (driver.Rows, error) {
	return st.s.QueryContext(context.Background(), st.q, namedValues(args))
}

func namedValues(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, a := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: a}
	}
	return out
}

type pgResult struct {
	id       int64
	affected int64
}

func (r pgResult) LastInsertId() (int64, error) { return r.id, nil }
func (r pgResult) RowsAffected() (int64, error) { return r.affected, nil }

func (s *pgSession) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	rows, err := s.run(ctx, q, args, false)
	if err != nil {
		return nil, err
	}
	res := pgResult{affected: rows.affected}
	if rows.lastID && len(rows.rows) > 0 {
		res.id, _ = rows.rows[len(rows.rows)-1][0].(int64)
	}
	return res, rows.Close()
}

func (s *pgSession) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := s.run(ctx, q, args, true)
	if err != nil {
		return nil, err // never a nil *pgRows in the interface
	}
	return rows, nil
}

func (s *pgSession) run(ctx context.Context, q string, args []driver.NamedValue, query bool) (*pgRows, error) {
	stmts, err := translateSQL(q)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, truncateStr(q, 300))
	}
	if len(stmts) > 1 && len(args) > 0 {
		return nil, errors.New("several statements in one call cannot take parameters")
	}
	if len(stmts) > 0 && stmts[0].kind == pgDDL {
		s.d.recordSchema(q)
	}
	rows := &pgRows{}
	for _, st := range stmts {
		if rows, err = s.runOne(ctx, st, args, query && len(stmts) == 1); err != nil {
			return nil, pgError(err)
		}
	}
	return rows, nil
}

func (s *pgSession) runOne(ctx context.Context, st pgStatement, args []driver.NamedValue, query bool) (*pgRows, error) {
	switch st.kind {
	case pgSkip:
		return &pgRows{}, nil
	case pgBegin:
		_, err := s.BeginTx(ctx, driver.TxOptions{})
		return &pgRows{}, err
	case pgCommit, pgRollback:
		if s.tx == nil {
			return nil, errors.New("no transaction is open")
		}
		if st.kind == pgCommit {
			return &pgRows{}, s.tx.Commit()
		}
		return &pgRows{}, s.tx.Rollback()
	}
	if s.tx != nil {
		return s.d.runInTx(ctx, s.tx.p, st, args)
	}
	if st.kind == pgRead {
		return s.d.read(ctx, st, args, query)
	}
	if err := s.d.lockWriter(ctx); err != nil {
		return nil, err
	}
	defer s.d.unlockWriter()
	return s.d.write(ctx, st, args)
}

// ─── running a statement ─────────────────────────────

// read runs a query outside a transaction.
func (d *pgDB) read(ctx context.Context, st pgStatement, args []driver.NamedValue, stream bool) (*pgRows, error) {
	for try := 0; ; try++ {
		p, err := d.acquire(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := p.query(ctx, st, args, stream)
		if err == nil {
			if rows.rest == nil {
				p.release()
			} else {
				rows.done = p.release
			}
			return rows, nil
		}
		again := p.conn.IsClosed()
		if p.stale(err) {
			p.forget(ctx)
			again = true
		}
		p.release()
		if !again || try > 0 || ctx.Err() != nil {
			return nil, err
		}
	}
}

func (p *pgPhys) query(ctx context.Context, st pgStatement, args []driver.NamedValue, stream bool) (*pgRows, error) {
	sd, err := p.prepare(ctx, st.sql)
	if err != nil {
		return nil, err
	}
	vals, formats, err := pgParams(sd, args)
	if err != nil {
		return nil, err
	}
	rows := newPGRows(sd)
	rr := p.conn.ExecPrepared(ctx, sd.Name, vals, formats, rows.formats)
	size := 0
	for rr.NextRow() {
		row, n, err := rows.decode(rr.Values())
		if err != nil {
			rr.Close()
			return nil, err
		}
		rows.rows = append(rows.rows, row)
		if size += n; stream && size > pgBufferLimit {
			rows.rest = rr
			return rows, nil
		}
	}
	tag, err := rr.Close()
	rows.affected = tag.RowsAffected()
	return rows, err
}

// write runs one INSERT, UPDATE, DELETE or schema change as its own transaction, under the
// write lock. Lock and statement travel together, so this is one round trip.
func (d *pgDB) write(ctx context.Context, st pgStatement, args []driver.NamedValue) (*pgRows, error) {
	for try := 0; ; try++ {
		p, err := d.acquire(ctx)
		if err != nil {
			return nil, err
		}
		rows, sent, err := d.batch(ctx, p, st, args, []string{pgTakeWriteLock}, nil)
		if err == nil {
			p.release()
			return rows, nil
		}
		again := !sent && p.conn.IsClosed() || pgconn.SafeToRetry(err)
		if p.stale(err) {
			p.forget(ctx)
			again = true
		}
		p.release()
		if !again || try > 0 || ctx.Err() != nil {
			return nil, err
		}
	}
}

func (d *pgDB) runInTx(ctx context.Context, p *pgPhys, st pgStatement, args []driver.NamedValue) (*pgRows, error) {
	for try := 0; ; try++ {
		var before []string
		if _, err := d.target(ctx, p, st); err != nil {
			return nil, err
		}
		if q := d.text(st); st.kind == pgDDL || p.stmts[q] != nil {
			before = []string{`SAVEPOINT wrm`}
		} else if err := p.simple(ctx, `SAVEPOINT wrm`); err != nil {
			return nil, err
		}
		rows, _, err := d.batch(ctx, p, st, args, before, []string{`RELEASE SAVEPOINT wrm`})
		if err == nil {
			return rows, nil
		}
		if p.conn.IsClosed() {
			return nil, err
		}
		if uerr := p.simple(ctx, `ROLLBACK TO SAVEPOINT wrm; RELEASE SAVEPOINT wrm`); uerr != nil {
			return nil, errors.Join(err, uerr)
		}
		if try > 0 || !p.stale(err) {
			return nil, err
		}
		p.forget(ctx)
	}
}

// target reads which tables have a generated id when an INSERT needs to know.
func (d *pgDB) target(ctx context.Context, p *pgPhys, st pgStatement) (bool, error) {
	if st.insertTable == "" {
		return false, nil
	}
	d.mu.Lock()
	known := d.hasID
	d.mu.Unlock()
	if known == nil {
		res := p.conn.ExecParams(ctx, `SELECT c.relname FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
			WHERE c.relnamespace = current_schema()::regnamespace AND a.attname = 'id' AND a.attidentity <> ''`, nil, nil, nil, nil).Read()
		if res.Err != nil {
			return false, res.Err
		}
		known = map[string]bool{}
		for _, r := range res.Rows {
			known[string(r[0])] = true
		}
		d.mu.Lock()
		d.hasID = known
		d.mu.Unlock()
	}
	return known[st.insertTable], nil
}

func (d *pgDB) wantsID(st pgStatement) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return st.insertTable != "" && d.hasID[st.insertTable]
}

func (d *pgDB) text(st pgStatement) string {
	if d.wantsID(st) {
		return st.sql + ` RETURNING id`
	}
	return st.sql
}

// batch sends a statement with others around it in one message; without an open transaction
// the server treats them as one. sent: the statement may have reached the server.
func (d *pgDB) batch(ctx context.Context, p *pgPhys, st pgStatement, args []driver.NamedValue, before, after []string) (rows *pgRows, sent bool, err error) {
	if _, err := d.target(ctx, p, st); err != nil {
		return nil, false, err
	}
	q := d.text(st)
	b := &pgconn.Batch{}
	for _, x := range before {
		b.ExecParams(x, nil, nil, nil, nil)
	}
	if st.kind == pgDDL {
		if len(args) > 0 {
			return nil, false, errors.New("a schema change takes no parameters")
		}
		rows = &pgRows{}
		b.ExecParams(q, nil, nil, nil, nil)
	} else {
		sd, err := p.prepare(ctx, q)
		if err != nil {
			return nil, false, err
		}
		vals, formats, err := pgParams(sd, args)
		if err != nil {
			return nil, false, err
		}
		rows = newPGRows(sd)
		rows.lastID = d.wantsID(st)
		b.ExecPrepared(sd.Name, vals, formats, rows.formats)
	}
	for _, x := range after {
		b.ExecParams(x, nil, nil, nil, nil)
	}
	mrr := p.conn.ExecBatch(ctx, b)
	for n := 0; mrr.NextResult(); n++ {
		rr := mrr.ResultReader()
		if n != len(before) {
			rr.Close()
			continue
		}
		for rr.NextRow() {
			row, _, derr := rows.decode(rr.Values())
			if derr != nil && err == nil {
				err = derr
			}
			rows.rows = append(rows.rows, row)
		}
		tag, _ := rr.Close() // mrr.Close returns the error
		rows.affected = tag.RowsAffected()
	}
	if cerr := mrr.Close(); cerr != nil {
		err = cerr
	}
	if st.kind == pgDDL {
		d.mu.Lock()
		d.hasID = nil
		d.mu.Unlock()
	}
	return rows, true, err
}

// ─── values ──────────────────────────────────────────

// Type ids of PostgreSQL that WRM's schema and expressions use.
const (
	oidBool    = 16
	oidBytea   = 17
	oidInt8    = 20
	oidInt2    = 21
	oidInt4    = 23
	oidOID     = 26
	oidFloat4  = 700
	oidFloat8  = 701
	oidNumeric = 1700
)

func pgParams(sd *pgconn.StatementDescription, args []driver.NamedValue) ([][]byte, []int16, error) {
	if len(args) != len(sd.ParamOIDs) {
		return nil, nil, fmt.Errorf("the statement has %d parameters, %d were given", len(sd.ParamOIDs), len(args))
	}
	vals, formats := make([][]byte, len(args)), make([]int16, len(args))
	for i, a := range args {
		v, format, err := pgParam(sd.ParamOIDs[i], a.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		vals[i], formats[i] = v, format
	}
	return vals, formats, nil
}

func pgParam(oid uint32, v driver.Value) ([]byte, int16, error) {
	switch v := v.(type) {
	case nil:
		return nil, 0, nil
	case int64:
		if oid == oidBool {
			return []byte(strconv.FormatBool(v != 0)), 0, nil
		}
		if oid != oidBytea {
			return strconv.AppendInt(nil, v, 10), 0, nil
		}
	case bool:
		switch {
		case oid == oidBool:
			return []byte(strconv.FormatBool(v)), 0, nil
		case v:
			return []byte("1"), 0, nil
		}
		return []byte("0"), 0, nil
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<53 && oid != oidFloat8 {
			return strconv.AppendInt(nil, int64(v), 10), 0, nil
		}
		return strconv.AppendFloat(nil, v, 'g', -1, 64), 0, nil
	case string:
		if oid == oidBytea {
			return append([]byte{}, v...), 1, nil
		}
		return []byte(pgText(v)), 0, nil
	case []byte:
		if oid == oidBytea {
			return append([]byte{}, v...), 1, nil // an empty value is not NULL
		}
		return append([]byte{}, pgText(string(v))...), 0, nil
	}
	return nil, 0, fmt.Errorf("a %T cannot be stored in this column", v)
}

// pgText is s without what a PostgreSQL text cannot hold: a zero byte and bytes that are no
// UTF-8. Each becomes U+FFFD, as encoding/json writes them, so the hash of an audit entry
// (over its JSON) stays the same for the second kind.
func pgText(s string) string {
	if utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s { // an invalid byte is one U+FFFD
		if r == 0 {
			r = '␀'
		}
		b.WriteRune(r)
	}
	return b.String()
}

type pgRows struct {
	cols     []string
	oids     []uint32
	formats  []int16
	rows     [][]driver.Value
	at       int
	affected int64
	lastID   bool                 // the only column is the id of an INSERT, not asked for by the caller
	rest     *pgconn.ResultReader // more rows are still on the connection
	done     func()
}

func newPGRows(sd *pgconn.StatementDescription) *pgRows {
	r := &pgRows{cols: make([]string, len(sd.Fields)), oids: make([]uint32, len(sd.Fields)), formats: make([]int16, len(sd.Fields))}
	for i, f := range sd.Fields {
		r.cols[i], r.oids[i] = f.Name, f.DataTypeOID
		if f.DataTypeOID == oidBytea {
			r.formats[i] = 1
		}
	}
	return r
}

// decode copies one row: the buffer belongs to the connection.
func (r *pgRows) decode(raw [][]byte) ([]driver.Value, int, error) {
	out, size := make([]driver.Value, len(raw)), 0
	for i, b := range raw {
		size += len(b) + 16
		if b == nil {
			continue
		}
		var err error
		switch r.oids[i] {
		case oidInt8, oidInt4, oidInt2, oidOID:
			out[i], err = strconv.ParseInt(string(b), 10, 64)
		case oidBool:
			out[i] = int64(0)
			if string(b) == "t" {
				out[i] = int64(1)
			}
		case oidFloat8, oidFloat4:
			out[i], err = strconv.ParseFloat(string(b), 64)
		case oidNumeric: // SUM of integers
			if n, nerr := strconv.ParseInt(string(b), 10, 64); nerr == nil {
				out[i] = n
			} else {
				out[i], err = strconv.ParseFloat(string(b), 64)
			}
		case oidBytea:
			out[i] = append([]byte{}, b...)
		default:
			out[i] = string(b)
		}
		if err != nil {
			return nil, 0, fmt.Errorf("column %s: %w", r.cols[i], err)
		}
	}
	return out, size, nil
}

func (r *pgRows) Columns() []string { return r.cols }

func (r *pgRows) Next(dest []driver.Value) error {
	if r.at < len(r.rows) {
		copy(dest, r.rows[r.at])
		r.rows[r.at] = nil
		r.at++
		return nil
	}
	if r.rest == nil {
		return io.EOF
	}
	if r.rest.NextRow() {
		row, _, err := r.decode(r.rest.Values())
		copy(dest, row)
		return err
	}
	if err := r.Close(); err != nil {
		return err
	}
	return io.EOF
}

func (r *pgRows) Close() error {
	if r.rest == nil {
		return nil
	}
	_, err := r.rest.Close()
	r.rest = nil
	if r.done != nil {
		r.done()
	}
	return pgError(err)
}

// ─── errors ──────────────────────────────────────────

// pgFailure is an error of the server in the words WRM's code and users know from SQLite. The
// original stays reachable with errors.As; its Detail, which can hold values, is not printed.
type pgFailure struct {
	msg string
	err *pgconn.PgError
}

func (e *pgFailure) Error() string { return e.msg }
func (e *pgFailure) Unwrap() error { return e.err }

// pgConnectionFailed begins the text of an error that names the server; publicDBError keeps it
// out of answers.
const pgConnectionFailed = "the database connection failed"

func pgError(err error) error {
	var known *pgFailure
	var e *pgconn.PgError
	if err == nil || errors.As(err, &known) {
		return err
	}
	var conn *pgconn.ConnectError
	if strings.HasPrefix(err.Error(), pgConnectionFailed) {
		return err
	}
	if errors.As(err, &conn) {
		return fmt.Errorf("%s: %w", pgConnectionFailed, err)
	}
	if !errors.As(err, &e) {
		return err
	}
	msg := e.Message + " (SQLSTATE " + e.Code + ")"
	switch e.Code {
	case "23505":
		msg = "UNIQUE constraint failed: " + pgKeyColumns(e)
	case "23503":
		msg = "FOREIGN KEY constraint failed: " + e.TableName
	case "23502":
		msg = "NOT NULL constraint failed: " + e.TableName + "." + e.ColumnName
	case "23514":
		msg = "CHECK constraint failed: " + e.ConstraintName
	case "42701":
		msg = "duplicate column name: " + e.Message
	case "42P01":
		msg = "no such table: " + e.Message
	case "42703":
		msg = "no such column: " + e.Message
	case "55P03", "40P01", "40001":
		msg = "database is locked: " + e.Message
	case "25006":
		msg = "attempt to write a readonly database: " + e.Message
	case "53100":
		msg = "database or disk is full: " + e.Message
	case "P0001":
		msg = e.Message
	}
	return &pgFailure{msg, e}
}

// pgKeyColumns names the columns of a conflict, from "Key (user_id, name)=(1, x) already exists.".
func pgKeyColumns(e *pgconn.PgError) string {
	cols, _, ok := strings.Cut(e.Detail, ")=(")
	if _, after, found := strings.Cut(cols, "("); ok && found {
		if strings.Contains(after, "(") { // an index on an expression, which names itself
			return e.TableName + "." + e.ConstraintName
		}
		parts := strings.Split(after, ", ")
		for i := range parts {
			parts[i] = e.TableName + "." + strings.Trim(parts[i], `"`)
		}
		return strings.Join(parts, ", ")
	}
	return e.TableName
}
