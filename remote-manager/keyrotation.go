package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

// ─── ENCRYPTION KEY ROTATION (wrm -rotate-encryption-key) ───
//
// Every value that WRM encrypts is "ENC:" + base64, wherever it is stored. The rotation does
// not keep a list of columns: it walks every column of every table and replaces each such
// value, also inside JSON and inside other encrypted values, so a new feature is covered the
// day it is added. The only table it leaves alone is audit_log: its rows are signed and never
// changed (audit.go keeps the earlier signing keys instead).
//
// The database and the key are two places, so the order matters. At every moment the key of
// the database is in <key file> or in <key file>.next, and the check value in the database
// says in which one:
//
//  1. refuse while WRM (or anything else) uses the database; keep it locked until the end
//  2. write the new key to <key file>.next, sync it and read it back
//  3. in ONE transaction: encrypt every value with the new key, keep the audit signing key of
//     the earlier entries, write the audit entry, store the new check value, drop the secret
//     that signs short-lived tokens (a start makes a new one)                      → COMMIT
//  4. keep the old key file as <key file>.old-<id>, move .next to <key file>
//  5. encrypt the files outside the database (Bitwarden and Medium profiles)
//
// Stopped before the commit: the database still uses the old key; .next is ignored. Stopped
// after it: the next start (or the next run of the command) sees that the check value belongs
// to .next and finishes step 4, and step 5 from the previous key that the transaction stored,
// encrypted with the new one.

const (
	keyFileNextSuffix = ".next"
	keyFileOldInfix   = ".old-"

	// previousKeysSetting holds the earlier data keys, encrypted with the current one, until
	// a start has checked that every encrypted file outside the database is converted.
	previousKeysSetting = "encryption_previous_keys"
)

// rotationStep is called between the steps; tests end the process there.
var rotationStep = func(step string) {}

// dbHandle is what *sql.DB, *sql.Conn and *sql.Tx have in common.
type dbHandle interface {
	ExecContext(ctx context.Context, q string, args ...interface{}) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...interface{}) *sql.Row
}

func sqliteDSN(path, pragma string) string {
	if strings.Contains(path, "#") {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "_pragma=" + pragma
}

func hasTable(ctx context.Context, d dbHandle, name string) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return n > 0, err
}

