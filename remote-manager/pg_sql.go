package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// ─── WRM'S SQL ON POSTGRESQL (v14.56.0, plan A5a) ────
//
// WRM is written against SQLite, which stays the default. With DB_URL the same statements run
// on PostgreSQL: this file rewrites the few constructs that the two do not share, below
// database/sql, so no handler has to know which database it talks to.
//
// The rewriting works on tokens, never on the text of string literals, and only knows what WRM
// uses. A construct it does not know is passed on unchanged and PostgreSQL refuses it, which
// the tests notice (TestV1456EveryStatementPrepares).
//
// What stays the same on both sides:
//   - ? parameters (also ?1), LIKE and COLLATE NOCASE without regard to ASCII case, and texts
//     ordered by their bytes: every TEXT column is created with COLLATE "C".
//   - INTEGER is 64 bits wide, a comparison read into an integer is 0 or 1.
//   - An error inside a transaction undoes that one statement (pg_driver.go).

type sqlTokKind int

const (
	tokWord   sqlTokKind = iota // keyword or unquoted name
	tokQuoted                   // "name"
	tokString                   // 'text'
	tokBlob                     // x'00ff'
	tokNumber
	tokParam // ? or ?1, rewritten to $1
	tokOp
	tokRaw // text made by the translation
)

type sqlTok struct {
	kind sqlTokKind
	text string
}

// is compares a keyword without regard to case.
func (t sqlTok) is(words ...string) bool {
	if t.kind != tokWord {
		return false
	}
	for _, w := range words {
		if strings.EqualFold(t.text, w) {
			return true
		}
	}
	return false
}

func (t sqlTok) op(s string) bool { return t.kind == tokOp && t.text == s }

func isSQLWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// sqlTokens splits a statement text. Comments and white space are dropped.
func sqlTokens(q string) ([]sqlTok, error) {
	var out []sqlTok
	quoted := func(i int, quote byte) (int, error) {
		for j := i + 1; j < len(q); j++ {
			if q[j] != quote {
				continue
			}
			if j+1 < len(q) && q[j+1] == quote {
				j++
				continue
			}
			return j + 1, nil
		}
		return 0, errors.New("unterminated quoted text")
	}
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '-' && strings.HasPrefix(q[i:], "--"):
			if n := strings.IndexByte(q[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(q)
			}
		case c == '/' && strings.HasPrefix(q[i:], "/*"):
			n := strings.Index(q[i:], "*/")
			if n < 0 {
				return nil, errors.New("unterminated comment")
			}
			i += n + 2
		case c == '\'' || c == '"' || c == '`':
			j, err := quoted(i, c)
			if err != nil {
				return nil, err
			}
			kind := tokString
			if c != '\'' {
				kind = tokQuoted
			}
			text := q[i:j]
			if c == '`' {
				text = quoteIdent(strings.ReplaceAll(text[1:len(text)-1], "``", "`"))
			}
			out = append(out, sqlTok{kind, text})
			i = j
		case (c == 'x' || c == 'X') && i+1 < len(q) && q[i+1] == '\'':
			j, err := quoted(i+1, '\'')
			if err != nil {
				return nil, err
			}
			out = append(out, sqlTok{tokBlob, q[i+2 : j-1]})
			i = j
		case c == '?':
			j := i + 1
			for j < len(q) && q[j] >= '0' && q[j] <= '9' {
				j++
			}
			out = append(out, sqlTok{tokParam, q[i+1 : j]})
			i = j
		case c >= '0' && c <= '9':
			j := i + 1
			for j < len(q) && (isSQLWordByte(q[j]) || q[j] == '.' || (q[j] == '-' || q[j] == '+') && (q[j-1] == 'e' || q[j-1] == 'E')) {
				j++
			}
			out = append(out, sqlTok{tokNumber, q[i:j]})
			i = j
		case isSQLWordByte(c):
			j := i + 1
			for j < len(q) && isSQLWordByte(q[j]) {
				j++
			}
			out = append(out, sqlTok{tokWord, q[i:j]})
			i = j
		default:
			n := 1
			if i+1 < len(q) {
				switch q[i : i+2] {
				case "||", "<=", ">=", "<>", "!=", "==", "<<", ">>", "::", "->":
					n = 2
				}
			}
			out = append(out, sqlTok{tokOp, q[i : i+n]})
			i += n
		}
	}
	return out, nil
}

