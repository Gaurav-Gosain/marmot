package ssacheck

// Captures by value (internal/codegen escape.go byValueFreeVars, MARMOT_BYVALUE): a closure
// gets a copy of a captured variable instead of its address, as gc does for a variable that
// does not change after the capture. The copy is made when the closure is made, so it is
// right when:
//
//	settled   no store to the variable runs after the MakeClosure unless the variable is
//	          made again first (a fresh one per loop iteration), and nothing but loads,
//	          stores of other values and closures that only load it uses its address
//	read-only the closure body only loads through the free variable
//
// With the copy, the closure holds no pointer to the variable: the escape rules count the
// capture as a load (escape.go).

import (
	"fmt"
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// ByValueCaptures checks the captures by value of the closures fn makes. It returns the
// number checked and a reason for each rejected one.
func ByValueCaptures(fn *ssa.Function, env *Env) (int, []string) {
	if env.ByValue == nil {
		return 0, nil
	}
	var bad []string
	n := 0
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			mc, ok := in.(*ssa.MakeClosure)
			if !ok {
				continue
			}
			body, ok := mc.Fn.(*ssa.Function)
			if !ok {
				continue
			}
			byv := env.ByValue(body)
			for i, bnd := range mc.Bindings {
				if !byv[i] {
					continue
				}
				n++
				if why := byValueOK(mc, body, i, bnd); why != "" {
					bad = append(bad, fmt.Sprintf("%s: %s captures %s by value, but %s", fn, body, bnd.Name(), why))
				}
			}
		}
	}
	return n, bad
}

// readOnly: a closure body only loads through its free variable fv.
func readOnly(fv *ssa.FreeVar) string {
	for _, r := range *fv.Referrers() {
		if u, ok := r.(*ssa.UnOp); ok && u.Op == token.MUL {
			continue
		}
		if _, ok := r.(*ssa.DebugRef); !ok {
			return fmt.Sprintf("the body uses its address (%q)", r)
		}
	}
	return ""
}

func byValueOK(mc *ssa.MakeClosure, body *ssa.Function, i int, bnd ssa.Value) string {
	a, ok := bnd.(*ssa.Alloc)
	if !ok {
		return "it is not a variable"
	}
	if why := readOnly(body.FreeVars[i]); why != "" {
		return why
	}
	stores := map[ssa.Instruction]bool{}
	for _, r := range *a.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return fmt.Sprintf("its address reaches %q", r)
			}
		case *ssa.Store:
			if x.Addr != ssa.Value(a) || x.Val == ssa.Value(a) {
				return fmt.Sprintf("its address is stored (%q)", r)
			}
			stores[x] = true
		case *ssa.MakeClosure:
			other, ok := x.Fn.(*ssa.Function)
			if !ok {
				return fmt.Sprintf("another closure captures it (%q), which may write it", r)
			}
			for k, bound := range x.Bindings {
				if bound != bnd {
					continue
				}
				if why := readOnly(other.FreeVars[k]); why != "" {
					return fmt.Sprintf("another closure captures it (%q), and %s", r, why)
				}
			}
		default:
			return fmt.Sprintf("its address reaches %q", r)
		}
	}
	// Every path from the MakeClosure: a store before the Alloc runs again writes the
	// variable the closure copied.
	var scan func(b *ssa.BasicBlock, from int) string
	seen := map[*ssa.BasicBlock]bool{}
	scan = func(b *ssa.BasicBlock, from int) string {
		for _, in := range b.Instrs[from:] {
			if in == ssa.Instruction(a) {
				return ""
			}
			if stores[in] {
				return fmt.Sprintf("%q runs after the closure is made", in)
			}
		}
		for _, s := range b.Succs {
			if !seen[s] {
				seen[s] = true
				if why := scan(s, 0); why != "" {
					return why
				}
			}
		}
		return ""
	}
	mb := mc.Block()
	for k, in := range mb.Instrs {
		if in == ssa.Instruction(mc) {
			return scan(mb, k+1)
		}
	}
	return "the closure is not in its block"
}
