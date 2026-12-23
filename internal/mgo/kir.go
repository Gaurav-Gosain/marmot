package mgo

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strings"
)

// The kernel subset. A kernel func runs once per GPU thread. Its body may
// use int32, uint32, float32 and bool values, fixed arrays of them, the
// slices it takes as parameters, if and for statements, conversions between
// those types, len of a parameter slice converted to int32 or uint32, min
// and max, the float32 functions of package gpu, and the Thread's
// positions. Everything else is an error (M0418) at its position. WGSL has
// no 64-bit types, so int, int64, uint64 and float64 are errors too.
//
// The checker (kernelGen) is the one place that decides what a kernel may
// do. It builds the kernel IR below: structured statements (if, loop with a
// continuing part, blocks) and typed expressions in which every Go
// semantic that a GPU language lacks is an explicit node (a checked index,
// a checked division, a shift by any count). The printers (WGSL in
// wgsl.go) only spell the IR. Names, check numbers and helper needs are
// fixed by the checker, so every printer reports the same check for the
// same failure: the error word holds 1 + the index in Pos of the largest
// check that failed, in the order the checker meets them.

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
	One         int       // the offset of mgo_one (a float32 1) in the uniform buffer, or -1
	Pos         []string  `json:",omitempty"`
	Shared      bool      `json:",omitempty"`
	Errors      ErrorList `json:",omitempty"`
	// MSL is the kernel in the Metal Shading Language, with the bindings
	// of WGSL (msl.go), for builds whose package gpu has Metal true
	// (metalBuild).
	MSL string `json:",omitempty"`
	// SPIRV is the kernel as a SPIR-V module for Vulkan (spirv_kir.go),
	// for builds whose package gpu has Vulkan true (vulkanBuild), and
	// SPIRVText its instructions as text, for the goldens.
	SPIRV     []uint32 `json:"-"`
	SPIRVText string   `json:"-"`
}

// KernelParam is how one parameter after the Thread binds: a storage
// binding for a slice, an offset in the uniform buffer for a value.
type KernelParam struct {
	Binding int
	Written bool `json:",omitempty"`
	Offset  int  // the offset of a value in the uniform buffer, or -1
	Len     int  // the offset of a slice's length in the uniform buffer, or -1
}

// kScalar is a scalar type of the kernel IR.
type kScalar uint8

const (
	kNone kScalar = iota // an untyped constant whose type the context does not fix
	kI32
	kU32
	kF32
	kBool
	kU64 // only in the functions of package kmath (kmath.go)
)

// kType is a scalar or a fixed array of them.
type kType struct {
	scalar kScalar
	dims   []int // array lengths, the outermost first
}

// The expressions of the kernel IR.
type (
	kExpr interface{ isExpr() }

	kLit struct { // a constant of type t (kNone: untyped)
		t kScalar
		v constant.Value
	}
	kParam  struct{ p *kparam } // a value parameter
	kSlice  struct{ p *kparam } // a slice parameter, only as the base of an index
	kLen    struct{ p *kparam } // the length of a slice parameter, a u32
	kVar    struct{ name string }
	kThread struct{ which, c string } // a Thread position: t.Global.X is {"Global", "x"}
	kParen  struct{ x kExpr }
	kIndex  struct { // x[i]: konst is the folded index, else a bounds check of i (a u32) against n
		x, i, n kExpr
		konst   string
		check   int
	}
	kU32Lit     struct{ n uint64 } // a u32 constant
	kBitcastU32 struct{ x kExpr }  // the bits of an i32 as a u32
	kBitsF32    struct{ x kExpr }  // the bits of an f32 as a u32
	kFromBits   struct{ x kExpr }  // the f32 with the bits of a u32
	kCall       struct {           // a call of a function of package kmath (kmath.go)
		name string // the printed name: mgo_k_ and the Go name
		args []kExpr
		t    kScalar // the result type
	}
	kUnary struct {
		op  token.Token
		x   kExpr
		u32 bool    // the operand is a u32 (unary minus)
		t   kScalar // the type of the result
	}
	kBinary struct {
		op   token.Token
		x, y kExpr
		bare bool    // no parentheses (the condition of a range loop)
		t    kScalar // the type of x, kNone when untyped
		// f32 marks a float32 * or /: WGSL may fuse a multiply into an
		// add and round a division to 2.5 ulps, so its printer keeps Go's
		// rounding with mgo_u.mgo_one and mgo_fdiv.
		f32 bool
	}
	kDiv struct { // a checked integer x / y or x % y
		rem   bool
		t     kScalar
		x, y  kExpr
		check int
	}
	kShift struct { // x << n or x >> n with Go's result for counts of the width or more
		right  bool
		t      kScalar
		x, n   kExpr
		k      int  // a constant count below the width, or -1
		signed bool // n is an i32 (its bits are the count)
		wide   bool // n is a u64
	}
	kConvert struct {
		to   kType
		x    kExpr
		from kScalar // the type of x, kNone when untyped
	}
	kMinMax struct {
		max  bool
		args []kExpr
	}
	kMath struct { // a float32 function of package gpu, by its lower case name
		name string
		args []kExpr
	}
	kAtomic struct { // an atomic function of package gpu on x, an element of slice p
		op   string // load, store, add, swap, and, or, xor, min, max or cas
		p    *kparam
		x    kIndex
		args []kExpr
	}
)

