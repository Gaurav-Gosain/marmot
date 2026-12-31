package ssacheck

// Frame regions (internal/codegen frameregion.go, MARMOT_FRAME_REGIONS): a call F(.., a, ..)
// whose argument a points into a frame object A runs F's region clone with a region that
// the caller frees at every return, and that the collector does not scan. The root is the
// call and the argument. It is safe when:
//
//	frame      a is A or a field address of A, and A is a frame variable or a stack decision
//	           (which Escape checks as its own root)
//	deep       nothing loaded out of A, at any depth, leaves the caller (deep summaries)
//	param      F is region-parametric in that parameter: F's objects (OBJ) and the pointers
//	           loaded out of them (RVAL) are stored only into OBJ memory or the memory behind
//	           the parameter (PARAM), which receives only non-pointers, nil, RVAL or pointers
//	           loaded from PARAM memory; OBJ memory receives only non-pointers, nil or RVAL
//	           (no heap pointer in an unscanned region); no aggregate holding pointers is
//	           loaded from either; OBJ and RVAL values leave only by loads, address steps,
//	           comparisons and deep non-escaping arguments through which the callee stores
//	           no pointer
//
// This file shares no code with frameregion.go.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// FrameCall is a call that passes the frame region for argument Arg.
type FrameCall struct {
	Call *ssa.Call
	Arg  int
}

// FrameRegionCalls checks the frame region calls of fn. It returns the number checked and a
// reason for each rejected one.
func FrameRegionCalls(fn *ssa.Function, calls []FrameCall, stack map[ssa.Value]bool, env *Env) (int, []string) {
	c := &esc{env: env, running: map[sumKey]bool{}}
	var bad []string
	for _, fc := range calls {
		if why := c.frameCall(fn, fc, stack); why != "" {
			bad = append(bad, fmt.Sprintf("%s: frame region call %s: %s", fn, fc.Call.Name(), why))
		}
	}
	return len(calls), bad
}

func (c *esc) frameCall(fn *ssa.Function, fc FrameCall, stack map[ssa.Value]bool) string {
	x := fc.Call
	if x.Parent() != fn || x.Call.IsInvoke() || fc.Arg < 0 || fc.Arg >= len(x.Call.Args) {
		return "not a static call with that argument"
	}
	callee := x.Call.StaticCallee()
	if callee == nil || callee == fn || !c.env.Summaries || !c.sameUnit(fn, callee) || !c.bodyLinks(callee) {
		return "no static callee whose body this compile links"
	}
	a := x.Call.Args[fc.Arg]
	for {
		fa, ok := a.(*ssa.FieldAddr)
		if !ok {
			break
		}
		a = fa.X
	}
	A, ok := a.(*ssa.Alloc)
	if !ok || A.Parent() != fn || (A.Heap && !stack[A]) {
		return "the argument does not point into a frame object"
	}
	c.deep = true
	why := c.leaks(A, false, noResult)
	c.deep = false
	if why != "" {
		return "the frame object escapes deeply: " + why
	}
	if why := c.regionParam(callee, fc.Arg); why != "" {
		return fmt.Sprintf("%s is not region-parametric in parameter %d: %s", callee, fc.Arg, why)
	}
	return ""
}