// readInternalSetting is getInternal for any handle, with errors: a value that cannot be read
// must not look like a value that is not there.
func readInternalSetting(ctx context.Context, d dbHandle, key string) (string, error) {
	if ok, err := hasTable(ctx, d, "app_settings"); err != nil || !ok {
		return "", err
	}
	var v string
	err := d.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key=?`, "_"+key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func writeInternalSetting(ctx context.Context, d dbHandle, key, value string) error {
	_, err := d.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, "_"+key, value)
	return err
}

// ─── finding and replacing encrypted values ──────────

// encTokenRe finds an encrypted value inside a longer text (JSON). An empty text encrypts to
// 28 bytes, 38 base64 characters without the padding.
var encTokenRe = regexp.MustCompile(`ENC:[A-Za-z0-9+/]{38,}={0,2}`)

const encPrefix = "ENC:"

// secretWalk reads (newKey nil) or replaces encrypted values.
type secretWalk struct {
	oldKey, newKey []byte
	legacyKey      []byte
	firstOnly      bool // stop at the first value the key opens
	readable       int
	unreadable     map[string]int // table.column → values no known key opens
	where          string
}

var errWalkDone = errors.New("done")

func newSecretWalk(oldKey, newKey []byte) *secretWalk {
	return &secretWalk{oldKey: oldKey, newKey: newKey, legacyKey: legacyDeriveKey(legacyDefaultEncryptionKey), unreadable: map[string]int{}}
}

func (s *secretWalk) unreadableCount() int {
	n := 0
	for _, c := range s.unreadable {
		n += c
	}
	return n
}

func (s *secretWalk) unreadableText() string {
	names := make([]string, 0, len(s.unreadable))
	for k := range s.unreadable {
		names = append(names, k)
	}
	sort.Strings(names)
	for i, k := range names {
		names[i] = fmt.Sprintf("%s (%d)", k, s.unreadable[k])
	}
	return strings.Join(names, ", ")
}

// text replaces every encrypted value in v, also one inside the plain text of another.
func (s *secretWalk) text(v string, depth int) (string, error) {
	if !strings.Contains(v, encPrefix) {
		return v, nil
	}
	var failed error
	out := encTokenRe.ReplaceAllStringFunc(v, func(tok string) string {
		if failed != nil {
			return tok
		}
		r, err := s.token(tok, depth)
		if err != nil {
			failed = err
			return tok
		}
		return r
	})
	return out, failed
}

func (s *secretWalk) token(tok string, depth int) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(tok[len(encPrefix):])
	if err != nil || len(raw) < 28 {
		return tok, nil // text that only looks like an encrypted value
	}
	plain, err := decryptWith(s.oldKey, tok)
	if err != nil {
		// A value with the public default key of old versions is converted at the next start
		// (migrateStoredSecrets); it says nothing about the current key.
		if _, err := decryptWith(s.legacyKey, tok); err != nil {
			s.unreadable[s.where]++
		}
		return tok, nil
	}
	s.readable++
	if s.newKey == nil {
		if s.firstOnly {
			return tok, errWalkDone
		}
		return tok, nil
	}
	if depth < 4 {
		if plain, err = s.text(plain, depth+1); err != nil {
			return tok, err
		}
	}
	return encryptWith(s.newKey, plain)
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// rotationSkipsTable: audit rows are signed, append-only and hold no encrypted values.
func rotationSkipsTable(name string) bool { return name == "audit_log" }

// database walks every column of every table.
func (s *secretWalk) database(ctx context.Context, d dbHandle) error {
	tables, err := queryStrings(ctx, d, `SELECT name FROM sqlite_master WHERE type='table' AND substr(name,1,7) != 'sqlite_' ORDER BY name`)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if rotationSkipsTable(t) {
			continue
		}
		if err := s.table(ctx, d, t); err != nil {
			if errors.Is(err, errWalkDone) {
				return nil
			}
			return fmt.Errorf("table %s: %w", t, err)
		}
	}
	return nil
}

// encryptableColumn is a column that may hold encrypted values, and the condition that a row
// has one.
type encryptableColumn struct{ Name, Has string }

func encryptableColumns(ctx context.Context, d dbHandle, table string) ([]encryptableColumn, error) {
	cols, err := queryStrings(ctx, d, `SELECT name || ' ' || type FROM pragma_table_xinfo(?) WHERE hidden=0 ORDER BY cid`, table)
	if err != nil {
		return nil, err
	}
	pg := isPostgres(ctx, d)
	var out []encryptableColumn
	for _, c := range cols {
		name, typ, _ := strings.Cut(c, " ")
		// Columns are dynamically typed in SQLite, so every column is searched, as bytes.
		has := `instr(CAST(` + quoteIdent(name) + ` AS BLOB), x'454E433A') > 0`
		if pg {
			switch dbColumnKind(typ) {
			case 't':
				has = `strpos(` + quoteIdent(name) + `, 'ENC:') > 0`
			case 'b':
				has = `position(x'454E433A' IN ` + quoteIdent(name) + `) > 0`
			default:
				continue
			}
		}
		out = append(out, encryptableColumn{name, has})
	}
	return out, nil
}

func (s *secretWalk) table(ctx context.Context, d dbHandle, table string) error {
	cols, err := encryptableColumns(ctx, d, table)
	if err != nil || len(cols) == 0 {
		return err
	}
	has, sel := make([]string, len(cols)), make([]string, len(cols))
	for i, c := range cols {
		has[i] = c.Has
		sel[i] = `CASE WHEN ` + c.Has + ` THEN ` + quoteIdent(c.Name) + ` END`
	}
	rowID, byID := `rowid`, `rowid=?`
	if isPostgres(ctx, d) {
		rowID, byID = `ctid::text`, `ctid=?::tid`
	}
	// #nosec G202 -- table and column names come from the schema and are quoted
	ids, err := queryStrings(ctx, d, `SELECT `+rowID+` FROM `+quoteIdent(table)+` WHERE `+strings.Join(has, ` OR `))
	if err != nil || len(ids) == 0 {
		return err
	}
	// Append-only tables (file_edits) refuse UPDATE through a trigger. The text of such a row
	// does not change here, only its encryption, so the triggers are taken off and put back
	// unchanged in the same transaction.
	var triggers []string
	if s.newKey != nil {
		names, err := queryStrings(ctx, d, `SELECT name FROM sqlite_master WHERE type='trigger' AND tbl_name=? ORDER BY name`, table)
		if err != nil {
			return err
		}
		if triggers, err = queryStrings(ctx, d, `SELECT sql FROM sqlite_master WHERE type='trigger' AND tbl_name=? ORDER BY name`, table); err != nil {
			return err
		}
		for _, n := range names {
			if _, err := d.ExecContext(ctx, `DROP TRIGGER `+quoteIdent(n)); err != nil {
				return err
			}
		}
	}
	// #nosec G202 -- table and column names come from the schema and are quoted
	read := `SELECT ` + strings.Join(sel, `, `) + ` FROM ` + quoteIdent(table) + ` WHERE ` + byID
	for _, id := range ids {
		vals, dest := make([]interface{}, len(cols)), make([]interface{}, len(cols))
		for i := range cols {
			dest[i] = &vals[i]
		}
		if err := d.QueryRowContext(ctx, read, id).Scan(dest...); err != nil {
			return err
		}
		var set []string
		var args []interface{}
		for i, c := range cols {
			blob, isBlob := vals[i].([]byte)
			old, isText := vals[i].(string)
			if isBlob {
				old = string(blob)
			} else if !isText {
				continue
			}
			s.where = table + "." + c.Name
			next, err := s.text(old, 0)
			if err != nil {
				return err
			}
			if next == old {
				continue
			}
			set = append(set, quoteIdent(c.Name)+`=?`)
			if isBlob {
				args = append(args, []byte(next))
			} else {
				args = append(args, next)
			}
		}
		if len(set) == 0 {
			continue
		}
		// #nosec G202 -- table and column names come from the schema and are quoted
		if _, err := d.ExecContext(ctx, `UPDATE `+quoteIdent(table)+` SET `+strings.Join(set, `, `)+` WHERE `+byID, append(args, id)...); err != nil {
			return err
		}
	}
	for _, q := range triggers {
		if _, err := d.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func queryStrings(ctx context.Context, d dbHandle, q string, args ...interface{}) ([]string, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// keyOpensDatabase returns an error when the database has encrypted values and key opens
// none of them.
func keyOpensDatabase(ctx context.Context, d dbHandle, key []byte) error {
	s := newSecretWalk(key, nil)
	s.firstOnly = true
	if err := s.database(ctx, d); err != nil {
		return err
	}
	if s.readable == 0 && s.unreadableCount() > 0 {
		return errors.New("it does not open the encrypted values of this database")
	}
	return nil
}

// ─── encrypted files outside the database ────────────

// encryptedFileKinds are the files WRM encrypts with the data key: root/<user id>/name. A
// test compares them with the code that writes such files.
func encryptedFileKinds() []struct{ root, name string } {
	return []struct{ root, name string }{
		{filepath.Dir(bitwardenDir(1)), "data.json.enc"},
		{filepath.Dir(mediumUserDir(1)), "preferences.enc"},
	}
}

// convertEncryptedFiles encrypts these files with key. A file that key already opens is left
// alone, so the step can be repeated.
func convertEncryptedFiles(key []byte, previous [][]byte) (converted int, unreadable []string, err error) {
	for _, kind := range encryptedFileKinds() {
		dirs, derr := os.ReadDir(kind.root)
		if derr != nil && !os.IsNotExist(derr) {
			err = errors.Join(err, derr)
		}
		for _, dir := range dirs {
			f := filepath.Join(kind.root, dir.Name(), kind.name)
			ok, ferr := convertEncryptedFile(f, key, previous)
			switch {
			case errors.Is(ferr, errUnknownKey):
				unreadable = append(unreadable, f)
			case ferr != nil && !os.IsNotExist(ferr) && dir.IsDir():
				err = errors.Join(err, ferr)
			case ferr == nil && ok:
				converted++
				rotationStep("file")
			}
		}
	}
	return converted, unreadable, err
}

// filesStartingWith lists path+suffix+anything (without the pattern rules of a glob).
func filesStartingWith(prefix string) []string {
	var out []string
	entries, _ := os.ReadDir(filepath.Dir(prefix))
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), filepath.Base(prefix)) {
			out = append(out, filepath.Join(filepath.Dir(prefix), e.Name()))
		}
	}
	return out
}

var errUnknownKey = errors.New("encrypted with an unknown key")

func convertEncryptedFile(path string, key []byte, previous [][]byte) (bool, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- profile file in the WRM data directory
	if err != nil {
		return false, err
	}
	v := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(v, encPrefix) {
		return false, nil
	}
	if _, err := decryptWith(key, v); err == nil {
		return false, nil
	}
	for _, k := range previous {
		plain, err := decryptWith(k, v)
		if err != nil {
			continue
		}
		enc, err := encryptWith(key, plain)
		if err != nil {
			return false, err
		}
		tmp := path + ".rekey"
		if err := writeKeyFile(tmp, []byte(enc), path); err != nil {
			return false, err
		}
		return true, replaceFile(tmp, path)
	}
	return false, errUnknownKey
}

// finishEncryptedFiles runs at every start: when a rotation left earlier keys, it converts
// what is left and then forgets them.
func finishEncryptedFiles() {
	enc, err := readInternalSetting(context.Background(), db, previousKeysSetting)
	if err != nil || enc == "" {
		return
	}
	previous, err := decodePreviousKeys(encryptionKey, enc)
	if err != nil {
		log.Printf("Encryption key rotation: the record of the previous key cannot be read: %v", err)
		return
	}
	n, unreadable, err := convertEncryptedFiles(encryptionKey, previous)
	if err != nil {
		log.Printf("Encryption key rotation: some files could not be converted, trying again at the next start: %v", err)
		return
	}
	if len(unreadable) > 0 {
		log.Printf("WARNING: %d encrypted file(s) cannot be opened with the current or the previous key: %s", len(unreadable), strings.Join(unreadable, ", "))
	}
	if n > 0 {
		log.Printf("Encryption key rotation: converted %d file(s)", n)
	}
	waits, err := nodesWithOldFiles(enc)
	if err != nil {
		log.Printf("Encryption key rotation: %v", err)
		return
	}
	if len(waits) > 0 {
		log.Printf("Encryption key rotation: the previous key is kept until these nodes have started once and converted their files: %s", strings.Join(waits, ", "))
		return
	}
	if _, err := db.Exec(`DELETE FROM app_settings WHERE key IN (?,?)`, "_"+previousKeysSetting, "_"+previousDoneSetting); err != nil {
		log.Printf("Encryption key rotation: %v", err)
	}
}

// previousDoneSetting lists the nodes whose files are converted. The files are on the disk of each
// node, and the first one that starts after a rotation must not forget the key the others need.
const previousDoneSetting = "encryption_previous_done"

// nodesWithOldFiles records that the files of this node are converted, and returns the nodes that
// have not started since the rotation. enc is the record of the previous keys.
func nodesWithOldFiles(enc string) (waits []string, err error) {
	if !clusterOn() {
		return nil, nil
	}
	var done struct {
		For   string   `json:"for"` // the rotation
		Nodes []string `json:"nodes"`
	}
	id := sha256Hex(enc)[:16]
	if err := changeInternal(previousDoneSetting, func(old string) (string, error) {
		if json.Unmarshal([]byte(old), &done); done.For != id {
			done.For, done.Nodes = id, nil
		}
		if me := clusterNodeName(); !slices.Contains(done.Nodes, me) {
			done.Nodes = append(done.Nodes, me)
		}
		return string(jsonMarshal(done)), nil
	}); err != nil {
		return nil, err
	}
	err = eachRow(`SELECT name FROM cluster_nodes ORDER BY name`, func(row rowScanner) error {
		var name string
		err := row.Scan(&name)
		if !slices.Contains(done.Nodes, name) {
			waits = append(waits, name)
		}
		return err
	})
	return waits, err
}

func decodePreviousKeys(key []byte, enc string) ([][]byte, error) {
	if enc == "" {
		return nil, nil
	}
	plain, err := decryptWith(key, enc)
	if err != nil {
		return nil, err
	}
	var list []string
	if err := json.Unmarshal([]byte(plain), &list); err != nil {
		return nil, err
	}
	out := make([][]byte, 0, len(list))
	for _, h := range list {
		k, err := hex.DecodeString(h)
		if err != nil || len(k) != 32 {
			return nil, errors.New("not a list of keys")
		}
		out = append(out, k)
	}
	return out, nil
}

// ─── key files ───────────────────────────────────────

// writeKeyFile creates path (replacing a leftover) with the access of like, and syncs it.
func writeKeyFile(path string, data []byte, like string) error {
	return writeSyncedFile(path, data, like, copyFileAccess)
}

// writeNewKeyFile is writeKeyFile for a key that replaces no file: readable only by the
// account that owns the database.
func writeNewKeyFile(path string, data []byte, dbPath string) error {
	return writeSyncedFile(path, data, dbPath, copyFileOwner)
}

func writeSyncedFile(path string, data []byte, like string, copyAccess func(src, dst string) error) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) { // #nosec G703 -- leftover of an earlier run next to the key file
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 G703 -- key file location of this installation
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if _, serr := os.Stat(like); serr == nil { // #nosec G703 -- key or database file of this installation
			err = copyAccess(like, path)
		}
	}
	if err == nil {
		err = syncDir(filepath.Dir(path))
	}
	if err != nil {
		os.Remove(path) // #nosec G703 -- file created above
	}
	return err
}

func replaceFile(from, to string) error {
	if err := os.Rename(from, to); err != nil { // #nosec G703 -- key file location of this installation
		return err
	}
	return syncDir(filepath.Dir(to))
}

// promoteKeyFile keeps the present key file as path.old-<id> and moves path.next to path.
// path itself exists at every moment.
func promoteKeyFile(path string) (kept string, err error) {
	old, err := os.ReadFile(path) // #nosec G304 G703 -- key file of this installation
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err == nil {
		kept = path + keyFileOldInfix + sha256Hex(string(old))[:8]
		if have, rerr := os.ReadFile(kept); rerr != nil || !bytes.Equal(have, old) { // #nosec G304 G703 -- name derived from the key file
			if err := writeKeyFile(kept, old, path); err != nil {
				return "", fmt.Errorf("keep the previous key file: %w", err)
			}
		}
	}
	rotationStep("old-kept")
	return kept, replaceFile(path+keyFileNextSuffix, path)
}

// finishKeyFile finishes an interrupted rotation when the key is loaded. A failure is not
// fatal: the key is known and stays in .next.
func finishKeyFile(path string) {
	kept, err := promoteKeyFile(path)
	if err != nil {
		log.Printf("WARNING: the encryption key of an interrupted rotation is in %s and could not be moved to %s: %v. Do not delete it; move it by hand.", path+keyFileNextSuffix, path, err) // #nosec G706 -- key file path of the operator, never request data
		return
	}
	log.Printf("Finished an interrupted encryption key rotation: %s holds the new key%s", path, map[bool]string{true: ", the previous one is kept in " + kept}[kept != ""]) // #nosec G706 -- key file path of the operator, never request data
}

// keptKeyFile finds the kept earlier key file with a check value.
func keptKeyFile(check string) string {
	paths := append(generatedKeyCandidates(resolveDBPath()), wrappedKeyPath())
	if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
		paths = append(paths, p)
	}
	for _, p := range paths {
		for _, f := range filesStartingWith(followLink(p) + keyFileOldInfix) {
			if w, err := readWrappedKey(f); err == nil && w.KeyCheck == check {
				return f
			}
			for _, decode := range []bool{true, false} {
				if k, err := readPlainKey(f, decode); err == nil && k != nil && keyFits(check, k.Key) {
					return f
				}
			}
		}
	}
	return ""
}

// checkReplaceable replaces path with a copy of itself. A file that is mounted on its own (a
// container secret) refuses this; that must be known before the database changes.
func checkReplaceable(path string) error {
	b, err := os.ReadFile(path) // #nosec G304 G703 -- key file of this installation
	if err != nil {
		return err
	}
	tmp := path + ".check"
	if err := writeKeyFile(tmp, b, path); err != nil {
		return err
	}
	if err := replaceFile(tmp, path); err != nil {
		os.Remove(tmp) // #nosec G703 -- file written above
		return err
	}
	return nil
}

// ─── the command ─────────────────────────────────────

// lockDatabaseForRotation opens the database alone. A WRM that runs on it holds a shared lock
// for as long as it has a connection, so the exclusive lock fails; the heartbeat also finds
// one on another host or in another container, where file locks may not be visible.
func lockDatabaseForRotation(ctx context.Context, dbPath string) (*sql.DB, *sql.Conn, error) {
	d, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*sql.DB, *sql.Conn, error) {
		d.Close()
		return nil, nil, err
	}
	conn, err := d.Conn(ctx)
	if err != nil {
		return fail(err)
	}
	fail = func(err error) (*sql.DB, *sql.Conn, error) {
		conn.Close() // before d, which leaves a connection in use open
		d.Close()
		return nil, nil, err
	}
	for _, q := range []string{
		`PRAGMA busy_timeout=2000`,
		`PRAGMA locking_mode=EXCLUSIVE`, // keep the lock between transactions, until Close
		`BEGIN EXCLUSIVE`,
		`ROLLBACK`,
		`PRAGMA synchronous=FULL`,
		`PRAGMA secure_delete=ON`, // overwrite the values that were encrypted with the old key
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			if strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "BUSY") {
				return fail(fmt.Errorf("WRM (or another program) is using the database %s; stop the WRM service first", dbPath))
			}
			return fail(fmt.Errorf("%s: %w", dbPath, err))
		}
	}
	if err := noRecentHeartbeat(ctx, conn); err != nil {
		return fail(err)
	}
	return d, conn, nil
}

// noRecentHeartbeat returns an error while a WRM server uses the database, or did a moment ago.
func noRecentHeartbeat(ctx context.Context, d dbHandle) error {
	if ok, err := hasTable(ctx, d, "server_heartbeat"); err != nil || !ok {
		return err
	}
	var at, host string
	var pid any
	err := d.QueryRowContext(ctx, `SELECT at, host, pid FROM server_heartbeat WHERE id=1`).Scan(&at, &host, &pid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if ts, terr := time.Parse(time.RFC3339, at); err == nil && terr == nil && time.Since(ts) < time.Minute {
		return fmt.Errorf("WRM was running on this database less than a minute ago (%s, process %v); stop it. After a crash, wait a minute and try again", host, pid)
	}
	return nil
}

// lockForKeyChange opens the database of this environment, SQLite or PostgreSQL, for a command
// that must be alone with it.
func lockForKeyChange(ctx context.Context) (conn *sql.Conn, closeAll func(), err error) {
	if raw := databaseURL(); raw != "" {
		d, conn, free, err := lockPostgresForRotation(ctx, raw)
		if err != nil {
			return nil, nil, err
		}
		return conn, func() { conn.Close(); d.Close(); free() }, nil
	}
	dbPath := resolveDBPath()
	if _, err := os.Stat(dbPath); err != nil { // #nosec G703 -- operator-supplied DB_PATH
		return nil, nil, fmt.Errorf("no database at %s (set DB_PATH, or use -env-file with the environment of the service): %v", dbPath, err)
	}
	d, conn, err := lockDatabaseForRotation(ctx, dbPath)
	if err != nil {
		return nil, nil, err
	}
	return conn, func() { conn.Close(); d.Close() }, nil
}

func rotateEncryptionKeyCLI(out io.Writer) error {
	ctx := context.Background()
	dbPath := resolveDBPath()
	conn, closeAll, err := lockForKeyChange(ctx)
	if err != nil {
		return err
	}
	defer closeAll()
	check, err := storedKeyCheck(ctx, conn)
	if err != nil {
		return err
	}
	cur, err := loadDataKey(check, keyLoadOptions{attempts: keystoreAttempts}) // also finishes an interrupted rotation
	if err != nil {
		return err
	}
	if cur == nil {
		return errors.New("no encryption key was found; run the command with the environment of the service (wrm -env-file FILE -rotate-encryption-key)")
	}

	// 1. The new key, durable and checked, before the database changes.
	newKey := make([]byte, 32)
	if _, err := rand.Read(newKey); err != nil {
		return err
	}
	target, data, err := newKeyFile(cur, newKey)
	if err != nil {
		return err
	}
	like, write := target, writeKeyFile
	if _, err := os.Stat(target); err == nil { // #nosec G703 -- key file of this installation
		if err := checkReplaceable(target); err != nil {
			return fmt.Errorf("the key file %s cannot be replaced, nothing was changed: %w. Mount its folder writable for this command, or move the key to a file WRM can write", target, err)
		}
	} else {
		like, write = dbPath, writeNewKeyFile
	}
	next := target + keyFileNextSuffix
	if err := write(next, data, like); err != nil {
		return fmt.Errorf("the new key could not be written to %s, nothing was changed: %w", next, err)
	}
	drop := func() { os.Remove(next) } // #nosec G703 -- file written above, not used by the database
	if err := verifyKeyFile(cur, next, newKey); err != nil {
		drop()
		return fmt.Errorf("the new key could not be read back from %s, nothing was changed: %w", next, err)
	}
	rotationStep("key-written")

	// 2. Everything in the database, in one transaction.
	if _, err := conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
		drop()
		return err
	}
	walk := newSecretWalk(cur.Key, newKey)
	if err := rotateDatabase(ctx, conn, walk, cur); err != nil {
		if _, rerr := conn.ExecContext(ctx, `ROLLBACK`); rerr == nil {
			drop()
		}
		return fmt.Errorf("nothing was changed: %w", err)
	}
	rotationStep("before-commit")
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		// The outcome is in the database, not in this error: .next stays, and the next start
		// or run decides by the check value.
		return fmt.Errorf("the transaction could not be committed: %w. Keep %s and run the command again", err, next)
	}
	rotationStep("committed")

	// 3. The key file, 4. the files outside the database. Both are repeatable at the next start.
	kept, err := promoteKeyFile(target)
	if err != nil {
		return fmt.Errorf("the database uses the new key, but the key file could not be moved: %w. The key is in %s: do not delete it. WRM finds it there; move it to %s", err, next, target)
	}
	rotationStep("promoted")
	files, unreadable, ferr := convertEncryptedFiles(newKey, [][]byte{cur.Key})

	fmt.Fprintf(out, "The encryption key was rotated: %d value(s) in the database and %d file(s) use the new key.\n", walk.readable, files)
	fmt.Fprintf(out, "  Key:          %s\n", target)
	if kept != "" {
		fmt.Fprintf(out, "  Previous key: %s\n", kept)
		fmt.Fprintf(out, "                Only database backups from before now need it. Move it off this server; WRM does not delete it.\n")
	}
	if cur.Kind == keyKindEnvironment {
		fmt.Fprintf(out, "  ENCRYPTION_KEY in the environment is the previous key now: remove it. WRM reads the new key from the file above.\n")
	}
	if n := walk.unreadableCount(); n > 0 {
		fmt.Fprintf(out, "WARNING: %d value(s) could not be opened with the previous key either and were left unchanged: %s. Enter them again.\n", n, walk.unreadableText())
	}
	if len(unreadable) > 0 {
		fmt.Fprintf(out, "WARNING: files that could not be opened with the previous key: %s\n", strings.Join(unreadable, ", "))
	}
	if ferr != nil {
		fmt.Fprintf(out, "NOTE: some files could not be converted now; WRM tries again when it starts: %v\n", ferr)
	}
	if databaseURL() != "" {
		fmt.Fprintf(out, "NOTE: PostgreSQL keeps the values that were encrypted with the previous key in its files until VACUUM ran, in its write-ahead log and in backups.\n")
	}
	if os.Getenv(clusterNodeEnv) != "" {
		fmt.Fprintf(out, "NOTE: every WRM node needs the new key: copy it to the other nodes (ENCRYPTION_KEY_FILE, or the wrapped key file of the key store) before you start them.\n")
	}
	fmt.Fprintf(out, "Start WRM again, then make a new backup of the database and, apart from it, of the key.\n")
	return nil
}

// newKeyFile returns where the new key goes and the content of that file.
func newKeyFile(cur *dataKey, newKey []byte) (string, []byte, error) {
	if cur.Kind == keyKindKeystore {
		c, err := keystoreFromEnv()
		if err != nil {
			return "", nil, err
		}
		data, err := c.wrap(newKey)
		if err != nil {
			return "", nil, fmt.Errorf("the key store did not wrap the new key: %w", err)
		}
		return followLink(c.Wrapped), data, nil
	}
	content := []byte(hex.EncodeToString(newKey) + "\n")
	path, protect := cur.Path, cur.protected
	if cur.Kind == keyKindEnvironment {
		path, _ = generatedKeyPaths(resolveDBPath(), systemServiceActive())
		protect = runtime.GOOS == "windows" && os.Getenv("ENCRYPTION_KEY_DPAPI") == "1"
	}
	if protect {
		var err error
		if content, err = encodeEncryptionKeyFile(content, true); err != nil {
			return "", nil, err
		}
	}
	return followLink(path), content, nil
}

// followLink returns the file behind a symbolic link, so a rename replaces the key and not
// the link to it. A path that does not exist (yet) is returned unchanged.
func followLink(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func verifyKeyFile(cur *dataKey, path string, want []byte) error {
	var got []byte
	if cur.Kind == keyKindKeystore {
		c, err := keystoreFromEnv()
		if err != nil {
			return err
		}
		w, err := readWrappedKey(path)
		if err != nil {
			return err
		}
		if got, err = c.unwrap(w, keystoreAttempts); err != nil {
			return err
		}
	} else {
		k, err := readPlainKey(path, true)
		if err != nil {
			return err
		}
		if k != nil {
			got = k.Key
		}
	}
	if !bytes.Equal(got, want) {
		return errors.New("the file holds another key")
	}
	return nil
}

// rotateDatabase does everything that belongs to the transaction.
func rotateDatabase(ctx context.Context, d dbHandle, walk *secretWalk, cur *dataKey) error {
	for _, t := range []string{"app_settings", "audit_log"} {
		if ok, err := hasTable(ctx, d, t); err != nil || !ok {
			return errors.Join(err, errors.New("this is not a database of this WRM version; start WRM once first"))
		}
	}
	if err := walk.database(ctx, d); err != nil {
		return err
	}
	if walk.readable == 0 && walk.unreadableCount() > 0 {
		return fmt.Errorf("the key from %s opens none of the encrypted values in this database; run the command with the environment of the service (wrm -env-file FILE -rotate-encryption-key)", cur.Source)
	}
	// The signing secret lies in the database in plain, so whoever had the database has it too.
	// WRM makes a new one at the next start; only tokens that live for minutes depend on it.
	if _, err := d.ExecContext(ctx, `DELETE FROM app_settings WHERE key IN ('_server_secret', '_`+keyIDSetting+`')`); err != nil {
		return err
	}
	// The walk has already encrypted an earlier record with the new key.
	enc, err := readInternalSetting(ctx, d, previousKeysSetting)
	if err != nil {
		return err
	}
	previous, err := decodePreviousKeys(walk.newKey, enc)
	if err != nil {
		return fmt.Errorf("the record of the previous keys: %w", err)
	}
	list := []string{}
	for _, k := range append(previous, walk.oldKey) {
		list = append(list, hex.EncodeToString(k))
	}
	if enc, err = encryptWith(walk.newKey, string(jsonMarshal(list))); err != nil {
		return err
	}
	if err := writeInternalSetting(ctx, d, previousKeysSetting, enc); err != nil {
		return err
	}
	if err := writeInternalSetting(ctx, d, keyCheckSetting, keyCheckValue(walk.newKey)); err != nil {
		return err
	}
	return auditKeyRotated(ctx, d, walk.oldKey, walk.newKey, map[string]interface{}{
		"source": cur.Kind, "values": walk.readable, "unreadable": walk.unreadableCount()})
}
