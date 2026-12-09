package mgo

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"strconv"
	"strings"
)

// The kernel subset and its WGSL. A kernel func runs once per GPU thread.
// Its body may use int32, uint32, float32 and bool values, fixed arrays of
// them, the slices it takes as parameters, if and for statements,
// conversions between those types, len of a parameter slice converted to
// int32 or uint32, min and max, the float32 functions of package gpu, and
// the Thread's positions. Everything else is an error (M0418) at its
// position. WGSL has no 64-bit types, so int, int64, uint64 and float64 are
// errors too.
//
// Go semantics that WGSL lacks are kept by helper functions: an index out
// of range or an integer division by zero records the check that failed in
// the error word (the largest number of the checks that failed), which
// gpu.Launch turns into a panic; a shift by the
// width of the type or more gives 0 (or the sign) as in Go.

// CodeKernel is the code of a kernel that uses what the GPU lacks.
const CodeKernel = "M0421"

// GPUPath is the import path of package gpu.
const GPUPath = "github.com/Gaurav-Gosain/marmot/gpu"

// KernelResult is the type pass's answer for a kernel func: its WGSL and
// how its parameters bind, or the errors of its body.
type KernelResult struct {
	WGSL        string        `json:",omitempty"`
	Params      []KernelParam `json:",omitempty"`
	Uniform     int
	UniformSize int
	Err         int
	Pos         []string  `json:",omitempty"`
	Shared      bool      `json:",omitempty"`
	Errors      ErrorList `json:",omitempty"`
}

// KernelParam is how one parameter after the Thread binds: a storage
// binding for a slice, an offset in the uniform buffer for a value.
type KernelParam struct {
	Binding int
	Written bool `json:",omitempty"`
	Offset  int  // the offset of a value in the uniform buffer, or -1
	Len     int  // the offset of a slice's length in the uniform buffer, or -1
}

// wgslGen emits the WGSL of one kernel.
type wgslGen struct {
	fset    *token.FileSet
	info    *types.Info
	fn      *ast.FuncDecl
	thread  types.Object
	params  map[types.Object]*kparam
	order   []*kparam
	names   map[types.Object]string
	nvar    int
	body    strings.Builder
	depth   int
	errs    ErrorList
	pos     []string
	help    map[string]bool
	shared  []string // declarations of shared variables (rank 6)
	barrier bool
}

type kparam struct {
	obj     types.Object
	name    string // the WGSL name
	elem    string // the WGSL element type of a slice, "" for a value
	scalar  string // the WGSL type of a value
	isBool  bool
	used    bool
	written bool
	lenUsed bool // the kernel reads len of the slice
}

// emitKernel checks the kernel fn and returns its WGSL and bindings.
func emitKernel(fset *token.FileSet, info *types.Info, fn *ast.FuncDecl) *KernelResult {
	g := &wgslGen{fset: fset, info: info, fn: fn, params: map[types.Object]*kparam{}, names: map[types.Object]string{}, help: map[string]bool{}}
	g.signature()
	if len(g.errs) == 0 {
		g.block(fn.Body.List)
	}
	if len(g.errs) == 0 {
		g.checkUniform(fn.Body.List)
	}
	if len(g.errs) > 0 {
		return &KernelResult{Errors: g.errs}
	}
	return g.module()
}

func (g *wgslGen) barrierError(s ast.Stmt) {
	p := g.fset.Position(s.Pos())
	g.errs = append(g.errs, Error{File: p.Filename, Line: p.Line, Col: p.Column, Code: CodeBarrier,
		Msg: "t.Barrier() must run in every thread of the block, but a condition before it depends on the thread"})
}

func (g *wgslGen) errorf(n ast.Node, format string, args ...any) {
	p := g.fset.Position(n.Pos())
	g.errs = append(g.errs, Error{File: p.Filename, Line: p.Line, Col: p.Column, Code: CodeKernel, Msg: fmt.Sprintf(format, args...)})
}

