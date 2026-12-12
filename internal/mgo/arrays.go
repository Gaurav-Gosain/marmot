package mgo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
)

// Array programming (design note D.1): arithmetic, bit and shift operators
// on fixed arrays and defined array types work element by element, a scalar
// operand is broadcast, op= updates every element, a conversion between
// array types of one shape converts every element, and swizzles (v.xyz,
// v.zyx = w) select elements of arrays of length 2 to 4. In .mgo files *
// between vec matrices, and between a vec matrix and a vector, is the
// matrix product. These forms parse as Go and only go/types rejects them,
// so they need no marker: the type pass finds them where it fails, and
// lowers each to element expressions.
//
// The lowering of an expression of array type T is the composite literal
// T{x[0] op y[0], ...}. An operand that is not a plain name, field or
// index (a call, say) is evaluated once, first, into a hidden variable of
// a function literal that is called at once:
// func() T { _mgoA0 := f(); return T{_mgoA0[0] op y[0], ...} }(). Above
// 16 elements the function literal fills its result in a loop. Every form
// keeps Go's semantics: wrapping overflow, the panics of integer division,
// Go's shift rules, no fused multiply-add.

// Codes of array programming errors.
const (
	CodeArrayOrder  = "M0417" // < <= > >= on arrays
	CodeArrayAssign = "M0418" // op= or a swizzle write the lowering cannot take
	CodeArrayType   = "M0419" // a result type the file cannot name
	CodeArrayLeft   = "M0424" // an array operator that no round could lower
)

// vecPath is the import path of package vec, whose matrix types take * as
// the matrix product.
const vecPath = "github.com/Gaurav-Gosain/marmot/vec"

// unrollMax is the largest element count lowered as one composite
// literal; larger arrays are filled in a loop.
const unrollMax = 16

// maxRounds bounds the type pass rounds of the array lowering. Each round
// lowers the sites go/types can type; a variable declared from a lowered
// expression gets its type in the next round.
const maxRounds = 8

// Edit replaces the bytes [Start, End) of a .mgo file with Text. The type
// pass answers the array sites of a file with edits.
type Edit struct {
	Start, End int
	Text       string
}

// arraysCall is the prefix of the Call of a file's array site: the site
// with line 0 asks the type pass for the array lowering of the whole file.
// The rest of Call is a hash of the file, so a cached answer never applies
// to other text.
const arraysCall = "arrays "

func arraysSite(f File) Site {
	sum := sha256.Sum256(f.Src)
	return Site{File: f.Name, Call: arraysCall + hex.EncodeToString(sum[:12])}
}

// IsArrays reports whether s asks for the array lowering of a file rather
// than for the results of a call.
func (s Site) IsArrays() bool { return s.Line == 0 && strings.HasPrefix(s.Call, arraysCall) }

// arrayShaped reports whether a parsed file has an expression that the
// array lowering may take: an arithmetic, bit, shift or order operator,
// a unary - + or ^, an op= assignment, a call with one argument (a
// conversion) or a selector named like a swizzle.
func arrayShaped(f *ast.File) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.BinaryExpr:
			found = x.Op != token.LAND && x.Op != token.LOR && x.Op != token.EQL && x.Op != token.NEQ
		case *ast.UnaryExpr:
			found = x.Op == token.SUB || x.Op == token.ADD || x.Op == token.XOR
		case *ast.AssignStmt:
			found = x.Tok != token.ASSIGN && x.Tok != token.DEFINE
		case *ast.CallExpr:
			found = len(x.Args) == 1 && x.Ellipsis == 0
		case *ast.SelectorExpr:
			found = swizzleIndices(x.Sel.Name, 4) != nil
		}
		return !found
	})
	return found
}

// swizzleIndices returns the element indices of a swizzle name on an array
// of length n: one to four letters, all of xyzw or all of rgba. It returns
// nil for any other name.
func swizzleIndices(name string, n int64) []int {
	if len(name) == 0 || len(name) > 4 {
		return nil
	}
	set := "xyzw"
	if strings.ContainsAny(name[:1], "rgba") {
		set = "rgba"
	}
	idx := make([]int, len(name))
	for i := range len(name) {
		k := strings.IndexByte(set, name[i])
		if k < 0 || int64(k) >= n {
			return nil
		}
		idx[i] = k
	}
	return idx
}

// Typed is an output of the type pass after go/types checked it.
type Typed struct {
	Mgo  string    // the .mgo file
	Src  []byte    // the output text
	Map  SourceMap // positions between the .mgo file and Src
	Fset *token.FileSet
	File *ast.File
	Info *types.Info // Types, Defs, Uses and Selections
	Pkg  *types.Package
}

// Checker type checks the outputs of the type pass and returns the files
// it checked. A file it cannot check is left out.
type Checker func(outs []Output) ([]Typed, error)

