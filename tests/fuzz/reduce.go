package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"slices"
	"strings"
)

// Start with halves, then try progressively smaller groups, down to
// single items. Visit the tail first: it often uses earlier declarations.
func chunks(n int, try func(lo, hi int) bool) bool {
	for size := (n + 1) / 2; size > 0; size /= 2 {
		for hi := n; hi > 0; hi -= size {
			if try(max(0, hi-size), hi) {
				return true
			}
		}
	}
	return false
}

// The generator puts main last. Remove groups of its lines before
// examining individual expressions or definitions. Keep whole blocks
// and the generator's unused-variable guards together.
func shrinkLines(src string, keep func(string) bool, stopped func() bool) {
	lines := strings.Split(src, "\n")
	start := slices.Index(lines, "func main() {")
	if start < 0 {
		return
	}
	start++
	end := start
	var body []string
	for end < len(lines) && lines[end] != "}" {
		i := end
		end = max(i, blockEnd(lines, i)) + 1
		if end < len(lines) && strings.HasPrefix(lines[end], "\t_ = ") {
			end++
		}
		body = append(body, strings.Join(lines[i:end], "\n"))
	}
	if end == len(lines) {
		return
	}
	// Finishing the sweep at each size avoids retrying all the larger
	// groups after every small deletion. The AST pass can revisit them.
	for size := (len(body) + 1) / 2; size > 0; size /= 2 {
		for hi := len(body); hi > 0; hi -= size {
			if stopped() {
				return
			}
			short := slices.Concat(body[:max(0, hi-size)], body[hi:])
			candidate := strings.Join(slices.Concat(lines[:start], short, lines[end:]), "\n")
			if keep(candidate) {
				body = short
			}
		}
	}
}

type syntax struct {
	src  string
	file *ast.File
	set  *token.FileSet
	info gotypes.Info
}