// scalarType is the WGSL type of a Go value type t, or "" with an error
// message.
func scalarType(t types.Type) (string, string) {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return "", fmt.Sprintf("a kernel cannot use a value of type %s: use int32, uint32, float32 or bool", t)
	}
	switch b.Kind() {
	case types.Int32:
		return "i32", ""
	case types.Uint32:
		return "u32", ""
	case types.Float32:
		return "f32", ""
	case types.Bool, types.UntypedBool:
		return "bool", ""
	case types.Int, types.Int64, types.Uint, types.Uint64, types.Uintptr, types.UntypedInt, types.UntypedRune:
		return "", fmt.Sprintf("a kernel cannot use %s: WGSL has no 64-bit integers. Use int32 or uint32", t)
	case types.Float64, types.UntypedFloat:
		return "", fmt.Sprintf("a kernel cannot use %s: WGSL has no 64-bit floats. Use float32", t)
	}
	return "", fmt.Sprintf("a kernel cannot use a value of type %s: use int32, uint32, float32 or bool", t)
}

// valueType is the WGSL type of a local variable: a scalar or a fixed
// array of scalars.
func (g *wgslGen) valueType(n ast.Node, t types.Type) string {
	if a, ok := t.Underlying().(*types.Array); ok {
		e := g.valueType(n, a.Elem())
		if e == "" {
			return ""
		}
		return fmt.Sprintf("array<%s, %d>", e, a.Len())
	}
	s, msg := scalarType(t)
	if msg != "" {
		g.errorf(n, "%s", msg)
	}
	return s
}

func (g *wgslGen) isThread(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Name() == "Thread" && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == GPUPath
}

func (g *wgslGen) signature() {
	ft := g.fn.Type
	if g.fn.Recv != nil {
		g.errorf(g.fn, "a kernel cannot be a method")
		return
	}
	if ft.TypeParams != nil && len(ft.TypeParams.List) > 0 {
		g.errorf(g.fn, "a kernel cannot have type parameters")
		return
	}
	if ft.Results != nil && len(ft.Results.List) > 0 {
		g.errorf(ft.Results, "a kernel cannot return results")
		return
	}
	first := true
	for _, f := range ft.Params.List {
		names := f.Names
		if len(names) == 0 {
			names = []*ast.Ident{nil}
		}
		for _, id := range names {
			var obj types.Object
			if id != nil {
				obj = g.info.Defs[id]
			}
			t := g.info.Types[f.Type].Type
			if first {
				first = false
				if !g.isThread(t) {
					g.errorf(f, "the first parameter of a kernel is a gpu.Thread")
					return
				}
				g.thread = obj
				continue
			}
			p := &kparam{obj: obj}
			if obj != nil {
				p.name = "p_" + obj.Name()
			}
			if s, ok := t.Underlying().(*types.Slice); ok {
				e, msg := scalarType(s.Elem())
				if msg != "" || e == "bool" {
					if msg == "" {
						msg = "a kernel cannot take a []bool: use []uint32"
					}
					g.errorf(f, "%s", msg)
					continue
				}
				p.elem = e
			} else {
				s, msg := scalarType(t)
				if msg != "" {
					g.errorf(f, "%s", msg)
					continue
				}
				p.scalar, p.isBool = s, s == "bool"
			}
			if obj != nil {
				g.params[obj] = p
			}
			g.order = append(g.order, p)
		}
	}
	if first {
		g.errorf(g.fn, "the first parameter of a kernel is a gpu.Thread")
	}
}

func (g *wgslGen) line(format string, args ...any) {
	g.body.WriteString(strings.Repeat("\t", g.depth+1))
	fmt.Fprintf(&g.body, format, args...)
	g.body.WriteByte('\n')
}

// varName is the WGSL name of a local variable: unique in the kernel, so
// Go's scopes need no care.
func (g *wgslGen) varName(obj types.Object) string {
	if n, ok := g.names[obj]; ok {
		return n
	}
	g.nvar++
	n := fmt.Sprintf("v%d_%s", g.nvar, obj.Name())
	g.names[obj] = n
	return n
}

// check records a run time check at n and returns its number.
func (g *wgslGen) check(n ast.Node) int {
	p := g.fset.Position(n.Pos())
	g.pos = append(g.pos, fmt.Sprintf("%s:%d:%d", base(p.Filename), p.Line, p.Column))
	return len(g.pos)
}

func (g *wgslGen) block(list []ast.Stmt) {
	for _, s := range list {
		g.stmt(s)
	}
}

