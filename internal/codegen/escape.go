package codegen

import (
	"go/token"
	"go/types"
	"os"
	"slices"

	"golang.org/x/tools/go/ssa"
)

// Escape analysis on SSA. x/tools SSA marks every
// variable whose address is taken as heap allocated (Alloc.Heap). A heap
// Alloc or a MakeClosure whose pointer provably stays inside the function
// is allocated on the stack instead. Pointers may flow into loads and
// stores through them, field and element addresses, unsafe.Pointer
// conversions, slicing, comparisons, deferred calls of the function, and
// parameters of static callees whose summary says the parameter does not
// escape (whole program, memoized, cycles count as escaping). Allocations
// in loops stay on the heap unless no pointer to them flows into a phi.

type escKey struct {
	fn *ssa.Function
	v  int // parameter index (receiver first), or -1-i for free variable i
	// except is j+1 for "escapes other than through the results other than
	// result j" (paramFlowsTo), else 0.
	except int
}

// retMode says which results of the function a value may leave through
// without counting as escaping.
type retMode int

const (
	retNone  retMode = iota // returning the value is escaping
	retAny                  // any result
	retOther                // retOther+j: any result but result j
)

// leaves reports whether r returns v in a way that counts as escaping.
func (m retMode) leaves(r *ssa.Return, v ssa.Value) bool {
	return m == retNone || m >= retOther && r.Results[m-retOther] == v
}

// escapeState holds memoized summaries. Guarded by Program.escMu. Only
// results that did not depend on an assumed answer for a recursive
// summary are kept here: those depend on the code alone, not on the order
// in which modules (generated in parallel) ask, so a module's text is the
// same in every build (editfuzz found an instance in x/uax29 compiled with
// a stack slot in one build and a heap object in another).
type escapeState struct {
	done map[escKey]bool // true: escapes
}

// escQuery is the state of one top-level question: the summaries being
// computed on its path (a recursive one is assumed to escape), whether the
// current result used such an assumption, and the results of this query
// that did (valid within it: its order of evaluation is fixed).
type escQuery struct {
	running map[escKey]bool
	cycle   bool
	local   map[escKey]bool
	// With MARMOT_ESC_FIXPOINT: the keys of local in the order they were
	// added, the running keys whose optimistic assumption (does not
	// escape) some result used, and the keys being recomputed with the
	// pessimistic one.
	order       []escKey
	assumed     map[escKey]bool
	pessimistic map[escKey]bool
}

func newEscQuery() *escQuery {
	return &escQuery{running: map[escKey]bool{}, local: map[escKey]bool{}, assumed: map[escKey]bool{}, pessimistic: map[escKey]bool{}}
}

// paramEscapes reports whether parameter i of fn may escape fn.
func (p *Program) paramEscapes(fn *ssa.Function, i int) bool {
	return p.paramEscapesQ(newEscQuery(), fn, i)
}

func (p *Program) paramEscapesQ(q *escQuery, fn *ssa.Function, i int) bool {
	if len(fn.Blocks) == 0 {
		// Body-less (assembly or the C core): unknown unless //go:noescape.
		return !optEscapeExt || p.pragmas[fn]&pragmaNoescape == 0
	}
	if i >= len(fn.Params) {
		return true
	}
	return p.summary(q, escKey{fn: fn, v: i}, fn.Params[i], retNone)
}

// paramToResult reports whether parameter i of fn leaves fn only through
// its results (gc's "leaking param content to result").
func (p *Program) paramToResult(fn *ssa.Function, i int) bool {
	return p.paramToResultQ(newEscQuery(), fn, i)
}

func (p *Program) paramToResultQ(q *escQuery, fn *ssa.Function, i int) bool {
	if len(fn.Blocks) == 0 || i >= len(fn.Params) {
		return false
	}
	// "Escapes other than through the results"; recursion assumes it does.
	return !p.summary(q, escKey{fn: fn, v: -1000 - i}, fn.Params[i], retAny)
}

// paramFlowsTo reports whether parameter i of fn, which leaves fn only
// through its results (paramToResultQ), may leave through result j.
func (p *Program) paramFlowsTo(q *escQuery, fn *ssa.Function, i, j int) bool {
	return p.summary(q, escKey{fn: fn, v: -1000 - i, except: j + 1}, fn.Params[i], retOther+retMode(j))
}