type pgStmtKind int

const (
	pgRead pgStmtKind = iota
	pgWrite
	pgDDL
	pgSkip // PRAGMA and VACUUM: nothing to do
	pgBegin
	pgCommit
	pgRollback
)

// pgStatement is one statement ready for PostgreSQL.
type pgStatement struct {
	kind        pgStmtKind
	sql         string
	insertTable string // INSERT without RETURNING: the table whose id LastInsertId wants
	explicitID  string // INSERT that lists the column id: the table
	creates     string // CREATE TABLE or INDEX … IF NOT EXISTS: its name; ADD COLUMN: the table
	addsColumn  string // ADD COLUMN: the column
}

type pgTranslation struct {
	stmts []pgStatement
	err   error
}

var pgTranslations = struct {
	sync.Mutex
	m map[string]*pgTranslation
}{m: map[string]*pgTranslation{}}

// translateSQL returns the PostgreSQL form of a text that holds one or more statements.
func translateSQL(q string) ([]pgStatement, error) {
	pgTranslations.Lock()
	t := pgTranslations.m[q]
	pgTranslations.Unlock()
	if t == nil {
		t = &pgTranslation{}
		t.stmts, t.err = translateSQLText(q)
		if len(q) < 1<<16 {
			pgTranslations.Lock()
			if len(pgTranslations.m) > 4000 { // IN lists of different lengths
				pgTranslations.m = map[string]*pgTranslation{}
			}
			pgTranslations.m[q] = t
			pgTranslations.Unlock()
		}
	}
	return t.stmts, t.err
}

func translateSQLText(q string) ([]pgStatement, error) {
	toks, err := sqlTokens(q)
	if err != nil {
		return nil, err
	}
	var out []pgStatement
	depth, start := 0, 0
	for i := 0; i <= len(toks); i++ {
		if i < len(toks) {
			if toks[i].op("(") {
				depth++
			} else if toks[i].op(")") {
				depth--
			}
			if !toks[i].op(";") || depth > 0 {
				continue
			}
		}
		if one := toks[start:i]; len(one) > 0 {
			st, err := translateStatement(append([]sqlTok(nil), one...))
			if err != nil {
				return nil, err
			}
			out = append(out, st...)
		}
		start = i + 1
	}
	return out, nil
}

func pgKindOf(t []sqlTok) pgStmtKind {
	switch first := t[0]; {
	case first.is("INSERT", "UPDATE", "DELETE", "REPLACE"):
		return pgWrite
	case first.is("CREATE", "ALTER", "DROP"):
		return pgDDL
	case first.is("PRAGMA", "VACUUM", "ANALYZE", "REINDEX"):
		return pgSkip
	case first.is("BEGIN"):
		return pgBegin
	case first.is("COMMIT", "END"):
		return pgCommit
	case first.is("ROLLBACK"):
		return pgRollback
	case first.is("WITH"):
		for _, x := range t {
			if x.is("INSERT", "UPDATE", "DELETE") {
				return pgWrite
			}
		}
	}
	return pgRead
}