func (kLit) isExpr()        {}
func (kParam) isExpr()      {}
func (kSlice) isExpr()      {}
func (kLen) isExpr()        {}
func (kVar) isExpr()        {}
func (kThread) isExpr()     {}
func (kParen) isExpr()      {}
func (kIndex) isExpr()      {}
func (kU32Lit) isExpr()     {}
func (kBitcastU32) isExpr() {}
func (kBitsF32) isExpr()    {}
func (kFromBits) isExpr()   {}
func (kCall) isExpr()       {}
func (kUnary) isExpr()      {}
func (kBinary) isExpr()     {}
func (kDiv) isExpr()        {}
func (kShift) isExpr()      {}
func (kConvert) isExpr()    {}
func (kMinMax) isExpr()     {}
func (kMath) isExpr()       {}
func (kAtomic) isExpr()     {}

// The statements of the kernel IR.
type (
	kStmt interface{ isStmt() }

	kVarDecl struct {
		name string
		t    kType
		init kExpr // or nil: the zero value
	}
	kDiscard  struct{ x kExpr } // _ = x
	kAssign   struct{ l, r kExpr }
	kOpAssign struct { // l op= r
		l  kExpr
		op string
		r  kExpr
		t  kScalar // the type of l
	}
	kLet struct { // a constant of the block
		name string
		x    kExpr
	}
	kBlock struct{ list []kStmt }
	kIf    struct {
		cond kExpr
		then []kStmt
		els  kStmt // or nil
	}
	kLoop struct { // loop { if !cond { break }; body; continuing { cont } }
		cond kExpr // or nil
		body []kStmt
		cont []kStmt // nil: no continuing part
	}
	kBreak    struct{}
	kContinue struct{}
	kReturn   struct{ x kExpr } // x: the result of a kmath function, else nil
	kBarrier  struct{}          // every thread of the block waits here
)

func (kVarDecl) isStmt()  {}
func (kDiscard) isStmt()  {}
func (kAssign) isStmt()   {}
func (kOpAssign) isStmt() {}
func (kLet) isStmt()      {}
func (kBlock) isStmt()    {}
func (kIf) isStmt()       {}
func (kLoop) isStmt()     {}
func (kBreak) isStmt()    {}
func (kContinue) isStmt() {}
func (kReturn) isStmt()   {}
func (kBarrier) isStmt()  {}

// kShared is a shared variable: one per block.
type kShared struct {
	name string
	t    kType
}

// kernelGen checks one kernel and builds its IR.
type kernelGen struct {
	fset    *token.FileSet
	info    *types.Info
	fn      *ast.FuncDecl
	thread  types.Object
	params  map[types.Object]*kparam
	order   []*kparam
	names   map[types.Object]string
	nvar    int
	body    []kStmt
	errs    ErrorList
	pos     []string
	help    map[string]bool
	shared  []kShared // shared variables (rank 6)
	barrier bool
	// atomicAt is the index expression of the atomic call being built: an
	// index of an atomic slice anywhere else is an error.
	atomicAt *ast.IndexExpr
	// exact: the functions of exactMath run package kmath's integer code
	// (MARMOT_GPU_EXACT=1), so every device gives the CPU device's bits.
	exact bool
	// lib: g builds a function of package kmath, which may use uint64.
	lib bool
	// calls are the functions of package kmath that the code calls, by
	// Go name; lib is their IR, callees first (kmathOrder).
	calls map[string]bool
	libs  []*libFunc
}

type kparam struct {
	obj     types.Object
	name    string // the name in the printed kernel
	slice   bool   // a slice of t, else a value of type t
	t       kScalar
	used    bool
	written bool
	lenUsed bool     // the kernel reads len of the slice
	atomic  bool     // the kernel uses atomic functions on the slice
	plain   ast.Node // the first index of the slice outside an atomic function, or nil
	cas     bool     // the kernel calls AtomicCompareAndSwap on the slice
}

