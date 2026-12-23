package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// ─── COPYING BETWEEN SQLITE AND POSTGRESQL (v14.56.0, plan A5a) ─
//
// wrm -migrate-to-postgres copies the SQLite file into an empty PostgreSQL database, in one
// transaction. Rows, a checksum of every table and the hash chain of the audit log are compared
// before it is committed; the SQLite file is only read.
//
// The other direction makes a SQLite file from PostgreSQL. It is the way back
// (wrm -export-db FILE) and what an encrypted backup of WRM on PostgreSQL holds, so
// wrm -restore and wrm -restore-test work the same for both.

type dbColumn struct {
	Name     string
	Kind     byte // 'i'nteger, 't'ext, 'r'eal, 'b'lob
	Nullable bool
}

func dbColumnKind(typ string) byte {
	switch t := strings.ToLower(typ); {
	case strings.Contains(t, "int") || t == "boolean":
		return 'i'
	case t == "real" || strings.HasPrefix(t, "double"):
		return 'r'
	case t == "blob" || t == "bytea":
		return 'b'
	}
	return 't'
}

// dbTables reads the tables and columns of either database.
func dbTables(ctx context.Context, d dbHandle) (map[string][]dbColumn, error) {
	names, err := queryStrings(ctx, d, `SELECT name FROM sqlite_master WHERE type='table' AND substr(name,1,7) != 'sqlite_' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]dbColumn, len(names))
	for _, t := range names {
		rows, err := d.QueryContext(ctx, `SELECT name, type, "notnull" FROM pragma_table_info(?) ORDER BY cid`, t)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c dbColumn
			var typ string
			var notNull bool
			if err := rows.Scan(&c.Name, &typ, &notNull); err != nil {
				rows.Close()
				return nil, err
			}
			c.Name, c.Kind, c.Nullable = strings.ToLower(c.Name), dbColumnKind(typ), !notNull
			out[t] = append(out[t], c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func sortedTables(m map[string][]dbColumn) []string {
	out := make([]string, 0, len(m))
	for t := range m {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func columnList(cols []dbColumn) string {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quoteIdent(c.Name)
	}
	return strings.Join(names, ", ")
}

// tableSum counts rows and adds up their hashes, so it does not depend on their order.
type tableSum struct {
	Rows int
	sum  [4]uint64
	buf  []byte
}

func (s *tableSum) add(row []driver.Value) {
	b := s.buf[:0]
	for _, v := range row {
		var text string
		tag := byte('t')
		switch v := v.(type) {
		case nil:
			tag = 'n'
		case int64:
			tag, text = 'i', strconv.FormatInt(v, 10)
		case float64:
			tag, text = 'r', strconv.FormatFloat(v, 'g', -1, 64)
		case []byte:
			tag, text = 'b', string(v)
		case string:
			text = v
		}
		b = append(b, tag)
		b = binary.AppendUvarint(b, uint64(len(text)))
		b = append(b, text...)
	}
	s.buf = b
	h := sha256.Sum256(b)
	for i := range s.sum {
		s.sum[i] += binary.BigEndian.Uint64(h[8*i:])
	}
	s.Rows++
}

func (s *tableSum) equal(o *tableSum) bool { return s.Rows == o.Rows && s.sum == o.sum }

// copyNotes collects what could not be taken over literally, per table and reason.
type copyNotes map[string]int

func (n copyNotes) lines() []string {
	out := make([]string, 0, len(n))
	for k, c := range n {
		out = append(out, fmt.Sprintf("%s: %d", k, c))
	}
	sort.Strings(out)
	return out
}

// fit gives a value the type of its column. SQLite stores whatever it is given; PostgreSQL does not.
func (c dbColumn) fit(table string, v driver.Value, notes copyNotes) (driver.Value, error) {
	where := table + "." + c.Name
	if v == nil {
		return nil, nil
	}
	if b, ok := v.(bool); ok {
		v = int64(boolToInt(b))
	}
	switch c.Kind {
	case 'i':
		switch x := v.(type) {
		case int64:
			return x, nil
		case float64:
			if x == float64(int64(x)) {
				return int64(x), nil
			}
		case string:
			x = strings.TrimSpace(x)
			if n, err := strconv.ParseInt(x, 10, 64); err == nil {
				return n, nil
			}
			if x == "" {
				notes[where+" held an empty text instead of a number"]++
				if c.Nullable {
					return nil, nil
				}
				return int64(0), nil
			}
		}
	case 'r':
		switch x := v.(type) {
		case int64:
			return float64(x), nil
		case float64:
			return x, nil
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return f, nil
			}
		}
	case 'b':
		switch x := v.(type) {
		case []byte:
			return x, nil
		case string:
			return []byte(x), nil
		}
	default:
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		case int64:
			s = strconv.FormatInt(x, 10)
		case float64:
			s = strconv.FormatFloat(x, 'g', -1, 64)
		default:
			return nil, fmt.Errorf("%s holds a %T", where, v)
		}
		if t := pgText(s); t != s {
			notes[where+" held bytes that are not UTF-8 text (replaced)"]++
			s = t
		}
		return s, nil
	}
	return nil, fmt.Errorf("%s holds a value that does not fit its type; correct it in the old database first", where)
}

// eachValueRow reads a query row by row without converting the values.
func eachValueRow(ctx context.Context, d dbHandle, q string, f func([]driver.Value) error) error {
	rows, err := d.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	vals, dest := make([]driver.Value, len(cols)), make([]any, len(cols))
	raw := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		for i := range raw {
			vals[i] = raw[i]
		}
		if err := f(vals); err != nil {
			return err
		}
	}
	return rows.Err()
}

// each streams a query on one connection, also inside a transaction.
func (p *pgPhys) each(ctx context.Context, q string, f func([]driver.Value) error) error {
	sd, err := p.prepare(ctx, q)
	if err != nil {
		return pgError(err)
	}
	w := p.d.watch(ctx, pgRead)
	defer w.stop()
	rows := newPGRows(sd)
	rr := p.conn.ExecPrepared(w, sd.Name, nil, nil, rows.formats)
	for rr.NextRow() {
		w.pause()
		row, _, err := rows.decode(rr.Values())
		if err == nil {
			err = f(row)
		}
		w.heard()
		if err != nil {
			rr.Close()
			return err
		}
	}
	_, err = rr.Close()
	return w.err(err)
}

// appendCopyValue writes a value in the text format of COPY.
func appendCopyValue(b []byte, v driver.Value) []byte {
	switch v := v.(type) {
	case nil:
		return append(b, `\N`...)
	case int64:
		return strconv.AppendInt(b, v, 10)
	case float64:
		return strconv.AppendFloat(b, v, 'g', -1, 64)
	case []byte:
		return hex.AppendEncode(append(b, `\\x`...), v)
	case string:
		for i := 0; i < len(v); i++ {
			switch c := v[i]; c {
			case '\\':
				b = append(b, `\\`...)
			case '\n':
				b = append(b, `\n`...)
			case '\r':
				b = append(b, `\r`...)
			case '\t':
				b = append(b, `\t`...)
			default:
				b = append(b, c)
			}
		}
	}
	return b
}

// copyInto loads the rows that read delivers with COPY.
func (p *pgPhys) copyInto(ctx context.Context, table string, cols []dbColumn, read func(emit func([]driver.Value) error) error) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	watch := p.d.watch(ctx, pgDDL)
	defer watch.stop()
	go func() {
		w := bufio.NewWriterSize(pw, 1<<16)
		var line []byte
		err := read(func(row []driver.Value) error {
			line = line[:0]
			for i, v := range row {
				if i > 0 {
					line = append(line, '\t')
				}
				line = appendCopyValue(line, v)
			}
			_, err := w.Write(append(line, '\n'))
			watch.heard()
			return err
		})
		if err == nil {
			err = w.Flush()
		}
		pw.CloseWithError(err) // nil ends the data
		done <- err
	}()
	_, err := p.conn.CopyFrom(watch, pr, `COPY `+quoteIdent(table)+` (`+columnList(cols)+`) FROM STDIN`)
	pr.CloseWithError(errors.New("the server stopped reading"))
	if rerr := <-done; rerr != nil && err == nil {
		return rerr
	} else if rerr != nil && !strings.Contains(rerr.Error(), "stopped reading") {
		return rerr // the reason, not that the copy was cancelled
	}
	return pgError(err)
}

type pgForeignKey struct{ name, table, column, parent, parentColumn, onDelete, def string }

func (p *pgPhys) foreignKeys(ctx context.Context) ([]pgForeignKey, error) {
	var out []pgForeignKey
	err := p.each(ctx, `SELECT c.conname::text, r.relname::text, a.attname::text, f.relname::text, fa.attname::text, c.confdeltype::text, pg_get_constraintdef(c.oid)
		FROM pg_constraint c JOIN pg_class r ON r.oid = c.conrelid JOIN pg_class f ON f.oid = c.confrelid
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1] JOIN pg_attribute fa ON fa.attrelid = c.confrelid AND fa.attnum = c.confkey[1]
		WHERE c.contype = 'f' AND c.connamespace = current_schema()::regnamespace ORDER BY r.relname, c.conname`, func(v []driver.Value) error {
		s := make([]string, len(v))
		for i := range v {
			s[i], _ = v[i].(string)
		}
		out = append(out, pgForeignKey{s[0], s[1], s[2], s[3], s[4], s[5], s[6]})
		return nil
	})
	return out, err
}

// dropOrphans applies the ON DELETE rule of a foreign key to rows whose parent is gone. Old
// versions of WRM did not enforce the keys on every connection, so a database can have some.
func (p *pgPhys) dropOrphans(ctx context.Context, keys []pgForeignKey, notes copyNotes) error {
	for changed := true; changed; {
		changed = false
		for _, k := range keys {
			t, c := quoteIdent(k.table), quoteIdent(k.column)
			where := ` WHERE ` + c + ` IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ` + quoteIdent(k.parent) + ` p WHERE p.` + quoteIdent(k.parentColumn) + ` = ` + t + `.` + c + `)`
			q, what := `DELETE FROM `+t+where, " pointed to a deleted row of "+k.parent+" (left out)"
			if k.onDelete == "n" {
				q, what = `UPDATE `+t+` SET `+c+` = NULL`+where, " pointed to a deleted row of "+k.parent+" (reference removed)"
			}
			res := p.conn.ExecParams(ctx, q, nil, nil, nil, nil).Read()
			if res.Err != nil {
				return pgError(res.Err)
			}
			if n := int(res.CommandTag.RowsAffected()); n > 0 {
				notes[k.table+"."+k.column+what] += n
				changed = true
			}
		}
	}
	return nil
}

// ─── SQLite → PostgreSQL ─────────────────────────────

type copyResult struct {
	Tables, Rows int
	Notes        copyNotes
	Skipped      []string
}

// copyToPostgres replaces the content of every table of dst, which has WRM's schema, in one
// transaction. check runs on the transaction before it is committed.
func copyToPostgres(ctx context.Context, src dbHandle, dst *sql.DB, check func(tx dbHandle) error) (copyResult, error) {
	res := copyResult{Notes: copyNotes{}}
	from, err := dbTables(ctx, src)
	if err != nil {
		return res, fmt.Errorf("read the SQLite database: %w", err)
	}
	to, err := dbTables(ctx, dst)
	if err != nil {
		return res, err
	}
	conn, err := dst.Conn(ctx)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN`); err != nil {
		return res, err
	}
	err = conn.Raw(func(x any) error { return x.(*pgSession).tx.p.load(ctx, src, from, to, &res) })
	if err == nil && check != nil {
		err = check(conn)
	}
	if err != nil {
		conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		return res, err
	}
	_, err = conn.ExecContext(ctx, `COMMIT`)
	return res, err
}