// resultEscapes reports whether the parameters of fn listed in params, which
// leave fn only through its results, escape through res, the value of a call
// of fn. Of several results only those that a parameter reaches count: in
//
//	func next(buf []T) (T, []T)
//
// buf may be the second result and never the first.
func (p *Program) resultEscapes(q *escQuery, fn *ssa.Function, params []int, res ssa.Value, seen map[ssa.Value]bool, noPhi bool, ret retMode) bool {
	if _, tuple := res.Type().(*types.Tuple); !tuple {
		return p.escapesF(q, res, seen, noPhi, ret)
	}
	for _, r := range *res.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.Extract:
			if len(ptrWords(x.Type(), p.opts.Sizes)) == 0 {
				continue
			}
			if slices.ContainsFunc(params, func(i int) bool { return p.paramFlowsTo(q, fn, i, x.Index) }) &&
				p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// freeVarEscapes reports whether free variable i of closure fn may escape.
func (p *Program) freeVarEscapes(fn *ssa.Function, i int) bool {
	return p.freeVarEscapesQ(newEscQuery(), fn, i)
}

func (p *Program) freeVarEscapesQ(q *escQuery, fn *ssa.Function, i int) bool {
	if !optEscSummary || i >= len(fn.FreeVars) {
		return true
	}
	return p.summary(q, escKey{fn: fn, v: -1 - i}, fn.FreeVars[i], retNone)
}

// summary reports whether v (a parameter or free variable of k.fn) may
// escape. ret says which results it may leave through.
func (p *Program) summary(q *escQuery, k escKey, v ssa.Value, ret retMode) bool {
	p.escMu.Lock()
	if p.esc.done == nil {
		p.esc.done = map[escKey]bool{}
	}
	r, ok := p.esc.done[k]
	p.escMu.Unlock()
	if ok {
		return r
	}
	if r, ok := q.local[k]; ok {
		q.cycle = true
		return r
	}
	if q.running[k] {
		q.cycle = true
		if optEscFixpoint && !q.pessimistic[k] {
			// Least fixed point: a value does not escape through a
			// recursive call alone. If k's result under this
			// assumption is "does not escape", the assumption holds;
			// otherwise k is computed again assuming the worst.
			q.assumed[k] = true
			return false
		}
		return true // recursion: assume the worst
	}
	q.running[k] = true
	outer := q.cycle
	q.cycle = false
	mark := len(q.order)
	r = p.escapesF(q, v, map[ssa.Value]bool{}, false, ret)
	if optEscFixpoint && r && q.assumed[k] {
		// The assumption did not hold: drop what was computed under it
		// and compute k again with the pessimistic answer for itself.
		for _, kk := range q.order[mark:] {
			delete(q.local, kk)
		}
		q.order = q.order[:mark]
		delete(q.assumed, k)
		q.pessimistic[k] = true
		q.cycle = false
		r = p.escapesF(q, v, map[ssa.Value]bool{}, false, ret)
		delete(q.pessimistic, k)
	}
	delete(q.assumed, k)
	delete(q.running, k)
	if q.cycle {
		q.local[k] = r
		q.order = append(q.order, k)
	} else {
		p.escMu.Lock()
		p.esc.done[k] = r
		p.escMu.Unlock()
	}
	q.cycle = q.cycle || outer
	return r
}

// escapes reports whether pointer value v (or a value derived from it) may
// outlive the function. noPhi makes flow into a phi count as escaping.
func (p *Program) escapes(v ssa.Value, seen map[ssa.Value]bool, noPhi bool) bool {
	return p.escapesF(newEscQuery(), v, seen, noPhi, retNone)
}

// escapesF is escapes; returning v (or a value derived from it) from its
// function through a result that ret allows does not count as escaping.
//
// Every instruction that can carry a pointer to v's memory in its result
// must be followed: its result escaping means v escapes. A case that stops
// without following such a result is a soundness bug (min and max on
// strings were one, tests in escminmax_test.go and ssacheck's framebuf
// cases). The classes, by referrer of v:
//
//   - followed: FieldAddr, IndexAddr, Slice, ChangeType,
//     SliceToArrayPointer, Phi (escapes outright with noPhi), string +,
//     ChangeInterface, TypeAssert to an interface or a pointer shape.
//   - followed when the result has pointers: Field, Index, Extract, and
//     Lookup of a string (a string lookup result aliases v's bytes).
//   - copies: Convert between strings and byte or rune slices; the
//     read-only views of roconv.go and tempString only read.
//   - followed through calls (callLeaksF): ssa:wrapnilchk, min and max of
//     strings, append (the result may share the array), and the unsafe
//     builtins that return a pointer into v.
//   - escape outright: MakeInterface of a non-pointer value, Store of v
//     into memory (except the local-store and capture cases), Go, Send,
//     Panic, MapUpdate, Select, MultiConvert and any instruction not listed.
func (p *Program) escapesF(q *escQuery, v ssa.Value, seen map[ssa.Value]bool, noPhi bool, ret retMode) bool {
	if seen[v] {
		return false
	}
	seen[v] = true
	refs := v.Referrers()
	if refs == nil {
		return true
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op == token.ARROW {
				return true
			}
			// Loads through v do not leak v.
		case *ssa.Store:
			if x.Val == v {
				// v itself is written to memory. Into a frame-local
				// variable that is only addressed, stored into and loaded
				// (MARMOT_ESC_LOCALSTORE): v escapes iff a value loaded
				// from that variable does (sort.Slice's lessSwap{less,
				// swap}, passed on by value). noPhi callers track one
				// value's identity: a load may merge stores, so not there.
				if (optLocalStore || optEscNoescArgs) && !noPhi {
					if a := p.localStoreRoot(x.Addr); a != nil {
						if p.localLoadsEscape(q, a, seen, ret) {
							return true
						}
						continue
					}
				}
				// Into a variable that closures capture (MARMOT_ESC_CAPTURE,
				// esccapture.go): v escapes iff a load or a capturing closure
				// does.
				if optEscCapture && !noPhi {
					if u, ok := p.capturedVar(x.Addr); ok {
						if p.capturedEscapes(q, u, seen, ret) {
							return true
						}
						continue
					}
				}
				return true
			}
		case *ssa.Field, *ssa.Index, *ssa.Extract:
			// A value read out of v holds no reference to v's memory unless
			// it has pointers itself.
			if optEscapeExt && len(ptrWords(x.(ssa.Value).Type(), p.opts.Sizes)) == 0 {
				continue
			}
			if p.escapesF(q, x.(ssa.Value), seen, noPhi, ret) {
				return true
			}
		case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.Slice, *ssa.ChangeType, *ssa.SliceToArrayPointer:
			if p.escapesF(q, x.(ssa.Value), seen, noPhi, ret) {
				return true
			}
		case *ssa.Convert:
			// Pointer <-> unsafe.Pointer conversions keep the pointer;
			// unsafe.Pointer -> uintptr loses track of it. Conversions
			// between strings and byte or rune slices copy.
			if optEscapeExt && (isString(v.Type()) || isString(x.Type())) {
				continue
			}
			if optEscapeExt && len(ptrWords(v.Type(), p.opts.Sizes)) == 0 {
				continue // a number converted to a number
			}
			if !isPtrRepr(x.Type()) {
				if optEscapeExt && isInteger(x.Type()) && uintOnly(x, 0) {
					continue // an address used only as a number (overlap checks)
				}
				return true
			}
			if p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.Range:
			// Ranging over a string yields runes (Next copies them out).
			if !optEscapeExt || !isString(v.Type()) {
				return true
			}
		case *ssa.Return:
			if ret.leaves(x, v) {
				return true
			}
		case *ssa.Lookup:
			// Looking up a key (or in a map) does not keep the key; a
			// string lookup result aliases v only if v is the string.
			if !optEscapeExt {
				return true
			}
			if x.X == v && isString(v.Type()) {
				if len(ptrWords(x.Type(), p.opts.Sizes)) > 0 && p.escapesF(q, x, seen, noPhi, ret) {
					return true
				}
			}
		case *ssa.Phi:
			if noPhi || p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.BinOp:
			// Comparisons do not leak. A string concatenation may return one
			// of its operands itself (the runtime returns the only non-empty
			// operand uncopied, as gc's does), so an operand escapes when the
			// result does (verify/testdata/progs/stackconcat.go).
			if x.Op == token.ADD && isString(x.Type()) && p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.TypeAssert:
			// To a concrete type that is not pointer shaped, the result is
			// a copy of the boxed value; to an interface (or a pointer
			// shape) it is the same data word.
			if !optStackBox && !optCtorSlotPtr {
				return true
			}
			if _, toIface := x.AssertedType.Underlying().(*types.Interface); !toIface && !isDirectIface(x.AssertedType) {
				continue
			}
			if p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.ChangeInterface:
			if (!optStackBox && !(optCtorSlot && ret != retNone)) || p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.MakeInterface:
			// Boxing a pointer allocates nothing: the interface holds the
			// pointer itself. In ret mode (MARMOT_CTORSLOT) the box is
			// followed like the pointer, so a constructor that returns its
			// object as an interface is a slot constructor (ctorslot.go).
			if !optCtorSlot || ret == retNone || !isDirectIface(x.X.Type()) || p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.Call:
			if p.callLeaksF(q, &x.Call, v, x, seen, noPhi, ret) {
				return true
			}
		case *ssa.Defer:
			// The callee and arguments must survive the body frame of a
			// range-over-func loop, or storage reuse on a later iteration.
			if !isOwnDeferStack(x.DeferStack) || inLoop(x.Block()) ||
				p.callLeaksF(q, &x.Call, v, nil, map[ssa.Value]bool{}, false, retNone) {
				return true
			}
		case *ssa.MakeClosure:
			fn, ok := x.Fn.(*ssa.Function)
			if !ok || !p.sameUnit(x.Parent(), fn) {
				return true
			}
			byv := p.byValueFreeVars(fn)
			byRef := false
			for i, b := range x.Bindings {
				if b == v && !byv[i] {
					byRef = true
					if p.freeVarEscapesQ(q, fn, i) {
						return true
					}
				}
			}
			// Captured by value: only a copy of the contents goes into the
			// closure. By reference: the closure must not escape either.
			if byRef && p.escapesF(q, x, seen, noPhi, ret) {
				return true
			}
		default:
			// Return, MakeInterface, Go, Send, Panic, MapUpdate, Select,
			// Lookup, Range, ...: assume the pointer leaks.
			return true
		}
	}
	return false
}

