package codegen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"hash/fnv"
	"os"

	"golang.org/x/tools/go/ssa"
)

// go for in .mgo files lowers to a call of the support package's
// ParallelFor with a function literal that runs the iterations [lo, hi)
// in a counted loop (internal/mgo/gofor.go):
//
//	mgo.ParallelFor(n, func(lo, hi int) { ...; for i := a; i < b; i++ { body } })
//
// Under gc, ParallelFor splits [0, n) over goroutines. marmot instead calls
// the literal once with [0, n), gives its function the attribute
// "marmot-go-for", and marks the loop itself: the back edge of the counted
// loop carries llvm.loop.parallel_accesses (goForAccesses). The backend's
// loop parallelizer takes the iterations of that loop as independent,
// without its own proof, and runs it on rt_parallel_for, and with -gpu
// offers it to the GPU. The claim stays on the loop's own loop ID: a
// transform that unrolls or removes the loop drops it, and inner loops and
// loops before it never get it. When the loop does
// not qualify (calls, accesses it cannot outline), it runs serially, which
// a go for allows.
//
// Only literals whose body is plain loop code are taken: no calls but
// builtins and the support package's Bounds, no goroutines, channels,
// allocation, explicit panics or pointer stores. Other bodies keep the
// goroutines of ParallelFor, which marmot runs as gc does.

const goForSupport = "github.com/Gaurav-Gosain/marmot/mgo"

// goForBody returns the function literal of call when call is a
// ParallelFor call that marmot runs as one parallel loop, else nil.
func (p *Program) goForBody(call *ssa.Call) *ssa.Function {
	callee := call.Call.StaticCallee()
	if callee == nil || callee.Pkg == nil || callee.Pkg.Pkg.Path() != goForSupport || callee.Name() != "ParallelFor" ||
		len(call.Call.Args) != 2 {
		return nil
	}
	var fn *ssa.Function
	switch a := call.Call.Args[1].(type) {
	case *ssa.MakeClosure:
		fn, _ = a.Fn.(*ssa.Function)
		if refs := a.Referrers(); refs == nil || nonDebugRefs(*refs) != 1 {
			return nil
		}
	case *ssa.Function:
		fn = a
	}
	// Under the race detector the goroutines of ParallelFor stay, so that
	// it sees conflicts between iterations. They also stay in builds whose
	// backend runs no loop passes (tier0): one call of the literal would
	// run the loop on one thread there.
	if fn == nil || fn.Parent() == nil || p.opts.Race || p.opts.GoForGoroutines || !p.goForShape(fn) {
		return nil
	}
	if p.goForSite(fn) != call {
		return nil
	}
	return fn
}

// goForInvariant reports whether the go for body reads the captured
// variable fv only, and no store in the body can change it, so that one
// load at entry serves every iteration. Without it the loop reloads a
// captured slice in every iteration, and the backend cannot version the
// bounds checks of a loop whose bound is loaded in it (an access in the
// loop might write the slice header, as far as LLVM knows). The body's
// stores hold no pointers (goForPlain), and a variable of these types
// has no part without a pointer that Go can address, so no store in the
// body writes it.
func goForInvariant(fv *ssa.FreeVar) bool {
	pt, ok := fv.Type().(*types.Pointer)
	if !ok {
		return false
	}
	switch t := pt.Elem().Underlying().(type) {
	case *types.Slice, *types.Map, *types.Pointer, *types.Chan, *types.Signature, *types.Interface:
	case *types.Basic:
		if t.Info()&types.IsString == 0 {
			return false
		}
	default:
		return false
	}
	for _, r := range *fv.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// goForScalars (MARMOT_GPU_RESIDENT=1, shared with the backend): a
// captured number or bool that the body only reads is also loaded once,
// before the loop, so the loop gets it by value. Read through its cell, the
// variable is one of the loop's memory ranges, and on the GPU a residency
// region must flush before the store that sets it on every pass
// (backend/lib/Driver/Gpu.cpp).
var goForScalars = os.Getenv("MARMOT_GPU_RESIDENT") == "1"

// goForScalar reports whether free variable i of the go for body fn is a
// number or bool that one load before the loop may serve (goForScalars).
// Unlike a slice, a number can change through a plain store to an alias, so
// the variable's cell must have no other address: its only users in the
// enclosing function are stores to it, loads of it and the go for closure.
// Then no store can change it while the body runs (the body's own users of
// it are loads, as goForInvariant checks).
func (p *Program) goForScalar(fn *ssa.Function, i int) bool {
	if !goForScalars {
		return false
	}
	fv := fn.FreeVars[i]
	pt, ok := fv.Type().(*types.Pointer)
	if !ok {
		return false
	}
	b, ok := pt.Elem().Underlying().(*types.Basic)
	if !ok || b.Info()&(types.IsNumeric|types.IsBoolean) == 0 {
		return false
	}
	for _, r := range *fv.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		default:
			return false
		}
	}
	site := p.goForSite(fn)
	if site == nil {
		return false
	}
	mc, ok := site.Call.Args[1].(*ssa.MakeClosure)
	if !ok || i >= len(mc.Bindings) {
		return false
	}
	cell, ok := mc.Bindings[i].(*ssa.Alloc)
	if !ok {
		return false
	}
	for _, r := range *cell.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.Store:
			if x.Addr != cell || x.Val == cell {
				return false
			}
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		case *ssa.MakeClosure:
			if x != mc {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// goForSite returns the only use of the literal fn: a ParallelFor call
// with fn as its body, or nil when fn has another use.
func (p *Program) goForSite(fn *ssa.Function) *ssa.Call {
	if c, ok := p.goForSites.Load(fn); ok {
		return c.(*ssa.Call)
	}
	var site *ssa.Call
	uses := 0
	parent := fn.Parent()
	for _, b := range parent.Blocks {
		for _, in := range b.Instrs {
			if mc, ok := in.(*ssa.MakeClosure); ok && mc.Fn == fn {
				continue // the closure itself; its uses count below
			}
			if _, ok := in.(*ssa.DebugRef); ok {
				continue // debug mode (the loader's): not a use
			}
			var ops []*ssa.Value
			for _, o := range in.Operands(ops) {
				if o == nil || *o == nil {
					continue
				}
				switch v := (*o).(type) {
				case *ssa.Function:
					if v != fn {
						continue
					}
				case *ssa.MakeClosure:
					if v.Fn != fn {
						continue
					}
				default:
					continue
				}
				uses++
				if c, ok := in.(*ssa.Call); ok && len(c.Call.Args) == 2 && c.Call.Args[1] == *o {
					site = c
				}
			}
		}
	}
	if uses != 1 {
		site = nil
	}
	p.goForSites.Store(fn, site)
	return site
}

// goForShape reports whether fn has the form the lowering writes, func(lo,
// hi int) whose body ends with a counted for loop, and plain loop code
// only.
func (p *Program) goForShape(fn *ssa.Function) bool {
	sig := fn.Signature
	if sig.Params().Len() != 2 || sig.Results().Len() != 0 {
		return false
	}
	for v := range sig.Params().Variables() {
		if b, ok := v.Type().Underlying().(*types.Basic); !ok || b.Kind() != types.Int {
			return false
		}
	}
	lit, ok := fn.Syntax().(*ast.FuncLit)
	if !ok || len(lit.Body.List) == 0 {
		return false
	}
	loop, ok := lit.Body.List[len(lit.Body.List)-1].(*ast.ForStmt)
	if !ok || loop.Init == nil || loop.Cond == nil || loop.Post == nil {
		return false
	}
	if inc, ok := loop.Post.(*ast.IncDecStmt); !ok || inc.Tok != token.INC {
		return false
	}
	if c, ok := loop.Cond.(*ast.BinaryExpr); !ok || c.Op != token.LSS {
		return false
	}
	for _, s := range lit.Body.List[:len(lit.Body.List)-1] {
		if _, ok := s.(*ast.AssignStmt); !ok {
			return false
		}
	}
	if len(fn.AnonFuncs) > 0 {
		return false
	}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if !goForPlain(in) {
				return false
			}
		}
	}
	return true
}

