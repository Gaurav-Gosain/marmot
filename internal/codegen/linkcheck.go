package codegen

import (
	"cmp"
	"errors"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// checkLinknames reports each body-less function whose symbol (its
// //go:linkname target, or its own name when a push defines it) is defined
// in the program with another lowered signature. A target that is not
// defined is not reported here: export data and copied GOROOTs make
// "defined" hard to see, and std's unused pulls of undefined names link. A call through
// the declaration passes its arguments in the declaration's layout and the
// definition reads them in its own, so the mismatch is a silent miscompile:
// ugorji/go/codec pulls runtime.growslice with gc's (oldPtr, newLen, oldCap,
// num, typ) order. gc does not check either; its runtime keeps the
// signatures that pullers use (go.dev/issue/67401). The check compares LLVM
// types, so declarations that differ only in Go types of one layout
// (unsafe.Pointer and *T, int and uintptr) pass.
func (p *Program) checkLinknames() error {
	tm := newTypeMapper(p.opts.Sizes)
	errs, failed := p.redirectGCCompat(tm)
	// Every function the program defines, methods included (byPkg holds
	// the methods of the named types too): goccy/go-json pulls
	// reflect.(*rtype).Kind and 28 more, which a scan of package members
	// alone did not see, so neither their signatures nor their presence
	// were checked.
	defs := map[string]*ssa.Function{}
	for _, pkg := range p.pkgs {
		for _, fn := range p.byPkg[pkg] {
			if fn.TypeParams().Len() == 0 && !p.bodyless(fn) {
				defs[p.computeSymbol(fn)] = fn
			}
		}
	}
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			fn, ok := mem.(*ssa.Function)
			if !ok || !p.bodyless(fn) || failed[fn] {
				continue
			}
			// A pull names its target (//go:linkname local target); a
			// declaration without a directive takes a push's symbol
			// (sync.runtime_Semacquire, defined in runtime).
			sym := p.computeSymbol(fn)
			if _, gcOnly := gcOnlyTargets[sym]; gcOnly && p.outsideStd(fn) {
				// Whether or not marmot defines the name (getg has a Go
				// body or the C core's).
				errs = append(errs, p.errorf(fn.Pos(), "//go:linkname %s %s: %s", fn.Name(), sym, gcLayoutProblem(sym, nil)))
				continue
			}
			def := defs[sym]
			if def == nil || def == fn {
				continue
			}
			if p.outsideStd(fn) {
				if why := gcLayoutProblem(sym, def); why != "" {
					errs = append(errs, p.errorf(fn.Pos(), "//go:linkname %s %s: %s", fn.Name(), sym, why))
					continue
				}
			}
			if a, b := lowered(tm, fn), lowered(tm, def); a != b {
				e := p.errorf(fn.Pos(), "//go:linkname %s %s: the declaration %s%s (%s) does not match the definition %s%s at %s (%s)",
					fn.Name(), sym, fn.Name(), sigString(fn), a, def.Name(), sigString(def), p.fset.Position(def.Pos()), b)
				errs = append(errs, e)
			}
		}
	}
	errs = append(errs, p.checkVarLinknames(tm)...)
	if len(errs) == 0 {
		return nil
	}
	slices.SortFunc(errs, func(a, b *Error) int {
		return cmp.Or(cmp.Compare(a.Pos.Filename, b.Pos.Filename), cmp.Compare(a.Pos.Line, b.Pos.Line), cmp.Compare(a.Msg, b.Msg))
	})
	out := make([]error, len(errs))
	for i, e := range errs {
		out[i] = e
	}
	return errors.Join(out...)
}

// checkVarLinknames reports each variable that a package outside the
// standard library pulls (//go:linkname local target on a var) whose type
// has another memory layout than the variable the program defines under
// that symbol: the puller reads and writes the target's memory in its own
// layout. gc's standard library makes 30 variables linkable
// (tests/std/linknames.txt), such as runtime.zeroVal; before this check a
// pull of one was never compared. A target that is not defined is not
// reported, as for functions.
func (p *Program) checkVarLinknames(tm *typeMapper) []*Error {
	defs := map[string]*ssa.Global{}
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			g, ok := mem.(*ssa.Global)
			if !ok {
				continue
			}
			sym := pkg.Pkg.Path() + "." + g.Name()
			if t, pulled := p.globalLink[g]; pulled && t != sym {
				continue
			}
			defs[sym] = g
		}
	}
	var errs []*Error
	for g, sym := range p.globalLink {
		if len(p.opts.StdPkgs) == 0 || p.opts.StdPkgs[g.Pkg.Pkg.Path()] {
			continue
		}
		def := defs[sym]
		if def == nil || def == g {
			continue
		}
		elem := func(g *ssa.Global) types.Type { return g.Type().(*types.Pointer).Elem() }
		if a, b := tm.memType(elem(g)), tm.memType(elem(def)); a != b {
			errs = append(errs, p.errorf(g.Pos(), "//go:linkname %s %s: the variable %s %s (%s) does not match the definition %s %s at %s (%s)",
				g.Name(), sym, g.Name(), types.TypeString(elem(g), types.RelativeTo(g.Pkg.Pkg)), a,
				def.Name(), types.TypeString(elem(def), types.RelativeTo(def.Pkg.Pkg)), p.fset.Position(def.Pos()), b))
		}
	}
	return errs
}

