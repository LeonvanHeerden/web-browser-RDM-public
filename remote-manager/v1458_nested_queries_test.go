package main

import (
	"fmt"
	"go/ast"
	"go/build"
	goimporter "go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// A loop over rows, and a transaction, hold a connection of the pool. Code that asks db again in
// the meantime needs a second one. When as many requests as the pool has connections do that at
// the same time, each waits for a connection that another one holds, for ever, and the whole WRM
// stands still. So: read the rows first, then ask again. In a transaction ask tx, not db.
//
// The same happens with a lock: one request holds a connection and waits for the lock, another
// one holds the lock and waits for a connection.
//
// nestedQueries finds the places in the source, also through the functions that are called.

type nestedChecker struct {
	fset   *token.FileSet
	info   *types.Info
	funcs  map[types.Object]*nestedFunc
	lits   map[*ast.FuncLit]*nestedFunc
	named  []types.Type // the types of the package, for calls through an interface
	db     types.Object // the pool of WRM
	goal   map[*ast.CallExpr][]*nestedFunc
	params map[types.Object]bool
	edges  map[[2]types.Object]map[string]string // what is held, what is waited for: place and how
	grew   bool
}

// nestedFunc is what a function does with the pools. A pool is known by the variable that holds
// it: db, or a parameter, which the caller replaces by what it passes.
type nestedFunc struct {
	params []types.Object
	body   *ast.BlockStmt
	needs  map[types.Object]string                // pools that it takes a connection of, and how
	calls  map[types.Object]map[types.Object]bool // function parameters it calls, and the pools it holds then
}

func nestedQueries(fset *token.FileSet, files []*ast.File) []string {
	c := &nestedChecker{fset: fset, funcs: map[types.Object]*nestedFunc{}, lits: map[*ast.FuncLit]*nestedFunc{}, goal: map[*ast.CallExpr][]*nestedFunc{},
		params: map[types.Object]bool{}, edges: map[[2]types.Object]map[string]string{},
		info: &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}}
	// Only database/sql is read for real. What other packages return is unknown, and that is
	// enough here and a hundred times faster.
	conf := types.Config{Importer: onlySQL{goimporter.ForCompiler(fset, "source", nil)}, Error: func(error) {}}
	pkg, _ := conf.Check("main", fset, files, c.info)
	c.db = pkg.Scope().Lookup("db")
	for _, n := range pkg.Scope().Names() {
		if t, ok := pkg.Scope().Lookup(n).(*types.TypeName); ok {
			c.named = append(c.named, t.Type())
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Body != nil {
					c.funcs[c.info.Defs[n.Name]] = c.newFunc(n.Type, n.Body)
				}
			case *ast.FuncLit:
				c.lits[n] = c.newFunc(n.Type, n.Body)
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool { // name := func…, var name = func…, name = func…
			switch n := n.(type) {
			case *ast.ValueSpec:
				for i, v := range n.Values {
					if l, ok := v.(*ast.FuncLit); ok && i < len(n.Names) {
						c.funcs[c.info.Defs[n.Names[i]]] = c.lits[l]
					}
				}
			case *ast.AssignStmt:
				for i, v := range n.Rhs {
					if l, ok := v.(*ast.FuncLit); ok && len(n.Lhs) == len(n.Rhs) {
						if o := c.object(n.Lhs[i]); o != nil {
							c.funcs[o] = c.lits[l]
						}
					}
				}
			}
			return true
		})
	}
	for c.grew = true; c.grew; {
		c.grew = false
		for _, f := range c.funcs {
			c.walk(f)
		}
		for _, f := range c.lits {
			c.walk(f)
		}
	}
	var out []string
	for pair, places := range c.edges {
		pool := pair[0].Type().String() == "*database/sql.DB"
		if pool && (pair[1] == pair[0] || len(c.edges[[2]types.Object{pair[1], pair[0]}]) > 0) {
			for at, how := range places {
				out = append(out, at+": "+how)
			}
		}
	}
	sort.Strings(out)
	return out
}

type onlySQL struct{ types.Importer }

func (i onlySQL) Import(path string) (*types.Package, error) {
	if path != "database/sql" {
		return nil, fmt.Errorf("not needed")
	}
	return i.Importer.Import(path)
}