func (c *esc) regionParam(fn *ssa.Function, pi int) string {
	if len(fn.Blocks) == 0 || fn.Recover != nil || len(fn.FreeVars) > 0 || pi >= len(fn.Params) {
		return "no body, a recover, free variables, or no such parameter"
	}
	param := map[ssa.Value]bool{fn.Params[pi]: true}
	obj := map[ssa.Value]bool{}
	rval := map[ssa.Value]bool{}
	fromParam := map[ssa.Value]bool{}
	allocs := 0
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Alloc:
				if x.Heap {
					obj[x], rval[x] = true, true
					allocs++
				}
			case *ssa.Go, *ssa.Defer, *ssa.Select:
				return fmt.Sprintf("a %T", in)
			}
		}
	}
	if allocs == 0 {
		return "no allocation"
	}
	ptrBase := func(x *ssa.IndexAddr) bool {
		_, ok := x.X.Type().Underlying().(*types.Pointer)
		return ok
	}
	for changed := true; changed; {
		changed = false
		set := func(m map[ssa.Value]bool, v ssa.Value) {
			if !m[v] {
				m[v], changed = true, true
			}
		}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				var base ssa.Value
				switch x := in.(type) {
				case *ssa.FieldAddr:
					base = x.X
				case *ssa.IndexAddr:
					if ptrBase(x) {
						base = x.X
					}
				case *ssa.UnOp:
					if x.Op == token.MUL && pointerShaped(x.Type()) {
						if obj[x.X] {
							set(rval, x)
							set(obj, x)
						} else if param[x.X] {
							set(fromParam, x)
						}
					}
				}
				if base != nil {
					v := in.(ssa.Value)
					if param[base] {
						set(param, v)
					}
					if obj[base] {
						set(obj, v)
					}
				}
			}
		}
	}
	free := func(v ssa.Value) bool {
		if noPtr(v.Type()) {
			return true
		}
		k, ok := v.(*ssa.Const)
		return ok && k.IsNil()
	}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Store:
				switch {
				case obj[x.Addr]:
					if !free(x.Val) && !rval[x.Val] {
						return fmt.Sprintf("%q stores a pointer that is not a region pointer into a region object", in)
					}
				case param[x.Addr]:
					if !free(x.Val) && !rval[x.Val] && !fromParam[x.Val] {
						return fmt.Sprintf("%q stores a heap pointer into the parameter's memory", in)
					}
				default:
					if rval[x.Val] || obj[x.Val] {
						return fmt.Sprintf("%q stores a region pointer outside the region and the parameter", in)
					}
				}
			case *ssa.UnOp:
				if x.Op == token.MUL && (obj[x.X] || param[x.X]) && !noPtr(x.Type()) && !pointerShaped(x.Type()) {
					return fmt.Sprintf("%q loads an aggregate holding pointers", in)
				}
			}
		}
	}
	for _, set := range []map[ssa.Value]bool{rval, obj} {
		for v := range set {
			if why := c.regionValueLeaks(v, map[ssa.Value]bool{}); why != "" {
				return why
			}
		}
	}
	return ""
}

func (c *esc) regionValueLeaks(v ssa.Value, seen map[ssa.Value]bool) string {
	if seen[v] {
		return ""
	}
	seen[v] = true
	for _, r := range *v.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef, *ssa.Store, *ssa.FieldAddr, *ssa.IndexAddr:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return fmt.Sprintf("region value %s used by %q", v.Name(), r)
			}
		case *ssa.BinOp:
			switch x.Op {
			case token.EQL, token.NEQ:
			case token.ADD:
				if isString(x.Type()) {
					if why := c.regionValueLeaks(x, seen); why != "" {
						return why
					}
				}
			default:
				if !noPtr(x.Type()) {
					return fmt.Sprintf("region value %s used by %q", v.Name(), r)
				}
			}
		case *ssa.Call:
			if why := c.deepArg(x, v); why != "" {
				return "region value " + v.Name() + ": " + why
			}
			callee := x.Call.StaticCallee()
			for k, a := range x.Call.Args {
				if a == v && callee != nil && !c.noPtrStore(callee, k, map[*ssa.Function]bool{}) {
					return fmt.Sprintf("region value %s: %s may store a pointer through argument %d (the region is not scanned)", v.Name(), callee, k)
				}
			}
			if !noPtr(x.Type()) {
				return fmt.Sprintf("region value %s is an argument of %q, whose result holds pointers", v.Name(), r)
			}
		default:
			return fmt.Sprintf("region value %s used by %q, which the rule does not allow", v.Name(), r)
		}
	}
	return ""
}

// noPtrStore: fn stores no pointer other than nil into memory reached from parameter i.
// Recursion assumes it does (a pessimistic answer: rejects, never accepts wrongly).
func (c *esc) noPtrStore(fn *ssa.Function, i int, visiting map[*ssa.Function]bool) bool {
	if len(fn.Blocks) == 0 || i >= len(fn.Params) || visiting[fn] {
		return false
	}
	visiting[fn] = true
	defer delete(visiting, fn)
	return c.noPtrStoreThrough(fn.Params[i], map[ssa.Value]bool{}, visiting)
}

func (c *esc) noPtrStoreThrough(v ssa.Value, seen map[ssa.Value]bool, visiting map[*ssa.Function]bool) bool {
	if seen[v] {
		return true
	}
	seen[v] = true
	for _, r := range *v.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef, *ssa.BinOp:
		case *ssa.FieldAddr, *ssa.IndexAddr:
			if !c.noPtrStoreThrough(x.(ssa.Value), seen, visiting) {
				return false
			}
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
			if !noPtr(x.Type()) && !c.noPtrStoreThrough(x, seen, visiting) {
				return false
			}
		case *ssa.Store:
			if x.Val == v {
				return false
			}
			if !noPtr(x.Val.Type()) {
				if k, ok := x.Val.(*ssa.Const); !ok || !k.IsNil() {
					return false
				}
			}
		case *ssa.Call:
			g := x.Call.StaticCallee()
			if g == nil || x.Call.IsInvoke() {
				return false
			}
			for k, a := range x.Call.Args {
				if a == v && !c.noPtrStore(g, k, visiting) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}
