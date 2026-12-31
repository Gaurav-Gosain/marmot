package ssacheck

// The stack decisions on calls, and the callee of one-type interface calls.
//
// A call goes to the stack in two shapes (internal/codegen ctorinline.go, ctorslot.go):
//   - a closure constructor (Summaries): the callee's one block makes a closure over its
//     parameters (directly or through variables that hold them) and returns it, so the
//     caller can build that closure in its own frame;
//   - a slot constructor (CtorSlot): every result the callee returns is nil or one object
//     it allocates, boxes in an interface (CtorSlotPtr) or gets from another slot constructor, the object leaves the callee
//     only through the return, and at most one producer runs in a call. The caller passes
//     a frame slot and the callee builds the object there. For a slice result the object is
//     the array of a []T{a, b} that some return gives; other returns may give any slice.
// The call's result must then not escape the caller; Escape checks that like any other
// allocation.

import (
	"fmt"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// ctorRoot returns "" when call x of fn has one of the two shapes, else why not.
func (c *esc) ctorRoot(fn *ssa.Function, x *ssa.Call) string {
	if x.Call.IsInvoke() {
		return "an interface call"
	}
	callee := x.Call.StaticCallee()
	if callee == nil || !c.sameUnit(fn, callee) {
		return "no static callee this compile may look into"
	}
	if maker := c.closureMaker(x); maker != nil {
		return c.ctorCaptures(maker)
	}
	if c.env.CtorSlot {
		return c.slotCtor(callee, map[*ssa.Function]bool{})
	}
	return "the callee is not a closure constructor"
}

// closureMaker returns the closure constructor whose closure x returns: its callee, or the
// one at the end of a short chain of callees that each do nothing but return the result of
// one static call, with their own parameters or constants as the arguments.
func (c *esc) closureMaker(x *ssa.Call) *ssa.Function {
	if !c.env.Summaries {
		return nil
	}
	for hops := 0; hops < 4; hops++ {
		g := x.Call.StaticCallee()
		if x.Call.IsInvoke() || g == nil || !c.sameUnit(x.Parent(), g) || len(x.Call.Args) != len(g.Params) {
			return nil
		}
		if closureCtor(g) {
			return g
		}
		if x = onlyForwards(g); x == nil {
			return nil
		}
	}
	return nil
}

func onlyForwards(g *ssa.Function) *ssa.Call {
	if len(g.Blocks) != 1 || g.Recover != nil || len(g.FreeVars) > 0 {
		return nil
	}
	instrs := g.Blocks[0].Instrs
	ret, ok := instrs[len(instrs)-1].(*ssa.Return)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	chain := map[ssa.Instruction]bool{ret: true}
	v := ret.Results[0]
	for {
		in, ok := v.(ssa.Instruction)
		if !ok {
			return nil
		}
		chain[in] = true
		ct, ok := v.(*ssa.ChangeType)
		if !ok {
			break
		}
		v = ct.X
	}
	call, ok := v.(*ssa.Call)
	if !ok {
		return nil
	}
	for _, in := range instrs {
		if _, dbg := in.(*ssa.DebugRef); !dbg && !chain[in] {
			return nil
		}
	}
	for _, a := range call.Call.Args {
		_, isParam := a.(*ssa.Parameter)
		if _, isConst := a.(*ssa.Const); !isParam && !isConst {
			return nil
		}
	}
	return call
}

// closureCtor: fn's one block holds only variables that receive a parameter each, one
// MakeClosure, type changes and the return of that closure.
func closureCtor(fn *ssa.Function) bool {
	if len(fn.Blocks) != 1 || fn.Recover != nil || len(fn.FreeVars) > 0 {
		return false
	}
	params := map[ssa.Value]bool{}
	for _, p := range fn.Params {
		params[p] = true
	}
	stored := map[*ssa.Alloc]bool{}
	var mc *ssa.MakeClosure
	var ret *ssa.Return
	for _, in := range fn.Blocks[0].Instrs {
		switch x := in.(type) {
		case *ssa.DebugRef, *ssa.ChangeType:
		case *ssa.Alloc:
			stored[x] = false
		case *ssa.Store:
			a, ok := x.Addr.(*ssa.Alloc)
			if !ok || stored[a] || !params[x.Val] {
				return false
			}
			stored[a] = true
		case *ssa.MakeClosure:
			if mc != nil {
				return false
			}
			mc = x
		case *ssa.Return:
			ret = x
		default:
			return false
		}
	}
	if mc == nil || ret == nil || len(ret.Results) != 1 {
		return false
	}
	v := ret.Results[0]
	for {
		ct, ok := v.(*ssa.ChangeType)
		if !ok {
			break
		}
		v = ct.X
	}
	if v != ssa.Value(mc) {
		return false
	}
	for _, b := range mc.Bindings {
		a, ok := b.(*ssa.Alloc)
		if !params[b] && !(ok && stored[a]) {
			return false
		}
	}
	return true
}

// ctorCaptures: the caller builds a closure constructor's variables in its own frame too
// (ctorinline.go: the capture slots), so they must not outlive the call any more than the
// closure may. The closure is checked as the call's result; each variable it captures by
// reference is checked here, through the closure body's summary of that free variable. A
// slot can escape in the body even when the closure is only called: Extract(name, dest)
// returning func(tr) { return &T{f: func() { *dest = name }} } puts both slots into a heap
// object.
func (c *esc) ctorCaptures(fn *ssa.Function) string {
	for _, in := range fn.Blocks[0].Instrs {
		mc, ok := in.(*ssa.MakeClosure)
		if !ok {
			continue
		}
		body, ok := mc.Fn.(*ssa.Function)
		if !ok {
			return "the closure of unknown code"
		}
		var byv map[int]bool
		if c.env.ByValue != nil {
			byv = c.env.ByValue(body) // a copy, no slot (byvalue.go)
		}
		for i, b := range mc.Bindings {
			if _, byRef := b.(*ssa.Alloc); byRef && !byv[i] && c.freeVarEscapes(body, i) {
				return fmt.Sprintf("%s captures variable %s, built in this frame, and it escapes in %s", fn, b.Name(), body)
			}
		}
	}
	return ""
}

// slotCtor returns "" when fn is a slot constructor, else why not.
func (c *esc) slotCtor(fn *ssa.Function, visiting map[*ssa.Function]bool) string {
	if visiting[fn] {
		return "a recursive constructor"
	}
	visiting[fn] = true
	defer delete(visiting, fn)
	if len(fn.Blocks) == 0 || fn.Signature.Results().Len() != 1 || fn.Recover != nil {
		return "not a function with a body and one result"
	}
	var producers []ssa.Instruction
	_, isSlice := fn.Signature.Results().At(0).Type().Underlying().(*types.Slice)
	seen := map[ssa.Value]bool{}
	var walk func(v ssa.Value) string
	walk = func(v ssa.Value) string {
		if seen[v] {
			return ""
		}
		seen[v] = true
		if isSlice {
			// []T{a, b}: the array is the object. Any other slice is not in the slot, so its
			// producer allocates as in a plain call, and the caller's uses of the result are
			// checked for it as well.
			if a := returnedArray(v); a != nil {
				producers = append(producers, a)
				if why := c.leaks(a, onCycle(a.Block()), allResult); why != "" {
					return "its array escapes other than by the return: " + why
				}
			}
			return ""
		}
		switch x := v.(type) {
		case *ssa.Const:
			if x.IsNil() {
				return ""
			}
			return "returns a constant that is not nil"
		case *ssa.Phi:
			for _, e := range x.Edges {
				if why := walk(e); why != "" {
					return why
				}
			}
			return ""
		case *ssa.MakeInterface:
			if !isDirectIface(x.X.Type()) {
				if !c.env.CtorSlotPtr {
					return "returns a boxed value"
				}
				// The box of a value is the object: it is built where x runs.
				producers = append(producers, x)
				if why := c.leaks(x, onCycle(x.Block()), allResult); why != "" {
					return "its box escapes other than by the return: " + why
				}
				return ""
			}
			return walk(x.X)
		case *ssa.ChangeInterface:
			return walk(x.X)
		case *ssa.Alloc:
			if !x.Heap {
				return "returns a frame variable"
			}
			producers = append(producers, x)
			if why := c.leaks(x, onCycle(x.Block()), allResult); why != "" {
				return "its object escapes other than by the return: " + why
			}
			return ""
		case *ssa.Call:
			g := x.Call.StaticCallee()
			if g == nil || x.Call.IsInvoke() || !c.sameUnit(fn, g) {
				return "returns the result of a call that is not a slot constructor"
			}
			if why := c.slotCtor(g, visiting); why != "" {
				return "returns the result of " + g.String() + ": " + why
			}
			producers = append(producers, x)
			if why := c.leaks(x, onCycle(x.Block()), allResult); why != "" {
				return "the object from " + g.String() + " escapes other than by the return: " + why
			}
			return ""
		}
		return "returns a value that is not a fresh object"
	}
	returns := 0
	for _, b := range fn.Blocks {
		r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		if !ok {
			continue
		}
		returns++
		if why := walk(r.Results[0]); why != "" {
			return why
		}
	}
	if returns == 0 {
		return "" // never returns (it panics): it makes no object
	}
	if len(producers) == 0 {
		return "returns no object"
	}
	// At most one producer runs per call: none lies in a loop, and none reaches another.
	for _, p := range producers {
		if onCycle(p.Block()) {
			return "an object is made in a loop"
		}
		for _, q := range producers {
			if p == q {
				continue
			}
			if p.Block() == q.Block() || reaches(p.Block().Succs, q.Block(), nil) {
				return "two objects can be made in one call"
			}
		}
	}
	return ""
}

// returnedArray: v is a slice of an array that its function allocates.
func returnedArray(v ssa.Value) *ssa.Alloc {
	for {
		switch x := v.(type) {
		case *ssa.ChangeType:
			v = x.X
		case *ssa.Slice:
			a, ok := x.X.(*ssa.Alloc)
			if !ok || !a.Heap {
				return nil
			}
			return a
		default:
			return nil
		}
	}
}

// invokeCallee: the method an interface call reaches when its receiver has one dynamic type.
func (c *esc) invokeCallee(from *ssa.Function, cc *ssa.CallCommon) *ssa.Function {
	if !cc.IsInvoke() || !c.env.Devirt1 || from == nil {
		return nil
	}
	t, _ := c.dynType(cc.Value, map[ssa.Value]bool{}, map[*ssa.Function]bool{})
	if t == nil {
		return nil
	}
	prog := from.Prog
	sel := prog.MethodSets.MethodSet(t).Lookup(cc.Method.Pkg(), cc.Method.Name())
	if sel == nil {
		return nil
	}
	fn := prog.MethodValue(sel)
	if fn == nil || !c.sameUnit(from, fn) || !c.bodyLinks(fn) {
		return nil
	}
	return fn
}

// dynType: the one concrete type interface value v can hold (nilOnly: v is only ever nil).
func (c *esc) dynType(v ssa.Value, seen map[ssa.Value]bool, calls map[*ssa.Function]bool) (t types.Type, nilOnly bool) {
	if seen[v] {
		return nil, true
	}
	seen[v] = true
	switch x := v.(type) {
	case *ssa.MakeInterface:
		if types.IsInterface(x.X.Type()) {
			return nil, false
		}
		return x.X.Type(), false
	case *ssa.ChangeInterface:
		return c.dynType(x.X, seen, calls)
	case *ssa.Const:
		return nil, x.Value == nil
	case *ssa.Phi:
		var out types.Type
		for _, e := range x.Edges {
			t, nilOnly := c.dynType(e, seen, calls)
			if nilOnly {
				continue
			}
			if t == nil || (out != nil && !types.Identical(out, t)) {
				return nil, false
			}
			out = t
		}
		return out, out == nil
	case *ssa.Call:
		return c.returnedType(x, 0, calls)
	case *ssa.Extract:
		if call, ok := x.Tuple.(*ssa.Call); ok {
			return c.returnedType(call, x.Index, calls)
		}
	}
	return nil, false
}

func (c *esc) returnedType(call *ssa.Call, k int, calls map[*ssa.Function]bool) (types.Type, bool) {
	fn := call.Call.StaticCallee()
	if fn == nil || call.Call.IsInvoke() || len(fn.Blocks) == 0 || !c.sameUnit(call.Parent(), fn) || !c.bodyLinks(fn) || calls[fn] {
		return nil, false
	}
	if fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
		return nil, false
	}
	calls[fn] = true
	defer delete(calls, fn)
	var out types.Type
	for _, b := range fn.Blocks {
		r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		if !ok {
			continue
		}
		if k >= len(r.Results) {
			return nil, false
		}
		t, nilOnly := c.dynType(r.Results[k], map[ssa.Value]bool{}, calls)
		if nilOnly {
			continue
		}
		if t == nil || (out != nil && !types.Identical(out, t)) {
			return nil, false
		}
		out = t
	}
	return out, out == nil
}