func (c *nestedChecker) newFunc(t *ast.FuncType, body *ast.BlockStmt) *nestedFunc {
	f := &nestedFunc{body: body, needs: map[types.Object]string{}, calls: map[types.Object]map[types.Object]bool{}}
	for _, p := range t.Params.List {
		for _, n := range p.Names {
			f.params = append(f.params, c.info.Defs[n])
			c.params[c.info.Defs[n]] = true
		}
	}
	return f
}

// object is the variable, field or function that an expression names.
func (c *nestedChecker) object(e ast.Expr) types.Object {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		if o := c.info.Defs[e]; o != nil {
			return o
		}
		return c.info.Uses[e]
	case *ast.SelectorExpr:
		return c.info.Uses[e.Sel]
	}
	return nil
}

func (c *nestedChecker) typeOf(e ast.Expr) string {
	if t := c.info.TypeOf(e); t != nil {
		return t.String()
	}
	return ""
}

// pool is the variable of e, when e can be a pool: a *sql.DB, or an interface that can hold one.
func (c *nestedChecker) pool(e ast.Expr) types.Object {
	if t := c.info.TypeOf(e); t == nil || t.String() != "*database/sql.DB" && !types.IsInterface(t) {
		return nil
	}
	return c.object(e)
}

// held are the connections that are taken at one place of a function: the variable with the
// rows or the transaction, and the pools they belong to.
type held map[types.Object]map[types.Object]bool

func (h held) copy() held {
	out := held{}
	for k, v := range h {
		out[k] = v
	}
	return out
}

// endedIn takes over what a branch has closed, when the code goes on after it. After
// "if err != nil { tx.Rollback(); return }" the transaction is still open.
func (h held) endedIn(branch held, s ast.Stmt) {
	b, ok := s.(*ast.BlockStmt)
	if !ok || len(b.List) == 0 {
		return
	}
	switch b.List[len(b.List)-1].(type) {
	case *ast.ReturnStmt, *ast.BranchStmt:
		return
	}
	for o := range h {
		if branch[o] == nil {
			delete(h, o)
		}
	}
}

func (h held) pools() map[types.Object]bool {
	out := map[types.Object]bool{}
	for _, v := range h {
		for p := range v {
			out[p] = true
		}
	}
	return out
}

func (c *nestedChecker) walk(f *nestedFunc) {
	h := held{}
	for _, p := range f.params {
		if p != nil && p.Type().String() == "*database/sql.Rows" {
			h[p] = map[types.Object]bool{c.db: true}
		}
	}
	c.stmt(f, f.body, h)
}