// Answer answers the sites of Gen with a type checker: the result counts
// of calls, and the array lowering of each file with an array site. The
// array lowering runs in rounds: each round type checks the outputs with
// the array edits found so far and lowers the sites that now have types.
func Answer(files []File, sites []Site, check Checker) (map[Site]Result, error) {
	arrays := map[string]Site{}
	for _, s := range sites {
		if s.IsArrays() {
			arrays[s.File] = s
		}
	}
	extra := map[string][]Edit{}
	var typed []Typed
	var outs []Output
	outOfRounds := false
	for round := 0; ; round++ {
		var err error
		outs = typePassWith(files, extra)
		if typed, err = check(outs); err != nil {
			return nil, err
		}
		if len(arrays) == 0 || round == maxRounds {
			outOfRounds = round == maxRounds
			break
		}
		grew := false
		for _, t := range firstOf(typed) {
			if _, ok := arrays[t.Mgo]; !ok {
				continue
			}
			if eds, _ := lowerArrays(t); len(eds) > 0 {
				extra[t.Mgo] = append(extra[t.Mgo], eds...)
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	res := map[Site]Result{}
	// A file the type pass got (no lowering error) but no types for: the
	// go command left it out, and Gen reports it (notLoaded). A cgo file
	// never has types here: go/packages type checks the files that cgo
	// writes, under other names. Its sites keep the defaults (one result,
	// a range over an integer), as before.
	loaded, sent := map[string]bool{}, map[string]bool{}
	for _, t := range typed {
		loaded[cleanPath(t.Mgo)] = true
	}
	for _, o := range outs {
		if !importsC(o.Src) {
			sent[cleanPath(o.Mgo)] = true
		}
	}
	for _, s := range sites {
		if f := cleanPath(s.File); sent[f] && !loaded[f] {
			res[s] = Result{Untyped: true}
		}
	}
	for _, t := range firstOf(typed) {
		s, ok := arrays[t.Mgo]
		if !ok {
			continue
		}
		_, errs := lowerArrays(t)
		if len(errs) == 0 {
			// The output must type check: an array operator still in it
			// is Go that does not compile, so gen fails here, not the
			// build after it.
			errs = leftoverArrays(t, outOfRounds)
		}
		eds := extra[t.Mgo]
		sort.Slice(eds, func(i, j int) bool { return eds[i].Start < eds[j].Start })
		res[s] = Result{Arrays: true, Edits: eds, Errs: errs}
	}
	type pos struct {
		file      string
		line, col int
	}
	want := map[pos]Site{}
	for _, s := range sites {
		if !s.IsArrays() {
			want[pos{cleanPath(s.File), s.Line, s.Col}] = s
		}
	}
	if len(want) == 0 {
		return res, nil
	}
	errType := types.Universe.Lookup("error").Type()
	for _, t := range typed {
		ast.Inspect(t.File, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			at := t.Fset.Position(c.Rparen)
			s, ok := want[pos{cleanPath(at.Filename), at.Line, at.Column}]
			if !ok {
				return true
			}
			tv, ok := t.Info.Types[c]
			if !ok {
				return true
			}
			var r Result
			switch ty := tv.Type.(type) {
			case *types.Tuple:
				if r.N = ty.Len(); r.N > 0 {
					r.LastError = types.Identical(ty.At(r.N-1).Type(), errType)
				}
			default:
				if !tv.IsVoid() && ty != nil {
					r.N, r.LastError = 1, types.Identical(ty, errType)
				}
			}
			res[s] = r
			return true
		})
	}
	answerGPU(typed, sites, res)
	return res, nil
}

// firstOf keeps the first checked copy of each .mgo file: go/packages
// checks a file once per package variant (the package and its test).
func firstOf(typed []Typed) []Typed {
	seen := map[string]bool{}
	var out []Typed
	for _, t := range typed {
		if !seen[t.Mgo] {
			seen[t.Mgo] = true
			out = append(out, t)
		}
	}
	return out
}

// arrayPass lowers the array sites of one checked output.
type arrayPass struct {
	t     Typed
	tf    *token.File
	names map[string]string // import path to the name the file uses
	kinds map[ast.Node]siteKind
	inf   map[ast.Expr]types.Type
	errs  []Error
	seen  map[token.Pos]bool // errors already reported
	// opAssign holds the binary expression of each a op= b site, and
	// swizValue the value written by each swizzle write.
	opAssign  map[*ast.AssignStmt]*ast.BinaryExpr
	swizValue map[*ast.AssignStmt]ast.Expr
	// written holds the swizzles of several elements on the left of an
	// assignment: they are never lowered as reads.
	written map[ast.Node]bool
}

type siteKind int

const (
	notSite        siteKind = iota
	siteElem                // element-wise binary or unary operator
	siteConv                // element conversion
	siteSwiz                // swizzle read
	siteMat                 // matrix product: a method call
	siteOpAssign            // a op= b
	siteSwizAssign          // v.zyx = w, v.xy += w
)

// lowerArrays returns the edits (in .mgo offsets) of the array sites of a
// checked output that go/types can type, and the array errors of the file.
func lowerArrays(t Typed) ([]Edit, ErrorList) {
	a := newArrayPass(t)
	if a.tf == nil {
		return nil, nil
	}
	a.importNames()
	// Classify every node first, so that render sees nested sites.
	ast.Inspect(t.File, func(n ast.Node) bool {
		switch x := n.(type) {
		case ast.Expr:
			a.typ(x)
		case *ast.AssignStmt:
			a.assign(x)
		}
		return true
	})
	var eds []Edit
	// stack holds the nodes above n. A site under an operator expression
	// that has no type yet waits for a later round (pending): lowered now,
	// its edit would split the expression, and the outer site that the
	// next round finds would touch the edit and never lower.
	var stack []ast.Node
	ast.Inspect(t.File, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if a.written[n] {
			return false
		}
		if a.kinds[n] == notSite || a.pending(stack) {
			stack = append(stack, n)
			return true
		}
		start, end := a.off(n.Pos()), a.off(n.End())
		if a.inSpan(start, end) {
			return false
		}
		text, ok := a.lower(n)
		if !ok {
			return false
		}
		o0, o1 := t.Map.ToMgo(start), t.Map.ToMgo(end)
		if o1-o0 != end-start {
			return false
		}
		eds = append(eds, Edit{o0, o1, withLines(text, strings.Count(string(t.Src[start:end]), "\n"))})
		return false
	})
	sort.Slice(a.errs, func(i, j int) bool {
		if a.errs[i].Line != a.errs[j].Line {
			return a.errs[i].Line < a.errs[j].Line
		}
		return a.errs[i].Col < a.errs[j].Col
	})
	return eds, a.errs
}

// pending reports whether the operator expressions right above a node
// (stack, innermost last) include one with no type yet: an operand of it
// gets its type in a later round, when the expression lowers whole.
func (a *arrayPass) pending(stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		e, ok := stack[i].(ast.Expr)
		if !ok || !operatorExpr(e) {
			return false
		}
		if _, ok := a.known(e); !ok && a.typ(e) == nil {
			// An undefined name is the user's error: no round types it,
			// and the sites under it lower now, as before.
			return !a.unresolved(e)
		}
	}
	return false
}

