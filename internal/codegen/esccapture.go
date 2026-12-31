package codegen

import (
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// Values stored into captured variables (MARMOT_ESC_CAPTURE, a lifetime
// switch). SSA spills a variable that a closure captures into an Alloc, and a
// parameter that a closure captures is stored into such an Alloc first. A
// store of a value counts as a leak, so a function that captures its func
// parameter in a local closure and only calls that closure (encoding/json's
// marshalEmbeddedFallbackAll and its marshalKey) made every caller's closure,
// and every variable that closure captures, a heap allocation. gc keeps them
// in the frame.
//
// With the switch (on by default), a value stored into a captured variable escapes only if:
// a load of the variable in its own function escapes; a load through a free
// variable that captures it escapes in the closure body (nested captures
// too); or a closure that captures it escapes. Any other use of the variable
// or of such a free variable (its address passed on or stored, a closure of
// unknown code) still counts as a leak. A closure run by go escapes, so the
// variable is never shared with another goroutine.
//
// verify/ssacheck implements the same rule on its own (Env.Capture), so the
// per-compile escape checker has a root for every decision this rule makes.

// capUses are the uses of a captured variable that capturedVar found.
type capUses struct {
	loads    []ssa.Value        // loads of the variable in its own function
	inner    []ssa.Value        // loads through free variables that capture it, in closure bodies
	closures []*ssa.MakeClosure // the closures that capture it, nested ones included
}

// capturedVar returns the uses of the variable that addr points into
// (through field and array element addresses), when at least one closure
// captures the variable and every use of it and of the free variables that
// capture it is a field or element address, a store into it, a load from it,
// a debug reference or a capture by a closure whose body this compile sees.
func (p *Program) capturedVar(addr ssa.Value) (capUses, bool) {
	var root *ssa.Alloc
	for root == nil {
		switch a := addr.(type) {
		case *ssa.Alloc:
			root = a
		case *ssa.FieldAddr:
			addr = a.X
		case *ssa.IndexAddr:
			if _, ok := a.X.Type().Underlying().(*types.Pointer); !ok {
				return capUses{}, false // a slice element: the array may be shared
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
				if !ok || !p.sameUnit(x.Parent(), fn) {
					return capUses{}, false
				}
				u.closures = append(u.closures, x)
				for i, b := range x.Bindings {
					if b == it.v && !seen[fn.FreeVars[i]] {
						seen[fn.FreeVars[i]] = true
						work = append(work, item{fn.FreeVars[i], true})
					}
				}
			default:
				return capUses{}, false
			}
		}
	}
	return u, len(u.closures) > 0
}

// capturedEscapes reports whether a value stored into the captured variable
// whose uses are u may escape. ret applies to loads in the variable's own
// function only: a closure body's return is not its function's return.
func (p *Program) capturedEscapes(q *escQuery, u capUses, seen map[ssa.Value]bool, ret retMode) bool {
	for _, l := range u.loads {
		if optEscapeExt && len(ptrWords(l.Type(), p.opts.Sizes)) == 0 {
			continue
		}
		if p.escapesF(q, l, seen, false, ret) {
			return true
		}
	}
	for _, l := range u.inner {
		if optEscapeExt && len(ptrWords(l.Type(), p.opts.Sizes)) == 0 {
			continue
		}
		if p.escapesF(q, l, seen, false, retNone) {
			return true
		}
	}
	for _, mc := range u.closures {
		if p.escapesF(q, mc, seen, false, retNone) {
			return true
		}
	}
	return false
}
