package ssacheck

// Frontend escape analysis (internal/codegen/escape.go): a heap Alloc, a MakeClosure, or a
// call whose result the frame can hold (a closure constructor, a slot constructor) goes to
// the stack when no pointer to it can outlive the function. The rule checked is the use
// table of verify/lean/Escape.lean, written for SSA, with the extensions the frontend's
// switches turn on (Env). This file shares no code with escape.go; it computes its own
// callee summaries.
//
//	derive    FieldAddr, IndexAddr, Field, Index, Extract (with pointer words, under Ext),
//	          Slice, ChangeType, SliceToArrayPointer, Convert to a pointer shape, Phi (not for
//	          an allocation in a loop), string +, ssa:wrapnilchk, the result of append and
//	          the unsafe builtins on t (Ext), a call's result when t leaves the callee only
//	          through its results (Ext)
//	harmless  a load through t, a store into t, comparisons and other operators, the
//	          builtins len, cap, copy, min, max, clear, print, println, calling t itself,
//	          an argument of a callee whose summary says it does not escape (Summaries),
//	          a defer outside a loop on the same terms if it uses this function's own stack
//	escape    everything else: stored as a value, returned, any other call argument, a go
//	          statement, an interface box, a channel operation
//
// Trusted (Env): which body links for a function, whether two functions are compiled
// together, the escape tags of functions compiled elsewhere, and //go:noescape on body-less
// functions, and internal/abi.NoEscape (NoEscapeFunc). They are the contracts of code this compile does not analyze, as go.noescape
// on declarations is for go-escape (Escape.lean's trusted clause).

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"sync"

	"golang.org/x/tools/go/ssa"
)

// Env is the frontend's configuration and the facts it trusts.
type Env struct {
	Summaries bool // MARMOT_ESCAPE_SUMMARY: callee summaries and closure constructors
	XPkg      bool // MARMOT_XPKG_ESCAPE: summaries of callees in other packages
	Ext       bool // MARMOT_ESCAPE_EXT: the extended rules
	Devirt1   bool // MARMOT_DEVIRT1: one-type interface receivers
	CtorSlot  bool // MARMOT_CTORSLOT: slot constructors
	// CtorSlotPtr: MARMOT_CTORSLOT_PTR: slots of types with pointers, each with a zeroing
	// plan (slotdead.go). SlotPlan gives the instructions before which codegen zeroes the
	// slot of call c; ok is false when c has no plan.
	CtorSlotPtr bool
	SlotPlan    func(c *ssa.Call) (plan []ssa.Instruction, ok bool)
	StackBox    bool // MARMOT_STACKBOX: interface boxes in the frame
	// Fixpoint: MARMOT_ESC_FIXPOINT: plain summaries take the least fixpoint over recursion,
	// as deep summaries always do (see summary).
	Fixpoint bool
	// LocalStore: MARMOT_ESC_LOCALSTORE: a value stored into a frame variable that is only
	// addressed, stored into and loaded is followed through the loads (frameVarLoads).
	LocalStore bool
	// NoescArgs: MARMOT_ESC_NOESCAPEARGS: frameVarLoads also takes a frame variable whose
	// address goes to body-less //go:noescape functions (NoEscapePragma), which by gc's rule
	// leak neither the address nor what it points to. Without LocalStore only such
	// variables count.
	NoescArgs bool
	// Capture: MARMOT_ESC_CAPTURE: a value stored into a variable that closures capture is
	// followed through the loads of that variable, the loads through the free variables that
	// capture it, and the closures that capture it (capturedVarUses).
	Capture bool
	// ByValue: the free variables of closure fn the compiler captures by value
	// (MARMOT_BYVALUE); nil when none are. These are decisions: ByValueCaptures checks them.
	ByValue func(fn *ssa.Function) map[int]bool

	Sizes          types.Sizes
	BodyLinks      func(fn *ssa.Function) bool       // the SSA body of fn is the code that links
	SameUnit       func(from, fn *ssa.Function) bool // from may look into fn's body
	ImportTag      func(fn *ssa.Function) (uint64, bool)
	NoEscapePragma func(fn *ssa.Function) bool // body-less fn with //go:noescape
	// NoEscapeFunc: fn is internal/abi.NoEscape under MARMOT_NOESCAPEFN. As for gc, its
	// arguments do not escape and its result is not followed: its callers promise that the
	// pointer it hides does not outlive them (its body, a uintptr round trip, would make
	// every argument escape).
	NoEscapeFunc func(fn *ssa.Function) bool
	// ROConv: MARMOT_ROCONV: a []byte(s) argument of a callee that only reads it aliases the
	// string (ReadOnlyBytes).
	ROConv bool
	// ImportWritten: the written-parameter bits of fn, compiled in another unit (bit i set:
	// parameter i may be written through); ok is false when fn has none.
	ImportWritten func(fn *ssa.Function) (uint64, bool)

	// Summaries that did not depend on a recursive assumption depend on the code alone, so
	// every function of the compile shares them (they were recomputed per function).
	mu    sync.Mutex
	done  map[sumKey]bool
	wdone map[wrKey]bool // paramWritten results (roconv.go)
}