func (g *wgslGen) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.BlockStmt:
		g.line("{")
		g.depth++
		g.block(s.List)
		g.depth--
		g.line("}")
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			if ok && gd.Tok == token.CONST {
				return // constants are folded where they are used
			}
			g.errorf(s, "a kernel declares only variables and constants")
			return
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, id := range vs.Names {
				obj := g.info.Defs[id]
				if obj == nil {
					continue
				}
				t := g.valueType(id, obj.Type())
				if t == "" {
					return
				}
				if id.Name == "_" {
					if i < len(vs.Values) {
						g.line("_ = %s;", g.expr(vs.Values[i]))
					}
					continue
				}
				if i < len(vs.Values) {
					g.line("var %s: %s = %s;", g.varName(obj), t, g.expr(vs.Values[i]))
				} else {
					g.line("var %s: %s;", g.varName(obj), t)
				}
			}
		}
	case *ast.AssignStmt:
		g.assign(s)
	case *ast.IncDecStmt:
		op := "+="
		if s.Tok == token.DEC {
			op = "-="
		}
		g.markWrite(s.X)
		g.line("%s %s %s;", g.expr(s.X), op, g.one(g.info.Types[s.X].Type))
	case *ast.IfStmt:
		if s.Init != nil {
			g.line("{")
			g.depth++
			g.stmt(s.Init)
		}
		g.line("if (%s) {", g.expr(s.Cond))
		g.depth++
		g.block(s.Body.List)
		g.depth--
		if s.Else != nil {
			g.line("} else {")
			g.depth++
			g.stmt(s.Else)
			g.depth--
		}
		g.line("}")
		if s.Init != nil {
			g.depth--
			g.line("}")
		}
	case *ast.ForStmt:
		g.line("{")
		g.depth++
		if s.Init != nil {
			g.stmt(s.Init)
		}
		g.line("loop {")
		g.depth++
		if s.Cond != nil {
			g.line("if (!(%s)) { break; }", g.expr(s.Cond))
		}
		g.block(s.Body.List)
		if s.Post != nil {
			g.line("continuing {")
			g.depth++
			g.stmt(s.Post)
			g.depth--
			g.line("}")
		}
		g.depth--
		g.line("}")
		g.depth--
		g.line("}")
	case *ast.RangeStmt:
		t := g.info.Types[s.X].Type
		if b, ok := t.Underlying().(*types.Basic); !ok || b.Info()&types.IsInteger == 0 || s.Value != nil {
			g.errorf(s, "a kernel ranges only over an int32 or uint32 count")
			return
		}
		wt := g.valueType(s.X, t)
		if wt == "" {
			return
		}
		g.nvar++
		n := fmt.Sprintf("n%d", g.nvar)
		idx := fmt.Sprintf("r%d", g.nvar)
		if id, ok := s.Key.(*ast.Ident); ok && id.Name != "_" {
			if obj := g.info.Defs[id]; obj != nil {
				idx = g.varName(obj)
			}
		}
		g.line("{")
		g.depth++
		g.line("let %s = %s;", n, g.expr(s.X))
		g.line("var %s: %s = %s(0);", idx, wt, wt)
		g.line("loop {")
		g.depth++
		g.line("if (!(%s < %s)) { break; }", idx, n)
		g.block(s.Body.List)
		g.line("continuing {")
		g.line("\t%s += %s(1);", idx, wt)
		g.line("}")
		g.depth--
		g.line("}")
		g.depth--
		g.line("}")
	case *ast.BranchStmt:
		if s.Label != nil {
			g.errorf(s, "a kernel cannot use labels: WGSL has none")
			return
		}
		switch s.Tok {
		case token.BREAK:
			g.line("break;")
		case token.CONTINUE:
			g.line("continue;")
		default:
			g.errorf(s, "a kernel cannot use %s", s.Tok)
		}
	case *ast.ReturnStmt:
		g.line("return;")
	case *ast.ExprStmt:
		if g.isBarrier(s.X) {
			g.barrier = true
			g.line("workgroupBarrier();")
			return
		}
		n := len(g.errs)
		g.expr(s.X)
		if len(g.errs) == n {
			g.errorf(s, "a kernel uses the result of each call")
		}
	case *ast.EmptyStmt:
	default:
		g.errorf(s, "a kernel cannot use this statement: it has assignments, if, for, break, continue and return only")
	}
}