// operatorExpr reports whether e is an expression that the array lowering
// can take as a whole with its operands: an element-wise operator, a
// parenthesis or a swizzle.
func operatorExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return true
	case *ast.UnaryExpr:
		return x.Op == token.SUB || x.Op == token.ADD || x.Op == token.XOR
	case *ast.BinaryExpr:
		switch x.Op {
		case token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.AND, token.OR, token.XOR, token.AND_NOT, token.SHL, token.SHR:
			return true
		}
	case *ast.SelectorExpr:
		return swizzleIndices(x.Sel.Name, 4) != nil
	}
	return false
}

func newArrayPass(t Typed) *arrayPass {
	return &arrayPass{t: t, tf: t.Fset.File(t.File.Pos()), names: map[string]string{},
		kinds: map[ast.Node]siteKind{}, inf: map[ast.Expr]types.Type{}, seen: map[token.Pos]bool{},
		opAssign: map[*ast.AssignStmt]*ast.BinaryExpr{}, swizValue: map[*ast.AssignStmt]ast.Expr{}, written: map[ast.Node]bool{}}
}

// leftoverArrays returns an error for each array site left in the final
// output of the lowering, which is then Go that does not compile. It runs
// the classification of lowerArrays on that output, so it covers every
// kind of site: a site the lowering could type but did not lower, and an
// operator or op= with an operand of array type whose other operand has
// no type after the last round (a chain of declarations longer than the
// rounds allow). An operand with an undefined name is the user's error:
// the build reports it.
//
// outOfRounds tells that the lowering stopped at its last round: a site
// left then waited for a round that did not run. Otherwise the lowering
// found no more edits, and a site left is a bug of the lowering.
func leftoverArrays(t Typed, outOfRounds bool) ErrorList {
	a := newArrayPass(t)
	if a.tf == nil {
		return nil
	}
	a.importNames()
	ast.Inspect(t.File, func(n ast.Node) bool {
		switch x := n.(type) {
		case ast.Expr:
			a.typ(x)
		case *ast.AssignStmt:
			a.assign(x)
		}
		return true
	})
	isArray := func(e ast.Expr) bool {
		tv, ok := a.known(e)
		return ok && !tv.IsType() && arrayOf(tv.Type) != nil
	}
	// waiting returns the operand of an array operation that has no type
	// and no user error in it, or nil.
	waiting := func(x, y ast.Expr) ast.Expr {
		for _, p := range [][2]ast.Expr{{x, y}, {y, x}} {
			if _, ok := a.known(p[1]); isArray(p[0]) && !ok && !a.unresolved(p[1]) {
				return p[1]
			}
		}
		return nil
	}
	ast.Inspect(t.File, func(n ast.Node) bool {
		if n == nil || a.written[n] {
			return n == nil
		}
		// Text that touches an edit is not the user's: a lowered site, or
		// an expression around one, which the edit made valid Go.
		touched := a.inSpan(a.off(n.Pos()), a.off(n.End()))
		if a.kinds[n] != notSite && !touched {
			if what, at := siteName(n); what != "" {
				switch name := firstName(n); {
				case !outOfRounds:
					a.errAt(at, CodeArrayLeft, what+" on an array was not lowered: report it as a marmot bug")
				case name != "":
					a.errAt(at, CodeArrayLeft, what+" on an array was not lowered because the lowering stopped after its last round: give "+name+" a declared type")
				default:
					a.errAt(at, CodeArrayLeft, what+" on an array was not lowered because the lowering stopped after its last round: give the variables in it declared types")
				}
				return false
			}
		}
		var what string
		var at token.Pos
		var op ast.Expr
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if _, ok := a.known(x); !ok {
				what, at, op = "operator "+x.Op.String(), x.OpPos, waiting(x.X, x.Y)
			}
		case *ast.AssignStmt:
			if len(x.Lhs) == 1 && len(x.Rhs) == 1 && x.Tok != token.ASSIGN && x.Tok != token.DEFINE {
				what, at, op = "operator "+x.Tok.String(), x.TokPos, waiting(x.Lhs[0], x.Rhs[0])
			}
		}
		if op == nil || touched {
			return true
		}
		if id, ok := ast.Unparen(op).(*ast.Ident); ok {
			a.errAt(at, CodeArrayLeft, what+" on an array was not lowered because "+id.Name+" has no type after the last round: give "+id.Name+" a declared type")
		} else {
			a.errAt(at, CodeArrayLeft, what+" on an array was not lowered because an operand has no type after the last round: give the variables in it declared types")
		}
		return false
	})
	return a.errs
}

// firstName returns the first variable that a site reads, or "".
func firstName(n ast.Node) string {
	name := ""
	ast.Inspect(n, func(m ast.Node) bool {
		if id, ok := m.(*ast.Ident); ok && name == "" && id.Name != "_" {
			name = id.Name
		}
		return name == ""
	})
	return name
}

// siteName names an array site for an error, and gives its position.
func siteName(n ast.Node) (string, token.Pos) {
	switch x := n.(type) {
	case *ast.BinaryExpr:
		return "operator " + x.Op.String(), x.OpPos
	case *ast.UnaryExpr:
		return "operator " + x.Op.String(), x.OpPos
	case *ast.SelectorExpr:
		return "swizzle ." + x.Sel.Name, x.Sel.Pos()
	case *ast.CallExpr:
		return "conversion", x.Lparen
	case *ast.AssignStmt:
		return "operator " + x.Tok.String(), x.TokPos
	}
	return "", token.NoPos
}

// unresolved reports whether e names something that does not exist: an
// identifier with no object. The name of a selector is not checked, as a
// swizzle name has no object either.
func (a *arrayPass) unresolved(e ast.Expr) bool {
	bad := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			ast.Inspect(x.X, func(m ast.Node) bool {
				if id, ok := m.(*ast.Ident); ok && a.noObject(id) {
					bad = true
				}
				return !bad
			})
			return false
		case *ast.Ident:
			if a.noObject(x) {
				bad = true
			}
		}
		return !bad
	})
	return bad
}

func (a *arrayPass) noObject(id *ast.Ident) bool {
	if id.Name == "_" {
		return false
	}
	return a.t.Info.Uses[id] == nil && a.t.Info.Defs[id] == nil
}