func (e *Env) lookupWritten(k wrKey) (bool, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.wdone[k]
	return r, ok
}

func (e *Env) storeWritten(k wrKey, r bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.wdone == nil {
		e.wdone = map[wrKey]bool{}
	}
	e.wdone[k] = r
}

func (e *Env) lookup(k sumKey) (bool, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.done[k]
	return r, ok
}

func (e *Env) store(k sumKey, r bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done == nil {
		e.done = map[sumKey]bool{}
	}
	e.done[k] = r
}

// Escape checks the stack decisions of fn. It returns the number of decisions checked (-1
// when the configuration has rules the checker does not implement) and a reason for each
// rejected one.
func Escape(fn *ssa.Function, stack map[ssa.Value]bool, env *Env) (int, []string) {
	c := &esc{env: env, running: map[sumKey]bool{}}
	var bad []string
	n := 0
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			v, ok := instr.(ssa.Value)
			if !ok || !stack[v] {
				continue
			}
			n++
			loop := onCycle(b)
			switch x := v.(type) {
			case *ssa.Alloc:
				if !x.Heap {
					continue // a frame variable already
				}
			case *ssa.MakeClosure:
			case *ssa.MakeInterface:
				// MARMOT_STACKBOX: the box of a non-pointer value in the frame. The
				// interface value carries the box pointer, followed like any other.
				if !env.StackBox {
					bad = append(bad, fmt.Sprintf("%s: interface box %s on the stack, but MARMOT_STACKBOX is off", fn, x.Name()))
					continue
				}
				if isDirectIface(x.X.Type()) {
					continue // the value is the interface word: no box is made
				}
			case *ssa.Call:
				if why := c.ctorRoot(fn, x); why != "" {
					bad = append(bad, fmt.Sprintf("%s: call %s on the stack: %s", fn, x.Name(), why))
					continue
				}
				if why := c.slotPointers(fn, x); why != "" {
					bad = append(bad, fmt.Sprintf("%s: call %s on the stack: %s", fn, x.Name(), why))
					continue
				}
			default:
				bad = append(bad, fmt.Sprintf("%s: %T %s on the stack: not a kind of allocation the rules move", fn, v, v.Name()))
				continue
			}
			if why := c.leaks(v, loop, noResult); why != "" {
				bad = append(bad, fmt.Sprintf("%s: %s (%s) on the stack, but %s", fn, v.Name(), v, why))
			}
		}
	}
	if len(stack) > n {
		bad = append(bad, fmt.Sprintf("%s: %d stack decisions name values that are not instructions of the function", fn, len(stack)-n))
	}
	return n, bad
}

// onCycle reports whether b can reach itself.
func onCycle(b *ssa.BasicBlock) bool { return reaches(b.Succs, b, nil) }

// reaches reports whether some block in from reaches to without passing avoid.
func reaches(from []*ssa.BasicBlock, to, avoid *ssa.BasicBlock) bool {
	seen := map[*ssa.BasicBlock]bool{}
	work := slices.Clone(from)
	for len(work) > 0 {
		x := work[len(work)-1]
		work = work[:len(work)-1]
		if x == to {
			return true
		}
		if x == avoid || seen[x] {
			continue
		}
		seen[x] = true
		work = append(work, x.Succs...)
	}
	return false
}