// isBarrier reports whether e is t.Barrier() on the kernel's Thread.
func (g *wgslGen) isBarrier(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Barrier" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && g.thread != nil && g.info.Uses[id] == g.thread
}

// one is the literal 1 of the WGSL type of t.
func (g *wgslGen) one(t types.Type) string {
	s, _ := scalarType(t)
	switch s {
	case "f32":
		return "1.0f"
	case "u32":
		return "1u"
	}
	return "1i"
}

// markWrite records a write to a parameter slice through e.
func (g *wgslGen) markWrite(e ast.Expr) {
	for {
		switch x := e.(type) {
		case *ast.IndexExpr:
			e = x.X
			continue
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.Ident:
			if p := g.params[g.info.Uses[x]]; p != nil {
				p.written = true
			}
		}
		return
	}
}

// sharedDecl declares the WGSL var<workgroup> of NAME :=
// gpu.Shared[T](t, k), the lowering of shared var NAME T.
func (g *wgslGen) sharedDecl(s *ast.AssignStmt) bool {
	if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return false
	}
	c, ok := s.Rhs[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	ix, ok := c.Fun.(*ast.IndexExpr)
	if !ok {
		return false
	}
	sel, ok := ix.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Shared" {
		return false
	}
	if f, ok := g.info.Uses[sel.Sel].(*types.Func); !ok || f.Pkg() == nil || f.Pkg().Path() != GPUPath {
		return false
	}
	id, _ := s.Lhs[0].(*ast.Ident)
	obj := g.info.Defs[id]
	if obj == nil {
		return false
	}
	t := g.valueType(id, obj.Type().(*types.Pointer).Elem())
	if t == "" {
		return true
	}
	name := "w_" + obj.Name()
	g.names[obj] = name
	g.shared = append(g.shared, fmt.Sprintf("var<workgroup> %s: %s;\n", name, t))
	return true
}

func (g *wgslGen) assign(s *ast.AssignStmt) {
	if g.sharedDecl(s) {
		return
	}
	switch s.Tok {
	case token.DEFINE, token.ASSIGN:
		if len(s.Lhs) != len(s.Rhs) {
			g.errorf(s, "a kernel assigns one value to each variable")
			return
		}
		// Go evaluates every right side before it assigns.
		vals := make([]string, len(s.Rhs))
		for i, r := range s.Rhs {
			vals[i] = g.expr(r)
		}
		if len(s.Lhs) > 1 {
			for i := range vals {
				g.nvar++
				t := fmt.Sprintf("t%d", g.nvar)
				g.line("let %s = %s;", t, vals[i])
				vals[i] = t
			}
		}
		for i, l := range s.Lhs {
			id, isID := l.(*ast.Ident)
			if isID && id.Name == "_" {
				g.line("_ = %s;", vals[i])
				continue
			}
			if isID && s.Tok == token.DEFINE {
				if obj := g.info.Defs[id]; obj != nil {
					t := g.valueType(id, obj.Type())
					if t == "" {
						return
					}
					g.line("var %s: %s = %s;", g.varName(obj), t, vals[i])
					continue
				}
			}
			g.markWrite(l)
			g.line("%s = %s;", g.expr(l), vals[i])
		}
	default:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			g.errorf(s, "a kernel assigns one value to each variable")
			return
		}
		op := s.Tok.String()
		op = op[:len(op)-1]
		g.markWrite(s.Lhs[0])
		t := g.info.Types[s.Lhs[0]].Type
		switch s.Tok {
		case token.QUO_ASSIGN, token.REM_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN, token.AND_NOT_ASSIGN:
			// Go semantics through the helpers: evaluate the place once.
			l := g.expr(s.Lhs[0])
			g.line("%s = %s;", l, g.binary(s, tokenOf(op), l, g.expr(s.Rhs[0]), t, g.info.Types[s.Rhs[0]].Type, s.Rhs[0]))
		default:
			g.line("%s %s= %s;", g.expr(s.Lhs[0]), op, g.expr(s.Rhs[0]))
		}
	}
}

func tokenOf(op string) token.Token {
	for t := token.ADD; t <= token.AND_NOT; t++ {
		if t.String() == op {
			return t
		}
	}
	return token.ILLEGAL
}