// withLines puts n line breaks into text after its first { or (, so that
// the edit keeps the line count of the bytes it replaces and no line break
// ends the expression early.
func withLines(text string, n int) string {
	if n == 0 {
		return text
	}
	i := strings.IndexAny(text, "{(")
	if i < 0 {
		return text + strings.Repeat("\n", n)
	}
	return text[:i+1] + strings.Repeat("\n", n) + text[i+1:]
}

func (a *arrayPass) off(p token.Pos) int { return a.tf.Offset(p) }

// inSpan reports whether output bytes [start, end) touch an edit of the
// lowering: such text is not the user's, and a lowered site is not found
// again.
func (a *arrayPass) inSpan(start, end int) bool {
	for _, s := range a.t.Map.Spans {
		if start < s.G1 && s.G0 < end {
			return true
		}
	}
	return false
}

func (a *arrayPass) errAt(p token.Pos, code, msg string) {
	if a.seen[p] {
		return
	}
	a.seen[p] = true
	at := a.t.Fset.Position(p)
	a.errs = append(a.errs, Error{File: a.t.Mgo, Line: at.Line, Col: at.Column, Code: code, Msg: msg})
}

func (a *arrayPass) importNames() {
	byPath := map[string]*types.Package{}
	if a.t.Pkg != nil {
		for _, p := range a.t.Pkg.Imports() {
			byPath[p.Path()] = p
		}
	}
	for _, is := range a.t.File.Imports {
		path, err := strconv.Unquote(is.Path.Value)
		if err != nil {
			continue
		}
		switch {
		case is.Name != nil && is.Name.Name == "_":
		case is.Name != nil:
			a.names[path] = is.Name.Name
			if is.Name.Name == "." {
				a.names[path] = ""
			}
		case byPath[path] != nil:
			a.names[path] = byPath[path].Name()
		}
	}
}

// typeText writes t as the file can name it; ok is false when a package
// of t is not imported by the file.
func (a *arrayPass) typeText(t types.Type) (string, bool) {
	ok := true
	s := types.TypeString(t, func(p *types.Package) string {
		if p == a.t.Pkg {
			return ""
		}
		n, found := a.names[p.Path()]
		if !found {
			ok = false
			return p.Name()
		}
		return n
	})
	return s, ok
}

// known is the type go/types gives e, or nil.
func (a *arrayPass) known(e ast.Expr) (types.TypeAndValue, bool) {
	tv, ok := a.t.Info.Types[e]
	if !ok || tv.Type == nil || tv.Type == types.Typ[types.Invalid] {
		return tv, false
	}
	return tv, true
}

// typ returns the type of e: the one go/types gives, or the type of the
// array lowering of e when e is a site. It records the kind of each site.
func (a *arrayPass) typ(e ast.Expr) types.Type {
	if tv, ok := a.known(e); ok {
		if tv.IsType() {
			return nil
		}
		return tv.Type
	}
	if t, ok := a.inf[e]; ok {
		return t
	}
	a.inf[e] = nil // a cycle cannot happen in a tree, but stay safe
	var t types.Type
	switch x := e.(type) {
	case *ast.ParenExpr:
		t = a.typ(x.X)
	case *ast.BinaryExpr:
		t = a.binary(x)
	case *ast.UnaryExpr:
		if x.Op == token.SUB || x.Op == token.ADD || x.Op == token.XOR {
			if xt := a.typ(x.X); xt != nil && numericArray(xt, x.Op == token.XOR) {
				t, a.kinds[x] = xt, siteElem
			}
		}
	case *ast.CallExpr:
		t = a.conversion(x)
	case *ast.SelectorExpr:
		t = a.swizzle(x)
	case *ast.IndexExpr:
		if at := arrayOf(a.typ(x.X)); at != nil {
			t = at.Elem()
		}
	}
	a.inf[e] = t
	return t
}

// arrayOf returns the array under t, or nil.
func arrayOf(t types.Type) *types.Array {
	if t == nil {
		return nil
	}
	at, _ := t.Underlying().(*types.Array)
	return at
}

// leafOf returns the element type under all array levels of t, and the
// lengths of the levels.
func leafOf(t types.Type) (types.Type, []int64) {
	var dims []int64
	for {
		at := arrayOf(t)
		if at == nil {
			return t, dims
		}
		dims = append(dims, at.Len())
		t = at.Elem()
	}
}

// numericArray reports whether t is an array (maybe of arrays) of numbers,
// of integers when ints is set.
func numericArray(t types.Type, ints bool) bool {
	if arrayOf(t) == nil {
		return false
	}
	leaf, _ := leafOf(t)
	want := types.BasicInfo(types.IsNumeric)
	if ints {
		want = types.IsInteger
	}
	return allBasic(leaf, func(b *types.Basic) bool { return b.Info()&want != 0 })
}

// allBasic reports whether every type t can be is a basic type for which
// ok holds: t itself, or each term of the constraint of a type parameter.
func allBasic(t types.Type, ok func(*types.Basic) bool) bool {
	if tp, isTP := t.(*types.TypeParam); isTP {
		iface, _ := tp.Constraint().Underlying().(*types.Interface)
		return iface != nil && termsBasic(iface, ok)
	}
	b, isB := t.Underlying().(*types.Basic)
	return isB && ok(b)
}

// termsBasic reports whether the type set of a constraint is a non-empty
// list of basic types for which ok holds.
func termsBasic(iface *types.Interface, ok func(*types.Basic) bool) bool {
	n := 0
	for i := range iface.NumEmbeddeds() {
		switch e := iface.EmbeddedType(i).(type) {
		case *types.Union:
			for j := range e.Len() {
				b, isB := e.Term(j).Type().Underlying().(*types.Basic)
				if !isB || !ok(b) {
					return false
				}
				n++
			}
		default:
			if !allBasic(e, ok) {
				if sub, isI := e.Underlying().(*types.Interface); !isI || !termsBasic(sub, ok) {
					return false
				}
			}
			n++
		}
	}
	return n > 0
}