// stmt follows the statements in their order. h changes for the statements after this one; what
// ends in a branch (tx.Rollback and return) ends only there.
func (c *nestedChecker) stmt(f *nestedFunc, s ast.Stmt, h held) {
	switch s := s.(type) {
	case nil:
	case *ast.BlockStmt:
		for _, x := range s.List {
			c.stmt(f, x, h)
		}
	case *ast.IfStmt:
		c.stmt(f, s.Init, h)
		c.expr(f, s.Cond, h)
		in, other := h.copy(), h.copy()
		c.stmt(f, s.Body, in)
		c.stmt(f, s.Else, other)
		h.endedIn(in, s.Body)
		h.endedIn(other, s.Else)
	case *ast.ForStmt:
		c.stmt(f, s.Init, h)
		c.expr(f, s.Cond, h)
		in := h.copy()
		c.stmt(f, s.Body, in)
		c.stmt(f, s.Post, in)
		if call, ok := s.Cond.(*ast.CallExpr); ok && !breaksOut(s.Body) {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Next" {
				delete(h, c.object(sel.X)) // after the last row the connection is free
			}
		}
	case *ast.RangeStmt:
		c.expr(f, s.X, h)
		c.stmt(f, s.Body, h.copy())
	case *ast.SwitchStmt:
		c.stmt(f, s.Init, h)
		c.expr(f, s.Tag, h)
		c.stmt(f, s.Body, h.copy())
	case *ast.TypeSwitchStmt:
		c.stmt(f, s.Init, h)
		c.stmt(f, s.Assign, h)
		c.stmt(f, s.Body, h.copy())
	case *ast.SelectStmt:
		c.stmt(f, s.Body, h.copy())
	case *ast.CaseClause:
		in := h.copy()
		for _, e := range s.List {
			c.expr(f, e, in)
		}
		for _, x := range s.Body {
			c.stmt(f, x, in)
		}
	case *ast.CommClause:
		in := h.copy()
		c.stmt(f, s.Comm, in)
		for _, x := range s.Body {
			c.stmt(f, x, in)
		}
	case *ast.LabeledStmt:
		c.stmt(f, s.Stmt, h)
	case *ast.ExprStmt:
		c.expr(f, s.X, h)
	case *ast.SendStmt:
		c.expr(f, s.Value, h)
	case *ast.ReturnStmt:
		for _, e := range s.Results {
			c.expr(f, e, h)
		}
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok {
			for _, sp := range d.Specs {
				if v, ok := sp.(*ast.ValueSpec); ok {
					for _, e := range v.Values {
						c.expr(f, e, h)
					}
				}
			}
		}
	case *ast.DeferStmt:
		// It runs at the end: what it needs counts for the callers, not for this place.
		if name := calledName(s.Call); name != "Close" && name != "Rollback" && name != "Unlock" && name != "RUnlock" {
			c.expr(f, s.Call, held{})
		}
	case *ast.GoStmt: // another goroutine: nobody waits for it here
		for _, e := range s.Call.Args {
			if _, lit := e.(*ast.FuncLit); !lit {
				c.expr(f, e, h)
			}
		}
	case *ast.AssignStmt:
		for _, e := range s.Rhs {
			c.expr(f, e, h)
		}
		if len(s.Rhs) != 1 {
			return
		}
		call, ok := ast.Unparen(s.Rhs[0]).(*ast.CallExpr)
		if !ok {
			return
		}
		for _, l := range s.Lhs {
			switch t := c.typeOf(l); t {
			case "*database/sql.Rows", "*database/sql.Tx", "*database/sql.Conn":
				taken := map[types.Object]bool{}
				for p := range c.callNeeds(call) {
					taken[p] = true
				}
				if o := c.object(l); o != nil && len(taken) > 0 {
					h[o] = taken
				}
			}
		}
	}
}

func breaksOut(b *ast.BlockStmt) (out bool) {
	ast.Inspect(b, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit:
			return false
		case *ast.BranchStmt:
			out = out || n.Tok == token.BREAK
		}
		return true
	})
	return out
}

func calledName(call *ast.CallExpr) string {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func (c *nestedChecker) expr(f *nestedFunc, e ast.Expr, h held) {
	if e == nil {
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false // looked at where it is called
		}
		if call, ok := n.(*ast.CallExpr); ok {
			c.call(f, call, h)
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				switch sel.Sel.Name {
				case "Close", "Commit", "Rollback", "Unlock", "RUnlock": // it is free again
					delete(h, c.object(sel.X))
				case "Lock", "RLock":
					if o := c.object(sel.X); o != nil && c.funcOf(sel) == nil {
						h[o] = map[types.Object]bool{o: true}
					}
				}
			}
		}
		return true
	})
}

func (c *nestedChecker) call(f *nestedFunc, call *ast.CallExpr, h held) {
	pools := h.pools()
	for p, how := range c.callNeeds(call) {
		if f.needs[p] == "" {
			f.needs[p], c.grew = how, true
		}
		for held := range pools {
			c.edge(held, p, call, how)
		}
	}
	// note keeps that f calls a function that it got, or that a function around it got.
	note := func(o types.Object, holds map[types.Object]bool) {
		if f.calls[o] == nil {
			f.calls[o], c.grew = map[types.Object]bool{}, true
		}
		for p := range holds {
			if !f.calls[o][p] {
				f.calls[o][p], c.grew = true, true
			}
		}
	}
	if o := c.object(call.Fun); c.params[o] {
		note(o, pools)
	}
	for _, g := range c.targets(call) {
		for o, holds := range g.calls {
			with := joined(pools, nil)
			for p := range holds {
				if q := c.passed(g, call, p); q != nil {
					with[q] = true
				}
			}
			a := g.argument(call, o)
			if a == nil {
				if !g.isParam(o) {
					note(o, with)
				}
				continue
			}
			if o := c.object(a); c.params[o] {
				note(o, with)
			}
			if p := c.funcOf(a); p != nil {
				for need, how := range p.needs {
					for held := range with {
						c.edge(held, need, a, "in the function for "+calledName(call)+": "+how)
					}
				}
				for o, more := range p.calls {
					if !p.isParam(o) {
						note(o, joined(with, more))
					}
				}
			}
		}
	}
}