func (p *pgPhys) load(ctx context.Context, src dbHandle, from, to map[string][]dbColumn, res *copyResult) error {
	if err := p.checkIndexedTexts(ctx, src, from, to); err != nil {
		return err
	}
	keys, err := p.foreignKeys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := p.simple(ctx, `ALTER TABLE `+quoteIdent(k.table)+` DROP CONSTRAINT `+quoteIdent(k.name)); err != nil {
			return pgError(err)
		}
	}
	appendOnly := map[string]bool{}
	for _, t := range appendOnlyTables {
		appendOnly[t.table] = true // empty: checked before the copy, and TRUNCATE is refused
	}
	for _, t := range sortedTables(to) {
		if !appendOnly[t] {
			if err := p.simple(ctx, `TRUNCATE `+quoteIdent(t)); err != nil { // rows the new schema starts with
				return pgError(err)
			}
		}
	}
	for _, t := range sortedTables(from) {
		if len(to[t]) == 0 {
			res.Skipped = append(res.Skipped, t)
			continue
		}
		var cols []dbColumn // of the target: name and type
		have := map[string]bool{}
		for _, c := range from[t] {
			have[c.Name] = true
		}
		for _, c := range to[t] {
			if have[c.Name] {
				cols = append(cols, c)
				delete(have, c.Name)
			}
		}
		for c := range have {
			res.Skipped = append(res.Skipped, t+"."+c)
		}
		var sent, stored tableSum
		// #nosec G202 -- table and column names come from the schema and are quoted
		query := `SELECT ` + columnList(cols) + ` FROM ` + quoteIdent(t)
		if err := p.copyInto(ctx, t, cols, func(emit func([]driver.Value) error) error {
			return eachValueRow(ctx, src, query, func(row []driver.Value) error {
				for i := range row {
					var err error
					if row[i], err = cols[i].fit(t, row[i], res.Notes); err != nil {
						return err
					}
				}
				sent.add(row)
				return emit(row)
			})
		}); err != nil {
			return fmt.Errorf("table %s: %w", t, err)
		}
		if err := p.each(ctx, query, func(row []driver.Value) error { stored.add(row); return nil }); err != nil {
			return fmt.Errorf("table %s: %w", t, err)
		}
		if !sent.equal(&stored) {
			return fmt.Errorf("table %s: the copy differs from the original (%d rows read, %d stored)", t, sent.Rows, stored.Rows)
		}
		res.Tables, res.Rows = res.Tables+1, res.Rows+sent.Rows
	}
	sort.Strings(res.Skipped)
	if err := p.dropOrphans(ctx, keys, res.Notes); err != nil {
		return err
	}
	for _, k := range keys {
		if err := p.simple(ctx, `ALTER TABLE `+quoteIdent(k.table)+` ADD CONSTRAINT `+quoteIdent(k.name)+` `+k.def); err != nil {
			return pgError(err)
		}
	}
	return p.continueIDs(ctx, src)
}

