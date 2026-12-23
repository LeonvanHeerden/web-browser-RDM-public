package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var v1456SQLStart = regexp.MustCompile(`^\s*(SELECT\s|INSERT\s+(OR\s+\w+\s+)?INTO\s|UPDATE\s+(OR\s+\w+\s+)?\w+\s+SET\s|DELETE\s+FROM\s|WITH\s+\w+(\s*\([^)]*\))?\s+AS\s|REPLACE\s+INTO\s)`)

// v1456SourceStatements collects every SQL text written in the source: string literals and
// sums of literals and package constants that start like a statement. dynamic counts those
// with a part that is only known at run time.
func v1456SourceStatements(t *testing.T) (stmts map[string]string, dynamic int) {
	t.Helper()
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	consts := map[string]ast.Expr{}
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST && g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				for i, n := range v.Names {
					if i < len(v.Values) {
						consts[n.Name] = v.Values[i]
					}
				}
			}
		}
	}
	var eval func(e ast.Expr, depth int) (string, bool)
	eval = func(e ast.Expr, depth int) (string, bool) {
		switch e := e.(type) {
		case *ast.BasicLit:
			if e.Kind == token.STRING {
				s, err := strconv.Unquote(e.Value)
				return s, err == nil
			}
		case *ast.ParenExpr:
			return eval(e.X, depth)
		case *ast.BinaryExpr:
			a, ok := eval(e.X, depth)
			b, ok2 := eval(e.Y, depth)
			return a + b, ok && ok2 && e.Op == token.ADD
		case *ast.Ident:
			if x := consts[e.Name]; x != nil && depth < 5 {
				return eval(x, depth+1)
			}
		}
		return "", false
	}
	first := func(e ast.Expr) string {
		for {
			b, ok := e.(*ast.BinaryExpr)
			if !ok {
				break
			}
			e = b.X
		}
		s, _ := eval(e, 0)
		return s
	}
	stmts = map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			switch x := e.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.ADD {
					return true
				}
			case *ast.BasicLit:
			default:
				return true
			}
			if !v1456SQLStart.MatchString(first(e)) {
				return true
			}
			if s, ok := eval(e, 0); ok && !strings.Contains(s, "%s") {
				stmts[s] = fset.Position(e.Pos()).String()
			} else {
				dynamic++
			}
			return false
		})
	}
	return stmts, dynamic
}

var v1456Subquery = regexp.MustCompile(`(?i)\b(FROM|JOIN)\s*\(\s*(SELECT|VALUES)\b`)

func v1456NamelessSubquery(q string) string {
	for _, at := range v1456Subquery.FindAllStringIndex(q, -1) {
		depth := 0
		for i := at[0]; i < len(q); i++ {
			if q[i] == '(' {
				depth++
			} else if q[i] == ')' {
				if depth--; depth == 0 {
					rest := strings.TrimSpace(q[i+1:])
					if word := regexp.MustCompile(`^\w*`).FindString(rest); word == "" || regexp.MustCompile(`(?i)^(WHERE|ORDER|GROUP|LIMIT|ON|JOIN|LEFT|UNION)$`).MatchString(word) {
						return truncateStr(rest+" (end)", 40)
					}
					break
				}
			}
		}
	}
	return ""
}

// v1456OnlyInSQLite are the statements that only a SQLite file gets.
var v1456OnlyInSQLite = []string{"WHERE rowid NOT IN (SELECT MIN(rowid)"}

// TestV1456EveryStatementPrepares lets PostgreSQL parse and type-check every statement of the
// source, also those no other test runs.
func TestV1456EveryStatementPrepares(t *testing.T) {
	if testPG.base == "" {
		t.Skip("needs WRM_TEST_DB_URL")
	}
	stmts, dynamic := v1456SourceStatements(t)
	t.Logf("%d statements, %d are built at run time", len(stmts), dynamic)
	ctx := context.Background()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Raw(func(x any) error {
		p, err := x.(*pgSession).d.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer p.release()
	next:
		for q, at := range stmts {
			if strings.HasPrefix(at, "pg_") { // these talk to PostgreSQL or SQLite directly
				continue
			}
			for _, no := range v1456OnlyInSQLite {
				if strings.Contains(q, no) {
					continue next
				}
			}
			if strings.Contains(q, "$1") { // PostgreSQL's own language: the connection of a node (cluster.go)
				if _, err := p.conn.Prepare(ctx, "", q, nil); err != nil {
					t.Errorf("%s: %v\n\t%s", at, err, truncateStr(q, 400))
				}
				continue
			}
			list, err := translateSQL(q)
			if err != nil {
				t.Errorf("%s: %v\n\t%s", at, err, truncateStr(q, 400))
				continue
			}
			for _, st := range list {
				// PostgreSQL 14 and 15 want a name for each subquery in FROM.
				if aliasless := v1456NamelessSubquery(st.sql); aliasless != "" {
					t.Errorf("%s: a subquery in FROM needs a name: …%s", at, aliasless)
				}
				if _, err := p.conn.Prepare(ctx, "", st.sql, nil); err != nil {
					t.Errorf("%s: %v\n\t%s", at, err, truncateStr(strings.Join(strings.Fields(q), " "), 400))
				}
			}
		}
		return nil
	})
}