// emitKernel checks the kernel fn and returns its WGSL and bindings, with
// msl its MSL, and with spv its SPIR-V.
func emitKernel(fset *token.FileSet, info *types.Info, fn *ast.FuncDecl, msl, spv, exact bool) *KernelResult {
	g := &kernelGen{fset: fset, info: info, fn: fn, params: map[types.Object]*kparam{}, names: map[types.Object]string{}, help: map[string]bool{},
		exact: exact, calls: map[string]bool{}}
	g.signature()
	if len(g.errs) == 0 {
		g.body = g.block(fn.Body.List)
	}
	for _, p := range g.order {
		if p.atomic && p.plain != nil {
			g.errorf(p.plain, "a kernel that uses atomic functions on %s reads and writes it only with them: use gpu.AtomicLoad and gpu.AtomicStore", p.obj.Name())
		}
	}
	if len(g.errs) == 0 {
		g.checkUniform(fn.Body.List)
	}
	if len(g.errs) == 0 && len(g.calls) > 0 {
		libs, err := kmathOrder(g.calls)
		if err != nil {
			g.errorf(fn, "%v", err)
		}
		g.libs = libs
		for _, l := range libs {
			for h := range l.help {
				g.help[h] = true
			}
		}
	}
	if len(g.errs) > 0 {
		return &KernelResult{Errors: g.errs}
	}
	r := g.wgslModule()
	if msl && len(r.Errors) == 0 {
		r.MSL = g.mslModule(r)
	}
	if spv && len(r.Errors) == 0 {
		r.SPIRV, r.SPIRVText = g.spirvModule(r)
	}
	return r
}

func (g *kernelGen) barrierError(s ast.Stmt) {
	p := g.fset.Position(s.Pos())
	g.errs = append(g.errs, Error{File: p.Filename, Line: p.Line, Col: p.Column, Code: CodeBarrier,
		Msg: "t.Barrier() must run in every thread of the block, but a condition before it depends on the thread"})
}

func (g *kernelGen) errorf(n ast.Node, format string, args ...any) {
	p := g.fset.Position(n.Pos())
	g.errs = append(g.errs, Error{File: p.Filename, Line: p.Line, Col: p.Column, Code: CodeKernel, Msg: fmt.Sprintf(format, args...)})
}

// typeOf is the type of e. An expression without a type (the program has a
// type error there) is an error of the kernel, and its type is invalid.
func (g *kernelGen) typeOf(e ast.Expr) types.Type {
	if tv, ok := g.info.Types[e]; ok && tv.Type != nil {
		return tv.Type
	}
	p := g.fset.Position(e.Pos())
	if !slices.ContainsFunc(g.errs, func(x Error) bool { return x.Line == p.Line && x.Col == p.Column }) {
		g.errorf(e, "a kernel cannot use this expression: it has a type error")
	}
	return types.Typ[types.Invalid]
}

// scalarType is the kernel type of a Go value type t, or kNone with an
// error message.
func scalarType(t types.Type) (kScalar, string) {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return kNone, fmt.Sprintf("a kernel cannot use a value of type %s: use int32, uint32, float32 or bool", t)
	}
	switch b.Kind() {
	case types.Int32:
		return kI32, ""
	case types.Uint32:
		return kU32, ""
	case types.Float32:
		return kF32, ""
	case types.Bool, types.UntypedBool:
		return kBool, ""
	case types.Uint64:
		return kU64, ""
	case types.Int, types.Int64, types.Uint, types.Uintptr, types.UntypedInt, types.UntypedRune:
		return kNone, fmt.Sprintf("a kernel cannot use %s: WGSL has no 64-bit integers. Use int32 or uint32", t)
	case types.Float64, types.UntypedFloat:
		return kNone, fmt.Sprintf("a kernel cannot use %s: WGSL has no 64-bit floats. Use float32", t)
	}
	return kNone, fmt.Sprintf("a kernel cannot use a value of type %s: use int32, uint32, float32 or bool", t)
}

// valueType is the type of a local variable: a scalar or a fixed array of
// scalars. ok is false after an error.
func (g *kernelGen) valueType(n ast.Node, t types.Type) (kType, bool) {
	if a, ok := t.Underlying().(*types.Array); ok {
		e, ok := g.valueType(n, a.Elem())
		if !ok {
			return kType{}, false
		}
		return kType{scalar: e.scalar, dims: append([]int{int(a.Len())}, e.dims...)}, true
	}
	s, msg := g.scalar(t)
	if msg != "" {
		g.errorf(n, "%s", msg)
		return kType{}, false
	}
	return kType{scalar: s}, true
}

// scalar is scalarType for the code g builds: uint64 only in package kmath.
func (g *kernelGen) scalar(t types.Type) (kScalar, string) {
	s, msg := scalarType(t)
	if s == kU64 && !g.lib {
		return kNone, fmt.Sprintf("a kernel cannot use %s: WGSL has no 64-bit integers. Use int32 or uint32", t)
	}
	return s, msg
}

func (g *kernelGen) isThread(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Name() == "Thread" && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == GPUPath
}