func parseProgram(src string, imp gotypes.Importer) *syntax {
	p := &syntax{src: src, set: token.NewFileSet()}
	file, err := parser.ParseFile(p.set, "p.go", src, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil || file.Name.Name != "main" {
		return nil
	}
	p.file = file
	p.info = gotypes.Info{
		Types:     map[ast.Expr]gotypes.TypeAndValue{},
		Uses:      map[*ast.Ident]gotypes.Object{},
		Defs:      map[*ast.Ident]gotypes.Object{},
		Implicits: map[ast.Node]gotypes.Object{},
	}
	cfg := gotypes.Config{Importer: imp}
	pkg, err := cfg.Check("main", p.set, []*ast.File{file}, &p.info)
	if err != nil {
		return nil
	}
	if _, ok := pkg.Scope().Lookup("main").(*gotypes.Func); !ok {
		return nil
	}
	return p
}

// Confirmations and replay deliberately bypass the candidate cache.
// Each accepted edit starts the next pass on a freshly typed tree.
// A previously tried source cannot advance the reduction again.
func shrink(ctx context.Context, src, labeled string, limit int, check func(string) bool) (string, string) {
	if ctx.Err() != nil {
		return src, " (shrink time limit reached before the first check)"
	}
	if limit <= 0 {
		return src, " (shrink check limit reached before the first check)"
	}
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
	best := parseProgram(src, imp)
	if best == nil {
		return src, " (skipped shrinking because the source did not type-check)"
	}
	seen := map[[32]byte]bool{sha256.Sum256([]byte(src)): true}
	checks := 0
	stopped := func() bool { return checks >= limit || ctx.Err() != nil }
	try := func(s string) bool {
		if stopped() {
			return false
		}
		key := sha256.Sum256([]byte(s))
		if seen[key] {
			return false
		}
		seen[key] = true
		next := parseProgram(s, imp)
		if next == nil || stopped() {
			return false
		}
		checks++
		if !check(s) || ctx.Err() != nil {
			return false
		}
		best = next
		return true
	}
	// Never try unmarked deletions after a required probe fails.
	if labeled != "" && !try(labeled) {
		return src, ""
	}
	shrinkLines(best.src, try, stopped)
	for !stopped() && best.step(func(s string) bool { return stopped() || try(s) }) {
	}
	switch {
	case ctx.Err() != nil:
		return best.src, " (shrink time limit reached)"
	case checks >= limit:
		return best.src, fmt.Sprintf(" (shrink check limit reached at %d)", checks)
	}
	return best.src, ""
}

type edit struct {
	start, end token.Pos
	text       string
}

func remove(n ast.Node) edit { return edit{n.Pos(), n.End(), ""} }

// Include one comma in an edit to a comma-separated list.
func drop[T ast.Node](list []T, i int) edit {
	e := remove(list[i])
	if i+1 < len(list) {
		e.end = list[i+1].Pos()
	} else if i > 0 {
		e.start = list[i-1].End()
	}
	return e
}

func (p *syntax) text(n ast.Node) string {
	f := p.set.File(n.Pos())
	return p.src[f.Offset(n.Pos()):f.Offset(n.End())]
}

type attempt func(...edit) bool

func (p *syntax) step(keep func(string) bool) bool {
	try := func(edits ...edit) bool {
		if len(edits) == 0 {
			return false
		}
		edits = p.cleanup(edits)
		slices.SortFunc(edits, func(a, b edit) int { return int(a.start - b.start) })
		f := p.set.File(p.file.Pos())
		var b strings.Builder
		last := 0
		for _, e := range edits {
			start, end := f.Offset(e.start), f.Offset(e.end)
			// Avoid leaving an empty line for every deleted statement.
			if e.text == "" {
				a := strings.LastIndexByte(p.src[:start], '\n') + 1
				if z := strings.IndexByte(p.src[end:], '\n'); z >= 0 && strings.TrimSpace(p.src[a:start]) == "" && strings.TrimSpace(p.src[end:end+z]) == "" {
					start, end = a, end+z+1
				}
			}
			// Nested calls or literals can produce overlapping edits.
			if start < last {
				return false
			}
			b.WriteString(p.src[last:start])
			b.WriteString(e.text)
			last = end
		}
		b.WriteString(p.src[last:])
		data, err := format.Source([]byte(b.String()))
		return err == nil && keep(string(data))
	}
	if p.prune(try) || p.inline(try) {
		return true
	}
	for n := range ast.Preorder(p.file) {
		switch x := n.(type) {
		case *ast.BlockStmt:
			if chunks(len(x.List), func(lo, hi int) bool {
				return try(edit{x.List[lo].Pos(), x.List[hi-1].End(), ""})
			}) {
				return true
			}
		case *ast.CallExpr:
			// One println often observes several unrelated functions.
			id, ok := x.Fun.(*ast.Ident)
			if ok && (p.info.Uses[id] == gotypes.Universe.Lookup("println") || p.info.Uses[id] == gotypes.Universe.Lookup("print")) {
				for i := range x.Args {
					if try(drop(x.Args, i)) {
						return true
					}
				}
			}
		}
	}
	return p.fields(try) || p.expressions(try)
}

// Remove a local declaration or import together with its last reference.
// A separate deletion would fail type checking in either order.
func (p *syntax) cleanup(edits []edit) []edit {
	deleted := func(id *ast.Ident) bool {
		return slices.ContainsFunc(edits, func(e edit) bool {
			return e.start <= id.Pos() && id.End() <= e.end
		})
	}
	uses := map[gotypes.Object]int{}
	for id, obj := range p.info.Uses {
		if !deleted(id) {
			uses[obj]++
		}
	}
	// Work backwards so a removed initializer can release an earlier
	// variable or the last reference to an imported package.
	var locals []ast.Stmt
	for n := range ast.Preorder(p.file) {
		if b, ok := n.(*ast.BlockStmt); ok {
			locals = append(locals, b.List...)
		}
	}
	for _, stmt := range slices.Backward(locals) {
		id := localName(stmt)
		if id == nil || id.Name == "_" || uses[p.info.Defs[id]] != 0 || deleted(id) {
			continue
		}
		for n := range ast.Preorder(stmt) {
			if ref, ok := n.(*ast.Ident); ok && !deleted(ref) {
				uses[p.info.Uses[ref]]--
			}
		}
		edits = append(edits, remove(stmt))
	}
	for _, d := range p.file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			continue
		}
		var unused []edit
		for _, spec := range g.Specs {
			s := spec.(*ast.ImportSpec)
			obj := p.info.Implicits[s]
			if s.Name != nil {
				if s.Name.Name == "." || s.Name.Name == "_" {
					continue
				}
				obj = p.info.Defs[s.Name]
			}
			if uses[obj] == 0 {
				unused = append(unused, remove(s))
			}
		}
		if len(unused) == len(g.Specs) {
			edits = append(edits, remove(g))
		} else {
			edits = append(edits, unused...)
		}
	}
	return edits
}