func joined(a, b map[types.Object]bool) map[types.Object]bool {
	out := map[types.Object]bool{}
	for _, m := range []map[types.Object]bool{a, b} {
		for o := range m {
			out[o] = true
		}
	}
	return out
}

// edge: at the place at, code that holds one thing waits for another.
func (c *nestedChecker) edge(holds, needs types.Object, at ast.Node, how string) {
	pair := [2]types.Object{holds, needs}
	if c.edges[pair] == nil {
		c.edges[pair] = map[string]string{}
	}
	p := c.fset.Position(at.Pos())
	c.edges[pair][fmt.Sprintf("%s:%d", filepath.Base(p.Filename), p.Line)] = how
}

func (f *nestedFunc) isParam(o types.Object) bool {
	for _, p := range f.params {
		if p == o {
			return true
		}
	}
	return false
}

// argument is what a call passes for the parameter o.
func (f *nestedFunc) argument(call *ast.CallExpr, o types.Object) ast.Expr {
	for i, p := range f.params {
		if p == o && i < len(call.Args) {
			return call.Args[i]
		}
	}
	return nil
}

func (c *nestedChecker) funcOf(e ast.Expr) *nestedFunc {
	if e == nil {
		return nil
	}
	if l, ok := ast.Unparen(e).(*ast.FuncLit); ok {
		return c.lits[l]
	}
	if o := c.object(e); o != nil {
		return c.funcs[o]
	}
	return nil
}

// targets are the functions of the package that a call can run.
func (c *nestedChecker) targets(call *ast.CallExpr) []*nestedFunc {
	out, ok := c.goal[call]
	if !ok {
		out = c.findTargets(call)
		c.goal[call] = out
	}
	return out
}

func (c *nestedChecker) findTargets(call *ast.CallExpr) []*nestedFunc {
	if f := c.funcOf(call.Fun); f != nil {
		return []*nestedFunc{f}
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	recv := c.info.TypeOf(sel.X)
	if recv == nil || !types.IsInterface(recv) {
		return nil
	}
	var out []*nestedFunc
	for _, t := range c.named {
		if it := recv.Underlying().(*types.Interface); it.NumMethods() == 0 || types.IsInterface(t) || !types.Implements(types.NewPointer(t), it) {
			continue
		}
		if o, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, sel.Sel.Name); o != nil && c.funcs[o] != nil {
			out = append(out, c.funcs[o])
		}
	}
	return out
}

// passed is the pool of the caller behind a pool that the called function knows.
func (c *nestedChecker) passed(g *nestedFunc, call *ast.CallExpr, p types.Object) types.Object {
	if !g.isParam(p) {
		return p
	}
	if a := g.argument(call, p); a != nil {
		return c.pool(a)
	}
	return nil
}

// callNeeds are the pools that a call takes a connection of.
func (c *nestedChecker) callNeeds(call *ast.CallExpr) map[types.Object]string {
	out := map[types.Object]string{}
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		switch sel.Sel.Name {
		case "Lock", "RLock":
			if o := c.object(sel.X); o != nil && c.funcOf(sel) == nil {
				out[o] = "the lock " + o.Name()
			}
		case "Query", "QueryContext", "QueryRow", "QueryRowContext", "Exec", "ExecContext", "Begin", "BeginTx", "Conn", "Ping", "PingContext", "Prepare", "PrepareContext":
			if p := c.pool(sel.X); p != nil && (c.typeOf(sel.X) == "*database/sql.DB" || strings.HasSuffix(c.typeOf(sel.X), "dbHandle")) {
				out[p] = p.Name() + "." + sel.Sel.Name
			}
		}
	}
	for _, g := range c.targets(call) {
		for p, how := range g.needs {
			if q := c.passed(g, call, p); q != nil && out[q] == "" {
				if strings.Count(how, " > ") < 6 {
					how = calledName(call) + " > " + how
				}
				out[q] = how
			}
		}
		for o := range g.calls { // a function that it gets and calls
			if p := c.funcOf(g.argument(call, o)); p != nil {
				for q, how := range p.needs {
					if out[q] == "" {
						out[q] = how
					}
				}
			}
		}
	}
	if len(c.targets(call)) == 0 { // a function of another package: it may call what it gets
		for _, a := range call.Args {
			if l, ok := a.(*ast.FuncLit); ok && calledName(call) != "AfterFunc" {
				for q, how := range c.lits[l].needs {
					if out[q] == "" {
						out[q] = how
					}
				}
			}
		}
	}
	return out
}