// literal is the WGSL literal of constant v with Go type t.
func (g *wgslGen) literal(n ast.Node, v constant.Value, t types.Type) string {
	s, msg := scalarType(t)
	if msg != "" {
		// An untyped constant whose type the context does not fix.
		switch v.Kind() {
		case constant.Int:
			if x, ok := constant.Int64Val(v); ok && x >= math.MinInt32 && x <= math.MaxInt32 {
				return strconv.FormatInt(x, 10)
			}
		case constant.Float:
			f, _ := constant.Float64Val(v)
			return strconv.FormatFloat(f, 'g', -1, 64)
		case constant.Bool:
			return strconv.FormatBool(constant.BoolVal(v))
		}
		g.errorf(n, "%s", msg)
		return "0"
	}
	switch s {
	case "bool":
		return strconv.FormatBool(constant.BoolVal(v))
	case "f32":
		f, _ := constant.Float64Val(constant.ToFloat(v))
		f32 := float32(f)
		if math.IsInf(float64(f32), 0) {
			g.errorf(n, "the constant %s overflows float32", v)
			return "0.0f"
		}
		lit := strconv.FormatFloat(float64(f32), 'g', -1, 32)
		if !strings.ContainsAny(lit, ".e") {
			lit += ".0"
		}
		return lit + "f"
	case "u32":
		x, _ := constant.Uint64Val(constant.ToInt(v))
		return strconv.FormatUint(x, 10) + "u"
	default:
		x, _ := constant.Int64Val(constant.ToInt(v))
		if x == math.MinInt32 {
			return "i32(-2147483648)"
		}
		return strconv.FormatInt(x, 10) + "i"
	}
}

var threadBuiltins = map[string]string{
	"Global": "mgo_gid", "Local": "mgo_lid", "Group": "mgo_wid", "Grid": "mgo_nwg", "GroupSize": "mgo_wsize",
}

func (g *wgslGen) expr(e ast.Expr) string {
	tv := g.info.Types[e]
	if tv.Value != nil {
		return g.literal(e, tv.Value, tv.Type)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return "(" + g.expr(e.X) + ")"
	case *ast.Ident:
		obj := g.info.Uses[e]
		if obj == nil {
			obj = g.info.Defs[e]
		}
		if p := g.params[obj]; p != nil {
			p.used = true
			if p.elem != "" {
				g.errorf(e, "a kernel uses a slice parameter only to index it or to take its length")
				return "0"
			}
			if p.isBool {
				return "(mgo_u." + p.name + " != 0u)"
			}
			return "mgo_u." + p.name
		}
		if obj == g.thread && obj != nil {
			g.errorf(e, "a kernel uses its Thread only for its positions and Barrier")
			return "0"
		}
		if v, ok := obj.(*types.Var); ok && v.Parent() != nil && v.Parent() != types.Universe && v.Pkg() != nil && v.Parent() != v.Pkg().Scope() {
			return g.varName(obj)
		}
		g.errorf(e, "a kernel cannot use %s: it uses its parameters and its own variables only", e.Name)
		return "0"
	case *ast.SelectorExpr:
		if inner, ok := e.X.(*ast.SelectorExpr); ok {
			if id, ok := inner.X.(*ast.Ident); ok && g.thread != nil && g.info.Uses[id] == g.thread {
				b := threadBuiltins[inner.Sel.Name]
				c := strings.ToLower(e.Sel.Name)
				if b != "" && (c == "x" || c == "y" || c == "z") {
					return b + "." + c
				}
			}
		}
		g.errorf(e, "a kernel cannot use this selector: it reads t.Global, t.Local, t.Group, t.GroupSize and t.Grid")
		return "0"
	case *ast.IndexExpr:
		return g.index(e)
	case *ast.UnaryExpr:
		x := g.expr(e.X)
		switch e.Op {
		case token.SUB:
			if s, _ := scalarType(g.info.Types[e].Type); s == "u32" {
				return "(0u - " + x + ")" // WGSL has no unary minus on u32
			}
			return "(-" + x + ")"
		case token.ADD:
			return x
		case token.NOT:
			return "(!" + x + ")"
		case token.XOR:
			return "(~" + x + ")"
		}
		g.errorf(e, "a kernel cannot use the operator %s here", e.Op)
		return "0"
	case *ast.BinaryExpr:
		return g.binary(e, e.Op, g.expr(e.X), g.expr(e.Y), g.info.Types[e.X].Type, g.info.Types[e.Y].Type, e.Y)
	case *ast.CallExpr:
		return g.call(e)
	}
	g.errorf(e, "a kernel cannot use this expression")
	return "0"
}

