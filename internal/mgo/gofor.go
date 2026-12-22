package mgo

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// The go for statement: a data-parallel loop.
//
//	go for i := range len(y) {
//		y[i] = a*x[i] + y[i]
//	}
//
// The iterations may run in any order and at the same time; the statement
// returns after all of them. The body cannot leave the loop (break, return,
// goto, ?) and cannot defer (M0411). The lowering calls the support
// package's ParallelFor with a function literal that runs one split of the
// iterations, on the line of the statement:
//
//	{ _mgoN1 := len(y); _mgoP.ParallelFor(int(_mgoN1), func(_mgoLo, _mgoHi int) { _mgoA1, _mgoB1 := _mgoP.Bounds(_mgoN1, _mgoLo, _mgoHi); for i := _mgoA1; i < _mgoB1; i++ {
//		y[i] = a*x[i] + y[i]
//	} }) }
//
// Over a slice or an array the literal indexes a copy of the range
// expression (as for range evaluates it once), and the value variable is
// that element. The type pass tells an integer from a slice or an array.

// SupportPath is the import path of the support package of the lowering.
const SupportPath = "github.com/Gaurav-Gosain/marmot/mgo"

// supportName is the name the lowering imports SupportPath as.
const supportName = "_mgoP"

// Diagnostic codes of go for.
const (
	CodeGoForLeave = "M0411" // break, return, goto, ? or defer that leaves a go for body
	CodeGoForForm  = "M0420" // a go for that is not a range loop with := over an integer, slice or array
)

// rangePrefix starts the Call text of a Site that asks for the kind of a
// go for's range expression (Result.Range).
const rangePrefix = "range "

// Range kinds of a go for's range expression, from the type pass.
const (
	RangeInt   = "int"
	RangeSlice = "slice"
	RangeArray = "array" // an array, or a pointer to one
	RangeOther = "other" // a string, map, channel or function: an error
)

// goFor is one go for statement, in original offsets.
type goFor struct {
	k          int
	start      int    // the go keyword
	label      string // the user's label of the statement, or ""
	labelStart int    // start of the user's label
	key, val   string // the variables, "" when absent or blank
	x0, x1     int    // the range expression
	lbrace     int
	rbrace     int
}

// goForSite checks the go for statement whose marker label is ls and
// records it. stack holds the nodes from the file to ls.
func (l *lowered) goForSite(ls *ast.LabeledStmt, stack []ast.Node, off func(token.Pos) int) ErrorList {
	m := l.m
	start := off(ls.Pos())
	rs, ok := ls.Stmt.(*ast.RangeStmt)
	if !ok {
		return ErrorList{m.errAt(start, CodeGoForForm, "go for needs a range clause, as in go for i := range n")}
	}
	if rs.Tok == token.ASSIGN {
		return ErrorList{m.errAt(start, CodeGoForForm, "declare the variables of a go for with :=")}
	}
	g := goFor{k: len(l.goFors) + 1, start: start, x0: off(rs.X.Pos()), x1: off(rs.X.End()),
		lbrace: off(rs.Body.Lbrace), rbrace: off(rs.Body.Rbrace)}
	name := func(e ast.Expr) string {
		if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
			return id.Name
		}
		return ""
	}
	if rs.Key != nil {
		g.key = name(rs.Key)
	}
	if rs.Value != nil {
		g.val = name(rs.Value)
	}
	if len(stack) >= 2 {
		if p, ok := stack[len(stack)-2].(*ast.LabeledStmt); ok && p.Stmt == ls {
			g.label, g.labelStart = p.Label.Name, off(p.Pos())
		}
	}
	errs := l.goForLeaves(rs.Body, g.label, off)
	if errs != nil {
		return errs
	}
	l.goFors = append(l.goFors, g)
	return nil
}

// goForLeaves reports the statements of a go for body that leave it or
// defer: each iteration runs in a call of its own.
func (l *lowered) goForLeaves(body *ast.BlockStmt, own string, off func(token.Pos) int) ErrorList {
	inner := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.LabeledStmt:
			inner[x.Label.Name] = true
		}
		return true
	})
	var errs ErrorList
	bad := func(p token.Pos, msg string) { errs = append(errs, l.m.errAt(off(p), CodeGoForLeave, msg)) }
	var walk func(n ast.Node, breakable int)
	walk = func(n ast.Node, breakable int) {
		ast.Inspect(n, func(c ast.Node) bool {
			if c == n {
				return true
			}
			switch x := c.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				walk(x, breakable+1)
				return false
			case *ast.ReturnStmt:
				bad(x.Pos(), "a go for body cannot return: each iteration runs as a call of its own")
			case *ast.DeferStmt:
				bad(x.Pos(), "a go for body cannot defer: each iteration runs as a call of its own")
			case *ast.BranchStmt:
				lab := ""
				if x.Label != nil {
					lab = x.Label.Name
				}
				switch x.Tok {
				case token.BREAK:
					if lab == "" && breakable == 0 || lab != "" && !inner[lab] {
						bad(x.Pos(), "break cannot leave a go for body: every iteration runs")
					}
				case token.CONTINUE:
					if lab != "" && !inner[lab] && lab != own {
						bad(x.Pos(), "continue cannot go to a loop outside a go for body")
					}
				case token.GOTO:
					if !inner[lab] {
						bad(x.Pos(), "goto cannot leave a go for body")
					}
				}
			}
			return true
		})
	}
	walk(body, 0)
	return errs
}

// inGoFor reports whether the innermost function or go for body on the
// stack is a go for body.
func (l *lowered) inGoFor(stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		switch x := stack[i].(type) {
		case *ast.FuncLit, *ast.FuncDecl:
			return false
		case *ast.LabeledStmt:
			if x.Label.Name == "mgoGoFor_" && l.m.inMarker(l.tf.Offset(x.Label.Pos())) {
				return true
			}
		}
	}
	return false
}

