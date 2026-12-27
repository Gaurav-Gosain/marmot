package codegen

import (
	"encoding/json"
	"sort"

	"golang.org/x/tools/go/ssa"
)

// importedInstance runs only for a shared function with a body. These
// imported instances are linkonce_odr SSA functions.
// Globals, descriptors and private helper data follow the usual helper
// part rules: reference the owner's external symbol or emit a local copy.
func (m *moduleGen) importedInstance(fn *ssa.Function, sym string) bool {
	o := fn.Origin()
	if o == nil || len(fn.TypeArgs()) == 0 || o.Pkg == m.pkg {
		return false
	}
	if o.Pkg == nil || fn.Parent() != nil || len(fn.FreeVars) != 0 || fn.Synthetic == "" {
		m.imports.unsupported = true
		return false
	}
	m.imports.addFunc(sym, fn)
	return true
}

// GenerateInstanceParts tries a second module for imported instances in
// an otherwise unsplit package, optionally including its user helpers.
// Publish both modules only after both pass the checkers.
// Retry the original single module on a reject,
// so withFallback records and disables decisions in the original context.
func (p *Program) GenerateInstanceParts(pkg *ssa.Package, users bool) ([]Module, string, error) {
	defer p.budget.release(p.budget.acquire(p.PackageInstrs(pkg)))
	h := newHelperSet()
	if users {
		h.users = p.stableUsers(pkg)
	}
	first, err := p.generate(pkg, nil, h)
	reason := "the checker rejected the split"
	if err == nil && !h.unsupported {
		if len(h.fns) == 0 && len(h.users) == 0 {
			return []Module{first}, "no imported instances", nil
		}
		sort.Slice(h.fns, func(i, j int) bool { return p.symbol(h.fns[i]) < p.symbol(h.fns[j]) })
		sort.Slice(h.adapters, func(i, j int) bool { return p.symbol(h.adapters[i]) < p.symbol(h.adapters[j]) })
		if extra, err := p.generateHelpers(pkg, h, nil); err == nil {
			if len(h.bases) != 0 {
				bases, err := json.Marshal(h.bases)
				if err != nil {
					return nil, "", err
				}
				first.Text.Prepend(LineBasesHeader + string(bases) + "\n")
			}
			extra.InstancePart = true
			return []Module{first, extra}, "separate module", nil
		}
	} else if h.unsupported {
		reason = "unsupported instance"
	}
	if first.Text != nil {
		first.Spilled("")
	}
	one, err := p.withFallback(func(safe map[string]family) (Module, error) {
		return p.generate(pkg, safe, nil)
	})
	return []Module{one}, reason, err
}