// callLeaks reports whether passing v to call c may leak it. res is the
// call's value (its result may carry v back), or nil for defer.
func (p *Program) callLeaks(c *ssa.CallCommon, v ssa.Value, res ssa.Value) bool {
	return p.callLeaksF(newEscQuery(), c, v, res, map[ssa.Value]bool{}, false, retNone)
}

// callLeaksF reports whether passing v to call c may let it escape; res is
// the call's value (nil for go and defer).
func (p *Program) callLeaksF(q *escQuery, c *ssa.CallCommon, v ssa.Value, res ssa.Value, seen map[ssa.Value]bool, noPhi bool, ret retMode) bool {
	if c.IsInvoke() {
		// One dynamic type (MARMOT_DEVIRT1): the summaries of the method it
		// reaches, whose parameters are the receiver, then c.Args.
		from := v.Parent()
		if res != nil {
			from = res.Parent()
		}
		m := p.invokeCallee(from, c)
		if m == nil || (c.Value == v && !optCtorSlot) || !summaryAllowed(v, m) || (!optEscapeExt && m.Signature.Variadic()) {
			return true
		}
		var toResult []int
		if c.Value == v {
			// The receiver (MARMOT_CTORSLOT): parameter 0 of the method,
			// h.Write(data) on h := sha256.New(). A value receiver that
			// is not pointer shaped is a copy of the boxed value: the
			// method never sees the box.
			rt := m.Signature.Recv().Type()
			copied := optCtorSlotPtr && !isPtrRepr(rt) && !isDirectIface(rt)
			if !copied && p.paramEscapesQ(q, m, 0) {
				if res == nil || !optEscapeExt || !p.paramToResultQ(q, m, 0) {
					return true
				}
				toResult = append(toResult, 0)
			}
		}
		for i, a := range c.Args {
			if a != v || !p.paramEscapesQ(q, m, i+1) {
				continue
			}
			if res == nil || !optEscapeExt || !p.paramToResultQ(q, m, i+1) {
				return true
			}
			toResult = append(toResult, i+1)
		}
		return len(toResult) > 0 && p.resultEscapes(q, m, toResult, res, seen, noPhi, ret)
	}
	if c.Value == v && !slices.Contains(c.Args, v) {
		return false // calling the closure itself
	}
	// v as an argument too (h(h)): the callee checks below see it as an argument
	// (tests/run/core/closure_selfarg.go).
	switch fn := c.Value.(type) {
	case *ssa.Builtin:
		switch fn.Name() {
		case "len", "cap", "print", "println", "copy", "ssa:wrapnilchk", "min", "max", "clear":
			// ssa:wrapnilchk returns its argument. min and max return one of
			// theirs: a string result shares v's bytes.
			if res != nil && (fn.Name() == "ssa:wrapnilchk" || isString(res.Type()) && (fn.Name() == "min" || fn.Name() == "max")) {
				return p.escapesF(q, res, seen, noPhi, ret)
			}
			return false
		case "append":
			// The result may share s's array; appended elements are copied.
			if !optEscapeExt {
				return true
			}
			if len(c.Args) > 0 && c.Args[0] != v {
				if _, isSlice := v.Type().Underlying().(*types.Slice); isSlice || isString(v.Type()) {
					return false
				}
				return true
			}
			fallthrough
		case "SliceData", "StringData", "String", "Slice", "Add":
			// unsafe: the result points into v.
			if res == nil || !optEscapeExt {
				return true
			}
			return p.escapesF(q, res, seen, noPhi, ret)
		}
		return true
	case *ssa.Function:
		if optNoEscapeFn && isNoEscapeFunc(fn) {
			// internal/abi.NoEscape (MARMOT_NOESCAPEFN): as for gc, its
			// callers promise that the pointer it hides does not outlive
			// them, and its result is not followed (its body, a uintptr
			// round trip, would make every argument escape). marmot does
			// not move goroutine stacks, so the promise holds as for gc.
			return false
		}
		from := v.Parent()
		if res != nil {
			from = res.Parent()
		}
		if !p.sameUnit(from, fn) {
			// Another package's function: its escape tag (esctags.go), or
			// unknown in separate compilation.
			t, ok := p.importTag(fn)
			if !ok || !summaryAllowed(v, fn) || (!optEscapeExt && fn.Signature.Variadic()) {
				return true
			}
			toResult := false
			for i, a := range c.Args {
				if a != v || t&(1<<i) == 0 {
					continue
				}
				if res == nil || !optEscapeExt || t&(1<<(32+i)) == 0 {
					return true
				}
				toResult = true
			}
			if toResult {
				return p.escapesF(q, res, seen, noPhi, ret)
			}
			return false
		}
		if !optEscapeExt && fn.Signature.Variadic() {
			return true
		}
		if !summaryAllowed(v, fn) {
			return true
		}
		return p.argLeaks(q, fn, c, v, res, seen, noPhi, ret)
	case *ssa.MakeClosure:
		// A closure of this function, called where it is known.
		g, ok := fn.Fn.(*ssa.Function)
		if !ok || !p.sameUnit(fn.Parent(), g) || !summaryAllowed(v, g) || (!optEscapeExt && g.Signature.Variadic()) {
			return true
		}
		return p.argLeaks(q, g, c, v, res, seen, noPhi, ret)
	}
	// A call through a function value that a static callee returns: when
	// every return of that callee returns a closure of one function, that
	// function is the callee (range over slices.Backward(s): the loop body
	// closure is passed to Backward's own closure, which only calls it).
	if g := p.returnedClosure(c.Value, v, maxForward); g != nil {
		return p.argLeaks(q, g, c, v, res, seen, noPhi, ret)
	}
	return true
}

