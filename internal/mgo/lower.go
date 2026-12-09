package mgo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
)

// edit replaces the original bytes [start, end) with text.
type edit struct {
	start, end int
	text       string
}

// tryForm is the statement form of a ?.
type tryForm int

const (
	tryBare   tryForm = iota // call?
	tryDefine                // a, b := call?
	tryAssign                // a, b = call?
	tryReturn                // return call?
)

// try is one ? site, in original offsets.
type try struct {
	form   tryForm
	q      int // the ?
	stmt   int // start of the statement
	lhsEnd int // end of the last left-hand expression (define and assign)
	call   int // the start of the call
	rparen int // the closing parenthesis of the call
	zeros  []string
	k      int // number of the hidden error variable
}

// lowered is a .mgo file after pass 2: the edits that are known without
// types, and the ? sites whose lowering needs the result count.
type lowered struct {
	file     File
	m        *marked
	tf       *token.File // the marked text, parsed
	edits    []edit
	tries    []try
	enums    []*enumDecl
	matches  []*matchSite
	goFors   []goFor
	kernels  []kernelDecl
	launches []launchSite
	nshared  int  // shared var declarations so far
	pkgEnd   int  // end of the package name, where the support import goes
	cgo      bool // the file imports a C header (cimport.go)
	// arrays is set when the file has an expression the array lowering
	// may take (arrays.go): Gen then asks the type pass about the file.
	arrays bool
}

// lowerAll runs passes 1 and 2 over files, then lowers the match
// statements with the enums of each package (the files of one directory).
// It returns the files without errors.
func lowerAll(files []File) ([]*lowered, ErrorList) {
	var errs ErrorList
	var lows []*lowered
	for _, f := range files {
		l, e := lowerFile(f)
		errs = append(errs, e...)
		if l != nil {
			lows = append(lows, l)
		}
	}
	enums := map[string]map[string]*enumDecl{} // dir, variant name
	for _, l := range lows {
		d := filepath.Dir(l.file.Name)
		if enums[d] == nil {
			enums[d] = map[string]*enumDecl{}
		}
		for _, e := range l.enums {
			for _, v := range e.variants {
				enums[d][v.name] = e
			}
		}
	}
	kernels := map[string]map[string]bool{} // dir, kernel name
	for _, l := range lows {
		d := filepath.Dir(l.file.Name)
		for _, k := range l.kernels {
			if kernels[d] == nil {
				kernels[d] = map[string]bool{}
			}
			kernels[d][k.name] = true
		}
	}
	ok := lows[:0]
	for _, l := range lows {
		l.edits = append(l.edits, l.launchEdits(kernels[filepath.Dir(l.file.Name)])...)
		var fe ErrorList
		for k, s := range l.matches {
			eds, e := l.matchEdits(s, l.tf, enums[filepath.Dir(l.file.Name)], k+1)
			fe = append(fe, e...)
			l.edits = append(l.edits, eds...)
		}
		if fe != nil {
			errs = append(errs, fe...)
			continue
		}
		ok = append(ok, l)
	}
	return ok, errs
}

