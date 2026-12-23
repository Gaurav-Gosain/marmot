package ssacheck

// Static loads (internal/codegen staticglobal.go, MARMOT_MAPLIT_ALL): in the package
// initializer, a load of a package variable g is replaced by the value of g's one store, so
// "C = _C" and a map literal whose values are such loads become static data. A wrong static
// load gives a value that g does not hold when the load runs: the store had not run yet, or
// something wrote g after it. This checker decides again, on its own rules, that every
// static load reads the value of the one store:
//
//	accept    a load where every rule below holds
//	reject    anything else
//
// The rules, for a load of g (an UnOp * of the Global) that the compiler made static:
//
//	where     the load is in the package initializer of g's package, and g is a variable
//	          of that package that nothing names by symbol (linked)
//	store     the declaring package has exactly one instruction that writes g: a
//	          Store of the whole of g (Addr is g itself), in the same initializer
//	order     the store comes before the load: the same block and an earlier position, or
//	          a block that dominates the load's block
//	once      neither the store's nor the load's block is in a cycle of the initializer, so
//	          the store runs once and nothing runs it again between the two
//	uses      every other use of g in its package is a load (UnOp *) or a
//	          DebugRef: no address of g (or of a part of it) goes anywhere, so no call or
//	          pointer write can change g between the store and the load
//
// The value the compiler folds is the value the store stores; that the folded bytes equal
// that value is the job of the static image code, which the conformance tests cover.

import (
	"fmt"
	"go/token"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// StaticLoads checks loads, the loads of package variables that the compiler replaced by
// static values in init, the package initializer. uses indexes every function of the
// program; linked reports a package variable that something names by symbol. It returns the
// number of loads checked and the reasons for a reject.
func StaticLoads(init *ssa.Function, loads []*ssa.UnOp, uses *GlobalUses, linked func(*ssa.Global) bool) (int, []string) {
	var bad []string
	cyc := cycleBlocks(init)
	for _, ld := range loads {
		if why := staticLoad(init, ld, uses, linked, cyc); why != "" {
			bad = append(bad, fmt.Sprintf("%s: a static load %s, but %s", init, describe(ld), why))
		}
	}
	return len(loads), bad
}

func staticLoad(init *ssa.Function, ld *ssa.UnOp, uses *GlobalUses, linked func(*ssa.Global) bool, cyc map[*ssa.BasicBlock]bool) string {
	g, ok := ld.X.(*ssa.Global)
	if !ok || ld.Op != token.MUL {
		return "it is not a load of a package variable"
	}
	if ld.Parent() != init || init.Pkg == nil || g.Pkg != init.Pkg || init.Name() != "init" || init.Parent() != nil {
		return fmt.Sprintf("it is not in the initializer of %s's package", g.Name())
	}
	if strings.Contains(g.Name(), "$") {
		return g.Name() + " is compiler state"
	}
	if linked != nil && linked(g) {
		return g.Name() + " is named by symbol (linkname)"
	}
	var store *ssa.Store
	for _, u := range uses.uses[g] {
		// A different package naming g imports its declaring package. Its
		// initialization and main run after this initializer. Keep checking
		// synthetic functions without a package and the linkname guard above.
		if u.fn.Pkg != nil && u.fn.Pkg != g.Pkg {
			continue
		}
		switch x := u.in.(type) {
		case *ssa.DebugRef:
			continue
		case *ssa.UnOp:
			if x.Op == token.MUL && x.X == ssa.Value(g) {
				continue
			}
		case *ssa.Store:
			if x.Addr == ssa.Value(g) && x.Val != ssa.Value(g) {
				if store != nil {
					return g.Name() + " is stored twice"
				}
				store = x
				continue
			}
		}
		return fmt.Sprintf("%s has a use that is not a load: %s in %s", g.Name(), describe(u.in), u.fn)
	}
	if store == nil {
		return g.Name() + " has no store"
	}
	if store.Parent() != init {
		return fmt.Sprintf("the store of %s is in %s, not in the initializer", g.Name(), store.Parent())
	}
	sb, lb := store.Block(), ld.Block()
	if cyc[sb] || cyc[lb] {
		return "the store or the load is in a loop of the initializer"
	}
	if sb == lb {
		for _, in := range sb.Instrs {
			if in == ssa.Instruction(store) {
				return ""
			}
			if in == ssa.Instruction(ld) {
				return "the load comes before the store"
			}
		}
		return "the store is not in its block"
	}
	if !sb.Dominates(lb) {
		return "the store does not come before the load on every path"
	}
	return ""
}

// cycleBlocks returns the blocks of fn that lie on a cycle of its control flow graph.
func cycleBlocks(fn *ssa.Function) map[*ssa.BasicBlock]bool {
	out := map[*ssa.BasicBlock]bool{}
	for _, b := range fn.Blocks {
		seen := map[*ssa.BasicBlock]bool{}
		stack := append([]*ssa.BasicBlock(nil), b.Succs...)
		for len(stack) > 0 {
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if x == b {
				out[b] = true
				break
			}
			if seen[x] {
				continue
			}
			seen[x] = true
			stack = append(stack, x.Succs...)
		}
	}
	return out
}