// binary is x op y with Go's semantics where WGSL differs: division by
// zero is a checked error, shift counts of the width or more give 0 or the
// sign. Every operation is in parentheses, as WGSL wants for mixed
// operators.
func (g *wgslGen) binary(n ast.Node, op token.Token, x, y string, xt, yt types.Type, ye ast.Expr) string {
	xs, _ := scalarType(xt)
	switch op {
	case token.QUO, token.REM:
		if xs == "i32" || xs == "u32" {
			if c := g.info.Types[ye].Value; c != nil && constant.Sign(c) != 0 {
				return "(" + x + " " + op.String() + " " + y + ")"
			}
			fn := "mgo_div_" + xs
			if op == token.REM {
				fn = "mgo_rem_" + xs
			}
			g.help[fn] = true
			g.help["mgo_fail"] = true
			return fmt.Sprintf("%s(%s, %s, %du)", fn, x, y, g.check(n))
		}
	case token.SHL, token.SHR:
		cnt := "u32(" + y + ")"
		if c := g.info.Types[ye].Value; c != nil {
			if k, ok := constant.Uint64Val(constant.ToInt(c)); ok && k < 32 {
				return fmt.Sprintf("(%s %s %du)", x, op, k)
			}
		}
		ys, _ := scalarType(yt)
		if ys == "i32" {
			// A negative count panics in Go; here it is a count of the
			// width or more.
			cnt = "bitcast<u32>(" + y + ")"
		}
		fn := "mgo_shl_" + xs
		if op == token.SHR {
			fn = "mgo_shr_" + xs
		}
		g.help[fn] = true
		return fmt.Sprintf("%s(%s, %s)", fn, x, cnt)
	case token.AND_NOT:
		return "(" + x + " & (~" + y + "))"
	}
	return "(" + x + " " + op.String() + " " + y + ")"
}

func (g *wgslGen) index(e *ast.IndexExpr) string {
	switch t := g.info.Types[e.X].Type.Underlying().(type) {
	case *types.Slice:
		id, ok := ast.Unparen(e.X).(*ast.Ident)
		p := g.params[g.info.Uses[id]]
		if !ok || p == nil {
			g.errorf(e, "a kernel indexes only its slice parameters")
			return "0"
		}
		p.used = true
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		return fmt.Sprintf("%s[mgo_bc(%s, %s, %du)]", p.name, g.u32(e.Index), g.sliceLen(p), g.check(e))
	case *types.Pointer:
		// A shared variable: a pointer to the block's array.
		a, ok := t.Elem().Underlying().(*types.Array)
		if !ok {
			break
		}
		x := g.expr(e.X)
		if c := g.info.Types[e.Index].Value; c != nil {
			return fmt.Sprintf("%s[%s]", x, c.ExactString())
		}
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		return fmt.Sprintf("%s[mgo_bc(%s, %du, %du)]", x, g.u32(e.Index), a.Len(), g.check(e))
	case *types.Array:
		x := g.expr(e.X)
		if c := g.info.Types[e.Index].Value; c != nil {
			return fmt.Sprintf("%s[%s]", x, c.ExactString()) // go/types checked the range
		}
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		return fmt.Sprintf("%s[mgo_bc(%s, %du, %du)]", x, g.u32(e.Index), t.Len(), g.check(e))
	}
	g.errorf(e, "a kernel indexes only slices and arrays")
	return "0"
}

// u32 is index expression e as a u32: a negative int32 index becomes a
// large one, which the bounds check reports.
func (g *wgslGen) u32(e ast.Expr) string {
	if c := g.info.Types[e].Value; c != nil {
		if x, ok := constant.Uint64Val(constant.ToInt(c)); ok && x <= math.MaxUint32 {
			return strconv.FormatUint(x, 10) + "u"
		}
	}
	s, _ := scalarType(g.info.Types[e].Type)
	if s == "u32" {
		return g.expr(e)
	}
	return "bitcast<u32>(" + g.expr(e) + ")"
}