func pointerShaped(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return true
	case *types.Basic:
		return u.Kind() == types.UnsafePointer
	}
	return false
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func isInteger(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

// noPtr reports whether values of t hold no pointer word.
func noPtr(t types.Type) bool { return firstPtr(t, map[types.Type]bool{}) == "" }

// results says which results of a function a value may leave through without escaping: a
// result index, or one of
type results int

const (
	noResult  results = -1 // returning it is an escape
	allResult results = -2 // every result is fine
)

// butResult: every result is fine except result j.
func butResult(j int) results { return results(j) }

// refuses: returning t in r is an escape.
func (rs results) refuses(r *ssa.Return, t ssa.Value) bool {
	switch rs {
	case noResult:
		return true
	case allResult:
		return false
	}
	return r.Results[rs] == t
}

type sumKey struct {
	fn   *ssa.Function
	v    int // parameter i, or -1-i for free variable i
	ret  results
	deep bool // pointers loaded through the value count as the value (region.go)
}

type esc struct {
	env     *Env
	running map[sumKey]bool
	cycle   bool // the current summary used a recursive assumption
	deep    bool // the rule of deep summaries: what is loaded through t is t
}

// summary reports whether v, a parameter or free variable of k.fn, may escape k.fn; with
// k.ret, leaving through the results it allows does not count. A plain summary that is being computed
// is assumed to escape, unless Env.Fixpoint is set.
func (c *esc) summary(k sumKey, v ssa.Value) bool {
	if r, ok := c.env.lookup(k); ok {
		return r
	}
	if c.running[k] {
		// A recursive use of a summary being computed. Plain summaries assume escape, unless
		// Env.Fixpoint. Deep summaries, and plain ones under Env.Fixpoint, take the least
		// fixpoint, as go-escape's go.noescape (Escape.lean): the recursive call adds no
		// escape the other uses do not, so assume none. If the result then escapes, it
		// escapes in the least fixpoint too; if it does not, the assumption is a fixpoint.
		// Results that used the assumption are not stored. Under Env.Fixpoint the checker
		// takes the same optimistic rule as codegen's MARMOT_ESC_FIXPOINT, so on recursion it
		// checks the code against that rule, not against an independent one.
		c.cycle = true
		return !k.deep && !c.env.Fixpoint
	}
	c.running[k] = true
	outer, outerDeep := c.cycle, c.deep
	c.cycle, c.deep = false, k.deep
	r := c.leaks(v, false, k.ret) != ""
	c.deep = outerDeep
	delete(c.running, k)
	if !c.cycle {
		c.env.store(k, r)
	}
	c.cycle = c.cycle || outer
	return r
}

func (c *esc) paramEscapes(fn *ssa.Function, i int) bool {
	if len(fn.Blocks) == 0 {
		return !c.env.Ext || c.env.NoEscapePragma == nil || !c.env.NoEscapePragma(fn)
	}
	if i >= len(fn.Params) {
		return true
	}
	return c.summary(sumKey{fn, i, noResult, c.deep}, fn.Params[i])
}

// paramOnlyToResult: parameter i leaves fn only through its results.
func (c *esc) paramOnlyToResult(fn *ssa.Function, i int) bool {
	if len(fn.Blocks) == 0 || i >= len(fn.Params) {
		return false
	}
	return !c.summary(sumKey{fn, i, allResult, c.deep}, fn.Params[i])
}

// fromCall: t is parameter i of callee for each i in params, which leave callee only through
// its results; res is the call's value. With several results only the ones that some of these
// parameters can be count.
func (c *esc) fromCall(callee *ssa.Function, params []int, res ssa.Value, seen map[ssa.Value]bool, inCycle bool, ret results) string {
	tup, ok := res.Type().(*types.Tuple)
	if !ok {
		return c.leaksFrom(res, seen, inCycle, ret)
	}
	carries := make([]bool, tup.Len())
	for j := range carries {
		for _, i := range params {
			if !noPtr(tup.At(j).Type()) && c.summary(sumKey{callee, i, butResult(j), c.deep}, callee.Params[i]) {
				carries[j] = true
			}
		}
	}
	for _, r := range *res.Referrers() {
		if _, dbg := r.(*ssa.DebugRef); dbg {
			continue
		}
		x, ok := r.(*ssa.Extract)
		if !ok {
			return fmt.Sprintf("all results of %s reach %q", callee, r)
		}
		if carries[x.Index] {
			if why := c.leaksFrom(x, seen, inCycle, ret); why != "" {
				return why
			}
		}
	}
	return ""
}

func (c *esc) freeVarEscapes(fn *ssa.Function, i int) bool {
	if !c.env.Summaries || i >= len(fn.FreeVars) {
		return true
	}
	return c.summary(sumKey{fn, -1 - i, noResult, c.deep}, fn.FreeVars[i])
}

func pkgOf(fn *ssa.Function) *ssa.Package {
	if fn.Pkg == nil && fn.Origin() != nil {
		return fn.Origin().Pkg
	}
	return fn.Pkg
}

// allowed: an analysis of code in from may use callee's summaries.
func (c *esc) allowed(from, callee *ssa.Function) bool {
	if !c.env.Summaries {
		return false
	}
	if c.env.XPkg {
		return true
	}
	a, b := pkgOf(from), pkgOf(callee)
	return a != nil && a == b
}

func (c *esc) sameUnit(from, fn *ssa.Function) bool {
	return c.env.SameUnit == nil || c.env.SameUnit(from, fn)
}

func (c *esc) bodyLinks(fn *ssa.Function) bool {
	return c.env.BodyLinks != nil && c.env.BodyLinks(fn)
}

// leaks follows the uses of root; "" when nothing outlives the function (leaving
// through a result that ret allows does not count).
func (c *esc) leaks(root ssa.Value, inCycle bool, ret results) string {
	seen := map[ssa.Value]bool{}
	return c.leaksFrom(root, seen, inCycle, ret)
}

func (c *esc) leaksFrom(t ssa.Value, seen map[ssa.Value]bool, inCycle bool, ret results) string {
	if seen[t] {
		return ""
	}
	seen[t] = true
	refs := t.Referrers()
	if refs == nil {
		return fmt.Sprintf("%s has no referrer list", t.Name())
	}
	for _, r := range *refs {
		if why := c.use(r, t, seen, inCycle, ret); why != "" {
			return fmt.Sprintf("%s reaches %q: %s", t.Name(), r, why)
		}
	}
	return ""
}

// use applies the table to one use of the tainted value t by instruction r.
func (c *esc) use(r ssa.Instruction, t ssa.Value, seen map[ssa.Value]bool, inCycle bool, ret results) string {
	env := c.env
	derive := func(v ssa.Value) string {
		if why := c.leaksFrom(v, seen, inCycle, ret); why != "" {
			return "then " + why
		}
		return ""
	}
	switch x := r.(type) {
	case *ssa.DebugRef:
		return ""
	case *ssa.UnOp:
		if x.Op == token.ARROW {
			return "channel receive"
		}
		if c.deep && x.Op == token.MUL && !noPtr(x.Type()) {
			return derive(x) // a pointer loaded out of t's graph
		}
		return "" // a load through t, or an operator
	case *ssa.Store:
		if x.Val == t {
			if env.LocalStore || env.NoescArgs {
				var noesc func(*ssa.Function) bool
				if env.NoescArgs {
					noesc = env.NoEscapePragma
				}
				var hidden func(*ssa.Function) bool
				if env.LocalStore {
					hidden = env.NoEscapeFunc
				}
				if loads, viaCall, ok := frameVarLoads(x.Addr, noesc, hidden, env.Sizes); ok && (env.LocalStore || viaCall) {
					for _, l := range loads {
						if env.Ext && noPtr(l.Type()) {
							continue
						}
						if why := c.leaksFrom(l, seen, inCycle, ret); why != "" {
							return "stored into a frame variable, then " + why
						}
					}
					return ""
				}
			}
			if env.Capture {
				if u, ok := capturedVarUses(x.Addr, c.sameUnit); ok {
					for _, l := range u.loads {
						if env.Ext && noPtr(l.Type()) {
							continue
						}
						if why := c.leaksFrom(l, seen, inCycle, ret); why != "" {
							return "stored into a captured variable, then " + why
						}
					}
					// A closure body's return is not this function's return.
					for _, l := range u.inner {
						if env.Ext && noPtr(l.Type()) {
							continue
						}
						if why := c.leaksFrom(l, seen, inCycle, noResult); why != "" {
							return "stored into a captured variable, loaded in a closure, then " + why
						}
					}
					for _, mc := range u.closures {
						if why := c.leaksFrom(mc, seen, inCycle, noResult); why != "" {
							return fmt.Sprintf("stored into a variable that %s captures, and %s", mc.Fn, why)
						}
					}
					return ""
				}
			}
			return "stored as a value"
		}
		return ""
	case *ssa.Field, *ssa.Index, *ssa.Extract:
		if env.Ext && noPtr(x.(ssa.Value).Type()) {
			return ""
		}
		return derive(x.(ssa.Value))
	case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.Slice, *ssa.ChangeType, *ssa.SliceToArrayPointer:
		return derive(x.(ssa.Value))
	case *ssa.Convert:
		if env.Ext && (isString(t.Type()) || isString(x.Type())) {
			return "" // string and byte or rune slice conversions copy
		}
		if env.Ext && noPtr(t.Type()) {
			return ""
		}
		if !pointerShaped(x.Type()) {
			if env.Ext && isInteger(x.Type()) && numberOnly(x, 0) {
				return ""
			}
			return "converted to a non-pointer"
		}
		return derive(x)
	case *ssa.Range:
		if env.Ext && isString(t.Type()) {
			return ""
		}
		return "ranged over"
	case *ssa.Lookup:
		if !env.Ext {
			return "a map or string lookup"
		}
		if x.X == t && (isString(t.Type()) || c.deep) && !noPtr(x.Type()) {
			return derive(x)
		}
		return ""
	case *ssa.Phi:
		if inCycle {
			return "a phi, for an allocation in a loop"
		}
		return derive(x)
	case *ssa.BinOp:
		if x.Op == token.ADD && isString(x.Type()) {
			return derive(x) // the runtime may return an operand of a concatenation itself
		}
		return ""
	case *ssa.Return:
		if !ret.refuses(x, t) {
			return ""
		}
		return "returned"
	case *ssa.MakeInterface:
		if env.CtorSlot && ret != noResult && isDirectIface(x.X.Type()) {
			return derive(x)
		}
		return "put in an interface"
	case *ssa.ChangeInterface:
		if env.StackBox || env.CtorSlot && ret != noResult {
			return derive(x)
		}
		return "an interface conversion"
	case *ssa.TypeAssert:
		// To a concrete type stored indirectly, the value is copied out of the box: the
		// box address does not leave. To an interface or a pointer-shaped type, the result
		// may be t's data word itself.
		if !types.IsInterface(x.AssertedType) && !isDirectIface(x.AssertedType) {
			return ""
		}
		return derive(x)
	case *ssa.Call:
		return c.call(&x.Call, t, x, seen, inCycle, ret)
	case *ssa.Defer:
		if x.DeferStack != nil && !ownDeferStack(x.Parent(), x.DeferStack) {
			return "deferred to another function's stack"
		}
		if onCycle(x.Block()) {
			return "deferred in a loop"
		}
		return c.call(&x.Call, t, nil, map[ssa.Value]bool{}, false, noResult)
	case *ssa.MakeClosure:
		fn, ok := x.Fn.(*ssa.Function)
		if !ok || !c.sameUnit(x.Parent(), fn) {
			return "captured by a closure of unknown code"
		}
		var byv map[int]bool
		if c.env.ByValue != nil {
			byv = c.env.ByValue(fn)
		}
		byRef := false
		for i, b := range x.Bindings {
			if b == t && byv[i] {
				// A copy of the contents (byvalue.go): a load of t.
				if c.deep && !noPtr(x.Bindings[i].Type().(*types.Pointer).Elem()) {
					return fmt.Sprintf("its contents copied into %s", fn) // pointers out of t's graph
				}
				continue
			}
			if b == t {
				byRef = true
				if c.freeVarEscapes(fn, i) {
					return fmt.Sprintf("captured by %s, whose free variable %d escapes", fn, i)
				}
			}
		}
		if byRef {
			return derive(x)
		}
		return ""
	}
	return "an instruction the rule does not allow"
}

// isDirectIface: values of t are stored in an interface's data word directly.
func isDirectIface(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Pointer, *types.Chan, *types.Map, *types.Signature:
		return true
	case *types.Basic:
		return u.Kind() == types.UnsafePointer
	case *types.Struct:
		return u.NumFields() == 1 && isDirectIface(u.Field(0).Type())
	case *types.Array:
		return u.Len() == 1 && isDirectIface(u.Elem())
	}
	return false
}