// pgIndexLimit is a little less than the longest entry of an index (2704 bytes, compressed).
// SQLite has no such limit.
const pgIndexLimit = 2600

// checkIndexedTexts finds, before anything is copied, the rows whose texts are too long for an
// index of the target. Whether a long text fits depends on how well it compresses, so the server
// tries each of them.
func (p *pgPhys) checkIndexedTexts(ctx context.Context, src dbHandle, from, to map[string][]dbColumn) error {
	type index struct {
		table string
		cols  map[string]bool
	}
	var indexes []index
	if err := p.each(ctx, `SELECT r.relname::text, string_agg(a.attname::text, ' ') FROM pg_index x JOIN pg_class r ON r.oid = x.indrelid JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum > 0
		WHERE r.relnamespace = current_schema()::regnamespace AND (a.attnum = ANY (x.indkey) OR EXISTS (SELECT 1 FROM pg_depend d
			WHERE d.classid = 'pg_class'::regclass AND d.objid = x.indexrelid AND d.refclassid = 'pg_class'::regclass AND d.refobjid = r.oid AND d.refobjsubid = a.attnum))
		GROUP BY x.indexrelid, r.relname ORDER BY r.relname, x.indexrelid`, func(v []driver.Value) error {
		x := index{v[0].(string), map[string]bool{}}
		for _, c := range strings.Fields(v[1].(string)) {
			x.cols[c] = true
		}
		indexes = append(indexes, x)
		return nil
	}); err != nil {
		return err
	}
	var tooLong []string
	known := map[string]bool{}
	for _, x := range indexes {
		row := "rowid"
		for _, c := range from[x.table] {
			if c.Name == "id" {
				row = "id"
			}
		}
		var cols []dbColumn
		var names, bytes, defs []string
		for _, c := range to[x.table] {
			if x.cols[c.Name] && c.Kind == 't' && slices.ContainsFunc(from[x.table], func(f dbColumn) bool { return f.Name == c.Name }) {
				defs = append(defs, fmt.Sprintf(`c%d TEXT COLLATE "C"`, len(cols)))
				cols, names = append(cols, c), append(names, fmt.Sprintf("c%d", len(cols)))
				bytes = append(bytes, `COALESCE(length(CAST(`+quoteIdent(c.Name)+` AS BLOB)), 0)`)
			}
		}
		if len(cols) == 0 {
			continue
		}
		// #nosec G202 -- table and column names come from the schema and are quoted
		q := `SELECT ` + row + `, ` + columnList(cols) + ` FROM ` + quoteIdent(x.table) + ` WHERE ` + strings.Join(bytes, ` + `) + ` > ` + strconv.Itoa(pgIndexLimit/3) // a byte becomes at most 3 (pgText)
		if err := eachValueRow(ctx, src, q, func(v []driver.Value) error {
			total, longest := 0, 0
			sizes, vals := make([]int, len(cols)), make([]string, len(cols))
			for i, c := range cols {
				fitted, err := c.fit(x.table, v[i+1], copyNotes{})
				if err != nil {
					return err
				}
				text, _ := fitted.(string)
				sizes[i], vals[i] = len(text), `'`+strings.ReplaceAll(text, `'`, `''`)+`'`
				total += len(text)
				if sizes[i] > sizes[longest] {
					longest = i
				}
			}
			if total <= pgIndexLimit {
				return nil
			}
			err := p.simple(ctx, `SAVEPOINT wrm_long; CREATE TABLE wrm_long (`+strings.Join(defs, `, `)+`); CREATE INDEX ON wrm_long (`+strings.Join(names, `, `)+`); INSERT INTO wrm_long VALUES (`+strings.Join(vals, `, `)+`)`)
			if uerr := p.simple(ctx, `ROLLBACK TO SAVEPOINT wrm_long; RELEASE SAVEPOINT wrm_long`); uerr != nil {
				return pgError(errors.Join(err, uerr))
			}
			var e *pgconn.PgError
			if err != nil && (!errors.As(err, &e) || e.Code != "54000") {
				return pgError(err)
			}
			if what := fmt.Sprintf("%s, %s %v: %s (%d bytes)", x.table, row, v[0], cols[longest].Name, sizes[longest]); err != nil && !known[what] {
				known[what] = true
				tooLong = append(tooLong, what)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("table %s: %w", x.table, err)
		}
	}
	if len(tooLong) == 0 {
		return nil
	}
	more := ""
	if n := len(tooLong) - 20; n > 0 {
		tooLong, more = tooLong[:20], fmt.Sprintf("\n  and %d more", n)
	}
	return fmt.Errorf("these texts are too long for an index of PostgreSQL (about %d bytes). Shorten or delete them in the old database, then run the command again:\n  %s%s", pgIndexLimit, strings.Join(tooLong, "\n  "), more)
}

// continueIDs lets generated ids go on after the highest one ever used, as AUTOINCREMENT does:
// an id of a deleted user or connection must not come back.
func (p *pgPhys) continueIDs(ctx context.Context, src dbHandle) error {
	used := map[string]int64{}
	if err := eachValueRow(ctx, src, `SELECT name, seq FROM sqlite_sequence`, func(v []driver.Value) error {
		name, _ := v[0].(string)
		used[name], _ = v[1].(int64)
		return nil
	}); err != nil && !strings.Contains(err.Error(), "no such table") {
		return err
	}
	var tables []string
	if err := p.each(ctx, `SELECT c.relname::text FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = current_schema()::regnamespace AND a.attname = 'id' AND a.attidentity <> ''`, func(v []driver.Value) error {
		tables = append(tables, v[0].(string))
		return nil
	}); err != nil {
		return err
	}
	for _, t := range tables {
		q := `SELECT setval(pg_get_serial_sequence('` + strings.ReplaceAll(quoteIdent(t), `'`, `''`) + `', 'id'), m) FROM (SELECT GREATEST(MAX(id), ` +
			strconv.FormatInt(used[t], 10) + `) AS m FROM ` + quoteIdent(t) + `) x WHERE m > 0`
		if err := p.simple(ctx, q); err != nil {
			return pgError(err)
		}
	}
	return nil
}

// ─── PostgreSQL → SQLite ─────────────────────────────

// exportToSQLite writes one state of the PostgreSQL database into a new SQLite file. schema
// creates WRM's tables in it; nil: with the statements this process ran at start
// (pgDB.recordSchema). The PostgreSQL database is only read.
func exportToSQLite(ctx context.Context, src *sql.DB, path string, schema func(out *sql.DB) error) (res copyResult, err error) {
	ctx = pgLong(ctx)
	res.Notes = copyNotes{}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600) // #nosec G304 -- WRM's own work file or the name the operator gave
	if err != nil {
		return res, err
	}
	f.Close()
	out, err := sql.Open("sqlite", path)
	if err != nil {
		return res, err
	}
	out.SetMaxOpenConns(1)
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path) // #nosec G703 -- the file created above
		}
	}()
	if schema != nil {
		if err := schema(out); err != nil {
			return res, err
		}
	}
	if _, err := out.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return res, err
	}
	conn, err := src.Conn(ctx)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	err = conn.Raw(func(x any) error {
		s, ok := x.(*pgSession)
		if !ok {
			return errors.New("the database is not PostgreSQL")
		}
		var recorded []string
		if schema == nil {
			recorded = s.d.recordedSchema()
		}
		for _, q := range recorded {
			// Some upgrades add columns before the table is created for the first time. Whatever is
			// missing in the end, unload adds.
			if _, err := out.ExecContext(ctx, q); err != nil && !strings.Contains(err.Error(), "duplicate column") &&
				!(strings.Contains(err.Error(), "no such table") && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "ALTER")) {
				return fmt.Errorf("create the schema: %w", err)
			}
		}
		if _, err := s.BeginTx(ctx, driver.TxOptions{ReadOnly: true}); err != nil {
			return err
		}
		defer s.tx.Rollback()
		return s.tx.p.unload(ctx, out, &res)
	})
	if err != nil {
		return res, err
	}
	for _, q := range appendOnlyTriggerSQL() {
		if _, err := out.ExecContext(ctx, q); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (p *pgPhys) unload(ctx context.Context, out *sql.DB, res *copyResult) error {
	from := map[string][]dbColumn{}
	if err := p.each(ctx, `SELECT c.relname::text, a.attname::text, format_type(a.atttypid, a.atttypmod) FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p') AND a.attnum > 0 AND NOT a.attisdropped ORDER BY c.relname, a.attnum`, func(v []driver.Value) error {
		t := v[0].(string)
		from[t] = append(from[t], dbColumn{Name: v[1].(string), Kind: dbColumnKind(v[2].(string)), Nullable: true})
		return nil
	}); err != nil {
		return err
	}
	to, err := dbTables(ctx, out)
	if err != nil {
		return err
	}
	for _, t := range sortedTables(from) {
		have := map[string]bool{}
		for _, c := range to[t] {
			have[c.Name] = true
		}
		if len(to[t]) == 0 { // e.g. a table of another layout that an upgrade set aside
			if _, err := out.ExecContext(ctx, `CREATE TABLE `+quoteIdent(t)+` (`+sqliteColumns(from[t])+`)`); err != nil {
				return err
			}
		} else {
			for _, c := range from[t] {
				if !have[c.Name] {
					if _, err := out.ExecContext(ctx, `ALTER TABLE `+quoteIdent(t)+` ADD COLUMN `+sqliteColumns([]dbColumn{c})); err != nil {
						return err
					}
				}
			}
		}
		if err := p.unloadTable(ctx, out, t, from[t], res); err != nil {
			return fmt.Errorf("table %s: %w", t, err)
		}
	}
	return p.exportIDs(ctx, out)
}

func sqliteColumns(cols []dbColumn) string {
	names := map[byte]string{'i': "INTEGER", 't': "TEXT", 'r': "REAL", 'b': "BLOB"}
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = quoteIdent(c.Name) + " " + names[c.Kind]
	}
	return strings.Join(parts, ", ")
}