// argLeaks reports whether v, an argument of call c of fn, may escape by
// fn's summaries. When it leaves fn only through the results, it escapes iff
// the call's value does.
func (p *Program) argLeaks(q *escQuery, fn *ssa.Function, c *ssa.CallCommon, v, res ssa.Value, seen map[ssa.Value]bool, noPhi bool, ret retMode) bool {
	var toResult []int
	for i, a := range c.Args {
		if a != v || !p.paramEscapesQ(q, fn, i) {
			continue
		}
		if res == nil || !optEscapeExt || !p.paramToResultQ(q, fn, i) {
			return true
		}
		toResult = append(toResult, i)
	}
	return len(toResult) > 0 && p.resultEscapes(q, fn, toResult, res, seen, noPhi, ret)
}

// returnedClosure returns the function g when fv is the result of a static
// call whose callee returns only closures of g, and summaries may look into
// both (MARMOT_ESCAPE_SUMMARY); else nil. A callee that returns what such a
// call returns counts too, over depth calls (strings.SplitSeq).
func (p *Program) returnedClosure(fv ssa.Value, v ssa.Value, depth int) *ssa.Function {
	call, ok := fv.(*ssa.Call)
	if !optEscSummary || !ok || depth == 0 {
		return nil
	}
	f := p.calleeFor(call.Parent(), &call.Call)
	if f == nil || len(f.Blocks) == 0 || !summaryAllowed(v, f) {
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
		res := r.Results[0]
		for {
			ct, ok := res.(*ssa.ChangeType) // a closure returned as a named func type (iter.Seq2)
			if !ok {
				break
			}
			res = ct.X
		}
		var fn *ssa.Function
		switch x := res.(type) {
		case *ssa.MakeClosure:
			fn, _ = x.Fn.(*ssa.Function)
		case *ssa.Call:
			fn = p.returnedClosure(x, v, depth-1)
		}
		if fn == nil || (g != nil && fn != g) {
			return nil
		}
		g = fn
	}
	if g == nil || len(g.Blocks) == 0 || !p.sameUnit(call.Parent(), g) {
		return nil
	}
	return g
}