// numberOnly: integer v (an address as a number) is only compared or combined into other
// such numbers, never converted back, stored, passed or returned.
func numberOnly(v ssa.Value, depth int) bool {
	if depth > 8 {
		return false
	}
	for _, r := range *v.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.BinOp:
			switch x.Op {
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			default:
				if !numberOnly(x, depth+1) {
					return false
				}
			}
		case *ssa.Convert:
			if !isInteger(x.Type()) || !numberOnly(x, depth+1) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// call: t is used by call c; res is the call's value (nil for defer).
func (c *esc) call(cc *ssa.CallCommon, t ssa.Value, res ssa.Value, seen map[ssa.Value]bool, inCycle bool, ret results) string {
	env := c.env
	from := t.Parent()
	if res != nil {
		from = res.Parent()
	}
	viaResult := func(callee *ssa.Function, first int, args []ssa.Value) string {
		var toResult []int
		for i, a := range args {
			if a != t || !c.paramEscapes(callee, first+i) {
				continue
			}
			if res == nil || !env.Ext || !c.paramOnlyToResult(callee, first+i) {
				return fmt.Sprintf("argument %d of %s, which may escape", first+i, callee)
			}
			toResult = append(toResult, first+i)
		}
		if len(toResult) > 0 {
			if why := c.fromCall(callee, toResult, res, seen, inCycle, ret); why != "" {
				return "through the result of " + callee.String() + ": " + why
			}
		}
		return ""
	}
	if cc.IsInvoke() {
		m := c.invokeCallee(from, cc)
		if m == nil || !c.allowed(from, m) || (!env.Ext && m.Signature.Variadic()) {
			return "an interface call of unknown code"
		}
		if cc.Value == t {
			if !env.CtorSlot {
				return "the receiver of an interface call"
			}
			// A value receiver of an indirect type gets a copy of the boxed value: the
			// method sees the copy, never the box (deep: the copy's pointers leave t's graph).
			rt := m.Signature.Recv().Type()
			if _, isPtr := rt.Underlying().(*types.Pointer); !isPtr && !isDirectIface(rt) {
				if c.deep && !noPtr(rt) {
					return "the boxed value copied out as the receiver of " + m.String()
				}
			} else if why := viaResult(m, 0, []ssa.Value{t}); why != "" {
				return why
			}
		}
		return viaResult(m, 1, cc.Args)
	}
	if !slices.Contains(cc.Args, t) {
		return "" // calling t itself, or t is not an operand of the call
	}
	switch fn := cc.Value.(type) {
	case *ssa.Builtin:
		switch fn.Name() {
		case "copy":
			if c.deep && cc.Args[1] == t && !noPtr(t.Type()) {
				return "its elements copied out by copy" // pointers out of t's graph
			}
			return ""
		case "len", "cap", "print", "println", "clear":
			return ""
		case "min", "max":
			// The result is one of the arguments: a string result shares t's bytes.
			if res != nil && !noPtr(res.Type()) {
				return c.leaksFrom(res, seen, inCycle, ret)
			}
			return ""
		case "ssa:wrapnilchk":
			if res != nil {
				return c.leaksFrom(res, seen, inCycle, ret)
			}
		case "append":
			if !env.Ext {
				return "an argument of append"
			}
			if cc.Args[0] != t {
				if _, isSlice := t.Type().Underlying().(*types.Slice); isSlice || isString(t.Type()) {
					if c.deep && !noPtr(t.Type()) {
						return "its elements appended elsewhere" // pointers out of t's graph
					}
					return "" // the elements are copied
				}
				return "appended as an element"
			}
			if res == nil {
				return "an argument of a deferred append"
			}
			return c.leaksFrom(res, seen, inCycle, ret)
		case "SliceData", "StringData", "String", "Slice", "Add":
			if res == nil || !env.Ext {
				return "an argument of unsafe." + fn.Name()
			}
			return c.leaksFrom(res, seen, inCycle, ret)
		}
		return "an argument of builtin " + fn.Name()
	case *ssa.Function:
		if env.NoEscapeFunc != nil && env.NoEscapeFunc(fn) {
			return "" // trusted: the callers' promise (Env.NoEscapeFunc)
		}
		if !c.sameUnit(from, fn) {
			if c.deep {
				return "an argument of " + fn.String() + ", compiled elsewhere (its tag is not deep)"
			}
			tag, ok := uint64(0), false
			if env.ImportTag != nil {
				tag, ok = env.ImportTag(fn)
			}
			if !ok || !c.allowed(from, fn) || (!env.Ext && fn.Signature.Variadic()) {
				return "an argument of " + fn.String() + ", compiled elsewhere without a tag"
			}
			toResult := false
			for i, a := range cc.Args {
				if a != t || tag&(1<<i) == 0 {
					continue
				}
				if res == nil || !env.Ext || tag&(1<<(32+i)) == 0 {
					return fmt.Sprintf("argument %d of %s, which its tag says may escape", i, fn)
				}
				toResult = true
			}
			if toResult {
				return c.leaksFrom(res, seen, inCycle, ret)
			}
			return ""
		}
		if (!env.Ext && fn.Signature.Variadic()) || !c.allowed(from, fn) {
			return "an argument of " + fn.String()
		}
		return viaResult(fn, 0, cc.Args)
	case *ssa.MakeClosure:
		// The closure is made in this function: its body is the callee.
		body, ok := fn.Fn.(*ssa.Function)
		if !ok || !c.sameUnit(from, body) || !c.allowed(from, body) || (!env.Ext && body.Signature.Variadic()) {
			return "an argument of a closure of unknown code"
		}
		return viaResult(body, 0, cc.Args)
	}
	if g := c.returnedClosure(cc.Value, t, 4); g != nil {
		return viaResult(g, 0, cc.Args)
	}
	return "an argument of a call of unknown code"
}

// returnedClosure: fv is the result of a static call whose callee returns only closures of
// one function g, made there or returned by such a call in turn (hops), and summaries may look
// into both.
func (c *esc) returnedClosure(fv, t ssa.Value, hops int) *ssa.Function {
	call, ok := fv.(*ssa.Call)
	if !c.env.Summaries || !ok || hops == 0 {
		return nil
	}
	f := call.Call.StaticCallee()
	if f == nil || call.Call.IsInvoke() || !c.sameUnit(call.Parent(), f) || len(f.Blocks) == 0 || !c.allowed(t.Parent(), f) {
		return nil
	}
	var g *ssa.Function
	for _, b := range f.Blocks {
		r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		if !ok {
			continue
		}
		if len(r.Results) != 1 {
			return nil
		}
		v := r.Results[0]
		for {
			ct, ok := v.(*ssa.ChangeType)
			if !ok {
				break
			}
			v = ct.X
		}
		var fn *ssa.Function
		if mc, ok := v.(*ssa.MakeClosure); ok {
			fn, _ = mc.Fn.(*ssa.Function)
		} else {
			fn = c.returnedClosure(v, t, hops-1)
		}
		if fn == nil || (g != nil && fn != g) {
			return nil
		}
		g = fn
	}
	if g == nil || len(g.Blocks) == 0 || !c.sameUnit(call.Parent(), g) {
		return nil
	}
	return g
}

// frameVarLoads: addr is the address of a frame variable (a non-heap Alloc) or of a field or
// array element in it, and the variable's memory has no use other than field and array
// element addresses, stores into it and loads from it. It returns every load from the
// variable's memory, of any part: a value stored into one part is assumed to reach all of
// them.
//
// With noesc, an argument of a static call to a body-less function noesc accepts is a use too;
// viaCall reports one.
//
// With hidden, an address turned into an unsafe.Pointer that only goes to functions hidden
// accepts (internal/abi.NoEscape) is a use too, reported by viaCall: the callers promise that
// neither the address nor what it points to outlives them.
func frameVarLoads(addr ssa.Value, noesc, hidden func(*ssa.Function) bool, sizes types.Sizes) (loads []ssa.Value, viaCall, ok bool) {
	var root *ssa.Alloc
	for root == nil {
		switch a := addr.(type) {
		case *ssa.Alloc:
			// An address-taken variable (&f passed to the noescape call) only with noesc,
			// outside loops and at most 64 KiB: codegen keeps such a variable in the frame,
			// and its own check of the variable is the stack decision of the Alloc.
			if a.Heap && (noesc == nil && hidden == nil || onCycle(a.Block()) || sizes == nil || sizes.Sizeof(a.Type().(*types.Pointer).Elem()) > 64<<10) {
				return nil, false, false
			}
			root = a
		case *ssa.FieldAddr:
			addr = a.X
		case *ssa.IndexAddr:
			if _, isPtr := a.X.Type().Underlying().(*types.Pointer); !isPtr {
				return nil, false, false // an element of a slice's array
			}
			addr = a.X
		default:
			return nil, false, false
		}
	}
	work := []ssa.Value{root}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		refs := v.Referrers()
		if refs == nil {
			return nil, false, false
		}
		for _, r := range *refs {
			switch x := r.(type) {
			case *ssa.DebugRef:
			case *ssa.FieldAddr:
				work = append(work, x)
			case *ssa.IndexAddr:
				work = append(work, x)
			case *ssa.Store:
				if x.Addr != v {
					return nil, false, false // the address is the stored value
				}
			case *ssa.UnOp:
				if x.Op != token.MUL {
					return nil, false, false
				}
				loads = append(loads, x)
			case *ssa.Convert:
				if hidden == nil || x.Referrers() == nil {
					return nil, false, false
				}
				for _, u := range *x.Referrers() {
					if _, dbg := u.(*ssa.DebugRef); dbg {
						continue
					}
					c, isCall := u.(*ssa.Call)
					if !isCall || c.Call.StaticCallee() == nil || !hidden(c.Call.StaticCallee()) {
						return nil, false, false
					}
				}
				viaCall = true
			case *ssa.Call:
				g := x.Call.StaticCallee()
				if noesc == nil || g == nil || len(g.Blocks) != 0 || x.Call.Value == v || !noesc(g) {
					return nil, false, false
				}
				viaCall = true
			default:
				return nil, false, false
			}
		}
	}
	if root.Heap && !viaCall {
		return nil, false, false
	}
	return loads, viaCall, true
}