func translateStatement(t []sqlTok) ([]pgStatement, error) {
	kind := pgKindOf(t)
	if kind != pgRead && kind != pgWrite && kind != pgDDL {
		if len(t) > 1 && t[0].is("VACUUM") && t[1].is("INTO") {
			return nil, errors.New("VACUUM INTO works only with SQLite")
		}
		return []pgStatement{{kind: kind}}, nil
	}
	if kind == pgDDL {
		return translateDDL(t)
	}
	t, err := translateExpressions(t)
	if err != nil {
		return nil, err
	}
	st := pgStatement{kind: kind}
	if t[0].is("REPLACE") {
		return nil, errors.New("REPLACE INTO is not supported on PostgreSQL; use ON CONFLICT … DO UPDATE")
	}
	if t[0].is("INSERT") {
		ignore := false
		if len(t) > 3 && t[1].is("OR") {
			if !t[2].is("IGNORE") {
				return nil, fmt.Errorf("INSERT OR %s is not supported on PostgreSQL; use ON CONFLICT … DO UPDATE", strings.ToUpper(t[2].text))
			}
			ignore = true
			t = append(t[:1:1], t[3:]...)
		}
		returning := -1
		for i, x := range t {
			if x.is("RETURNING") {
				returning = i
			}
		}
		if ignore {
			at := len(t)
			if returning >= 0 {
				at = returning
			}
			t = append(t[:at:at], append([]sqlTok{{tokRaw, "ON CONFLICT DO NOTHING"}}, t[at:]...)...)
		}
		if returning < 0 && len(t) > 2 {
			st.insertTable = pgIdentName(t[2])
		}
		if len(t) > 3 && t[3].op("(") {
			cols, _ := callArgs(t, 3)
			for _, c := range cols {
				if len(c) == 1 && pgIdentName(c[0]) == "id" {
					st.explicitID = pgIdentName(t[2])
				}
			}
		}
	}
	st.sql = joinTokens(t)
	return []pgStatement{st}, nil
}

// pgIdentName is the name PostgreSQL looks a table or column up with.
func pgIdentName(t sqlTok) string {
	if t.kind == tokQuoted {
		return strings.ReplaceAll(strings.Trim(t.text, `"`), `""`, `"`)
	}
	return strings.ToLower(t.text)
}

func joinTokens(t []sqlTok) string {
	var b strings.Builder
	for i, x := range t {
		if i > 0 && !x.op(",") && !x.op(")") && !x.op(".") && !t[i-1].op("(") && !t[i-1].op(".") {
			b.WriteByte(' ')
		}
		b.WriteString(x.text)
	}
	return b.String()
}

// ─── expressions ─────────────────────────────────────