var gpuMath = map[string]int{
	"Sqrt": 1, "Abs": 1, "Floor": 1, "Ceil": 1, "Sin": 1, "Cos": 1, "Exp": 1, "Log": 1, "Tanh": 1, "Pow": 2,
}

func (g *wgslGen) call(c *ast.CallExpr) string {
	if tv := g.info.Types[c.Fun]; tv.IsType() {
		if len(c.Args) != 1 {
			g.errorf(c, "a kernel converts one value at a time")
			return "0"
		}
		to := g.valueType(c, tv.Type)
		if to == "" {
			return "0"
		}
		// len(s) of a parameter slice, as int32 or uint32.
		if inner, ok := ast.Unparen(c.Args[0]).(*ast.CallExpr); ok && g.isBuiltin(inner.Fun, "len") && len(inner.Args) == 1 {
			id, ok := ast.Unparen(inner.Args[0]).(*ast.Ident)
			if p := g.params[g.info.Uses[id]]; ok && p != nil && p.elem != "" {
				p.used = true
				return fmt.Sprintf("%s(%s)", to, g.sliceLen(p))
			}
			g.errorf(inner, "a kernel takes len of a slice parameter only")
			return "0"
		}
		return fmt.Sprintf("%s(%s)", to, g.expr(c.Args[0]))
	}
	switch {
	case g.isBuiltin(c.Fun, "len"):
		g.errorf(c, "a kernel cannot use len as an int: write uint32(len(s)) or int32(len(s))")
		return "0"
	case g.isBuiltin(c.Fun, "min"), g.isBuiltin(c.Fun, "max"):
		name := "min"
		if g.isBuiltin(c.Fun, "max") {
			name = "max"
		}
		if _, msg := scalarType(g.info.Types[c].Type); msg != "" {
			g.errorf(c, "%s", msg)
			return "0"
		}
		r := g.expr(c.Args[0])
		for _, a := range c.Args[1:] {
			r = fmt.Sprintf("%s(%s, %s)", name, r, g.expr(a))
		}
		return r
	}
	if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
		if f, ok := g.info.Uses[sel.Sel].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == GPUPath {
			if n, ok := gpuMath[f.Name()]; ok && n == len(c.Args) {
				args := make([]string, len(c.Args))
				for i, a := range c.Args {
					args[i] = g.expr(a)
				}
				return strings.ToLower(f.Name()) + "(" + strings.Join(args, ", ") + ")"
			}
		}
		if g.isBarrier(c) {
			g.errorf(c, "call t.Barrier() as a statement of its own")
			return "0"
		}
	}
	g.errorf(c, "a kernel cannot call this function: it calls min, max, len and the math functions of package gpu")
	return "0"
}

// sliceLen is the length of slice parameter p. It comes from the uniform
// buffer: arrayLength counts the elements of the buffer, which is never
// empty and may be longer than the slice.
func (g *wgslGen) sliceLen(p *kparam) string {
	p.lenUsed = true
	return "mgo_u." + p.name + "_len"
}