// goForSites lists the range expressions of the go for statements, whose
// lowering needs their kind.
func (l *lowered) goForSites() []Site {
	var s []Site
	for _, g := range l.goFors {
		s = append(s, l.goForKey(g))
	}
	return s
}

// goForKey is the Site of g's range expression: the position of its last
// byte.
func (l *lowered) goForKey(g goFor) Site {
	line, col := l.m.pos(g.x1 - 1)
	return Site{File: l.file.Name, Line: line, Col: col, Call: rangePrefix + string(l.m.src[g.x0:g.x1])}
}

// goForEdits returns the edits of every go for. info gives the kinds of
// the range expressions; one it does not know is an integer. typePass
// lowers each go for to the plain for statement.
func (l *lowered) goForEdits(info map[Site]Result, typePass bool) ([]edit, ErrorList) {
	if len(l.goFors) == 0 {
		return nil, nil
	}
	var eds []edit
	var errs ErrorList
	if typePass {
		// The blank import keeps the support package in the imports that go
		// list sees.
		eds = append(eds, edit{l.pkgEnd, l.pkgEnd, "; import _ " + fmt.Sprintf("%q", SupportPath)})
		for _, g := range l.goFors {
			eds = append(eds, edit{g.start, g.start + len("go"), ""})
		}
		return eds, nil
	}
	eds = append(eds, edit{l.pkgEnd, l.pkgEnd, "; import " + supportName + " " + fmt.Sprintf("%q", SupportPath)})
	for _, g := range l.goFors {
		kind := info[l.goForKey(g)].Range
		if kind == RangeOther {
			errs = append(errs, l.m.errAt(g.x0, CodeGoForForm, "go for ranges over an integer, a slice or an array"))
			continue
		}
		k := g.k
		key := g.key
		if key == "" {
			key = fmt.Sprintf("_mgoI%d", k)
		}
		label := ""
		if g.label != "" {
			// The label moves to the loop inside the literal, where continue
			// L finds it.
			eds = append(eds, edit{g.labelStart, g.start, ""})
			label = g.label + ": "
		}
		var pre, post strings.Builder
		switch kind {
		case RangeSlice, RangeArray:
			fmt.Fprintf(&pre, "{ _mgoS%d := ", k)
			fmt.Fprintf(&post, "; %s.ParallelFor(len(_mgoS%d), func(_mgoLo, _mgoHi int) { %sfor %s := _mgoLo; %s < _mgoHi; %s++ {", supportName, k, label, key, key, key)
			if g.val != "" {
				fmt.Fprintf(&post, " %s := _mgoS%d[%s];", g.val, k, key)
			}
		default:
			fmt.Fprintf(&pre, "{ _mgoN%d := ", k)
			fmt.Fprintf(&post, "; %s.ParallelFor(int(_mgoN%d), func(_mgoLo, _mgoHi int) { _mgoA%d, _mgoB%d := %s.Bounds(_mgoN%d, _mgoLo, _mgoHi); %sfor %s := _mgoA%d; %s < _mgoB%d; %s++ {",
				supportName, k, k, k, supportName, k, label, key, k, key, k, key)
		}
		eds = append(eds, edit{g.start, g.x0, pre.String()}, edit{g.x1, g.lbrace + 1, post.String()},
			edit{g.rbrace, g.rbrace + 1, "} }) }"})
	}
	return eds, errs
}

// rangeKind is the kind of a go for's range expression of type t.
func rangeKind(t types.Type) string {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		if _, ok := p.Elem().Underlying().(*types.Array); ok {
			return RangeArray
		}
		return RangeOther
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsInteger != 0 {
			return RangeInt
		}
	case *types.Slice:
		return RangeSlice
	case *types.Array:
		return RangeArray
	}
	return RangeOther
}

// answerGPU answers the go for range sites and the kernel sites from the
// checked files. A range site is at the last byte of the range
// expression; its answer is the kind of the widest expression that ends
// there, the range expression itself. A kernel site names its func; its
// answer is the kernel's WGSL or its errors.
func answerGPU(typed []Typed, sites []Site, res map[Site]Result) {
	type pos struct {
		file      string
		line, col int
	}
	ranges := map[pos]Site{}
	kernels := map[string]Site{} // by file and name
	for _, s := range sites {
		switch {
		case strings.HasPrefix(s.Call, rangePrefix):
			ranges[pos{cleanPath(s.File), s.Line, s.Col}] = s
		case strings.HasPrefix(s.Call, kernelPrefix):
			kernels[cleanPath(s.File)+" "+s.Call] = s
		}
	}
	if len(ranges) == 0 && len(kernels) == 0 {
		return
	}
	widest := map[Site]token.Pos{}
	for _, t := range firstOf(typed) {
		{
			for e, tv := range t.Info.Types {
				if tv.Type == nil {
					continue
				}
				at := t.Fset.Position(e.End() - 1)
				s, ok := ranges[pos{cleanPath(at.Filename), at.Line, at.Column}]
				if !ok {
					continue
				}
				if w, seen := widest[s]; !seen || e.Pos() < w {
					widest[s] = e.Pos()
					res[s] = Result{Range: rangeKind(tv.Type)}
				}
			}
		}
		for _, d := range t.File.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || len(kernels) == 0 {
				continue
			}
			at := t.Fset.Position(fd.Pos())
			if s, ok := kernels[cleanPath(at.Filename)+" "+kernelPrefix+fd.Name.Name]; ok {
				res[s] = Result{Kernel: emitKernel(t.Fset, t.Info, fd, metalBuild(t.Pkg), vulkanBuild(t.Pkg), exactBuild(t.Pkg))}
			}
		}
	}
}