// stackAllocs decides which heap Allocs and MakeClosures of fn can live in
// its frame.
func (p *Program) stackAllocs(fn *ssa.Function) map[ssa.Value]bool {
	out := map[ssa.Value]bool{}
	if os.Getenv("MARMOT_NO_ESCAPE") != "" {
		return out
	}
	for _, b := range fn.Blocks {
		loop := inLoop(b)
		for _, instr := range b.Instrs {
			var v ssa.Value
			switch x := instr.(type) {
			case *ssa.Alloc:
				if !x.Heap {
					continue
				}
				if p.opts.Sizes.Sizeof(x.Type().(*types.Pointer).Elem()) > p.maxStackVar() {
					continue
				}
				v = x
			case *ssa.MakeClosure:
				v = x
			case *ssa.Call:
				// A closure constructor's closure, built here instead
				// (ctorinline.go), or a slot constructor's object, built in
				// a slot of this frame (ctorslot.go).
				if c := p.ctorCall(x); c != nil {
					if !p.ctorCapturesStay(c) {
						continue
					}
				} else if cs := p.ctorSlotCall(fn, x); cs == nil || !p.keepSlotPlan(fn, x, cs) {
					continue
				}
				v = x
			case *ssa.MakeInterface:
				// The box of a value that is not pointer shaped.
				if _, isConst := x.X.(*ssa.Const); !optStackBox || isConst || isDirectIface(x.X.Type()) {
					continue
				}
				if sz := p.opts.Sizes.Sizeof(x.X.Type()); sz == 0 || sz > p.maxStackVar() {
					continue
				}
				v = x
			default:
				continue
			}
			if !p.escapes(v, map[ssa.Value]bool{}, loop) {
				out[v] = true
			}
		}
	}
	return out
}

