package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type sqliteConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ExecerContext
	driver.QueryerContext
}

// v1454DB is a new WRM database as `db`, whose statements can be made to fail.
type v1454DB struct {
	pg   *pgDB // on PostgreSQL
	base driver.Driver
	dsn  string
	fail atomic.Pointer[func(query string) bool]
	cut  atomic.Pointer[func(query string) bool] // the connection breaks after the first row
	full atomic.Bool                             // statements fail for lack of space
	lost atomic.Bool                             // the next COMMIT is done, but its answer does not arrive
}

type v1454Tx struct {
	driver.Tx
	d *v1454DB
}

func (x v1454Tx) Commit() error {
	err := x.Tx.Commit()
	if err == nil && x.d.lost.CompareAndSwap(true, false) {
		return errors.New("connection reset by peer")
	}
	return err
}

func (c v1454Conn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	tx, err := c.sqliteConn.BeginTx(ctx, o)
	if err != nil {
		return nil, err
	}
	return v1454Tx{tx, c.d}, nil
}

type v1454CutRows struct {
	driver.Rows
	n int
}

func (r *v1454CutRows) Next(dest []driver.Value) error {
	if r.n++; r.n > 1 {
		return errors.New("connection reset by peer")
	}
	return r.Rows.Next(dest)
}

type v1454Conn struct {
	sqliteConn
	d *v1454DB
}

func (d *v1454DB) Driver() driver.Driver { return d.base }

func (d *v1454DB) Connect(ctx context.Context) (driver.Conn, error) {
	var c driver.Conn
	var err error
	if d.pg != nil {
		c, err = d.pg.Connect(ctx)
	} else {
		c, err = d.base.Open(d.dsn)
	}
	if err != nil {
		return nil, err
	}
	return v1454Conn{c.(sqliteConn), d}, nil
}

func (d *v1454DB) failing(q string) error {
	if f := d.fail.Load(); f != nil && (*f)(q) {
		if d.full.Load() && d.pg != nil {
			return pgError(&pgconn.PgError{Code: "53100", Message: "could not extend file"})
		} else if d.full.Load() {
			return errors.New("database or disk is full (13)")
		}
		if d.pg != nil {
			return errors.New(pgConnectionFailed + ": failed to connect to `user=wrm database=wrm`: connection refused")
		}
		return errors.New("unable to open database file (14)")
	}
	return nil
}

func (d *v1454DB) failOn(f func(query string) bool) { d.fail.Store(&f) }
func (d *v1454DB) cutOn(f func(query string) bool)  { d.cut.Store(&f) }

func (c v1454Conn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	if err := c.d.failing(q); err != nil {
		return nil, err
	}
	rows, err := c.sqliteConn.QueryContext(ctx, q, a)
	if f := c.d.cut.Load(); err == nil && f != nil && (*f)(q) {
		return &v1454CutRows{Rows: rows}, nil
	}
	return rows, err
}

func (c v1454Conn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	if err := c.d.failing(q); err != nil {
		return nil, err
	}
	return c.sqliteConn.ExecContext(ctx, q, a)
}

func newV1454DB(t *testing.T) *v1454DB {
	t.Helper()
	var open *sql.DB // PostgreSQL: its connections go on below the new handle
	t.Cleanup(func() {
		if open != nil {
			open.Close()
		}
	})
	path := filepath.Join(t.TempDir(), "fresh.db")
	t.Setenv("DB_PATH", path)
	replaceDB(t)
	t.Cleanup(clearSetupCode)
	initDB()
	d := &v1454DB{base: db.Driver(), dsn: sqliteDSN(path, "busy_timeout(10000)&_pragma=foreign_keys(1)")}
	if dbPostgres {
		open = db
		d.pg = v1456DriverOf(t, open)
	} else {
		db.Close()
	}
	db = sql.OpenDB(d)
	t.Cleanup(func() { // what still waits is stored here, not in the database of the next test
		d.fail.Store(nil)
		d.cut.Store(nil)
		finishPendingWrites(5 * time.Second)
	})
	return d
}

func v1454Register(remote, user, code string) (int, string) {
	body, _ := json.Marshal(map[string]string{"username": user, "password": "First-Admin-Passw0rd-1454", "setup_code": code})
	r := httptest.NewRequest("POST", "/api/auth/register", bytes.NewReader(body))
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	apiAuthRegisterHandler(w, r)
	return w.Code, w.Body.String()
}

// The first account becomes the administrator. A database that cannot say how many accounts
// there are must not count as an empty one, whatever the error hits.
func TestV1454RegisterDatabaseError(t *testing.T) {
	d := newV1454DB(t)
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('v1454-boss','x',1,?)`, nowRFC()); err != nil {
		t.Fatal(err)
	}
	users := func() (n int) {
		d.failOn(func(string) bool { return false })
		if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	initSetupCode(os.Getenv("DB_PATH"))
	if code, _ := v1454Register("192.0.2.20:5000", "v1454-late", ""); code != 403 {
		t.Fatalf("healthy database, registration closed: %d", code)
	}

	count := 0
	for name, fail := range map[string]func(q string) bool{
		"every count": func(q string) bool { return strings.Contains(strings.ToUpper(q), "COUNT(*) FROM USERS") },
		"first count": func(q string) bool {
			if strings.Contains(strings.ToUpper(q), "COUNT(*) FROM USERS") {
				count++
				return count == 1
			}
			return false
		},
	} {
		d.failOn(fail)
		code, body := v1454Register("192.0.2.21:5000", "v1454-second", "")
		if n := users(); code != 503 || n != 1 {
			t.Errorf("%s fails: status %d %s, %d accounts", name, code, body, n)
		}
	}

	// The sign-in page is told to come back too, not that this is a first run.
	d.failOn(func(q string) bool { return strings.Contains(strings.ToUpper(q), "COUNT(*) FROM USERS") })
	w := httptest.NewRecorder()
	apiAuthConfigHandler(w, httptest.NewRequest("GET", "/api/auth/config", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "first_run") {
		t.Errorf("sign-in page: %d %s", w.Code, w.Body)
	}
	// A start that could not read the accounts asks for the setup code, should there be none.
	initSetupCode(os.Getenv("DB_PATH"))
	users()
	if !setupCodeRequired(httptest.NewRequest("POST", "/api/auth/register", nil)) {
		t.Error("no setup code after a start without a readable database")
	}
}

func TestV1454FirstRegistrationsAtOnce(t *testing.T) {
	newV1454DB(t)
	initSetupCode(os.Getenv("DB_PATH"))
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("DB_PATH")), setupCodeFile))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	codes := make([]int, 20)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = v1454Register(fmt.Sprintf("192.0.2.%d:5000", 30+i), fmt.Sprintf("v1454-first-%d", i), strings.TrimSpace(string(raw)))
		}()
	}
	wg.Wait()
	var admins, users int
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(is_admin),0) FROM users`).Scan(&users, &admins)
	if admins != 1 || users != 1 {
		t.Fatalf("answers %v: %d accounts, %d administrators", codes, users, admins)
	}
}