func parseForNested(t *testing.T, fset *token.FileSet, name string, src interface{}) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestV1458NoNestedQueries(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		if ok, _ := build.Default.MatchFile(".", e.Name()); ok {
			files = append(files, parseForNested(t, fset, e.Name(), nil))
		}
	}
	if len(files) < 100 {
		t.Fatalf("only %d files of the source were found", len(files))
	}
	for _, place := range nestedQueries(fset, files) {
		t.Errorf("%s\n\tneeds a second connection while the first one is taken: read the rows first, then ask again (in a transaction ask tx)", place)
	}
}

// The check itself: what it must find, and what is fine.
func TestV1458NestedQueriesAreFound(t *testing.T) {
	const src = `package main

import "database/sql"

var db *sql.DB

type registry struct { sync.Mutex; m map[int]bool }

var reg registry

type row interface{ Scan(...any) error }

func each(q string, f func(row) error) {
	rows, _ := db.Query(q)
	defer rows.Close()
	for rows.Next() { f(rows) }
}

func list[T any](q string, scan func(row) (T, error)) (out []T) {
	each(q, func(r row) error { v, err := scan(r); out = append(out, v); return err })
	return out
}

func inTx(f func(tx *sql.Tx)) {
	tx, _ := db.Begin()
	defer tx.Rollback()
	f(tx)
	if tx.Commit() != nil { return }
	name(1)
}

func name(id int) string { var n string; db.QueryRow("").Scan(&n); return n }
func count(tx *sql.Tx) { tx.QueryRow("") }
func running(id int) bool { reg.Lock(); defer reg.Unlock(); return reg.m[id] }
func stop(ok func(int) bool) { reg.Lock(); defer reg.Unlock(); ok(1) }
func stopAll() { stop(func(id int) bool { return name(id) != "" }) }

func bad() {
	rows, _ := db.Query("")
	defer rows.Close()
	db.Exec("") // FOUND
	for rows.Next() {
		name(1) // FOUND
		running(1) // FOUND
	}
	each("", func(r row) error { name(1); return nil }) // FOUND
	list("", func(r row) (string, error) { return name(1), nil }) // FOUND
	inTx(func(tx *sql.Tx) { name(1) }) // FOUND
	if rows, err := db.Query(""); err == nil {
		for rows.Next() { if name(1) == "" { break } } // FOUND
		name(1) // FOUND
		rows.Close()
	}
	tx, err := db.Begin()
	if err != nil { tx.Rollback(); return }
	name(1) // FOUND
	tx.Commit()
}

func good() {
	rows, _ := db.Query("")
	defer rows.Close()
	for rows.Next() { go name(1) }
	name(1)
	each("", func(r row) error { return nil })
	if more, err := db.Query(""); err == nil {
		for more.Next() {}
		more.Close()
	}
	name(1)
	running(1)
	inTx(func(tx *sql.Tx) { count(tx) })
	tx, _ := db.Begin()
	if tx.Commit() != nil { name(1) }
	name(1)
	list("", func(r row) (string, error) { return "", r.Scan() })
}
`
	fset := token.NewFileSet()
	got := map[string]bool{}
	for _, place := range nestedQueries(fset, []*ast.File{parseForNested(t, fset, "src.go", src)}) {
		at, _, _ := strings.Cut(place, ": ")
		got[at] = true
	}
	for i, line := range strings.Split(src, "\n") {
		at := fmt.Sprintf("src.go:%d", i+1)
		if want := strings.Contains(line, "// FOUND"); want != got[at] {
			t.Errorf("%s: found %v, want %v: %s", at, got[at], want, strings.TrimSpace(line))
		}
	}
}