// maxByValue is the size of the largest variable a closure gets as a copy,
// as in gc (cmd/compile/internal/escape: 128 bytes).
const maxByValue = 128

// byValueFreeVars returns the free variables of closure fn that can be
// captured by value: at every MakeClosure of fn the binding is an Alloc that
// no store writes after the closure is made (allocSettled), and fn only
// loads through the free variable. gc captures such variables by value too.
func (p *Program) byValueFreeVars(fn *ssa.Function) map[int]bool {
	if !optByValue || fn.Parent() == nil || fn.Synthetic != "" || len(fn.FreeVars) == 0 ||
		fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
		return nil
	}
	p.escMu.Lock()
	if r, ok := p.byValue[fn]; ok {
		p.escMu.Unlock()
		return r
	}
	p.escMu.Unlock()
	out := map[int]bool{}
	refs := fn.Referrers()
	for i, fv := range fn.FreeVars {
		pt, ok := fv.Type().Underlying().(*types.Pointer)
		ok = ok && refs != nil && len(*refs) > 0 && p.opts.Sizes.Sizeof(pt.Elem()) <= maxByValue
		ok = ok && loadsOnly(fv)
		if ok {
			for _, r := range *refs {
				mc, isMC := r.(*ssa.MakeClosure)
				if !isMC || mc.Fn != ssa.Value(fn) || !allocSettled(mc, mc.Bindings[i]) {
					ok = false
					break
				}
			}
		}
		if ok {
			out[i] = true
		}
	}
	p.escMu.Lock()
	if p.byValue == nil {
		p.byValue = map[*ssa.Function]map[int]bool{}
	}
	p.byValue[fn] = out
	p.escMu.Unlock()
	return out
}

