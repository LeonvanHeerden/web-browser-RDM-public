package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// v1458CommitDB is a second handle on the database of the tests whose next COMMIT can go wrong
// the way a broken connection makes it go wrong: with an error, after the database has done it
// (the answer got lost) or without.
type v1458CommitDB struct {
	base driver.Driver
	open func(ctx context.Context) (driver.Conn, error)
	next atomic.Pointer[func(commit, rollback func() error) error]
	hits atomic.Int32
}

func (d *v1458CommitDB) Driver() driver.Driver { return d.base }
func (d *v1458CommitDB) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := d.open(ctx)
	if err != nil {
		return nil, err
	}
	return v1458CommitConn{c.(sqliteConn), d}, nil
}

type v1458CommitConn struct {
	sqliteConn
	d *v1458CommitDB
}

func (c v1458CommitConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	tx, err := c.sqliteConn.BeginTx(ctx, o)
	if err != nil {
		return nil, err
	}
	return v1458CommitTx{tx, c.d}, nil
}

type v1458CommitTx struct {
	driver.Tx
	d *v1458CommitDB
}

func (t v1458CommitTx) Commit() error {
	if f := t.d.next.Swap(nil); f != nil {
		t.d.hits.Add(1)
		return (*f)(t.Tx.Commit, t.Tx.Rollback)
	}
	return t.Tx.Commit()
}

var errV1458ConnLost = errors.New(pgConnectionFailed + ": conn closed")

func (d *v1458CommitDB) loseAnswer() {
	f := func(commit, _ func() error) error { commit(); return errV1458ConnLost }
	d.next.Store(&f)
}

func (d *v1458CommitDB) loseCommit() {
	f := func(_, rollback func() error) error { rollback(); return errV1458ConnLost }
	d.next.Store(&f)
}

func v1458SwapCommitDB(t *testing.T) *v1458CommitDB {
	t.Helper()
	d := &v1458CommitDB{base: db.Driver()}
	if dbPostgres {
		d.open = v1456DriverOf(t, db).Connect
	} else {
		var seq int
		var name, path string
		if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
			t.Fatal(err)
		}
		dsn := sqliteDSN(path, "busy_timeout(10000)&_pragma=foreign_keys(1)")
		d.open = func(context.Context) (driver.Conn, error) { return d.base.Open(dsn) }
	}
	saved, own := db, sql.OpenDB(d)
	db = own
	t.Cleanup(func() {
		waitDBUnused(t)
		db = saved
		if !dbPostgres { // on PostgreSQL both handles share the connections
			own.Close()
		}
	})
	return d
}

// v1458SecondStorage adds an empty storage and returns it as the target of a move.
func v1458SecondStorage(e *fileEnv) Storage {
	e.t.Helper()
	stub := &fileStub{s3Stub: newS3Stub(e.t, "second-bucket", "AKIAFILES", "files-secret-value")}
	s3 := httptest.NewServer(stub)
	e.t.Cleanup(s3.Close)
	stub.url = s3.URL
	s, err := loadFileStorage(e.addStorage(e.admin.userID, "second", s3.URL, "second-bucket", "team"))
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := updateFileState(func(st *fileStorageState) { st.pin(s.ID, backupTargetPrint(s)) }); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// A recording that is moved from one storage to another has no other copy than its object. When the
// connection to the database breaks at the COMMIT, either the old object or the new one is the
// recording, and WRM must not give up that one.
func TestV1458MoveSurvivesLostCommit(t *testing.T) {
	for _, c := range []struct {
		name string
		lose func(*v1458CommitDB)
		done bool
	}{
		{"the answer is lost", (*v1458CommitDB).loseAnswer, true},
		{"the commit is lost", (*v1458CommitDB).loseCommit, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newFileEnv(t, "commit-"+map[bool]string{true: "answer", false: "undone"}[c.done])
			e.enable()
			r := e.record("the only copy\r\n")
			e.tick()
			if exists(r.local()) {
				t.Fatal("the recording is still on the local disk")
			}
			target := v1458SecondStorage(e)
			d := v1458SwapCommitDB(t)
			fileStep = func(s string) {
				if s == "verified" {
					c.lose(d)
				}
			}
			err := restoreObject(context.Background(), target, fileKindRecording, r.rel)
			fileStep = func(string) {}
			if d.hits.Load() != 1 {
				t.Fatalf("%d commits were cut", d.hits.Load())
			}
			if (err == nil) != c.done {
				t.Errorf("restoreObject: %v", err)
			}
			e.wantPlays("after the lost commit", r)
			o, found, ferr := fileObjectFor(fileKindRecording, r.rel)
			if ferr != nil || !found || (o.StorageID == target.ID) != c.done {
				t.Errorf("the recording is in storage %d (found %v, %v), target %d", o.StorageID, found, ferr, target.ID)
			}
			// The other object is given up, not both.
			var left int
			db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE ref=? AND file_key != ''`, r.rel).Scan(&left)
			if left != 1 {
				t.Errorf("%d objects with a key", left)
			}
		})
	}
}

// While the database does not say how the upload ended, nothing is given up.
func TestV1458LostCommitWithoutDatabase(t *testing.T) {
	e := newFileEnv(t, "commit-down")
	e.enable()
	r := e.record("the only copy, once more\r\n")
	e.tick()
	target := v1458SecondStorage(e)
	d := v1458SwapCommitDB(t)
	down := v1458Outage(t, d)
	fileStep = func(s string) {
		if s == "verified" {
			f := func(commit, _ func() error) error { commit(); down.Store(true); return errV1458ConnLost }
			d.next.Store(&f)
		}
	}
	err := restoreObject(context.Background(), target, fileKindRecording, r.rel)
	fileStep = func(string) {}
	down.Store(false)
	if err == nil || !strings.Contains(err.Error(), pgConnectionFailed) {
		t.Errorf("restoreObject: %v", err)
	}
	e.wantPlays("after the outage", r)
}

// v1458Outage makes every statement on d fail while the returned switch is on.
func v1458Outage(t *testing.T, d *v1458CommitDB) *atomic.Bool {
	t.Helper()
	var down atomic.Bool
	open := d.open
	d.open = func(ctx context.Context) (driver.Conn, error) {
		c, err := open(ctx)
		if err != nil {
			return nil, err
		}
		return v1458DownConn{c.(sqliteConn), &down}, nil
	}
	db.SetMaxIdleConns(0) // the connections made before the switch existed go away
	return &down
}

type v1458DownConn struct {
	sqliteConn
	down *atomic.Bool
}

func (c v1458DownConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	if c.down.Load() {
		return nil, errV1458ConnLost
	}
	return c.sqliteConn.QueryContext(ctx, q, a)
}

func (c v1458DownConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	if c.down.Load() {
		return nil, errV1458ConnLost
	}
	return c.sqliteConn.ExecContext(ctx, q, a)
}