func localName(stmt ast.Stmt) *ast.Ident {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE && len(s.Lhs) == 1 {
			id, _ := s.Lhs[0].(*ast.Ident)
			return id
		}
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok && d.Tok == token.VAR && len(d.Specs) == 1 {
			if v := d.Specs[0].(*ast.ValueSpec); len(v.Names) == 1 {
				return v.Names[0]
			}
		}
	}
	return nil
}

// Prune whole chains and cycles in one check. Follow references from
// main and init, including methods that may be called through interfaces.
func (p *syntax) prune(try attempt) bool {
	owner := map[gotypes.Object]ast.Node{}
	live := map[ast.Node]bool{}
	var roots []ast.Node
	for _, d := range p.file.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			owner[p.info.Defs[x.Name]] = x
			if x.Recv == nil && (x.Name.Name == "main" || x.Name.Name == "init") {
				roots = append(roots, x)
			}
		case *ast.GenDecl:
			for _, spec := range x.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					owner[p.info.Defs[s.Name]] = d
				case *ast.ValueSpec:
					for _, id := range s.Names {
						owner[p.info.Defs[id]] = d
					}
				}
			}
		}
	}
	var visit func(ast.Node)
	visit = func(d ast.Node) {
		if d == nil || live[d] {
			return
		}
		live[d] = true
		for n := range ast.Preorder(d) {
			if id, ok := n.(*ast.Ident); ok {
				visit(owner[p.info.Uses[id]])
				if name, ok := p.info.Defs[id].(*gotypes.TypeName); ok {
					if typ, ok := name.Type().(*gotypes.Named); ok {
						for i := range typ.NumMethods() {
							visit(owner[typ.Method(i)])
						}
					}
				}
			}
		}
	}
	for _, d := range roots {
		visit(d)
	}
	var edits []edit
	for _, d := range p.file.Decls {
		if live[d] {
			continue
		}
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			continue
		}
		e := remove(d)
		if f, ok := d.(*ast.FuncDecl); ok && f.Doc != nil {
			e.start = f.Doc.Pos()
		}
		edits = append(edits, e)
	}
	// The generator protects variables with "_ = v" even when it uses
	// them later. Drop those guards together, along with dead locals.
	for _, root := range roots {
		for n := range ast.Preorder(root) {
			a, ok := n.(*ast.AssignStmt)
			if !ok || a.Tok != token.ASSIGN || len(a.Lhs) != 1 {
				continue
			}
			id, blank := a.Lhs[0].(*ast.Ident)
			_, variable := a.Rhs[0].(*ast.Ident)
			if blank && id.Name == "_" && variable {
				edits = append(edits, remove(a))
			}
		}
	}
	if try(slices.Clone(edits)...) {
		return true
	}
	// A compile error can be in an unreachable function.
	return len(edits) > 1 && chunks(len(edits), func(lo, hi int) bool {
		return try(slices.Clone(edits[lo:hi])...)
	})
}

// Remove a parameter at every direct call or a struct field at every
// literal. A remaining use, indirect call or interface mismatch will
// fail the in-memory type check.
func (p *syntax) fields(try attempt) bool {
	for n := range ast.Preorder(p.file) {
		var fields *ast.FieldList
		switch x := n.(type) {
		case *ast.FuncDecl:
			fields = x.Type.Params
		case *ast.StructType:
			fields = x.Fields
		default:
			continue
		}
		index := 0
		for i, f := range fields.List {
			for j := range max(1, len(f.Names)) {
				e := drop(fields.List, i)
				if len(f.Names) > 1 {
					e = drop(f.Names, j)
				}
				edits := []edit{e}
				for node := range ast.Preorder(p.file) {
					switch x := n.(type) {
					case *ast.FuncDecl:
						c, ok := node.(*ast.CallExpr)
						if ok && index < len(c.Args) && p.callee(c.Fun) == p.info.Defs[x.Name] {
							edits = append(edits, drop(c.Args, index))
						}
					case *ast.StructType:
						lit, ok := node.(*ast.CompositeLit)
						if ok && p.info.TypeOf(lit).Underlying() == p.info.TypeOf(x) {
							if k := p.fieldIndex(lit, f, j, index); k >= 0 {
								edits = append(edits, drop(lit.Elts, k))
							}
						}
					}
				}
				if try(edits...) {
					return true
				}
				index++
			}
		}
	}
	return false
}