// goForPlain reports whether in is plain loop code: the loop parallelizer
// can run it on helper threads, which run no Go runtime code.
func goForPlain(in ssa.Instruction) bool {
	switch x := in.(type) {
	case *ssa.BinOp, *ssa.Convert, *ssa.ChangeType, *ssa.Field, *ssa.FieldAddr,
		*ssa.Index, *ssa.IndexAddr, *ssa.Extract, *ssa.Phi, *ssa.If, *ssa.Jump,
		*ssa.Return, *ssa.DebugRef:
		return true
	case *ssa.UnOp:
		return x.Op != token.ARROW
	case *ssa.Alloc:
		return !x.Heap
	case *ssa.Store:
		return !hasPointers(x.Val.Type())
	case *ssa.Call:
		if x.Call.IsInvoke() {
			return false
		}
		switch c := x.Call.Value.(type) {
		case *ssa.Builtin:
			switch c.Name() {
			case "len", "cap", "min", "max", "real", "imag", "complex":
				return true
			}
		case *ssa.Function:
			o := c.Origin()
			if o == nil {
				o = c
			}
			return o.Pkg != nil && o.Pkg.Pkg.Path() == goForSupport && o.Name() == "Bounds"
		}
	}
	return false
}

// goForCall emits a ParallelFor call that goForBody accepted: a call of
// the literal over [0, n).
func (f *funcGen) goForCall(call *ssa.Call, fn *ssa.Function) {
	args := []string{f.constInt(0, "i64"), f.value(call.Call.Args[0])}
	if len(fn.FreeVars) > 0 {
		args = append(args, f.value(call.Call.Args[1]))
	}
	f.directCall(fn, args)
}

// goForAccesses is the loop annotation of the go for loop of fn's back
// edge: a parallel_accesses list with an access group of its own. No
// access is in the group, so LLVM's own users of the annotation
// (isAnnotatedParallel) see nothing; the parallelizer reads it as the
// claim. The group's distinct id comes from fn's name, so that two go for
// loops of a module do not share a group and the text is the same in
// every build.
func goForAccesses(fn *ssa.Function) string {
	h := fnv.New32a()
	h.Write([]byte(fn.String()))
	return fmt.Sprintf("parallelAccesses = #llvm.access_group<id = distinct[%d]<>>", h.Sum32()&0x7fffffff)
}

// goForLatch returns the block whose branch closes an iteration of the go
// for loop of the body fn: the back edge into the loop header, which is
// the first for.loop block (the literal's statements before the loop are
// assignments). It returns nil when it cannot tell.
func goForLatch(fn *ssa.Function) *ssa.BasicBlock {
	for _, h := range fn.Blocks {
		if h.Comment != "for.loop" {
			continue
		}
		var latch *ssa.BasicBlock
		for _, p := range h.Preds {
			if h.Dominates(p) {
				if latch != nil {
					return nil // two back edges
				}
				latch = p
			}
		}
		return latch
	}
	return nil
}

// isGoForBody reports whether fn is a literal that goForBody accepted at
// its call: it gets the "marmot-go-for" attribute and is not inlined, so
// that the backend finds its loop.
func (p *Program) isGoForBody(fn *ssa.Function) bool {
	if fn.Parent() == nil || !fn.Pos().IsValid() {
		return false
	}
	c := p.goForSite(fn)
	return c != nil && p.goForBody(c) == fn
}