func (p *pgPhys) unloadTable(ctx context.Context, out *sql.DB, t string, cols []dbColumn, res *copyResult) error {
	tx, err := out.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// #nosec G202 -- table and column names come from the schema and are quoted
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+quoteIdent(t)); err != nil {
		return err
	}
	// #nosec G202 -- table and column names come from the schema and are quoted
	ins, err := tx.PrepareContext(ctx, `INSERT INTO `+quoteIdent(t)+` (`+columnList(cols)+`) VALUES (`+strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")+`)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	var sent, stored tableSum
	args := make([]any, len(cols))
	query := `SELECT ` + columnList(cols) + ` FROM ` + quoteIdent(t)
	if err := p.each(ctx, query, func(row []driver.Value) error {
		for i := range row {
			args[i] = row[i]
		}
		sent.add(row)
		_, err := ins.ExecContext(ctx, args...)
		return err
	}); err != nil {
		return err
	}
	if err := eachValueRow(ctx, tx, query, func(row []driver.Value) error { stored.add(row); return nil }); err != nil {
		return err
	}
	if !sent.equal(&stored) {
		return fmt.Errorf("the copy differs from the original (%d rows read, %d stored)", sent.Rows, stored.Rows)
	}
	res.Tables, res.Rows = res.Tables+1, res.Rows+sent.Rows
	return tx.Commit()
}

// exportIDs keeps the highest id ever used for each table.
func (p *pgPhys) exportIDs(ctx context.Context, out *sql.DB) error {
	last := map[string]int64{}
	if err := p.each(ctx, `SELECT c.relname::text, COALESCE(pg_sequence_last_value(pg_get_serial_sequence(quote_ident(c.relname), 'id')::regclass), 0)
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = current_schema()::regnamespace AND a.attname = 'id' AND a.attidentity <> ''`, func(v []driver.Value) error {
		last[v[0].(string)], _ = v[1].(int64)
		return nil
	}); err != nil {
		return err
	}
	for t, n := range last {
		if n == 0 {
			continue
		}
		if _, err := out.ExecContext(ctx, `DELETE FROM sqlite_sequence WHERE name=?`, t); err != nil {
			return err
		}
		if _, err := out.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)`, t, n); err != nil {
			return err
		}
	}
	return nil
}