func (g *kernelGen) signature() {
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
			t := g.typeOf(f.Type)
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
				e, msg := g.scalar(s.Elem())
				if msg != "" || e == kBool {
					if msg == "" {
						msg = "a kernel cannot take a []bool: use []uint32"
					}
					g.errorf(f, "%s", msg)
					continue
				}
				p.slice, p.t = true, e
			} else {
				s, msg := g.scalar(t)
				if msg != "" {
					g.errorf(f, "%s", msg)
					continue
				}
				p.t = s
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

// varName is the name of a local variable: unique in the kernel, so Go's
// scopes need no care.
func (g *kernelGen) varName(obj types.Object) string {
	if n, ok := g.names[obj]; ok {
		return n
	}
	g.nvar++
	n := fmt.Sprintf("v%d_%s", g.nvar, obj.Name())
	g.names[obj] = n
	return n
}

// check records a run time check at n and returns its number.
func (g *kernelGen) check(n ast.Node) int {
	p := g.fset.Position(n.Pos())
	g.pos = append(g.pos, fmt.Sprintf("%s:%d:%d", base(p.Filename), p.Line, p.Column))
	return len(g.pos)
}

func (g *kernelGen) block(list []ast.Stmt) []kStmt {
	var out []kStmt
	for _, s := range list {
		out = g.stmt(out, s)
	}
	return out
}

// stmt appends the IR of s to out.
func (g *kernelGen) stmt(out []kStmt, s ast.Stmt) []kStmt {
	switch s := s.(type) {
	case *ast.BlockStmt:
		return append(out, kBlock{g.block(s.List)})
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			if ok && gd.Tok == token.CONST {
				return out // constants are folded where they are used
			}
			g.errorf(s, "a kernel declares only variables and constants")
			return out
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, id := range vs.Names {
				obj := g.info.Defs[id]
				if obj == nil {
					continue
				}
				t, ok := g.valueType(id, obj.Type())
				if !ok {
					return out
				}
				if id.Name == "_" {
					if i < len(vs.Values) {
						out = append(out, kDiscard{g.expr(vs.Values[i])})
					}
					continue
				}
				name := g.varName(obj)
				var init kExpr
				if i < len(vs.Values) {
					init = g.expr(vs.Values[i])
				}
				out = append(out, kVarDecl{name, t, init})
			}
		}
		return out
	case *ast.AssignStmt:
		return g.assign(out, s)
	case *ast.IncDecStmt:
		op := "+"
		if s.Tok == token.DEC {
			op = "-"
		}
		g.markWrite(s.X)
		t, _ := scalarType(g.typeOf(s.X))
		return append(out, kOpAssign{g.expr(s.X), op, g.one(g.typeOf(s.X)), t})
	case *ast.IfStmt:
		var init []kStmt
		if s.Init != nil {
			init = g.stmt(nil, s.Init)
		}
		st := kIf{cond: g.expr(s.Cond), then: g.block(s.Body.List)}
		if s.Else != nil {
			if e := g.stmt(nil, s.Else); len(e) == 1 {
				st.els = e[0]
			}
		}
		if s.Init != nil {
			return append(out, kBlock{append(init, st)})
		}
		return append(out, st)
	case *ast.ForStmt:
		var list []kStmt
		if s.Init != nil {
			list = g.stmt(list, s.Init)
		}
		loop := kLoop{}
		if s.Cond != nil {
			loop.cond = g.expr(s.Cond)
		}
		loop.body = g.block(s.Body.List)
		if s.Post != nil {
			loop.cont = g.stmt([]kStmt{}, s.Post)
		}
		return append(out, kBlock{append(list, loop)})
	case *ast.RangeStmt:
		t := g.typeOf(s.X)
		if b, ok := t.Underlying().(*types.Basic); !ok || b.Info()&types.IsInteger == 0 || s.Value != nil {
			g.errorf(s, "a kernel ranges only over an int32 or uint32 count")
			return out
		}
		wt, ok := g.valueType(s.X, t)
		if !ok {
			return out
		}
		g.nvar++
		n := fmt.Sprintf("n%d", g.nvar)
		idx := fmt.Sprintf("r%d", g.nvar)
		if id, ok := s.Key.(*ast.Ident); ok && id.Name != "_" {
			if obj := g.info.Defs[id]; obj != nil {
				idx = g.varName(obj)
			}
		}
		zero := kConvert{to: wt, x: kLit{kNone, constant.MakeInt64(0)}}
		one := kConvert{to: wt, x: kLit{kNone, constant.MakeInt64(1)}}
		list := []kStmt{kLet{n, g.expr(s.X)}, kVarDecl{idx, wt, zero}}
		loop := kLoop{cond: kBinary{op: token.LSS, x: kVar{idx}, y: kVar{n}, bare: true, t: wt.scalar}}
		loop.body = g.block(s.Body.List)
		loop.cont = []kStmt{kOpAssign{kVar{idx}, "+", one, wt.scalar}}
		return append(out, kBlock{append(list, loop)})
	case *ast.BranchStmt:
		if s.Label != nil {
			g.errorf(s, "a kernel cannot use labels: WGSL has none")
			return out
		}
		switch s.Tok {
		case token.BREAK:
			return append(out, kBreak{})
		case token.CONTINUE:
			return append(out, kContinue{})
		default:
			g.errorf(s, "a kernel cannot use %s", s.Tok)
		}
		return out
	case *ast.ReturnStmt:
		if g.lib && len(s.Results) == 1 {
			return append(out, kReturn{g.expr(s.Results[0])})
		}
		if len(s.Results) > 0 {
			g.errorf(s, "a kernel returns no results")
			return out
		}
		return append(out, kReturn{})
	case *ast.ExprStmt:
		if g.isBarrier(s.X) {
			g.barrier = true
			return append(out, kBarrier{})
		}
		n := len(g.errs)
		x := g.expr(s.X)
		if a, ok := x.(kAtomic); ok {
			return append(out, kDiscard{a})
		}
		if len(g.errs) == n {
			g.errorf(s, "a kernel uses the result of each call")
		}
		return out
	case *ast.EmptyStmt:
		return out
	}
	g.errorf(s, "a kernel cannot use this statement: it has assignments, if, for, break, continue and return only")
	return out
}

