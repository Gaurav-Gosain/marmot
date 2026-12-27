package codegen

import (
	"go/token"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// stableUsers selects strong definitions for the instance module. Keep
// entry points and all their transitive callers together: only part zero
// can import bodies from the other part. A callback can move independently
// of its parent. Its signature and free variable accesses are in its text.
func (p *Program) stableUsers(pkg *ssa.Package) map[*ssa.Function]bool {
	users := make(map[*ssa.Function]bool)
	callers := make(map[*ssa.Function][]*ssa.Function)
	var roots []*ssa.Function
	var operands []*ssa.Value
	for _, fn := range p.byPkg[pkg] {
		outer := fn
		for outer.Parent() != nil {
			outer = outer.Parent()
		}
		entry := fn.Parent() == nil && token.IsExported(fn.Name())
		if pkg.Pkg.Name() == "main" {
			entry = fn == pkg.Func("main")
		}
		if entry || outer.Name() == "init" || strings.HasPrefix(outer.Name(), "init#") ||
			outer.Synthetic != "" || p.linkname[outer] != "" || len(fn.Blocks) == 0 {
			roots = append(roots, fn)
			continue
		}
		users[fn] = true
		for _, block := range fn.Blocks {
			for _, inst := range block.Instrs {
				operands = inst.Operands(operands[:0])
				for _, op := range operands {
					if to, ok := (*op).(*ssa.Function); ok && p.owner[to] == pkg {
						callers[to] = append(callers[to], fn)
					}
				}
			}
		}
	}
	for i := 0; i < len(roots); i++ {
		for _, caller := range callers[roots[i]] {
			if users[caller] {
				delete(users, caller)
				roots = append(roots, caller)
			}
		}
	}
	// Keep a small arithmetic leaf beside its only direct callers. Tier
	// zero can then still inline it and fold branches on its result.
	for _, root := range roots {
		for _, block := range root.Blocks {
			for _, inst := range block.Instrs {
				if call, ok := inst.(*ssa.Call); ok {
					fn := call.Call.StaticCallee()
					if users[fn] && p.arithmeticLeaf(fn) && !slices.ContainsFunc(callers[fn], func(c *ssa.Function) bool { return users[c] }) {
						delete(users, fn)
					}
				}
			}
		}
	}
	return users
}

// A conservative subset of the candidates for tier zero leaf inlining.
func (p *Program) arithmeticLeaf(fn *ssa.Function) bool {
	if p.pragmas[fn]&pragmaNoinline != 0 || len(fn.Blocks) != 1 {
		return false
	}
	n := 0
	for _, inst := range fn.Blocks[0].Instrs {
		switch inst.(type) {
		case *ssa.DebugRef:
			continue
		case *ssa.Return, *ssa.BinOp, *ssa.Convert, *ssa.ChangeType:
			n++
		default:
			return false
		}
	}
	return n <= 24
}
