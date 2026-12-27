package codegen

import (
	"go/token"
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
	return users
}