func sameDims(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// unify returns the type of an element-wise operation on arrays of types x
// and y: x when they are identical, else the defined one of the two when
// the other is an unnamed array with the same underlying type (a swizzle
// result, a literal type), as assignment allows.
func unify(x, y types.Type) types.Type {
	if types.Identical(x, y) {
		return x
	}
	if !types.Identical(x.Underlying(), y.Underlying()) {
		return nil
	}
	_, xn := x.(*types.Named)
	_, yn := y.(*types.Named)
	switch {
	case xn && !yn:
		return x
	case yn && !xn:
		return y
	}
	return nil
}

// scalarFits reports whether e, of type t, can be broadcast against arrays
// whose leaf type is leaf: a value of the leaf type, or an untyped constant
// the leaf type can hold.
func (a *arrayPass) scalarFits(e ast.Expr, t, leaf types.Type) bool {
	if arrayOf(t) != nil {
		return false
	}
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
		tv, _ := a.known(e)
		if tv.Value == nil {
			return false
		}
		return allBasic(leaf, func(lb *types.Basic) bool {
			switch {
			case lb.Info()&types.IsInteger != 0:
				return constant.ToInt(tv.Value).Kind() == constant.Int
			case lb.Info()&types.IsFloat != 0:
				return constant.ToFloat(tv.Value).Kind() == constant.Float
			case lb.Info()&types.IsComplex != 0:
				return constant.ToComplex(tv.Value).Kind() == constant.Complex
			}
			return false
		})
	}
	return types.Identical(t, leaf)
}

// shiftCount reports whether e, of type t, is a valid shift count.
func (a *arrayPass) shiftCount(e ast.Expr, t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return false
	}
	if b.Info()&types.IsUntyped != 0 {
		tv, _ := a.known(e)
		return tv.Value != nil && constant.ToInt(tv.Value).Kind() == constant.Int
	}
	return b.Info()&types.IsInteger != 0
}

func (a *arrayPass) binary(x *ast.BinaryExpr) types.Type {
	ints := false
	switch x.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO:
	case token.REM, token.AND, token.OR, token.XOR, token.AND_NOT, token.SHL, token.SHR:
		ints = true
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		if arrayOf(a.typ(x.X)) != nil || arrayOf(a.typ(x.Y)) != nil {
			a.errAt(x.OpPos, CodeArrayOrder, "operator "+x.Op.String()+" is not defined on arrays: compare the elements, or use == and != for whole arrays")
		}
		return nil
	default:
		return nil
	}
	tx, ty := a.typ(x.X), a.typ(x.Y)
	if tx == nil || ty == nil {
		return nil
	}
	if x.Op == token.MUL {
		if r := matProduct(tx, ty); r != nil {
			a.kinds[x] = siteMat
			return r
		}
	}
	ax, ay := arrayOf(tx), arrayOf(ty)
	shift := x.Op == token.SHL || x.Op == token.SHR
	var r types.Type
	switch {
	case ax != nil && ay != nil:
		if shift {
			_, dx := leafOf(tx)
			_, dy := leafOf(ty)
			if sameDims(dx, dy) && numericArray(ty, true) {
				r = tx
			}
		} else {
			r = unify(tx, ty)
		}
	case ax != nil:
		leaf, _ := leafOf(tx)
		if shift && a.shiftCount(x.Y, ty) || !shift && a.scalarFits(x.Y, ty, leaf) {
			r = tx
		}
	case ay != nil && !shift:
		leaf, _ := leafOf(ty)
		if a.scalarFits(x.X, tx, leaf) {
			r = ty
		}
	}
	if r == nil || !numericArray(r, ints) {
		return nil
	}
	a.kinds[x] = siteElem
	return r
}

// matProduct returns the type of m * n for vec matrices: m.Mul(n) for two
// matrices, m.MulVec(n) for a matrix and a vector. It returns nil for any
// other operands.
func matProduct(m, n types.Type) types.Type {
	if !isVecMat(m) {
		return nil
	}
	for _, name := range []string{"Mul", "MulVec"} {
		obj, _, _ := types.LookupFieldOrMethod(m, false, nil, name)
		fn, ok := obj.(*types.Func)
		if !ok {
			continue
		}
		sig := fn.Type().(*types.Signature)
		if sig.Params().Len() == 1 && sig.Results().Len() == 1 && types.AssignableTo(n, sig.Params().At(0).Type()) &&
			(name == "Mul") == isVecMat(n) {
			return sig.Results().At(0).Type()
		}
	}
	return nil
}

// isVecMat reports whether t is a matrix type of package vec.
func isVecMat(t types.Type) bool {
	nt, ok := t.(*types.Named)
	if !ok || nt.Obj().Pkg() == nil || nt.Obj().Pkg().Path() != vecPath {
		return false
	}
	return strings.HasPrefix(nt.Obj().Name(), "Mat")
}

// conversion types [N]U(a): an array conversion between types of one
// shape with number leaves, which Go rejects when the leaves differ.
func (a *arrayPass) conversion(c *ast.CallExpr) types.Type {
	if len(c.Args) != 1 || c.Ellipsis.IsValid() {
		return nil
	}
	tv, ok := a.t.Info.Types[c.Fun]
	if !ok || !tv.IsType() {
		return nil
	}
	to, from := tv.Type, a.typ(c.Args[0])
	if from == nil || !numericArray(to, false) || !numericArray(from, false) {
		return nil
	}
	_, dt := leafOf(to)
	_, df := leafOf(from)
	if !sameDims(dt, df) {
		return nil
	}
	a.kinds[c] = siteConv
	return to
}

// swizzle types v.xyz on an array of length 2 to 4 (or a pointer to one)
// without a field or method of that name: a method named like a swizzle
// wins, as Go's selector rules say.
func (a *arrayPass) swizzle(s *ast.SelectorExpr) types.Type {
	if _, ok := a.t.Info.Selections[s]; ok {
		return nil
	}
	if id, ok := s.X.(*ast.Ident); ok {
		if _, isPkg := a.t.Info.Uses[id].(*types.PkgName); isPkg {
			return nil
		}
	}
	at := a.swizzleBase(a.typ(s.X))
	if at == nil || at.Len() < 2 || at.Len() > 4 {
		return nil
	}
	idx := swizzleIndices(s.Sel.Name, at.Len())
	if idx == nil {
		return nil
	}
	a.kinds[s] = siteSwiz
	if len(idx) == 1 {
		return at.Elem()
	}
	res := types.NewArray(at.Elem(), int64(len(idx)))
	if vt := a.vecType(a.typ(s.X), res); vt != nil {
		return vt
	}
	return res
}

