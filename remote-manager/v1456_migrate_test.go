package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// v1456Audit writes entries into the audit log of another database than the one of the tests.
func v1456Audit(t *testing.T, d *sql.DB, key []byte, entries ...auditRow) {
	t.Helper()
	if _, _, err := auditAdd(context.Background(), d, key, auditMark{}, entries...); err != nil {
		t.Fatal(err)
	}
}

func v1456Open(t *testing.T, address string) *sql.DB {
	t.Helper()
	d, err := openPostgres(context.Background(), address, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// TestV1456MigrateRotateExport moves a used SQLite database to PostgreSQL with the real
// commands, rotates the key there, and moves it back into a file.
func TestV1456MigrateRotateExport(t *testing.T) {
	v1456DB(t)
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	key := v1452FileKey(t, e.db+".key")
	e.seed(key)
	address := testPGDatabase(e.db)
	pg := "DB_URL=" + address

	d := e.open()
	d.SetMaxOpenConns(1)
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (11, 'Ana', 'x', 1, '2026-01-01T00:00:00Z'), (17, 'ivo', 'x', 0, '')`,
		`INSERT INTO folders (id, name, user_id) VALUES (3, 'Ž folder', 17)`,
		`INSERT INTO connections (id, name, host, folder_id, user_id) VALUES (805, 'web', 'web.example.com', 3, 17), (900, 'gone', 'x', NULL, 17)`,
		`DELETE FROM connections WHERE id = 900`, // its id must not be used again
		// SQLite takes what it gets: a row without its parent, and an empty text as a number
		`PRAGMA foreign_keys=OFF`,
		`INSERT INTO connection_order (user_id, conn_id, position) VALUES (17, 4242, 1), (17, 805, '')`,
		`PRAGMA foreign_keys=ON`,
	} {
		v1452Exec(t, d, q)
	}
	v1452Exec(t, d, `INSERT INTO connections (id, name, host, notes) VALUES (806, 'odd', 'y', ?)`, "a\x00b\xffc")
	// versions before v14.56.0 stored such a name of a failed sign-in as it came
	v1456Audit(t, d, key, auditRow{ts: nowRFC(), username: "x\x00y\xff", action: "login.failed", details: "{}"},
		auditRow{ts: nowRFC(), username: "ivo", action: "login.ok", details: "{}"})
	before := verifyAuditChainIn(context.Background(), d, key)
	if !before.OK || before.Checked < 2 {
		t.Fatalf("%+v", before)
	}
	d.Close()
	file, _ := os.ReadFile(e.db)

	code, out := e.main("-migrate-to-postgres", pg)
	if code != 0 {
		t.Fatalf("migrate: %d\n%s", code, out)
	}
	if strings.Contains(out, "postgres://") {
		t.Errorf("the address is printed:\n%s", out)
	}
	for _, want := range []string{"checksums of every table match", "The audit log is intact", "connections.notes held", "connection_order"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if now, _ := os.ReadFile(e.db); string(now) != string(file) {
		t.Error("the SQLite file was changed")
	}
	if code, out := e.main("-migrate-to-postgres", pg); code == 0 || !strings.Contains(out, "already holds data") {
		t.Errorf("a second migration: %d\n%s", code, out)
	}

	p := v1456Open(t, address)
	var pos, orders int
	var name, notes string
	if err := p.QueryRow(`SELECT o.position, f.name, (SELECT COUNT(*) FROM connection_order) FROM connections c JOIN folders f ON f.id=c.folder_id JOIN connection_order o ON o.conn_id=c.id WHERE c.id=805`).Scan(&pos, &name, &orders); err != nil || pos != 0 || name != "Ž folder" || orders != 1 {
		t.Errorf("%d %q %d %v", pos, name, orders, err)
	}
	if err := p.QueryRow(`SELECT notes FROM connections WHERE id=806`).Scan(&notes); err != nil || notes != "a␀b\uFFFDc" {
		t.Errorf("%q %v", notes, err)
	}
	insert := func(d *sql.DB, want int64) {
		t.Helper()
		res, err := d.Exec(`INSERT INTO connections (name, host) VALUES ('new', 'z')`)
		if err != nil {
			t.Fatal(err)
		}
		if id, _ := res.LastInsertId(); id != want {
			t.Errorf("the next id is %d, want %d", id, want)
		}
	}
	insert(p, 901)
	if v := verifyAuditChainIn(context.Background(), p, key); !v.OK || v.Checked < before.Checked {
		t.Errorf("audit log after the move: %+v", v)
	}
	r := e.start(pg)
	e.wantReadable("on PostgreSQL", r)
	if r.Check == "" {
		t.Error("the key is not checked")
	}

	// ── a new key ──
	inst, err := lockInstance(address, 0)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := e.run("rotate", pg); code == 0 || !strings.Contains(out, "another WRM server") {
		t.Errorf("rotation while a server runs: %d\n%s", code, out)
	}
	inst.Close(context.Background())
	if code, out := e.run("rotate", pg); code != 0 || strings.Contains(out, "WARNING") {
		t.Fatalf("rotate: %d\n%s", code, out)
	}
	newKey := v1452FileKey(t, e.db+".key")
	if string(newKey) == string(key) {
		t.Fatal("the key did not change")
	}
	var token string
	p.QueryRow(`SELECT password FROM connections WHERE name='v1452-plain'`).Scan(&token)
	if v, err := decryptWith(newKey, token); err != nil || v != "pw-canary" {
		t.Errorf("after the rotation: %v", err)
	}
	r = e.start(pg)
	e.wantReadable("after the rotation", r)

	// ── back into a file ──
	back := newV1452Env(t)
	os.Remove(back.db)
	if code, out := e.main("-export-db "+back.db, pg); code != 0 {
		t.Fatalf("export: %d\n%s", code, out)
	}
	if code, out := e.main("-export-db "+back.db, pg); code == 0 {
		t.Errorf("an existing file was overwritten\n%s", out)
	}
	if fi, err := os.Stat(back.db); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", fi, err)
	}
	for _, f := range []string{".key", ".bitwarden/7/data.json.enc", ".medium/users/7/preferences.enc"} {
		b, err := os.ReadFile(e.db + f)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(back.db+f), 0o700)
		os.WriteFile(back.db+f, b, 0o600)
	}
	back.wantReadable("the exported file", back.start())
	d = back.open()
	insert(d, 902)
	var s string
	if err := d.QueryRow(`PRAGMA integrity_check`).Scan(&s); err != nil || s != "ok" {
		t.Errorf("%s %v", s, err)
	}
	if rows, err := queryStrings(context.Background(), d, `SELECT "table" FROM pragma_foreign_key_check`); err != nil || len(rows) > 0 {
		t.Errorf("foreign keys: %v %v", rows, err)
	}
	if _, err := d.Exec(`DELETE FROM audit_log`); err == nil {
		t.Error("the exported audit log is not append-only")
	}
}

func TestV1456MigrationRefusals(t *testing.T) {
	v1456DB(t)
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	pg := "DB_URL=" + testPGDatabase(e.db)
	refused := func(what, want string, env ...string) {
		t.Helper()
		if code, out := e.main("-migrate-to-postgres", env...); code == 0 || !strings.Contains(out, want) {
			t.Errorf("%s: %d\n%s", what, code, out)
		}
	}
	refused("no address", "DB_URL")
	refused("not PostgreSQL", "postgres://", "DB_URL=mysql://u@localhost/x")
	refused("no TLS", "sslmode", "DB_URL=postgres://u:v1456-pw@db.example.com/x?sslmode=disable")
	refused("no file", "no SQLite database", pg, "DB_PATH="+e.db+".missing")

	d := e.open()
	v1452Exec(t, d, `INSERT INTO server_heartbeat (id, at, host, pid) VALUES (1, ?, 'demo', 1) ON CONFLICT(id) DO UPDATE SET at=excluded.at`, time.Now().UTC().Format(time.RFC3339))
	d.Close()
	refused("WRM runs", "less than a minute ago", pg)
	d = e.open()
	v1452Exec(t, d, `DELETE FROM server_heartbeat`)

	// a changed audit log is copied as it is, and said so
	d.SetMaxOpenConns(1)
	key := v1452FileKey(t, e.db+".key")
	v1456Audit(t, d, key, auditRow{ts: nowRFC(), username: "a", action: "x", details: "{}"}, auditRow{ts: nowRFC(), username: "b", action: "x", details: "{}"})
	v1452Exec(t, d, `DROP TRIGGER IF EXISTS audit_log_no_update`)
	for _, name := range func() []string {
		n, _ := queryStrings(context.Background(), d, `SELECT name FROM sqlite_master WHERE type='trigger' AND tbl_name='audit_log'`)
		return n
	}() {
		v1452Exec(t, d, `DROP TRIGGER `+quoteIdent(name))
	}
	v1452Exec(t, d, `UPDATE audit_log SET username='c' WHERE username='a'`)
	d.Close()
	// the missing key stops it: the logs cannot be compared
	if err := os.Rename(e.db+".key", e.db+".kept"); err != nil {
		t.Fatal(err)
	}
	refused("no key", "encryption key", pg)
	os.Rename(e.db+".kept", e.db+".key")
	if code, out := e.main("-migrate-to-postgres", pg); code != 0 || !strings.Contains(out, "already damaged") {
		t.Errorf("a changed audit log: %d\n%s", code, out)
	}
}