func (g *wgslGen) isBuiltin(fun ast.Expr, name string) bool {
	id, ok := ast.Unparen(fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := g.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}

var wgslHelpers = map[string]string{
	"mgo_fail":    "fn mgo_fail(site: u32) {\n\tatomicMax(&mgo_err, site);\n}\n",
	"mgo_bc":      "fn mgo_bc(i: u32, n: u32, site: u32) -> u32 {\n\tif (i >= n) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn i;\n}\n",
	"mgo_div_i32": "fn mgo_div_i32(a: i32, b: i32, site: u32) -> i32 {\n\tif (b == 0i) {\n\t\tmgo_fail(site);\n\t\treturn 0i;\n\t}\n\tif (b == -1i) {\n\t\treturn 0i - a;\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_i32": "fn mgo_rem_i32(a: i32, b: i32, site: u32) -> i32 {\n\tif (b == 0i) {\n\t\tmgo_fail(site);\n\t\treturn 0i;\n\t}\n\tif (b == -1i) {\n\t\treturn 0i;\n\t}\n\treturn a % b;\n}\n",
	"mgo_div_u32": "fn mgo_div_u32(a: u32, b: u32, site: u32) -> u32 {\n\tif (b == 0u) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_u32": "fn mgo_rem_u32(a: u32, b: u32, site: u32) -> u32 {\n\tif (b == 0u) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn a % b;\n}\n",
	"mgo_shl_i32": "fn mgo_shl_i32(a: i32, s: u32) -> i32 {\n\treturn select(a << min(s, 31u), 0i, s >= 32u);\n}\n",
	"mgo_shl_u32": "fn mgo_shl_u32(a: u32, s: u32) -> u32 {\n\treturn select(a << min(s, 31u), 0u, s >= 32u);\n}\n",
	"mgo_shr_i32": "fn mgo_shr_i32(a: i32, s: u32) -> i32 {\n\treturn a >> min(s, 31u);\n}\n",
	"mgo_shr_u32": "fn mgo_shr_u32(a: u32, s: u32) -> u32 {\n\treturn select(a >> min(s, 31u), 0u, s >= 32u);\n}\n",
}

// module assembles the shader: bindings, helpers and the entry point.
func (g *wgslGen) module() *KernelResult {
	r := &KernelResult{Uniform: -1, Err: -1, Shared: len(g.shared) > 0 || g.barrier}
	var b strings.Builder
	b.WriteString("// Kernel " + g.fn.Name.Name + ", written by marmot gen.\n")
	binding := 0
	var uniform []string
	slices := 0
	for _, p := range g.order {
		if p.elem != "" && p.used {
			slices++
		}
	}
	if max := 7; slices > max {
		g.errorf(g.fn, "a kernel takes at most %d slices: WebGPU binds at most 8 storage buffers, and the kernel uses one for its errors", max)
		return &KernelResult{Errors: g.errs}
	}
	for _, p := range g.order {
		kp := KernelParam{Binding: -1, Offset: -1, Len: -1}
		switch {
		case p.elem != "" && p.used:
			access := "read"
			if p.written {
				access = "read_write"
			}
			fmt.Fprintf(&b, "@group(0) @binding(%d) var<storage, %s> %s: array<%s>;\n", binding, access, p.name, p.elem)
			kp.Binding, kp.Written = binding, p.written
			binding++
			if p.lenUsed {
				kp.Len = 4 * len(uniform)
				uniform = append(uniform, fmt.Sprintf("\t%s_len: u32,\n", p.name))
			}
		case p.scalar != "" && p.used:
			kp.Offset = 4 * len(uniform)
			t := p.scalar
			if p.isBool {
				t = "u32"
			}
			uniform = append(uniform, fmt.Sprintf("\t%s: %s,\n", p.name, t))
		}
		r.Params = append(r.Params, kp)
	}
	if len(uniform) > 0 {
		b.WriteString("struct MgoParams {\n" + strings.Join(uniform, "") + "}\n")
		fmt.Fprintf(&b, "@group(0) @binding(%d) var<uniform> mgo_u: MgoParams;\n", binding)
		r.Uniform, r.UniformSize = binding, (4*len(uniform)+15)&^15
		binding++
	}
	if g.help["mgo_fail"] {
		fmt.Fprintf(&b, "@group(0) @binding(%d) var<storage, read_write> mgo_err: atomic<u32>;\n", binding)
		r.Err = binding
		r.Pos = g.pos
	}
	b.WriteString("const mgo_wsize = vec3<u32>(MGO_WX, MGO_WY, MGO_WZ);\n")
	for _, s := range g.shared {
		b.WriteString(s)
	}
	for _, name := range []string{"mgo_fail", "mgo_bc", "mgo_div_i32", "mgo_rem_i32", "mgo_div_u32", "mgo_rem_u32", "mgo_shl_i32", "mgo_shl_u32", "mgo_shr_i32", "mgo_shr_u32"} {
		if g.help[name] {
			b.WriteString(wgslHelpers[name])
		}
	}
	b.WriteString("@compute @workgroup_size(MGO_WX, MGO_WY, MGO_WZ)\n")
	b.WriteString("fn main(@builtin(global_invocation_id) mgo_gid: vec3<u32>, @builtin(local_invocation_id) mgo_lid: vec3<u32>, @builtin(workgroup_id) mgo_wid: vec3<u32>, @builtin(num_workgroups) mgo_nwg: vec3<u32>) {\n")
	b.WriteString(g.body.String())
	b.WriteString("}\n")
	r.WGSL = b.String()
	return r
}