// loadsOnly reports whether every use of address v is a load through it.
func loadsOnly(v ssa.Value) bool {
	for _, r := range *v.Referrers() {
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

// allocSettled reports whether b is an Alloc that nothing writes after mc,
// until the Alloc runs again and makes another variable: its address is only
// used by loads, by stores that mc does not reach, and by closures whose
// bodies only load it.
func allocSettled(mc *ssa.MakeClosure, b ssa.Value) bool {
	a, ok := b.(*ssa.Alloc)
	if !ok {
		return false
	}
	stores := map[ssa.Instruction]bool{}
	for _, r := range *a.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		case *ssa.Store:
			if x.Addr != b || x.Val == b {
				return false
			}
			stores[x] = true
		case *ssa.MakeClosure:
			if x == mc {
				continue
			}
			body, ok := x.Fn.(*ssa.Function)
			if !ok {
				return false
			}
			for i, bound := range x.Bindings {
				if bound == b && !loadsOnly(body.FreeVars[i]) {
					return false
				}
			}
		default:
			return false
		}
	}
	at := slices.Index(mc.Block().Instrs, ssa.Instruction(mc))
	work, seen := [][]ssa.Instruction{mc.Block().Instrs[at+1:]}, map[*ssa.BasicBlock]bool{}
	for len(work) > 0 {
		instrs := work[len(work)-1]
		work = work[:len(work)-1]
		again := false
		for _, in := range instrs {
			if stores[in] {
				return false
			}
			if again = in == ssa.Instruction(a); again {
				break
			}
		}
		if again {
			continue
		}
		for _, s := range instrs[len(instrs)-1].Block().Succs {
			if !seen[s] {
				seen[s] = true
				work = append(work, s.Instrs)
			}
		}
	}
	return true
}

// uintOnly reports whether integer value v (an address converted to
// uintptr) is only compared or combined into other such integers, and
// never converted back to a pointer, stored, passed or returned.
func uintOnly(v ssa.Value, depth int) bool {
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
				if !uintOnly(x, depth+1) {
					return false
				}
			}
		case *ssa.Convert:
			if !isInteger(x.Type()) || !uintOnly(x, depth+1) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// localStoreRoot returns the frame-local variable that address addr points
// into through field and array element addresses, when every use of that
// variable's memory is a field or element address, a store into it or a
// load from it (localOnlyUses); else nil.
//
// Under MARMOT_ESC_NOESCAPEARGS the address may also be an argument of a
// body-less //go:noescape function (gc semantics: such a function leaks
// neither its pointer arguments nor what they point to). The goasm adapter
// passes its frame struct so. With that switch alone, without
// MARMOT_ESC_LOCALSTORE, only variables with such a use qualify.
func (p *Program) localStoreRoot(addr ssa.Value) *ssa.Alloc {
	for {
		switch a := addr.(type) {
		case *ssa.FieldAddr:
			addr = a.X
		case *ssa.IndexAddr:
			if _, ok := a.X.Type().Underlying().(*types.Pointer); !ok {
				return nil // a slice element: the array may be shared
			}
			addr = a.X
		case *ssa.Alloc:
			ok, viaCall := p.localOnlyUses(a)
			if !ok || (!optLocalStore && !viaCall) {
				return nil
			}
			if a.Heap {
				// Its address is taken (&f for the noescape call or
				// abi.NoEscape): only that form, and only when stackAllocs keeps the variable in the
				// frame, so no heap object points into the frame.
				if !viaCall || inLoop(a.Block()) || p.opts.Sizes.Sizeof(a.Type().(*types.Pointer).Elem()) > p.maxStackVar() ||
					p.escapes(a, map[ssa.Value]bool{}, false) {
					return nil
				}
			}
			return a
		default:
			return nil
		}
	}
}