func (p *syntax) callee(fun ast.Expr) gotypes.Object {
	switch f := fun.(type) {
	case *ast.Ident:
		return p.info.Uses[f]
	case *ast.SelectorExpr:
		return p.info.Uses[f.Sel]
	case *ast.IndexExpr:
		return p.callee(f.X)
	case *ast.IndexListExpr:
		return p.callee(f.X)
	}
	return nil
}

func (p *syntax) fieldIndex(lit *ast.CompositeLit, f *ast.Field, j, index int) int {
	for k, item := range lit.Elts {
		pair, keyed := item.(*ast.KeyValueExpr)
		if !keyed {
			if index < len(lit.Elts) {
				return index
			}
			break
		}
		if id, ok := pair.Key.(*ast.Ident); ok && len(f.Names) > 0 && p.info.Uses[id] == p.info.Defs[f.Names[j]] {
			return k
		}
	}
	return -1
}

func (p *syntax) inline(try attempt) bool {
	for n := range ast.Preorder(p.file) {
		switch x := n.(type) {
		case *ast.ForStmt:
			if cond, ok := x.Cond.(*ast.BinaryExpr); ok && (cond.Op == token.LSS || cond.Op == token.LEQ) {
				if bound := p.text(cond.Y); bound != "1" && bound != "0" && try(edit{cond.Y.Pos(), cond.Y.End(), "1"}) {
					return true
				}
			}
			// Keep the initializer only when the body needs it.
			if try(edit{x.Pos(), x.Body.Pos(), ""}) {
				return true
			}
			if x.Init != nil && try(edit{x.Pos(), x.Init.Pos(), "{\n"}, edit{x.Init.End(), x.Body.Lbrace + 1, "\n"}) {
				return true
			}
		case *ast.IfStmt:
			if try(edit{x.Pos(), x.Body.Pos(), ""}, edit{x.Body.End(), x.End(), ""}) {
				return true
			}
			if x.Else != nil && try(edit{x.Pos(), x.Else.Pos(), ""}) {
				return true
			}
		case *ast.SwitchStmt:
			for _, stmt := range x.Body.List {
				c := stmt.(*ast.CaseClause)
				if len(c.Body) > 0 && try(edit{x.Pos(), c.Colon + 1, "{\n"}, edit{c.End(), x.End(), "\n}"}) {
					return true
				}
			}
		case *ast.BlockStmt:
			for _, stmt := range x.List {
				if b, ok := stmt.(*ast.BlockStmt); ok && try(removeBrace(b.Lbrace), removeBrace(b.Rbrace)) {
					return true
				}
			}
		}
	}
	return false
}

func removeBrace(pos token.Pos) edit { return edit{pos, pos + 1, ""} }

func (p *syntax) expressions(try attempt) bool {
	for n := range ast.Preorder(p.file) {
		x, ok := n.(ast.Expr)
		if !ok || !p.info.Types[x].IsValue() {
			continue
		}
		t := p.info.TypeOf(x)
		// A constant can discard both operands in one check.
		if basic, ok := t.Underlying().(*gotypes.Basic); ok {
			var value string
			switch {
			case basic.Info()&gotypes.IsNumeric != 0:
				value = "0"
			case basic.Info()&gotypes.IsBoolean != 0:
				value = "false"
			case basic.Info()&gotypes.IsString != 0:
				value = `""`
			}
			if value != "" && p.text(x) != value && try(edit{x.Pos(), x.End(), value}) {
				return true
			}
		}
		var operands []ast.Expr
		switch e := x.(type) {
		case *ast.BinaryExpr:
			operands = []ast.Expr{e.X, e.Y}
		case *ast.UnaryExpr:
			operands = []ast.Expr{e.X}
		case *ast.ParenExpr:
			operands = []ast.Expr{e.X}
		case *ast.CallExpr:
			operands = e.Args
		}
		for _, op := range operands {
			if gotypes.Identical(p.info.TypeOf(op), t) && try(edit{x.Pos(), op.Pos(), ""}, edit{op.End(), x.End(), ""}) {
				return true
			}
		}
	}
	return false
}