// lowerFile runs passes 1 and 2 over one file.
func lowerFile(f File) (*lowered, ErrorList) {
	m, errs := mark(f.Name, f.Src)
	if errs != nil {
		return nil, errs
	}
	l := &lowered{file: f, m: m}
	if len(m.segs) == 0 && !m.cimport && !m.gpu {
		// No construct: the file is Go, and lowers to itself unless the type
		// pass finds array sites. go/parser and gc report its errors.
		if af, err := parser.ParseFile(token.NewFileSet(), f.Name, m.text, parser.SkipObjectResolution); err == nil {
			l.arrays = arrayShaped(af)
		}
		return l, nil
	}
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, f.Name, m.text, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, l.syntaxErrors(err)
	}
	tf := fset.File(af.Pos())
	l.tf = tf
	l.arrays = arrayShaped(af)
	off := func(p token.Pos) int { return m.orig(tf.Offset(p)) }
	l.pkgEnd = off(af.Name.End())
	var stack []ast.Node
	n := 0
	ast.Inspect(af, func(nd ast.Node) bool {
		if nd == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, nd)
		if id, ok := nd.(*ast.Ident); ok && reserved(id.Name) && !m.inMarker(tf.Offset(id.Pos())) {
			errs = append(errs, m.errAt(off(id.Pos()), CodeReserved,
				fmt.Sprintf("the name %s is reserved in .mgo files; rename it", id.Name)))
		}
		switch x := nd.(type) {
		case *ast.GenDecl:
			if x.Tok == token.TYPE && len(x.Specs) == 1 {
				e, ee := l.enumOf(x, x.Specs[0].(*ast.TypeSpec), tf)
				errs = append(errs, ee...)
				if e != nil {
					l.enums = append(l.enums, e)
					l.edits = append(l.edits, l.enumEdits(e)...)
				}
			}
		case *ast.LabeledStmt:
			if x.Label.Name == "mgoGoFor_" && m.inMarker(tf.Offset(x.Label.Pos())) {
				errs = append(errs, l.goForSite(x, stack, off)...)
			}
			if x.Label.Name == "mgoShared_" && m.inMarker(tf.Offset(x.Label.Pos())) {
				errs = append(errs, l.sharedVar(x, stack, off)...)
			}
		case *ast.SwitchStmt:
			if c, ok := x.Tag.(*ast.CallExpr); ok && len(c.Args) == 1 {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "mgoMatch_" && m.inMarker(tf.Offset(id.Pos())) {
					l.matches = append(l.matches, &matchSite{sw: x, subject: c.Args[0], kw: off(x.Switch), rbrace: off(x.Body.Rbrace)})
				}
			}
		}
		c, ok := nd.(*ast.CallExpr)
		if !ok || len(c.Args) != 0 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "mgoTry_" || !m.inMarker(tf.Offset(sel.Sel.Pos())) {
			return true
		}
		q := off(sel.Sel.Pos())
		call, ok := ast.Unparen(sel.X).(*ast.CallExpr)
		if !ok {
			errs = append(errs, m.errAt(q, CodeTryCall, "? applies only to a call whose last result is an error"))
			return true
		}
		t := try{q: q, call: off(call.Pos()), rparen: off(call.Rparen)}
		if !l.siteForm(&t, stack, c, off) {
			errs = append(errs, m.errAt(q, CodeNested, "use ? only at the end of a statement"))
			return true
		}
		if l.inGoFor(stack) {
			errs = append(errs, m.errAt(q, CodeGoForLeave, "? cannot return from a go for body: each iteration runs as a call of its own"))
			return true
		}
		ft := enclosingFunc(stack)
		zeros, ok := zeroResults(ft)
		if !ok {
			errs = append(errs, m.errAt(q, CodeTryFunc, "? returns an error, but the enclosing function's last result is not error"))
			return true
		}
		n++
		t.k, t.zeros = n, zeros
		l.tries = append(l.tries, t)
		return true
	})
	if len(errs) > 0 {
		return nil, errs
	}
	if e := l.kernelScan(af, tf, off); e != nil {
		return nil, e
	}
	if m.cimport {
		eds, e := l.cImports(af, tf)
		if e != nil {
			return nil, e
		}
		l.edits = append(l.edits, eds...)
	}
	return l, nil
}

// siteForm finds the statement form of the ? whose marker call is c.
func (l *lowered) siteForm(t *try, stack []ast.Node, c *ast.CallExpr, off func(token.Pos) int) bool {
	if len(stack) < 3 {
		return false
	}
	parent, grand := stack[len(stack)-2], stack[len(stack)-3]
	inBlock := func() bool {
		switch grand.(type) {
		case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause, *ast.LabeledStmt:
			return true
		}
		return false
	}
	switch p := parent.(type) {
	case *ast.ExprStmt:
		if p.X == c && inBlock() {
			t.form, t.stmt = tryBare, off(p.Pos())
			return true
		}
	case *ast.AssignStmt:
		if len(p.Rhs) == 1 && p.Rhs[0] == c && inBlock() && (p.Tok == token.DEFINE || p.Tok == token.ASSIGN) {
			t.form, t.stmt, t.lhsEnd = tryAssign, off(p.Pos()), off(p.Lhs[len(p.Lhs)-1].End())
			if p.Tok == token.DEFINE {
				t.form = tryDefine
			}
			return true
		}
	case *ast.ReturnStmt:
		if len(p.Results) == 1 && p.Results[0] == c {
			t.form, t.stmt = tryReturn, off(p.Pos())
			return true
		}
	}
	return false
}

// enclosingFunc is the type of the innermost function on the stack.
func enclosingFunc(stack []ast.Node) *ast.FuncType {
	for i := len(stack) - 1; i >= 0; i-- {
		switch f := stack[i].(type) {
		case *ast.FuncLit:
			return f.Type
		case *ast.FuncDecl:
			return f.Type
		}
	}
	return nil
}

// zeroResults returns the zero value expressions of every result of ft
// but the last, which must be error.
func zeroResults(ft *ast.FuncType) ([]string, bool) {
	if ft == nil || ft.Results == nil || len(ft.Results.List) == 0 {
		return nil, false
	}
	var types_ []ast.Expr
	for _, f := range ft.Results.List {
		k := max(len(f.Names), 1)
		for range k {
			types_ = append(types_, f.Type)
		}
	}
	if id, ok := types_[len(types_)-1].(*ast.Ident); !ok || id.Name != "error" {
		return nil, false
	}
	var z []string
	for _, t := range types_[:len(types_)-1] {
		z = append(z, "*new("+types.ExprString(t)+")")
	}
	return z, true
}

// reserved reports whether name is in the space the lowering uses.
func reserved(name string) bool {
	return strings.HasPrefix(name, "_mgo") || strings.HasPrefix(name, "mgo") && strings.HasSuffix(name, "_")
}