// vecType returns the type of package vec with the shape of res when t
// (or the type t points to) is a type of package vec and the file imports
// vec: v.xyz on a vec.Vec4 is a vec.Vec3, so the vector operators and
// methods apply to it. Otherwise it returns nil.
func (a *arrayPass) vecType(t types.Type, res *types.Array) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != vecPath {
		return nil
	}
	if _, named := a.names[vecPath]; !named && n.Obj().Pkg() != a.t.Pkg {
		return nil
	}
	scope := n.Obj().Pkg().Scope()
	for _, name := range scope.Names() {
		if tn, ok := scope.Lookup(name).(*types.TypeName); ok && tn.Exported() && types.Identical(tn.Type().Underlying(), res) {
			return tn.Type()
		}
	}
	return nil
}

// swizzleBase returns the array of a swizzle operand of type t: an array
// or a pointer to an array.
func (a *arrayPass) swizzleBase(t types.Type) *types.Array {
	if at := arrayOf(t); at != nil {
		return at
	}
	if t == nil {
		return nil
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return arrayOf(p.Elem())
	}
	return nil
}

// assign classifies a op= b on arrays and writes through swizzles.
func (a *arrayPass) assign(s *ast.AssignStmt) {
	for _, l := range s.Lhs {
		a.typ(l) // classify the left side before the statement
		if sel, ok := l.(*ast.SelectorExpr); ok && a.isMultiSwizzle(sel) {
			a.written[sel] = true
		}
	}
	if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		for _, l := range s.Lhs {
			if sel, ok := l.(*ast.SelectorExpr); ok && a.isMultiSwizzle(sel) {
				a.errAt(sel.Sel.Pos(), CodeArrayAssign, "a write through a swizzle must be the only left-hand side of its assignment")
			}
		}
		return
	}
	lhs := s.Lhs[0]
	if sel, ok := lhs.(*ast.SelectorExpr); ok && a.isMultiSwizzle(sel) {
		if s.Tok == token.DEFINE {
			return
		}
		idx := swizzleIndices(sel.Sel.Name, 4)
		for i := range idx {
			for j := range i {
				if idx[i] == idx[j] {
					a.errAt(sel.Sel.Pos(), CodeArrayAssign, "a swizzle written to names each element once: "+sel.Sel.Name+" repeats one")
					return
				}
			}
		}
		if !pure(sel.X) {
			a.errAt(sel.Sel.Pos(), CodeArrayAssign, "the left side of a write through a swizzle may not call functions or receive: assign it to a variable first")
			return
		}
		at := a.swizzleBase(a.typ(sel.X))
		var v ast.Expr = s.Rhs[0]
		if op, ok := opOf(s.Tok); ok {
			b := &ast.BinaryExpr{X: sel, OpPos: s.TokPos, Op: op, Y: s.Rhs[0]}
			if a.binary(b) == nil {
				return
			}
			v = b
		} else if s.Tok != token.ASSIGN {
			return
		} else {
			rt := arrayOf(a.typ(s.Rhs[0]))
			if rt == nil || rt.Len() != int64(len(idx)) || !types.Identical(rt.Elem(), at.Elem()) {
				return
			}
		}
		a.kinds[s] = siteSwizAssign
		a.swizValue[s] = v
		return
	}
	op, ok := opOf(s.Tok)
	if !ok {
		return
	}
	lt := a.typ(lhs)
	if arrayOf(lt) == nil {
		return
	}
	// The statement is the binary expression lhs op rhs, assigned.
	b := &ast.BinaryExpr{X: lhs, OpPos: s.TokPos, Op: op, Y: s.Rhs[0]}
	r := a.binary(b)
	if r == nil {
		return
	}
	if !types.AssignableTo(r, lt) {
		return
	}
	if !pure(lhs) {
		a.errAt(s.TokPos, CodeArrayAssign, "the left side of "+s.Tok.String()+" on an array may not call functions or receive: assign it to a variable first")
		return
	}
	a.kinds[s] = siteOpAssign
	a.opAssign[s] = b
}

func (a *arrayPass) isMultiSwizzle(sel *ast.SelectorExpr) bool {
	return a.kinds[sel] == siteSwiz && len(sel.Sel.Name) > 1
}

// opOf returns the binary operator of an op= token.
func opOf(t token.Token) (token.Token, bool) {
	switch t {
	case token.ADD_ASSIGN:
		return token.ADD, true
	case token.SUB_ASSIGN:
		return token.SUB, true
	case token.MUL_ASSIGN:
		return token.MUL, true
	case token.QUO_ASSIGN:
		return token.QUO, true
	case token.REM_ASSIGN:
		return token.REM, true
	case token.AND_ASSIGN:
		return token.AND, true
	case token.OR_ASSIGN:
		return token.OR, true
	case token.XOR_ASSIGN:
		return token.XOR, true
	case token.AND_NOT_ASSIGN:
		return token.AND_NOT, true
	case token.SHL_ASSIGN:
		return token.SHL, true
	case token.SHR_ASSIGN:
		return token.SHR, true
	}
	return 0, false
}

// pure reports whether evaluating e twice is the same as once: e calls
// no function and receives from no channel.
func pure(e ast.Expr) bool {
	ok := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr, *ast.FuncLit:
			ok = false
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				ok = false
			}
		}
		return ok
	})
	return ok
}

// simple reports whether an operand may be read once per element instead
// of once: a name, a literal, a field, an index or a dereference of such.
func simple(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return simple(x.X)
	case *ast.SelectorExpr:
		return simple(x.X)
	case *ast.IndexExpr:
		return simple(x.X) && simple(x.Index)
	case *ast.StarExpr:
		return simple(x.X)
	}
	return false
}

