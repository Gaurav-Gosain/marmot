package ssacheck

// Region clones (internal/codegen region.go, MARMOT_REGIONS): a call v = F(args) runs F's
// clone, which allocates in a region the caller frees after the last use of v's graph. The
// root is the call and the instruction after which the region is freed. Two facts make it
// safe (verify/lean/Region.lean, sets C and M):
//
//	cloneable  F's heap objects and the results of cloneable calls (C, with the addresses
//	           of their fields and elements) only reach: loads, comparisons, stores into
//	           a C object, F's return, and arguments that do not escape deeply; values
//	           that may point into the region (M: C plus pointers loaded out of M) obey
//	           the same rules, and a call result with pointers must be in M
//	confined   in the caller, v, addresses derived from it and pointers loaded out of the
//	           graph are used only in the call's block, at or before the free, by loads,
//	           comparisons and deep non-escaping arguments of calls whose results hold
//	           no pointers
//
// This file shares no code with region.go. Deep summaries are the escape summaries with
// the rule that a pointer loaded through the value is the value (escape.go).

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// RegionPlan is one call that runs a region clone: the region is freed after Last.
type RegionPlan struct {
	Call *ssa.Call
	Last ssa.Instruction
}

// RegionCalls checks the region calls of fn. It returns the number checked and a reason for
// each rejected one.
func RegionCalls(fn *ssa.Function, plans []RegionPlan, env *Env) (int, []string) {
	c := &esc{env: env, running: map[sumKey]bool{}}
	var bad []string
	for _, pl := range plans {
		if why := c.regionCall(fn, pl); why != "" {
			bad = append(bad, fmt.Sprintf("%s: region call %s: %s", fn, pl.Call.Name(), why))
		}
	}
	return len(plans), bad
}

func (c *esc) regionCall(fn *ssa.Function, pl RegionPlan) string {
	x := pl.Call
	if x.Parent() != fn || pl.Last == nil || pl.Last.Block() != x.Block() {
		return "the free is not in the call's block"
	}
	callee := x.Call.StaticCallee()
	if callee == nil || x.Call.IsInvoke() || callee == fn {
		return "no static callee other than the function itself"
	}
	if !c.env.Summaries || !c.sameUnit(fn, callee) || !c.bodyLinks(callee) {
		return "the callee's body is not the code this compile links"
	}
	if why := c.cloneable(callee, map[*ssa.Function]bool{}); why != "" {
		return callee.String() + " is not region cloneable: " + why
	}
	return c.confined(x, pl.Last)
}

// confined: every use of the graph v's call returns is in v's block, at or before last.
func (c *esc) confined(v *ssa.Call, last ssa.Instruction) string {
	b := v.Block()
	pos := map[ssa.Instruction]int{}
	for i, in := range b.Instrs {
		pos[in] = i
	}
	end, ok := pos[last]
	if !ok || end < pos[v] {
		return "the free comes before the call"
	}
	seen := map[ssa.Value]bool{}
	work := []ssa.Value{v}
	for len(work) > 0 {
		t := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[t] {
			continue
		}
		seen[t] = true
		for _, r := range *t.Referrers() {
			if _, ok := r.(*ssa.DebugRef); ok {
				continue
			}
			i, ok := pos[r]
			if !ok {
				return fmt.Sprintf("%s is used in another block (%q)", t.Name(), r)
			}
			if i > end {
				return fmt.Sprintf("%s is used after the region is freed (%q)", t.Name(), r)
			}
			switch x := r.(type) {
			case *ssa.FieldAddr, *ssa.IndexAddr:
				work = append(work, x.(ssa.Value))
			case *ssa.Field, *ssa.Index:
				if !noPtr(x.(ssa.Value).Type()) {
					work = append(work, x.(ssa.Value))
				}
			case *ssa.UnOp:
				if x.Op != token.MUL {
					if x.Op == token.NOT || x.Op == token.SUB || x.Op == token.XOR {
						continue
					}
					return fmt.Sprintf("%s used by %q", t.Name(), r)
				}
				if !noPtr(x.Type()) {
					work = append(work, x)
				}
			case *ssa.BinOp:
				switch x.Op {
				case token.EQL, token.NEQ:
				case token.ADD:
					if isString(x.Type()) {
						work = append(work, x) // the runtime may return an operand itself
					}
				default:
					if !noPtr(x.Type()) {
						return fmt.Sprintf("%s used by %q", t.Name(), r)
					}
				}
			case *ssa.Call:
				if why := c.deepArg(x, t); why != "" {
					return why
				}
				if !noPtr(x.Type()) {
					return fmt.Sprintf("%s is an argument of %q, whose result holds pointers", t.Name(), r)
				}
			default:
				return fmt.Sprintf("%s used by %q, which the rule does not allow", t.Name(), r)
			}
		}
	}
	return ""
}