// isBarrier reports whether e is t.Barrier() on the kernel's Thread.
func (g *kernelGen) isBarrier(e ast.Expr) bool {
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

// one is the constant 1 of the type of t.
func (g *kernelGen) one(t types.Type) kExpr {
	s, _ := scalarType(t)
	if s == kNone || s == kBool {
		s = kI32
	}
	return kLit{s, constant.MakeInt64(1)}
}

// markWrite records a write to a parameter slice through e.
func (g *kernelGen) markWrite(e ast.Expr) {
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

// sharedDecl declares the shared variable of NAME := gpu.Shared[T](t, k),
// the lowering of shared var NAME T.
func (g *kernelGen) sharedDecl(s *ast.AssignStmt) bool {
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
	t, ok := g.valueType(id, obj.Type().(*types.Pointer).Elem())
	if !ok {
		return true
	}
	name := "w_" + obj.Name()
	g.names[obj] = name
	g.shared = append(g.shared, kShared{name, t})
	return true
}

func (g *kernelGen) assign(out []kStmt, s *ast.AssignStmt) []kStmt {
	if g.sharedDecl(s) {
		return out
	}
	switch s.Tok {
	case token.DEFINE, token.ASSIGN:
		if len(s.Lhs) != len(s.Rhs) {
			g.errorf(s, "a kernel assigns one value to each variable")
			return out
		}
		// Go evaluates every right side before it assigns.
		vals := make([]kExpr, len(s.Rhs))
		for i, r := range s.Rhs {
			vals[i] = g.expr(r)
		}
		if len(s.Lhs) > 1 {
			for i := range vals {
				g.nvar++
				t := fmt.Sprintf("t%d", g.nvar)
				out = append(out, kLet{t, vals[i]})
				vals[i] = kVar{t}
			}
		}
		for i, l := range s.Lhs {
			id, isID := l.(*ast.Ident)
			if isID && id.Name == "_" {
				out = append(out, kDiscard{vals[i]})
				continue
			}
			if isID && s.Tok == token.DEFINE {
				if obj := g.info.Defs[id]; obj != nil {
					t, ok := g.valueType(id, obj.Type())
					if !ok {
						return out
					}
					out = append(out, kVarDecl{g.varName(obj), t, vals[i]})
					continue
				}
			}
			g.markWrite(l)
			out = append(out, kAssign{g.expr(l), vals[i]})
		}
		return out
	}
	if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		g.errorf(s, "a kernel assigns one value to each variable")
		return out
	}
	op := s.Tok.String()
	op = op[:len(op)-1]
	g.markWrite(s.Lhs[0])
	t := g.info.Types[s.Lhs[0]].Type
	switch s.Tok {
	case token.MUL_ASSIGN:
		if s, _ := scalarType(t); s != kF32 {
			break
		}
		fallthrough
	case token.QUO_ASSIGN, token.REM_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN, token.AND_NOT_ASSIGN:
		// Go semantics through the helpers: evaluate the place once.
		l := g.expr(s.Lhs[0])
		return append(out, kAssign{l, g.binary(s, tokenOf(op), l, g.expr(s.Rhs[0]), t, g.info.Types[s.Rhs[0]].Type, s.Rhs[0])})
	}
	l := g.expr(s.Lhs[0])
	ts, _ := scalarType(t)
	return append(out, kOpAssign{l, op, g.expr(s.Rhs[0]), ts})
}

func tokenOf(op string) token.Token {
	for t := token.ADD; t <= token.AND_NOT; t++ {
		if t.String() == op {
			return t
		}
	}
	return token.ILLEGAL
}

// literal is the constant v with Go type t.
func (g *kernelGen) literal(n ast.Node, v constant.Value, t types.Type) kExpr {
	s, msg := g.scalar(t)
	if msg != "" {
		// An untyped constant whose type the context does not fix.
		switch v.Kind() {
		case constant.Int:
			if x, ok := constant.Int64Val(v); ok && x >= math.MinInt32 && x <= math.MaxInt32 {
				return kLit{kNone, v}
			}
		case constant.Float, constant.Bool:
			return kLit{kNone, v}
		}
		g.errorf(n, "%s", msg)
		return nil
	}
	if s == kF32 {
		f, _ := constant.Float64Val(constant.ToFloat(v))
		if math.IsInf(float64(float32(f)), 0) {
			g.errorf(n, "the constant %s overflows float32", v)
			return nil
		}
	}
	return kLit{s, v}
}

func (g *kernelGen) expr(e ast.Expr) kExpr {
	tv := g.info.Types[e]
	if tv.Value != nil {
		return g.literal(e, tv.Value, tv.Type)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return kParen{g.expr(e.X)}
	case *ast.Ident:
		obj := g.info.Uses[e]
		if obj == nil {
			obj = g.info.Defs[e]
		}
		if p := g.params[obj]; p != nil {
			p.used = true
			if p.slice {
				g.errorf(e, "a kernel uses a slice parameter only to index it or to take its length")
				return nil
			}
			return kParam{p}
		}
		if obj == g.thread && obj != nil {
			g.errorf(e, "a kernel uses its Thread only for its positions and Barrier")
			return nil
		}
		if v, ok := obj.(*types.Var); ok && v.Parent() != nil && v.Parent() != types.Universe && v.Pkg() != nil && v.Parent() != v.Pkg().Scope() {
			return kVar{g.varName(obj)}
		}
		g.errorf(e, "a kernel cannot use %s: it uses its parameters and its own variables only", e.Name)
		return nil
	case *ast.SelectorExpr:
		if inner, ok := e.X.(*ast.SelectorExpr); ok {
			if id, ok := inner.X.(*ast.Ident); ok && g.thread != nil && g.info.Uses[id] == g.thread {
				c := strings.ToLower(e.Sel.Name)
				if threadPositions[inner.Sel.Name] && (c == "x" || c == "y" || c == "z") {
					return kThread{inner.Sel.Name, c}
				}
			}
		}
		g.errorf(e, "a kernel cannot use this selector: it reads t.Global, t.Local, t.Group, t.GroupSize and t.Grid")
		return nil
	case *ast.IndexExpr:
		return g.index(e)
	case *ast.UnaryExpr:
		x := g.expr(e.X)
		switch e.Op {
		case token.SUB:
			s, _ := scalarType(g.typeOf(e))
			return kUnary{op: e.Op, x: x, u32: s == kU32, t: s}
		case token.ADD:
			return x
		case token.NOT, token.XOR:
			s, _ := scalarType(g.typeOf(e))
			return kUnary{op: e.Op, x: x, t: s}
		}
		g.errorf(e, "a kernel cannot use the operator %s here", e.Op)
		return nil
	case *ast.BinaryExpr:
		return g.binary(e, e.Op, g.expr(e.X), g.expr(e.Y), g.typeOf(e.X), g.typeOf(e.Y), e.Y)
	case *ast.CallExpr:
		return g.call(e)
	}
	g.errorf(e, "a kernel cannot use this expression")
	return nil
}

// threadPositions are the fields of a Thread that a kernel reads.
var threadPositions = map[string]bool{"Global": true, "Local": true, "Group": true, "Grid": true, "GroupSize": true}

// binary is x op y with Go's semantics where GPU languages differ: division
// by zero is a checked error, shift counts of the width or more give 0 or
// the sign.
func (g *kernelGen) binary(n ast.Node, op token.Token, x, y kExpr, xt, yt types.Type, ye ast.Expr) kExpr {
	xs, _ := scalarType(xt)
	switch op {
	case token.QUO, token.REM:
		if xs == kU64 {
			g.errorf(n, "a kernel cannot divide a uint64 (package kmath)")
			return nil
		}
		if xs == kI32 || xs == kU32 {
			if c := g.info.Types[ye].Value; c != nil && constant.Sign(c) != 0 {
				return kBinary{op: op, x: x, y: y, t: xs}
			}
			fn := "mgo_div_" + xs.wgsl()
			if op == token.REM {
				fn = "mgo_rem_" + xs.wgsl()
			}
			g.help[fn] = true
			g.help["mgo_fail"] = true
			return kDiv{rem: op == token.REM, t: xs, x: x, y: y, check: g.check(n)}
		}
	case token.SHL, token.SHR:
		width := uint64(32)
		if xs == kU64 {
			width = 64
		}
		if c := g.info.Types[ye].Value; c != nil {
			if k, ok := constant.Uint64Val(constant.ToInt(c)); ok && k < width {
				if xs == kU64 {
					g.help["mgo_u64"] = true // WGSL: the u64 helpers
				}
				return kShift{right: op == token.SHR, t: xs, x: x, n: y, k: int(k)}
			}
		}
		ys, _ := scalarType(yt)
		fn := "mgo_shl_" + xs.name()
		if op == token.SHR {
			fn = "mgo_shr_" + xs.name()
		}
		g.help[fn] = true
		if xs == kU64 || ys == kU64 {
			g.help["mgo_u64"] = true
		}
		// A negative count panics in Go; here it is a count of the width
		// or more.
		return kShift{right: op == token.SHR, t: xs, x: x, n: y, k: -1, signed: ys == kI32, wide: ys == kU64}
	}
	if xs == kU64 {
		g.help["mgo_u64"] = true
	}
	if ys, _ := scalarType(yt); (op == token.MUL || op == token.QUO) && (xs == kF32 || ys == kF32) {
		if op == token.MUL {
			g.help["mgo_one"] = true
		} else {
			g.help["mgo_fdiv"] = true
		}
		return kBinary{op: op, x: x, y: y, t: xs, f32: true}
	}
	return kBinary{op: op, x: x, y: y, t: xs}
}

func (g *kernelGen) index(e *ast.IndexExpr) kExpr {
	switch t := g.typeOf(e.X).Underlying().(type) {
	case *types.Slice:
		id, ok := ast.Unparen(e.X).(*ast.Ident)
		p := g.params[g.info.Uses[id]]
		if !ok || p == nil {
			g.errorf(e, "a kernel indexes only its slice parameters")
			return nil
		}
		p.used = true
		if e != g.atomicAt && p.plain == nil {
			p.plain = e
		}
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		i := g.u32(e.Index)
		n := g.sliceLen(p)
		return kIndex{x: kSlice{p}, i: i, n: n, check: g.check(e)}
	case *types.Pointer:
		// A shared variable: a pointer to the block's array.
		a, ok := t.Elem().Underlying().(*types.Array)
		if !ok {
			break
		}
		x := g.expr(e.X)
		if c := g.info.Types[e.Index].Value; c != nil {
			return kIndex{x: x, konst: c.ExactString()}
		}
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		i := g.u32(e.Index)
		return kIndex{x: x, i: i, n: kU32Lit{uint64(a.Len())}, check: g.check(e)}
	case *types.Array:
		x := g.expr(e.X)
		if c := g.info.Types[e.Index].Value; c != nil {
			return kIndex{x: x, konst: c.ExactString()} // go/types checked the range
		}
		g.help["mgo_bc"] = true
		g.help["mgo_fail"] = true
		i := g.u32(e.Index)
		return kIndex{x: x, i: i, n: kU32Lit{uint64(t.Len())}, check: g.check(e)}
	}
	g.errorf(e, "a kernel indexes only slices and arrays")
	return nil
}

// u32 is index expression e as a u32: a negative int32 index becomes a
// large one, which the bounds check reports.
func (g *kernelGen) u32(e ast.Expr) kExpr {
	if c := g.info.Types[e].Value; c != nil {
		if x, ok := constant.Uint64Val(constant.ToInt(c)); ok && x <= math.MaxUint32 {
			return kU32Lit{x}
		}
	}
	s, _ := scalarType(g.typeOf(e))
	if s == kU32 {
		return g.expr(e)
	}
	return kBitcastU32{g.expr(e)}
}

// exactMath are the functions of package gpu that package kmath has, by
// their number of arguments.
var exactMath = map[string]int{"Sin": 1, "Cos": 1, "Exp": 1, "Log": 1, "Tanh": 1, "Pow": 2}

var gpuMath = map[string]int{
	"Sqrt": 1, "Abs": 1, "Floor": 1, "Ceil": 1, "Sin": 1, "Cos": 1, "Exp": 1, "Log": 1, "Tanh": 1, "Pow": 2,
}

// gpuAtomic maps the atomic functions of package gpu onto their kAtomic op.
var gpuAtomic = map[string]string{
	"AtomicLoad": "load", "AtomicStore": "store", "AtomicAdd": "add", "AtomicSwap": "swap", "AtomicAnd": "and",
	"AtomicOr": "or", "AtomicXor": "xor", "AtomicMin": "min", "AtomicMax": "max", "AtomicCompareAndSwap": "cas",
}

// atomic is the call c of an atomic function of package gpu. Its first
// argument is &s[i] of an int32 or uint32 slice parameter s.
func (g *kernelGen) atomic(c *ast.CallExpr, op string) kExpr {
	u, ok := ast.Unparen(c.Args[0]).(*ast.UnaryExpr)
	var ie *ast.IndexExpr
	if ok && u.Op == token.AND {
		ie, _ = ast.Unparen(u.X).(*ast.IndexExpr)
	}
	var p *kparam
	if ie != nil {
		if id, ok := ast.Unparen(ie.X).(*ast.Ident); ok {
			p = g.params[g.info.Uses[id]]
		}
	}
	if p == nil || !p.slice {
		g.errorf(c.Args[0], "an atomic function takes &s[i] of a slice parameter s")
		return nil
	}
	if p.t != kI32 && p.t != kU32 {
		g.errorf(c.Args[0], "an atomic function takes an element of an int32 or uint32 slice")
		return nil
	}
	g.atomicAt = ie
	x, _ := g.index(ie).(kIndex)
	g.atomicAt = nil
	p.atomic, p.written = true, true
	if op == "cas" {
		p.cas = true
		g.help["mgo_cas"] = true
	}
	a := kAtomic{op: op, p: p, x: x}
	for _, e := range c.Args[1:] {
		a.args = append(a.args, g.expr(e))
	}
	return a
}

func (g *kernelGen) call(c *ast.CallExpr) kExpr {
	if tv := g.info.Types[c.Fun]; tv.IsType() {
		if len(c.Args) != 1 {
			g.errorf(c, "a kernel converts one value at a time")
			return nil
		}
		to, ok := g.valueType(c, tv.Type)
		if !ok {
			return nil
		}
		// len(s) of a parameter slice, as int32 or uint32.
		if inner, ok := ast.Unparen(c.Args[0]).(*ast.CallExpr); ok && g.isBuiltin(inner.Fun, "len") && len(inner.Args) == 1 {
			id, ok := ast.Unparen(inner.Args[0]).(*ast.Ident)
			if p := g.params[g.info.Uses[id]]; ok && p != nil && p.slice {
				p.used = true
				return kConvert{to: to, x: g.sliceLen(p), from: kU32}
			}
			g.errorf(inner, "a kernel takes len of a slice parameter only")
			return nil
		}
		from, _ := g.scalar(g.typeOf(c.Args[0]))
		if from == kU64 || to.scalar == kU64 {
			g.help["mgo_u64"] = true // WGSL: mgo_i64
		}
		return kConvert{to: to, x: g.expr(c.Args[0]), from: from}
	}
	switch {
	case g.isBuiltin(c.Fun, "len"):
		g.errorf(c, "a kernel cannot use len as an int: write uint32(len(s)) or int32(len(s))")
		return nil
	case g.isBuiltin(c.Fun, "min"), g.isBuiltin(c.Fun, "max"):
		if _, msg := scalarType(g.typeOf(c)); msg != "" {
			g.errorf(c, "%s", msg)
			return nil
		}
		m := kMinMax{max: g.isBuiltin(c.Fun, "max")}
		for _, a := range c.Args {
			m.args = append(m.args, g.expr(a))
		}
		return m
	}
	if id, ok := c.Fun.(*ast.Ident); ok && g.lib {
		// A function of package kmath: one result, no recursion.
		if f, ok := g.info.Uses[id].(*types.Func); ok {
			res := f.Type().(*types.Signature).Results()
			if res.Len() != 1 {
				g.errorf(c, "a kernel calls kmath functions with one result only")
				return nil
			}
			t, msg := g.scalar(res.At(0).Type())
			if msg != "" {
				g.errorf(c, "%s", msg)
				return nil
			}
			g.calls[f.Name()] = true
			k := kCall{name: "mgo_k_" + f.Name(), t: t}
			for _, a := range c.Args {
				k.args = append(k.args, g.expr(a))
			}
			return k
		}
	}
	if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
		if f, ok := g.info.Uses[sel.Sel].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == GPUPath {
			if name := f.Name(); g.exact && exactMath[name] == len(c.Args) {
				// The integer code of package kmath on the bits: the CPU
				// device's result on every device.
				g.calls[name] = true
				k := kCall{name: "mgo_k_" + name, t: kU32}
				for _, a := range c.Args {
					k.args = append(k.args, kBitsF32{g.expr(a)})
				}
				return kFromBits{k}
			}
			if n, ok := gpuMath[f.Name()]; ok && n == len(c.Args) {
				m := kMath{name: strings.ToLower(f.Name())}
				if m.name == "sqrt" {
					g.help["mgo_fsqrt"] = true
				}
				for _, a := range c.Args {
					m.args = append(m.args, g.expr(a))
				}
				return m
			}
		}
		if f, ok := g.info.Uses[sel.Sel].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == GPUPath {
			if op, ok := gpuAtomic[f.Name()]; ok {
				return g.atomic(c, op)
			}
		}
		if g.isBarrier(c) {
			g.errorf(c, "call t.Barrier() as a statement of its own")
			return nil
		}
	}
	g.errorf(c, "a kernel cannot call this function: it calls min, max, len and the math functions of package gpu")
	return nil
}

// sliceLen is the length of slice parameter p. It comes from the uniform
// buffer: arrayLength counts the elements of the buffer, which is never
// empty and may be longer than the slice.
func (g *kernelGen) sliceLen(p *kparam) kExpr {
	p.lenUsed = true
	return kLen{p}
}

func (g *kernelGen) isBuiltin(fun ast.Expr, name string) bool {
	id, ok := ast.Unparen(fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := g.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}