// lower returns the text of a site; ok is false when the site cannot be
// lowered (an error was reported, or a type cannot be named).
func (a *arrayPass) lower(n ast.Node) (string, bool) {
	g := &gen{a: a, hoisted: map[ast.Expr]string{}, ok: true}
	var s string
	switch a.kinds[n] {
	case siteElem, siteConv:
		e := n.(ast.Expr)
		s = g.value(e, a.typ(e))
	case siteSwiz:
		sel := n.(*ast.SelectorExpr)
		idx := swizzleIndices(sel.Sel.Name, 4)
		if len(idx) == 1 {
			s = a.render(sel.X) + "[" + strconv.Itoa(idx[0]) + "]"
		} else {
			s = g.value(sel, a.typ(sel))
		}
	case siteMat:
		b := n.(*ast.BinaryExpr)
		m := "Mul"
		if !isVecMat(a.typ(b.Y)) {
			m = "MulVec"
		}
		s = g.primary(b.X) + "." + m + "(" + a.render(b.Y) + ")"
	case siteOpAssign:
		st := n.(*ast.AssignStmt)
		b := a.opAssign[st]
		s = a.render(st.Lhs[0]) + " = " + g.value(b, a.typ(b))
	case siteSwizAssign:
		s = g.swizAssign(n.(*ast.AssignStmt))
	default:
		return "", false
	}
	return s, g.ok
}

// render returns the text of n with its sites lowered.
func (a *arrayPass) render(n ast.Node) string {
	if a.kinds[n] != notSite {
		if s, ok := a.lower(n); ok {
			return s
		}
	}
	start, end := a.off(n.Pos()), a.off(n.End())
	var b strings.Builder
	last := start
	ast.Inspect(n, func(c ast.Node) bool {
		if c == nil || c == n {
			return true
		}
		if a.kinds[c] == notSite {
			return true
		}
		s, ok := a.lower(c)
		if !ok {
			return true
		}
		b.Write(a.t.Src[last:a.off(c.Pos())])
		b.WriteString(s)
		last = a.off(c.End())
		return false
	})
	b.Write(a.t.Src[last:end])
	return b.String()
}

// gen builds the lowering of one site: element expressions, and the
// operands evaluated once before them.
type gen struct {
	a       *arrayPass
	hoists  []string // texts of the operands evaluated once, in order
	hoisted map[ast.Expr]string
	ok      bool
}

func (g *gen) typeText(t types.Type, at token.Pos) string {
	s, ok := g.a.typeText(t)
	if !ok {
		g.ok = false
		g.a.errAt(at, CodeArrayType, "the lowering needs the type "+s+", which this file cannot name: import its package")
	}
	return s
}

// value returns an expression of array type t whose elements are those
// of e.
func (g *gen) value(e ast.Expr, t types.Type) string {
	if g.a.kinds[e] == siteMat {
		s, ok := g.a.lower(e)
		g.ok = g.ok && ok
		return s
	}
	tt := g.typeText(t, e.Pos())
	_, dims := leafOf(t)
	total := int64(1)
	for _, d := range dims {
		total *= d
	}
	if total <= unrollMax {
		body := g.literal(e, dims, nil)
		if len(g.hoists) == 0 {
			if strings.HasPrefix(tt, "[") {
				return tt + body
			}
			// A literal of a named type needs parentheses in the header of
			// an if, for or switch statement.
			return "(" + tt + body + ")"
		}
		return "func() " + tt + " { " + g.decl() + "; return " + tt + body + " }()"
	}
	var vars []string
	var b strings.Builder
	r := "_mgoR"
	for i := range dims {
		v := "_mgoI" + strconv.Itoa(i)
		fmt.Fprintf(&b, "for %s := range %s { ", v, r+indexText(vars))
		vars = append(vars, v)
	}
	el := g.elem(e, vars)
	head := "func() (_mgoR " + tt + ") { "
	if len(g.hoists) > 0 {
		head += g.decl() + "; "
	}
	return head + b.String() + r + indexText(vars) + " = " + el + strings.Repeat(" }", len(dims)) + "; return }()"
}

func indexText(idx []string) string {
	var b strings.Builder
	for _, i := range idx {
		b.WriteString("[" + i + "]")
	}
	return b.String()
}