// closing returns the index of the parenthesis that closes the one at i.
func closing(t []sqlTok, i int) int {
	depth := 0
	for ; i < len(t); i++ {
		if t[i].op("(") {
			depth++
		} else if t[i].op(")") {
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// callArgs splits the arguments of the call whose opening parenthesis is at i.
func callArgs(t []sqlTok, i int) (args [][]sqlTok, end int) {
	end = closing(t, i)
	if end < 0 {
		return nil, -1
	}
	depth, start := 0, i+1
	for j := i + 1; j < end; j++ {
		switch {
		case t[j].op("("):
			depth++
		case t[j].op(")"):
			depth--
		case t[j].op(",") && depth == 0:
			args = append(args, t[start:j])
			start = j + 1
		}
	}
	return append(args, t[start:end]), end
}

// sqlNotCall are the words before a parenthesis that are no function names.
var sqlNotCall = map[string]bool{"in": true, "and": true, "or": true, "not": true, "exists": true, "values": true, "select": true, "where": true,
	"on": true, "as": true, "by": true, "then": true, "else": true, "when": true, "case": true, "set": true, "from": true, "limit": true,
	"offset": true, "having": true, "union": true, "all": true, "any": true, "is": true, "like": true, "ilike": true, "between": true, "distinct": true}

// operandStart returns where the operand that ends before index end begins.
func operandStart(t []sqlTok, end int) int {
	i := end - 1
	switch {
	case i < 0:
		return 0
	case t[i].op(")"):
		depth := 0
		for ; i >= 0; i-- {
			if t[i].op(")") {
				depth++
			} else if t[i].op("(") {
				if depth--; depth == 0 {
					break
				}
			}
		}
		if i > 0 && t[i-1].kind == tokWord && !sqlNotCall[strings.ToLower(t[i-1].text)] {
			i--
		}
	case t[i].is("END"):
		depth := 0
		for ; i >= 0; i-- {
			if t[i].is("END") {
				depth++
			} else if t[i].is("CASE") {
				if depth--; depth == 0 {
					break
				}
			}
		}
	}
	for i >= 2 && t[i-1].op(".") {
		i -= 2
	}
	return max(i, 0)
}

// operandEnd returns the index after the operand that begins at i.
func operandEnd(t []sqlTok, i int) int {
	if i >= len(t) {
		return i
	}
	if t[i].is("CASE") {
		depth := 0
		for ; i < len(t); i++ {
			if t[i].is("CASE") {
				depth++
			} else if t[i].is("END") {
				if depth--; depth == 0 {
					return i + 1
				}
			}
		}
		return i
	}
	if t[i].op("(") {
		return closing(t, i) + 1
	}
	i++
	for i+1 < len(t) && t[i].op(".") {
		i += 2
	}
	if i < len(t) && t[i].op("(") && t[i-1].kind == tokWord {
		return closing(t, i) + 1
	}
	return i
}

// noCase wraps the operand so that it is compared and ordered like COLLATE NOCASE does: A-Z
// equal a-z, every other character by its bytes.
func noCase(operand []sqlTok) sqlTok {
	s := joinTokens(operand)
	if len(operand) == 1 && strings.HasPrefix(s, `lower((`) && operand[0].kind == tokRaw {
		return operand[0]
	}
	return sqlTok{tokRaw, `lower((` + s + `)::text COLLATE "C")`}
}

func splice(t []sqlTok, from, to int, with ...sqlTok) []sqlTok {
	out := make([]sqlTok, 0, len(t)-(to-from)+len(with))
	return append(append(append(out, t[:from]...), with...), t[to:]...)
}

func isComparison(t sqlTok) bool {
	return t.kind == tokOp && (t.text == "=" || t.text == "==" || t.text == "!=" || t.text == "<>" || t.text == "<" || t.text == ">" || t.text == "<=" || t.text == ">=")
}

func translateExpressions(t []sqlTok) ([]sqlTok, error) {
	// Parameters first: the numbers follow the order in the text.
	n := 0
	for i := range t {
		if t[i].kind != tokParam {
			continue
		}
		if k, err := strconv.Atoi(t[i].text); err == nil {
			n = max(n, k)
			t[i].text = "$" + t[i].text
		} else {
			n++
			t[i].text = "$" + strconv.Itoa(n)
		}
	}
	unnamed := 0
	for i := 0; i < len(t); i++ {
		x := t[i]
		next := func(k int) sqlTok {
			if i+k < len(t) {
				return t[i+k]
			}
			return sqlTok{tokOp, ""}
		}
		switch {
		case x.op("=="):
			t[i].text = "="
		case x.kind == tokBlob:
			t[i] = sqlTok{tokRaw, `'\x` + x.text + `'::bytea`}
		case x.is("IS") && next(1).kind == tokParam:
			t[i] = sqlTok{tokRaw, "IS NOT DISTINCT FROM"}
		case x.is("IS") && next(1).is("NOT") && next(2).kind == tokParam:
			t = splice(t, i, i+2, sqlTok{tokRaw, "IS DISTINCT FROM"})
		case x.is("LIMIT") && next(1).op("-") && next(2).text == "1":
			t = splice(t, i+1, i+3, sqlTok{tokRaw, "ALL"})
		case x.is("LIKE"):
			t[i].text = "ILIKE"
			end := operandEnd(t, i+1)
			for end < len(t) && t[end].op("||") {
				end = operandEnd(t, end+1)
			}
			if end >= len(t) || !t[end].is("ESCAPE") {
				t = splice(t, end, end, sqlTok{tokRaw, "ESCAPE ''"})
			}
		case x.is("COLLATE") && next(1).is("NOCASE"):
			from := operandStart(t, i)
			wrapped := noCase(t[from:i])
			t = splice(t, from, i+2, wrapped)
			i = from
			// The collation of one side of a comparison counts for both.
			if from >= 2 && isComparison(t[from-1]) {
				left := operandStart(t, from-1)
				w := noCase(t[left : from-1])
				t = splice(t, left, from-1, w)
				i = left + 2
			} else if i+2 < len(t) && isComparison(t[i+1]) {
				end := operandEnd(t, i+2)
				t = splice(t, i+2, end, noCase(t[i+2:end]))
			}
		case x.is("FROM", "JOIN") && next(1).op("(") && next(2).is("SELECT", "VALUES", "WITH"):
			// PostgreSQL 14 and 15 want a name for a subquery.
			if end := closing(t, i+1); end > 0 && (end+1 == len(t) || !isSubqueryName(t[end+1])) {
				unnamed++
				t = splice(t, end+1, end+1, sqlTok{tokRaw, "AS wrm_sub" + strconv.Itoa(unnamed)})
			}
		case x.is("sqlite_master"):
			t[i] = sqlTok{tokRaw, pgMasterSQL}
		case x.kind == tokWord && next(1).op("("):
			var err error
			if t, err = translateCall(t, i); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

// isSubqueryName: the token after a subquery in FROM gives it a name.
func isSubqueryName(t sqlTok) bool {
	return t.kind == tokQuoted || t.kind == tokWord && !t.is("WHERE", "GROUP", "HAVING", "WINDOW", "ORDER", "LIMIT", "OFFSET", "UNION", "INTERSECT", "EXCEPT",
		"JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL", "ON", "USING", "RETURNING")
}

func translateCall(t []sqlTok, i int) ([]sqlTok, error) {
	name := strings.ToLower(t[i].text)
	switch name {
	case "max", "min":
		args, end := callArgs(t, i+1)
		if end > 0 && len(args) > 1 {
			t[i].text = map[string]string{"max": "GREATEST", "min": "LEAST"}[name]
		}
	case "ifnull":
		t[i].text = "COALESCE"
	case "instr":
		t[i].text = "strpos"
	case "json_valid":
		t[i].text = "wrm_json_valid"
	case "json_extract":
		args, _ := callArgs(t, i+1)
		if len(args) != 2 || len(args[1]) != 1 || args[1][0].kind != tokString || !strings.HasPrefix(args[1][0].text, `'$.`) || strings.ContainsAny(args[1][0].text[3:], `.["`) {
			return nil, errors.New("json_extract is supported on PostgreSQL only with a path of one name")
		}
		t[i].text = "wrm_json_text"
		args[1][0].text = `'` + args[1][0].text[3:]
	case "strftime":
		args, end := callArgs(t, i+1)
		if len(args) < 2 || joinTokens(args[0]) != `'%Y-%m-%dT%H:%M:%SZ'` || joinTokens(args[1]) != `'now'` {
			return nil, errors.New("strftime is supported on PostgreSQL only for the current time in UTC")
		}
		at := `clock_timestamp()`
		for _, a := range args[2:] {
			at += ` + (` + joinTokens(a) + `)::interval`
		}
		return splice(t, i, end+1, sqlTok{tokRaw, `to_char((` + at + `) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`}), nil
	case "cast":
		end := closing(t, i+1)
		if end < 0 || end < i+4 || !t[end-2].is("AS") {
			return t, nil
		}
		switch arg := t[i+2 : end-2]; {
		case t[end-1].is("INTEGER", "INT"):
			// Like SQLite: the number a text begins with, 0 without one.
			inner, err := translateNested(arg)
			if err != nil {
				return nil, err
			}
			return splice(t, i, end+1, sqlTok{tokRaw, `wrm_int((` + joinTokens(inner) + `)::text)`}), nil
		case t[end-1].is("REAL"):
			t[end-1] = sqlTok{tokRaw, "DOUBLE PRECISION"}
		case t[end-1].is("BLOB"):
			return nil, errors.New("CAST AS BLOB is not supported on PostgreSQL")
		}
	case "pragma_table_info", "pragma_table_xinfo":
		args, end := callArgs(t, i+1)
		if len(args) != 1 {
			return nil, errors.New(name + " needs one argument")
		}
		return splice(t, i, end+1, sqlTok{tokRaw, `(` + strings.Replace(pgTableInfoSQL, "$TABLE", joinTokens(args[0])+`::text`, 1) + `) AS ` + name}), nil
	}
	return t, nil
}

// translateNested translates tokens whose parameters already have their numbers.
func translateNested(t []sqlTok) ([]sqlTok, error) {
	t = append([]sqlTok(nil), t...)
	for i := range t {
		if t[i].kind == tokParam {
			t[i].kind = tokRaw
		}
	}
	return translateExpressions(t)
}

// pgMasterSQL stands for sqlite_master: the tables, indexes and triggers of WRM's schema.
const pgMasterSQL = `(SELECT 'table' AS type, c.relname::text AS name, c.relname::text AS tbl_name, ''::text AS sql FROM pg_class c
	WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p')
	UNION ALL SELECT 'index', i.relname::text, r.relname::text, CASE WHEN con.oid IS NULL THEN pg_get_indexdef(i.oid) END
	FROM pg_index x JOIN pg_class i ON i.oid = x.indexrelid JOIN pg_class r ON r.oid = x.indrelid LEFT JOIN pg_constraint con ON con.conindid = i.oid AND con.contype IN ('p', 'u')
	WHERE r.relnamespace = current_schema()::regnamespace
	UNION ALL SELECT 'trigger', g.tgname::text, r.relname::text, pg_get_triggerdef(g.oid) FROM pg_trigger g JOIN pg_class r ON r.oid = g.tgrelid
	WHERE NOT g.tgisinternal AND r.relnamespace = current_schema()::regnamespace) AS sqlite_master`

const pgTableInfoSQL = `SELECT a.attnum - 1 AS cid, a.attname::text AS name, format_type(a.atttypid, a.atttypmod) AS type, a.attnotnull::int AS "notnull",
	pg_get_expr(d.adbin, d.adrelid) AS dflt_value, (EXISTS (SELECT 1 FROM pg_index x WHERE x.indrelid = a.attrelid AND x.indisprimary AND a.attnum = ANY (x.indkey)))::int AS pk, 0 AS hidden
	FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
	WHERE a.attrelid = to_regclass(quote_ident(current_schema()) || '.' || quote_ident($TABLE)) AND a.attnum > 0 AND NOT a.attisdropped`

// ─── schema ──────────────────────────────────────────

func translateDDL(t []sqlTok) ([]pgStatement, error) {
	ddl := func(t []sqlTok) []pgStatement { return []pgStatement{{kind: pgDDL, sql: joinTokens(t)}} }
	made := "" // the name in CREATE … IF NOT EXISTS name
	for i := 2; t[0].is("CREATE") && i+2 < len(t) && !t[i].op("("); i++ {
		if t[i].is("NOT") && t[i+1].is("EXISTS") {
			made = pgIdentName(t[i+2])
		}
	}
	at := 1
	if len(t) > at && t[at].is("TEMP", "TEMPORARY") {
		at++
	}
	if len(t) < 3 {
		return ddl(t), nil
	}
	if t[0].is("CREATE") && t[at].is("TRIGGER") {
		for _, x := range t {
			if x.is("EXECUTE") { // PostgreSQL's own form, as sqlite_master shows it
				return ddl(t), nil
			}
		}
		return nil, errors.New("triggers are created separately on PostgreSQL (createAppendOnlyTriggers)")
	}
	if t[0].is("DROP") && t[1].is("TRIGGER") { // PostgreSQL wants the table as well
		name := `'` + strings.ReplaceAll(pgIdentName(t[len(t)-1]), `'`, `''`) + `'`
		return []pgStatement{{kind: pgDDL, sql: `DO $wrm$ DECLARE t text; BEGIN
			SELECT g.tgrelid::regclass::text INTO STRICT t FROM pg_trigger g JOIN pg_class r ON r.oid = g.tgrelid
				WHERE g.tgname = ` + name + ` AND NOT g.tgisinternal AND r.relnamespace = current_schema()::regnamespace;
			EXECUTE format('DROP TRIGGER %I ON %s', ` + name + `, t); END $wrm$`}}, nil
	}
	if t[0].is("CREATE") && t[at].is("TABLE") {
		i := at + 1
		if t[i].is("IF") {
			i += 3
		}
		if i+1 < len(t) && t[i+1].op("(") {
			out, err := translateCreateTable(t, i)
			if err == nil && at == 1 { // a TEMP table hides one with the same name
				out[0].creates = made
			}
			return out, err
		}
	}
	if t[0].is("ALTER") && t[1].is("TABLE") {
		for i := 3; i < len(t); i++ {
			if t[i].is("ADD") {
				from := i + 1
				if t[from].is("COLUMN") {
					from++
				}
				def, nocase, err := translateColumn(t[from:])
				if err != nil || nocase {
					return nil, fmt.Errorf("unsupported column definition: %s", joinTokens(t[from:]))
				}
				out := ddl(append(t[:from:from], def...))
				out[0].creates, out[0].addsColumn = pgIdentName(t[2]), pgIdentName(t[from])
				return out, nil
			}
		}
		return ddl(t), nil
	}
	t, err := translateExpressions(t)
	out := ddl(t)
	out[0].creates = made
	return out, err
}

var sqlColumnConstraint = map[string]bool{"not": true, "null": true, "default": true, "primary": true, "unique": true, "check": true,
	"references": true, "collate": true, "constraint": true, "generated": true}

func translateCreateTable(t []sqlTok, name int) ([]pgStatement, error) {
	items, end := callArgs(t, name+1)
	if end < 0 {
		return nil, errors.New("unbalanced parentheses")
	}
	table := pgIdentName(t[name])
	out := append([]sqlTok(nil), t[:name+2]...)
	var indexes []pgStatement
	for n, item := range items {
		if len(item) == 0 {
			return nil, errors.New("empty column definition")
		}
		if n > 0 {
			out = append(out, sqlTok{tokOp, ","})
		}
		if item[0].is("PRIMARY", "UNIQUE", "FOREIGN", "CHECK", "CONSTRAINT") {
			item, err := translateExpressions(item)
			if err != nil {
				return nil, err
			}
			out = append(out, item...)
			continue
		}
		def, nocase, err := translateColumn(item)
		if err != nil {
			return nil, err
		}
		out = append(out, def...)
		if nocase {
			col := pgIdentName(item[0])
			indexes = append(indexes, pgStatement{kind: pgDDL, creates: "ux_" + table + "_" + col + "_nocase", sql: `CREATE UNIQUE INDEX IF NOT EXISTS ` + quoteIdent("ux_"+table+"_"+col+"_nocase") +
				` ON ` + quoteIdent(table) + ` (` + noCase([]sqlTok{{tokQuoted, quoteIdent(col)}}).text + `)`})
		}
	}
	out = append(out, sqlTok{tokOp, ")"}) // without WITHOUT ROWID or STRICT
	return append([]pgStatement{{kind: pgDDL, sql: joinTokens(out)}}, indexes...), nil
}

// translateColumn rewrites one column definition. uniqueNoCase: the column was UNIQUE COLLATE
// NOCASE, which needs an index on an expression. Statements that compare such a column say
// COLLATE NOCASE themselves, because PostgreSQL has no column property for it.
func translateColumn(item []sqlTok) (out []sqlTok, uniqueNoCase bool, err error) {
	i := 1
	for i < len(item) && !sqlColumnConstraint[strings.ToLower(item[i].text)] {
		i++
	}
	typ := strings.ToUpper(joinTokens(item[1:i]))
	rest := append([]sqlTok(nil), item[i:]...)
	out = append(out, item[0])
	pk := len(rest) >= 2 && rest[0].is("PRIMARY") && rest[1].is("KEY")
	switch typ {
	case "INTEGER", "INT", "BIGINT", "BOOLEAN":
		out = append(out, sqlTok{tokRaw, "BIGINT"})
		if pk && typ == "INTEGER" {
			rest = rest[2:]
			if len(rest) > 0 && rest[0].is("AUTOINCREMENT") {
				rest = rest[1:]
			}
			out = append(out, sqlTok{tokRaw, "GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY"})
		}
	case "TEXT", "DATETIME", "TIMESTAMP":
		out = append(out, sqlTok{tokRaw, `TEXT COLLATE "C"`})
	case "BLOB":
		out = append(out, sqlTok{tokRaw, "BYTEA"})
	case "REAL":
		out = append(out, sqlTok{tokRaw, "DOUBLE PRECISION"})
	default:
		return nil, false, fmt.Errorf("column type %q is not known on PostgreSQL", typ)
	}
	nocase := false
	for i := 0; i+1 < len(rest); i++ {
		if rest[i].is("COLLATE") && rest[i+1].is("NOCASE") {
			rest = append(rest[:i:i], rest[i+2:]...)
			nocase = true
		}
	}
	if nocase {
		for i := range rest {
			if rest[i].is("UNIQUE") {
				rest = append(rest[:i:i], rest[i+1:]...)
				uniqueNoCase = true
				break
			}
		}
	}
	if rest, err = translateExpressions(rest); err != nil {
		return nil, false, err
	}
	return append(out, rest...), uniqueNoCase, nil
}
