package codegen

import (
	"fmt"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// gc-compatible runtime functions (runtime/gccompat.go). A package outside
// the standard library that pulls a runtime function was written against
// gc's runtime: its signature and, for an iterator, the buffer it passes
// are gc's. marmot keeps its own functions under those names (generated
// code and the backend call them), and defines the gc versions under
// "<target>@gccompat[N]" pushes. Such a pull is sent to the version whose
// lowered signature it has; with none, the build fails (it never falls back
// to marmot's function). The table comes from the push directives, which a
// package loaded from export data keeps in its facts. The traceback table
// drops the @ suffix (marmot-pcln gcName), so frames print the gc name.

const gcCompatSuffix = "@gccompat"

// outsideStd reports whether fn's package is known to be outside the
// standard library (lib/src included in it). Without the list (unit
// tests) nothing is outside.
func (p *Program) outsideStd(fn *ssa.Function) bool {
	return len(p.opts.StdPkgs) > 0 && fn.Pkg != nil && !p.opts.StdPkgs[fn.Pkg.Pkg.Path()]
}

// redirectGCCompat points each pull from outside the standard library
// whose target has gc-compatible versions at the one with its signature.
// It returns the errors and the pulls that had them: the other checks skip
// those (one error per pull).
func (p *Program) redirectGCCompat(tm *typeMapper) ([]*Error, map[*ssa.Function]bool) {
	failed := map[*ssa.Function]bool{}
	compat := map[string][]*ssa.Function{}
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			fn, ok := mem.(*ssa.Function)
			if !ok || p.bodyless(fn) {
				continue
			}
			if sym, ok := p.linkname[fn]; ok {
				if i := strings.Index(sym, gcCompatSuffix); i > 0 {
					compat[sym[:i]] = append(compat[sym[:i]], fn)
				}
			}
		}
	}
	for _, cs := range compat {
		slices.SortFunc(cs, func(a, b *ssa.Function) int { return strings.Compare(p.linkname[a], p.linkname[b]) })
	}
	var errs []*Error
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			fn, ok := mem.(*ssa.Function)
			if !ok || !p.bodyless(fn) || !p.outsideStd(fn) {
				continue
			}
			target, ok := p.linkname[fn]
			cs := compat[target]
			if !ok || len(cs) == 0 {
				continue
			}
			want := lowered(tm, fn)
			var pick *ssa.Function
			var have []string
			for _, c := range cs {
				l := lowered(tm, c)
				if l == want {
					pick = c
					break
				}
				have = append(have, sigString(c)+" ("+l+")")
			}
			if pick == nil {
				errs = append(errs, p.errorf(fn.Pos(), "//go:linkname %s %s: the declaration %s%s (%s) matches none of marmot's gc-compatible %s: %s",
					fn.Name(), target, fn.Name(), sigString(fn), want, target, strings.Join(have, "; ")))
				failed[fn] = true
				continue
			}
			p.linkname[fn] = p.linkname[pick]
			p.syms.Delete(fn)
		}
	}
	return errs, failed
}

// ownedRuntimeTypes are runtime structs a pull may take or return
// pointers to: objects a caller only receives from the runtime and passes
// back, and the value headers whose layout is gc's (interfaces, slices,
// strings). Any other runtime struct behind a pointer is a buffer in the
// caller's layout, which is gc's (sudog, waitq, _defer and _panic too:
// nothing stops a caller from allocating one).
var ownedRuntimeTypes = map[string]bool{
	"_type": true, "maptype": true, "chantype": true, "slicetype": true, "ptrtype": true, "interfacetype": true,
	"functype": true, "structtype": true, "arraytype": true, "hmap": true, "hchan": true, "itab": true, "m": true,
	"eface": true, "iface": true, "slice": true, "stringStruct": true,
}

// gcOnlyTargets are targets whose result only means something in gc's
// runtime, with the reason a pull of one from outside the standard library
// is refused, whether or not marmot defines the name. gomonkey resolves
// method and name offsets in gc's type descriptors (its uncommon type's
// method table); marmot's descriptors hold neither.
var gcOnlyTargets = map[string]string{
	"runtime.getg":           "marmot's g is not gc's g: code that reads gc's g fields (goroutine ids) cannot run on marmot",
	"reflect.resolveNameOff": "it resolves a name offset in gc's type descriptors, and marmot's descriptors have no name offsets (they hold strings)",
	"reflect.resolveTextOff": "it resolves a method's code offset in gc's type descriptors, and marmot's descriptors have no text offsets",
}

// gcLayoutProblem returns why a pull from outside the standard library
// cannot use def, marmot's runtime function: it passes or returns a
// runtime struct the caller lays out as gc does (mapiterinit's hiter: the
// caller's buffer is gc's, marmot's iterator is larger), or it is
// runtime.getg (callers read gc's g fields; def may be nil). "" if
// neither.
func gcLayoutProblem(sym string, def *ssa.Function) string {
	if why, ok := gcOnlyTargets[sym]; ok {
		return why
	}
	path := ""
	if def != nil && def.Pkg != nil {
		path = def.Pkg.Pkg.Path()
	}
	if path != "runtime" && !strings.HasPrefix(path, "internal/runtime/") {
		return ""
	}
	buffer := func(t types.Type) string {
		ptr, ok := types.Unalias(t).Underlying().(*types.Pointer)
		if !ok {
			return ""
		}
		named, ok := types.Unalias(ptr.Elem()).(*types.Named)
		if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != path {
			return ""
		}
		if _, isStruct := named.Underlying().(*types.Struct); !isStruct || ownedRuntimeTypes[named.Obj().Name()] {
			return ""
		}
		return named.Obj().Name()
	}
	sig := def.Signature
	for v := range sig.Params().Variables() {
		if n := buffer(v.Type()); n != "" {
			return fmt.Sprintf("the caller passes a *%s in gc's layout, and marmot's %s is laid out differently; marmot has no gc-compatible %s", n, n, sym)
		}
	}
	for v := range sig.Results().Variables() {
		if n := buffer(v.Type()); n != "" {
			return fmt.Sprintf("%s returns a *%s that the caller reads in gc's layout, and marmot's %s is laid out differently; marmot has no gc-compatible %s", sym, n, n, sym)
		}
	}
	return ""
}
