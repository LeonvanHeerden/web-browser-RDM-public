package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// v1458Writes are the statements that need room.
func v1458Writes(q string) bool {
	q = strings.ToUpper(strings.TrimSpace(q))
	return strings.HasPrefix(q, "INSERT") || strings.HasPrefix(q, "UPDATE") || strings.HasPrefix(q, "DELETE")
}

// TestV1458DiskFull: a full disk is called that, for the user who signs in or saves something
// and for whoever watches /healthz, and the note goes when there is room again.
func TestV1458DiskFull(t *testing.T) {
	d := newV1454DB(t)
	initServerSecret()
	srv := newTestServer(t)
	t.Setenv("LISTEN_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	t.Cleanup(func() { setDatabaseFull(false) })
	admin := newTestUser(t, srv, "v1458-full", true)
	health := func() (int, map[string]interface{}) {
		t.Helper()
		var out struct {
			Status string
			Checks map[string]interface{}
		}
		code := admin.jsonDo("GET", "/healthz", nil, &out)
		return code, map[string]interface{}{"status": out.Status, "disk": out.Checks["disk"], "database": out.Checks["database"]}
	}
	if code, h := health(); code != 200 || h["disk"] != "ok" {
		t.Fatalf("healthy: %d %v", code, h)
	}

	d.full.Store(true)
	d.failOn(v1458Writes)
	want := databaseFullMessage()
	if where := map[bool]string{true: "database server", false: "WRM server"}[dbPostgres]; !strings.Contains(want, where) {
		t.Errorf("message %q does not name the %s", want, where)
	}
	for name, do := range map[string]func(out *map[string]interface{}) int{
		"sign in": func(out *map[string]interface{}) int {
			return admin.jsonDo("POST", "/api/auth/login", map[string]string{"username": "v1458-full", "password": "wrong"}, out)
		},
		"save a connection": func(out *map[string]interface{}) int {
			return admin.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "v1458", "host": "192.0.2.1", "port": 22, "protocol": "SSH", "username": "root"}, out)
		},
	} {
		var out map[string]interface{}
		says := map[bool]string{true: "Nothing was changed. " + want + ".", false: want}[name == "save a connection"]
		if code := do(&out); code != 503 || out["error"] != says {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if code, h := health(); code != 503 || h["status"] != "degraded" || h["disk"] != "full" || h["database"] != "ok" {
		t.Errorf("full disk: %d %v", code, h)
	}
	if why := hangCheck(); why != "" { // it would write a dump, which needs room too
		t.Errorf("the watchdog takes a full disk for a freeze: %s", why)
	}

	// One small write that finds a place says nothing while others wait.
	auditLogAs(nil, 0, "system", "test.v1458_full", "", nil)
	databaseHeartbeat(nil)
	if !databaseIsFull() {
		t.Error("not full any more although an audit entry waits for room")
	}

	d.fail.Store(nil)
	finishPendingWrites(10 * time.Second)
	stop := make(chan struct{})
	close(stop)
	runServerHeartbeat(stop) // one beat
	if code, h := health(); code != 200 || h["disk"] != "ok" {
		t.Errorf("room again: %d %v", code, h)
	}

	// The heartbeat finds a full disk by itself, without anybody who tries something.
	d.failOn(v1458Writes)
	runServerHeartbeat(stop)
	if !databaseIsFull() {
		t.Error("the heartbeat does not notice a full disk")
	}
}

func TestV1458DiskFullTexts(t *testing.T) {
	t.Cleanup(func() { setDatabaseFull(false) })
	setDatabaseFull(false)
	for _, code := range []int{400, 500} {
		if msg, got := publicDBError("database or disk is full (13)", code); got != http.StatusServiceUnavailable || msg != databaseFullMessage() {
			t.Errorf("status %d: %d %s", code, got, msg)
		}
	}
	if databaseIsFull() {
		t.Error("a text, which may be somebody's request, turns /healthz red")
	}
	const saved = "The credential is saved, but who may use it is not changed: "
	if msg, _ := publicDBError(saved+databaseDownMessage, 503); msg != saved+databaseDownMessage {
		t.Errorf("%s", msg)
	}
	setDatabaseFull(true)
	if msg, _ := publicDBError(saved+databaseDownMessage, 503); msg != saved+databaseFullMessage() {
		t.Errorf("%s", msg)
	}
}

// TestV1458DatabaseOpenErrors: what to do about a database file that cannot be opened.
func TestV1458DatabaseOpenErrors(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.db")
	run := func(dsn string, statements ...string) error {
		t.Helper()
		d, err := sql.Open("sqlite", dsn)
		if err != nil {
			return err
		}
		defer d.Close()
		d.SetMaxOpenConns(1)
		for _, q := range statements {
			if _, err := d.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}
	if err := run(good, `CREATE TABLE t (a TEXT)`); err != nil {
		t.Fatal(err)
	}
	noDB := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(noDB, []byte(strings.Repeat("no database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"no database", run(noDB, `SELECT * FROM t`), "not a WRM database"},
		{"missing folder", run(filepath.Join(dir, "gone", "wrm.db"), `SELECT 1`, `CREATE TABLE t (a TEXT)`), "folder is missing"},
		{"read-only", run("file:"+good+"?mode=ro", `INSERT INTO t VALUES ('x')`), "may not write there"},
		{"full", run(good, `PRAGMA max_page_count=2`, `INSERT INTO t VALUES (zeroblob(100000))`), "disk is full"},
	} {
		if c.err == nil {
			t.Errorf("%s: no error", c.name)
		} else if got := sqliteOpenHelp(c.err); !strings.Contains(got, c.want) {
			t.Errorf("%s: %v:%s", c.name, c.err, got)
		}
	}
	// The program names the file.
	e := newV1452Env(t)
	if err := os.WriteFile(e.db, []byte(strings.Repeat("no database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := e.main("-lockdown status"); code == 0 || !strings.Contains(out, "The database "+e.db+" cannot be opened") || !strings.Contains(out, "DB_PATH") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// The nodes share one database: with a full disk a load balancer must not take out all of them.
func TestV1458DiskFullWithNodes(t *testing.T) {
	srv := newTestServer(t)
	newLiveNodes(t, true)
	t.Cleanup(func() { setDatabaseFull(false) })
	setDatabaseFull(true)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Status string
		Checks map[string]string
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 || out.Status != "degraded" || out.Checks["disk"] != "full" {
		t.Errorf("%d %+v %v", resp.StatusCode, out, err)
	}
}