// lowered is fn's signature as LLVM types: the receiver and the parameters,
// then the result.
func lowered(tm *typeMapper, fn *ssa.Function) string {
	var ps []string
	sig := fn.Signature
	if r := sig.Recv(); r != nil {
		ps = append(ps, tm.valType(r.Type()))
	}
	for v := range sig.Params().Variables() {
		ps = append(ps, tm.valType(v.Type()))
	}
	res := "void"
	if sig.Results().Len() > 0 {
		res = tm.valType(sig.Results())
	}
	return "(" + strings.Join(ps, ", ") + ") -> " + res
}

func sigString(fn *ssa.Function) string {
	return strings.TrimPrefix(types.TypeString(fn.Signature, types.RelativeTo(fn.Pkg.Pkg)), "func")
}

// compatPushes are the symbols marmot pushes only for pullers outside the
// standard library (runtime/linkname_reflect.go, runtime/linkname_compat.go,
// reflect/linkname_compat.go and math/big/arith_marmot.go;
// TestCompatPushesListed keeps them in step).
var compatPushes = map[string]bool{
	"reflect.mapiterinit": true, "reflect.mapiternext": true, "reflect.mapiterkey": true, "reflect.mapiterelem": true,
	"reflect.mapaccess": true, "reflect.mapaccess_faststr": true, "reflect.mapassign": true, "reflect.mapassign0": true,
	"reflect.mapassign_faststr0": true, "reflect.maplen": true, "reflect.typedmemmove": true, "reflect.typedslicecopy": true,
	"reflect.unsafe_New": true, "reflect.unsafe_NewArray": true, "reflect.ifaceE2I": true, "reflect.typedmemclr": true,
	"reflect.makemap": true, "reflect.typelinks": true, "reflect.resolveTypeOff": true,
	// lib/src/reflect/linkname_compat.go (goccy/go-json)
	"reflect.(*rtype).ptrTo": true, "reflect.ifaceIndir": true, "reflect.rtypeOff": true,
	// lib/src/reflect/linkname_compat.go (goarista, fortio)
	"reflect.typesByString": true,
	// lib/src/runtime/linkname_compat.go
	"runtime.noescape": true, "sync.runtime_canSpin": true, "sync.runtime_doSpin": true, "runtime.atomicwb": true,
	"runtime.findfunc": true, "runtime.funcInfo.entry": true, "runtime.funcline1": true, "runtime.newInlineUnwinder": true, "runtime.srcFunc.name": true,
	"reflect.growslice": true, "runtime.stringHash": true, "runtime.add": true, "reflect.add": true,
	// lib/src/math/big/arith_marmot.go (remyoudompheng/bigfft)
	"math/big.addMulVVW": true, "math/big.shlVU": true,
}

// dropUnusedPushes removes from a whole-program build the functions that
// push a compatPushes or gc-compatible (@gccompat) symbol when nothing in
// the program declares it.
// Emitted unused, they are roots that change inlining in -release and data
// in every binary, also when the target package is not in the program
// (sha256 has no reflect). A separate (incremental) build compiles runtime
// once for all programs and keeps them. Other pushes are left as they are.
func (p *Program) dropUnusedPushes() {
	wanted := map[string]bool{}
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			if fn, ok := mem.(*ssa.Function); ok && p.bodyless(fn) {
				wanted[p.computeSymbol(fn)] = true
			}
		}
	}
	drop := map[*ssa.Function]bool{}
	for _, pkg := range p.pkgs {
		for _, fn := range p.byPkg[pkg] {
			sym, ok := p.linkname[fn]
			if ok && (compatPushes[sym] || strings.Contains(sym, gcCompatSuffix)) && !p.bodyless(fn) && !wanted[sym] {
				drop[fn] = true
				if p.droppedPushes == nil {
					p.droppedPushes = map[*ssa.Package][]string{}
				}
				p.droppedPushes[pkg] = append(p.droppedPushes[pkg], sym)
			}
		}
	}
	if len(drop) == 0 {
		return
	}
	dropped := func(fn *ssa.Function) bool {
		for ; fn != nil; fn = fn.Parent() {
			if drop[fn] {
				return true
			}
		}
		return false
	}
	for _, pkg := range p.pkgs {
		fns := p.byPkg[pkg]
		kept := fns[:0]
		for _, fn := range fns {
			if dropped(fn) {
				delete(p.owner, fn)
				continue
			}
			kept = append(kept, fn)
		}
		p.byPkg[pkg] = kept
	}
}