// literal returns the braces of a composite literal of e's elements below
// the index prefix.
func (g *gen) literal(e ast.Expr, dims []int64, prefix []string) string {
	if len(dims) == 0 {
		return g.elem(e, prefix)
	}
	parts := make([]string, dims[0])
	for i := range parts {
		parts[i] = g.literal(e, dims[1:], append(append([]string{}, prefix...), strconv.Itoa(i)))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func (g *gen) decl() string {
	names := make([]string, len(g.hoists))
	for i := range names {
		names[i] = "_mgoA" + strconv.Itoa(i)
	}
	return strings.Join(names, ", ") + " := " + strings.Join(g.hoists, ", ")
}

// hoist evaluates e once, before the elements.
func (g *gen) hoist(e ast.Expr) string {
	if n, ok := g.hoisted[e]; ok {
		return n
	}
	n := "_mgoA" + strconv.Itoa(len(g.hoists))
	g.hoists = append(g.hoists, g.a.render(e))
	g.hoisted[e] = n
	return n
}

// elem returns the element of e at the index path idx, which reaches a
// number.
func (g *gen) elem(e ast.Expr, idx []string) string {
	a := g.a
	if p, ok := e.(*ast.ParenExpr); ok {
		return g.elem(p.X, idx)
	}
	switch a.kinds[e] {
	case siteElem:
		switch x := e.(type) {
		case *ast.BinaryExpr:
			p := x.Op.Precedence()
			return wrap(g.operand(x.X, idx), p) + " " + x.Op.String() + " " + wrap(g.operand(x.Y, idx), p+1)
		case *ast.UnaryExpr:
			return x.Op.String() + wrap(g.operand(x.X, idx), unaryPrec)
		}
	case siteConv:
		c := e.(*ast.CallExpr)
		leaf, _ := leafOf(a.typ(c))
		return g.typeText(leaf, c.Pos()) + "(" + g.elem(c.Args[0], idx) + ")"
	case siteSwiz:
		s := e.(*ast.SelectorExpr)
		sw := swizzleIndices(s.Sel.Name, 4)
		if len(sw) == 1 {
			return g.elem(s.X, append([]string{strconv.Itoa(sw[0])}, idx...))
		}
		var first string
		if k, err := strconv.Atoi(idx[0]); err == nil {
			first = strconv.Itoa(sw[k])
		} else {
			parts := make([]string, len(sw))
			for i, v := range sw {
				parts[i] = strconv.Itoa(v)
			}
			first = "[...]int{" + strings.Join(parts, ", ") + "}[" + idx[0] + "]"
		}
		return g.elem(s.X, append([]string{first}, idx[1:]...))
	}
	if lit, ok := e.(*ast.CompositeLit); ok && len(idx) > 0 {
		if el, ok := g.litElem(lit, idx[0]); ok {
			return g.elem(el, idx[1:])
		}
	}
	if len(idx) == 0 {
		return g.operand(e, nil)
	}
	return g.leaf(e) + indexText(idx)
}

// litElem returns element i of an array literal whose elements are all
// given in order and are plain or constant, so that each is read where it
// is used.
func (g *gen) litElem(lit *ast.CompositeLit, i string) (ast.Expr, bool) {
	k, err := strconv.Atoi(i)
	at := arrayOf(g.a.litType(lit))
	if err != nil || at == nil || int64(len(lit.Elts)) != at.Len() {
		return nil, false
	}
	for _, el := range lit.Elts {
		switch x := el.(type) {
		case *ast.KeyValueExpr:
			return nil, false
		case *ast.CompositeLit:
			continue
		default:
			// A constant element is not read in place: element expressions
			// of constants fold at compile time, where Go's array element
			// values wrap or panic at run time.
			if tv, ok := g.a.known(x); ok && tv.Value != nil || !simple(x) || g.a.hasSite(x) {
				return nil, false
			}
		}
	}
	return lit.Elts[k], true
}

// litType is the type of a composite literal, also of one whose type is
// elided inside another.
func (a *arrayPass) litType(lit *ast.CompositeLit) types.Type {
	if tv, ok := a.t.Info.Types[lit]; ok {
		return tv.Type
	}
	return nil
}

// operand returns an operand of an element-wise operator at idx: an
// element of an array, or a broadcast scalar.
func (g *gen) operand(e ast.Expr, idx []string) string {
	t := g.a.typ(e)
	if arrayOf(t) != nil {
		_, dims := leafOf(t)
		if len(dims) == len(idx) {
			return g.elem(e, idx)
		}
	}
	if tv, ok := g.a.known(e); ok && tv.Value != nil {
		return g.a.render(e)
	}
	if simple(e) && !g.a.hasSite(e) {
		return g.a.render(e)
	}
	return g.hoist(e)
}

// unaryPrec is the precedence of a unary operator, above every binary one.
const unaryPrec = token.HighestPrec

// wrap puts parentheses around the expression s when its operator binds
// less tightly than prec. The precedence of s comes from parsing it.
func wrap(s string, prec int) string {
	if exprPrec(s) < prec {
		return "(" + s + ")"
	}
	return s
}

// exprPrec returns the precedence of the outermost operator of s:
// token.HighestPrec+1 for an operand, unaryPrec for a unary expression.
func exprPrec(s string) int {
	e, err := parser.ParseExpr(s)
	if err != nil {
		return 0
	}
	switch x := e.(type) {
	case *ast.BinaryExpr:
		return x.Op.Precedence()
	case *ast.UnaryExpr, *ast.StarExpr:
		return unaryPrec
	}
	return token.HighestPrec + 1
}

// leaf returns an array operand that is not a site, as a primary
// expression: plain operands are read in place, the others once.
func (g *gen) leaf(e ast.Expr) string {
	if simple(e) && !g.a.hasSite(e) {
		if _, star := e.(*ast.StarExpr); star {
			return "(" + g.a.render(e) + ")"
		}
		return g.a.render(e)
	}
	return g.hoist(e)
}

// primary returns e as the operand of a selector.
func (g *gen) primary(e ast.Expr) string {
	if g.a.kinds[e] == siteMat {
		return g.a.render(e)
	}
	if _, call := e.(*ast.CallExpr); call && !g.a.hasSite(e) {
		return g.a.render(e)
	}
	if simple(e) && !g.a.hasSite(e) {
		if _, star := e.(*ast.StarExpr); !star {
			return g.a.render(e)
		}
	}
	return "(" + g.a.render(e) + ")"
}

// hasSite reports whether e holds a site.
func (a *arrayPass) hasSite(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if n != nil && a.kinds[n] != notSite {
			found = true
		}
		return !found
	})
	return found
}

// swizAssign lowers v.zyx = w and v.xy op= w to one tuple assignment:
// v[2], v[1], v[0] = w[0], w[1], w[2]. The right side is evaluated
// before any element is written, so w may alias v.
func (g *gen) swizAssign(st *ast.AssignStmt) string {
	a := g.a
	sel := st.Lhs[0].(*ast.SelectorExpr)
	sw := swizzleIndices(sel.Sel.Name, 4)
	base := a.render(sel.X)
	if _, star := sel.X.(*ast.StarExpr); star {
		base = "(" + base + ")"
	}
	v := a.swizValue[st]
	at := a.swizzleBase(a.typ(sel.X))
	_, dims := leafOf(at.Elem())
	lhs := make([]string, len(sw))
	rhs := make([]string, len(sw))
	for j, k := range sw {
		lhs[j] = base + "[" + strconv.Itoa(k) + "]"
		if len(dims) == 0 {
			rhs[j] = g.elem(v, []string{strconv.Itoa(j)})
		} else {
			rhs[j] = g.typeText(at.Elem(), sel.Pos()) + g.literal(v, dims, []string{strconv.Itoa(j)})
		}
	}
	if len(g.hoists) == 0 {
		return strings.Join(lhs, ", ") + " = " + strings.Join(rhs, ", ")
	}
	et := g.typeText(at.Elem(), sel.Pos())
	res := strings.TrimSuffix(strings.Repeat(et+", ", len(sw)), ", ")
	return strings.Join(lhs, ", ") + " = func() (" + res + ") { " + g.decl() + "; return " + strings.Join(rhs, ", ") + " }()"
}