// syntaxErrors maps the errors of go/parser on the marked text back to
// the original file.
func (l *lowered) syntaxErrors(err error) ErrorList {
	el, ok := err.(scanner.ErrorList)
	if !ok {
		return ErrorList{{File: l.file.Name, Line: 1, Col: 1, Msg: err.Error()}}
	}
	var out ErrorList
	for _, e := range el {
		out = append(out, l.m.errAt(l.m.orig(e.Pos.Offset), "", strings.ReplaceAll(e.Msg, "mgoTry_", "?")))
	}
	return out
}

// sites lists the calls of call? statements, whose lowering needs the
// result count.
func (l *lowered) sites() []Site {
	var s []Site
	if l.arrays {
		s = append(s, arraysSite(l.file))
	}
	for _, t := range l.tries {
		if t.form == tryBare {
			line, col := l.m.pos(t.rparen)
			s = append(s, Site{File: l.file.Name, Line: line, Col: col, Call: string(l.m.src[t.call : t.rparen+1])})
		}
	}
	s = append(s, l.goForSites()...)
	return append(s, l.kernelSites()...)
}

// tryEdits returns the edits of every ?. info gives the result counts of
// bare sites; typePass lowers bare sites to the plain call.
func (l *lowered) tryEdits(info map[Site]Result, typePass bool) ([]edit, ErrorList) {
	var eds []edit
	var errs ErrorList
	for _, t := range l.tries {
		e := fmt.Sprintf("_mgoErr%d", t.k)
		ret := "{ return " + strings.Join(append(append([]string{}, t.zeros...), e), ", ") + " }"
		switch t.form {
		case tryReturn:
			eds = append(eds, edit{t.q, t.q + 1, ""})
		case tryDefine:
			eds = append(eds, edit{t.lhsEnd, t.lhsEnd, ", " + e}, edit{t.q, t.q + 1, "; if " + e + " != nil " + ret})
		case tryAssign:
			eds = append(eds, edit{t.stmt, t.stmt, "{ var " + e + " error; "},
				edit{t.lhsEnd, t.lhsEnd, ", " + e},
				edit{t.q, t.q + 1, "; if " + e + " != nil " + ret + " }"})
		case tryBare:
			if typePass {
				eds = append(eds, edit{t.q, t.q + 1, ""})
				continue
			}
			n := 1
			line, col := l.m.pos(t.rparen)
			if r, ok := info[Site{l.file.Name, line, col, string(l.m.src[t.call : t.rparen+1])}]; ok {
				if r.N == 0 || !r.LastError {
					errs = append(errs, l.m.errAt(t.q, CodeTryCall, "? applies only to a call whose last result is an error"))
					continue
				}
				n = r.N
			}
			eds = append(eds, edit{t.stmt, t.stmt, "if " + strings.Repeat("_, ", n-1) + e + " := "},
				edit{t.q, t.q + 1, "; " + e + " != nil " + ret})
		}
	}
	return eds, errs
}

func (l *lowered) finish(info map[Site]Result) ([]byte, SourceMap, ErrorList) {
	eds, errs := l.tryEdits(info, false)
	geds, gerrs := l.goForEdits(info, false)
	errs = append(errs, gerrs...)
	eds = append(eds, geds...)
	keds, kerrs := l.kernelEdits(info, false)
	errs = append(errs, kerrs...)
	eds = append(eds, keds...)
	var arr []Edit
	if l.arrays {
		r := info[arraysSite(l.file)]
		errs = append(errs, r.Errs...)
		arr = r.Edits
	}
	if errs != nil {
		return nil, SourceMap{}, errs
	}
	src, sm := apply(l.file.Name, l.file.Src, l.m, withArrays(append(l.edits, eds...), arr))
	return src, sm, nil
}

// withArrays adds the array edits to the other edits of a file. An array
// edit that overlaps another edit is left out: the type pass found it in
// text the lowering does not copy, so it never applies.
func withArrays(eds []edit, arr []Edit) []edit {
	out := eds
	for _, a := range arr {
		clash := a.Start > a.End
		for _, e := range eds {
			if a.Start < e.end && e.start < a.End || e.start == e.end && a.Start < e.start && e.start < a.End {
				clash = true
				break
			}
		}
		if !clash {
			out = append(out, edit{a.Start, a.End, a.Text})
		}
	}
	return out
}

// warnings returns the findings of the file that do not stop the
// lowering: return call? is return call, so the ? is redundant (M0402).
func (l *lowered) warnings() ErrorList {
	var out ErrorList
	for _, t := range l.tries {
		if t.form == tryReturn {
			out = append(out, l.m.errAt(t.q, CodeRedundant, "? after return call changes nothing: return call returns the error unchanged"))
		}
	}
	return out
}

func (l *lowered) typePass(arr []Edit) ([]byte, SourceMap, ErrorList) {
	eds, errs := l.tryEdits(nil, true)
	if errs != nil {
		return nil, SourceMap{}, errs
	}
	geds, _ := l.goForEdits(nil, true)
	eds = append(eds, geds...)
	keds, _ := l.kernelEdits(nil, true)
	eds = append(eds, keds...)
	src, sm := apply(l.file.Name, l.file.Src, l.m, withArrays(append(l.edits, eds...), arr))
	return src, sm, nil
}