// deepArg: t is only passed to parameters of x's static callee that do not escape deeply.
func (c *esc) deepArg(x *ssa.Call, t ssa.Value) string {
	if x.Call.IsInvoke() {
		return "an argument of an interface call"
	}
	if x.Call.Value == t {
		return "called"
	}
	if b, ok := x.Call.Value.(*ssa.Builtin); ok {
		switch b.Name() {
		case "len", "cap":
			return ""
		}
		return "an argument of builtin " + b.Name()
	}
	callee := x.Call.StaticCallee()
	if callee == nil || len(callee.Blocks) == 0 || !c.sameUnit(x.Parent(), callee) || !c.bodyLinks(callee) {
		return "an argument of a call of unknown code"
	}
	for i, a := range x.Call.Args {
		if a == t && c.deepParamEscapes(callee, i) {
			return fmt.Sprintf("argument %d of %s, which may escape deeply", i, callee)
		}
	}
	return ""
}

func (c *esc) deepParamEscapes(fn *ssa.Function, i int) bool {
	if i >= len(fn.Params) || len(fn.Blocks) == 0 {
		return true
	}
	return c.summary(sumKey{fn, i, noResult, true}, fn.Params[i])
}

// cloneable returns "" when fn is region cloneable. Recursion within one question is
// assumed cloneable, as the compiler assumes it; every function on the cycle is checked.
func (c *esc) cloneable(fn *ssa.Function, visiting map[*ssa.Function]bool) string {
	if visiting[fn] {
		return ""
	}
	visiting[fn] = true
	defer delete(visiting, fn)
	if len(fn.Blocks) == 0 || fn.Recover != nil || len(fn.FreeVars) > 0 {
		return "no body, a recover, or free variables"
	}
	res := fn.Signature.Results()
	if res.Len() != 1 || !pointerShaped(res.At(0).Type()) {
		return "not one pointer result"
	}
	must := map[ssa.Value]bool{}
	may := map[ssa.Value]bool{}
	var work []ssa.Value
	addMay := func(v ssa.Value) {
		if !may[v] {
			may[v] = true
			work = append(work, v)
		}
	}
	allocs := 0
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Alloc:
				if x.Heap {
					must[x] = true
					addMay(x)
					allocs++
				}
			case *ssa.Call:
				g := x.Call.StaticCallee()
				if g == nil || x.Call.IsInvoke() || !pointerShaped(x.Type()) {
					continue
				}
				if g == fn || visiting[g] {
					must[x] = true
					addMay(x)
					continue
				}
				if c.sameUnit(fn, g) && c.bodyLinks(g) && c.cloneable(g, visiting) == "" {
					must[x] = true
					addMay(x)
				}
			case *ssa.Go, *ssa.Defer, *ssa.Select, *ssa.Send:
				return fmt.Sprintf("a %T", in)
			}
		}
	}
	if allocs == 0 {
		return "no allocation"
	}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.FieldAddr:
				addMay(x)
			case *ssa.IndexAddr:
				if _, ok := x.X.Type().Underlying().(*types.Pointer); !ok {
					return "an element of a slice in the graph"
				}
				addMay(x)
			case *ssa.UnOp:
				if x.Op == token.MUL && !noPtr(x.Type()) {
					addMay(x)
				}
			}
		}
	}
	// MUST: the roots and their field and element addresses, never a loaded value.
	for changed := true; changed; {
		changed = false
		for v := range may {
			if must[v] {
				continue
			}
			var base ssa.Value
			switch x := v.(type) {
			case *ssa.FieldAddr:
				base = x.X
			case *ssa.IndexAddr:
				base = x.X
			}
			if base != nil && must[base] {
				must[v], changed = true, true
			}
		}
	}
	for v := range may {
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.DebugRef, *ssa.Return, *ssa.FieldAddr, *ssa.IndexAddr:
			case *ssa.UnOp:
				if x.Op != token.MUL {
					return fmt.Sprintf("%s used by %q", v.Name(), r)
				}
			case *ssa.BinOp:
				if x.Op != token.EQL && x.Op != token.NEQ {
					return fmt.Sprintf("%s used by %q", v.Name(), r)
				}
			case *ssa.Store:
				if x.Val == v && !must[x.Addr] {
					return fmt.Sprintf("%s stored outside the region's objects (%q)", v.Name(), r)
				}
			case *ssa.Call:
				if why := c.deepArg(x, v); why != "" {
					return why
				}
				if !noPtr(x.Type()) && !may[x] {
					return fmt.Sprintf("%s is an argument of %q, whose result holds pointers", v.Name(), r)
				}
			default:
				return fmt.Sprintf("%s used by %q, which the rule does not allow", v.Name(), r)
			}
		}
	}
	return ""
}