// localOnlyUses reports whether every use of address v (and of the field
// and element addresses derived from it) is such an address, a store into
// it, a load from it or a debug reference.
// viaCall reports a use as an argument of a body-less //go:noescape function
// (MARMOT_ESC_NOESCAPEARGS only) or of abi.NoEscape.
func (p *Program) localOnlyUses(v ssa.Value) (ok, viaCall bool) {
	refs := v.Referrers()
	if refs == nil {
		return false, false
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.FieldAddr, *ssa.IndexAddr:
			ok, via := p.localOnlyUses(x.(ssa.Value))
			if !ok {
				return false, false
			}
			viaCall = viaCall || via
		case *ssa.Store:
			if x.Val == v {
				return false, false // the address itself is stored
			}
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false, false
			}
		case *ssa.Convert:
			// &x hidden with abi.NoEscape, as sync.Map does for the hash of
			// a key: as for gc, the callers promise that neither the
			// address nor what it points to outlives them.
			if !optLocalStore || !optNoEscapeFn || !onlyNoEscapeArg(x) {
				return false, false
			}
			viaCall = true
		case *ssa.Call:
			if !optEscNoescArgs || !p.noescapeBodyless(x.Parent(), x.Common()) || x.Common().Value == v {
				return false, false
			}
			viaCall = true
		default:
			return false, false
		}
	}
	return true, viaCall
}

// onlyNoEscapeArg reports whether every use of x is an argument of
// internal/abi.NoEscape. That is a matter of the callee's name, so it holds
// in every unit, also when the callee's package is not loaded.
func onlyNoEscapeArg(x *ssa.Convert) bool {
	for _, r := range *x.Referrers() {
		switch c := r.(type) {
		case *ssa.DebugRef:
		case *ssa.Call:
			if fn, ok := c.Call.Value.(*ssa.Function); !ok || !isNoEscapeFunc(fn) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// noescapeBodyless reports whether c, a call in from, statically calls a
// function without a body (assembly) marked //go:noescape. It looks only at
// callees of from's unit (calleeFor): the pragmas of other units are not
// known in an incremental build, so the answer must not depend on them.
// Assembly is called by the Go wrappers of its own package, so this keeps
// the cases that matter.
func (p *Program) noescapeBodyless(from *ssa.Function, c *ssa.CallCommon) bool {
	fn := p.calleeFor(from, c)
	return fn != nil && len(fn.Blocks) == 0 && p.pragmas[fn]&pragmaNoescape != 0
}

// localLoadsEscape reports whether a value loaded from local variable a, or
// from a field or element of it, may escape. Every load counts, whichever
// store it reads.
func (p *Program) localLoadsEscape(q *escQuery, a ssa.Value, seen map[ssa.Value]bool, ret retMode) bool {
	for _, r := range *a.Referrers() {
		switch x := r.(type) {
		case *ssa.FieldAddr, *ssa.IndexAddr:
			if p.localLoadsEscape(q, x.(ssa.Value), seen, ret) {
				return true
			}
		case *ssa.UnOp:
			// A pointer-free load holds no reference (under MARMOT_ESCAPE_EXT,
			// as for Field and Index above; the checker's rule is the same).
			if x.Op != token.MUL || (optEscapeExt && len(ptrWords(x.Type(), p.opts.Sizes)) == 0) {
				continue
			}
			if p.escapesF(q, x, seen, false, ret) {
				return true
			}
		}
	}
	return false
}

// isNoEscapeFunc reports whether fn is internal/abi.NoEscape.
func isNoEscapeFunc(fn *ssa.Function) bool {
	return fn.Name() == "NoEscape" && fn.Signature.Recv() == nil && fn.Pkg != nil && fn.Pkg.Pkg.Path() == "internal/abi"
}