// capturedVarUses: addr is the address of a variable (an Alloc, captured or not) or of a field
// or array element in it, at least one closure captures the variable, and the variable and
// every free variable that captures it have no use other than field and array element
// addresses, stores into them, loads from them, debug references and captures by closures
// whose bodies the analysis may look into (sameUnit). It returns the loads in the variable's
// own function, the loads through the capturing free variables in closure bodies (nested
// captures included) and the capturing closures. A value stored into one part is assumed to
// reach every load of any part.
func capturedVarUses(addr ssa.Value, sameUnit func(from, fn *ssa.Function) bool) (capUses, bool) {
	var root *ssa.Alloc
	for root == nil {
		switch a := addr.(type) {
		case *ssa.Alloc:
			root = a
		case *ssa.FieldAddr:
			addr = a.X
		case *ssa.IndexAddr:
			if _, isPtr := a.X.Type().Underlying().(*types.Pointer); !isPtr {
				return capUses{}, false // an element of a slice's array
			}
			addr = a.X
		default:
			return capUses{}, false
		}
	}
	type item struct {
		v     ssa.Value
		inner bool
	}
	var u capUses
	work := []item{{root, false}}
	seen := map[ssa.Value]bool{root: true}
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		refs := it.v.Referrers()
		if refs == nil {
			return capUses{}, false
		}
		for _, r := range *refs {
			switch x := r.(type) {
			case *ssa.DebugRef:
			case *ssa.FieldAddr:
				work = append(work, item{x, it.inner})
			case *ssa.IndexAddr:
				if x.X != it.v {
					return capUses{}, false
				}
				work = append(work, item{x, it.inner})
			case *ssa.Store:
				if x.Addr != it.v {
					return capUses{}, false // the address is the stored value
				}
			case *ssa.UnOp:
				if x.Op != token.MUL {
					return capUses{}, false
				}
				if it.inner {
					u.inner = append(u.inner, x)
				} else {
					u.loads = append(u.loads, x)
				}
			case *ssa.MakeClosure:
				fn, ok := x.Fn.(*ssa.Function)
				if !ok || !sameUnit(x.Parent(), fn) {
					return capUses{}, false
				}
				u.closures = append(u.closures, x)
				for i, b := range x.Bindings {
					if fv := fn.FreeVars[i]; b == it.v && !seen[fv] {
						seen[fv] = true
						work = append(work, item{fv, true})
					}
				}
			default:
				return capUses{}, false
			}
		}
	}
	return u, len(u.closures) > 0
}

// capUses are the uses capturedVarUses found.
type capUses struct {
	loads    []ssa.Value
	inner    []ssa.Value
	closures []*ssa.MakeClosure
}
