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
// in the program with another lowered signature. A call through
// the declaration passes its arguments in the declaration's layout and the
// definition reads them in its own, so the mismatch is a silent miscompile:
// ugorji/go/codec pulls runtime.growslice with gc's (oldPtr, newLen, oldCap,
// num, typ) order. gc does not check either; its runtime keeps the
// signatures that pullers use (go.dev/issue/67401). The check compares LLVM
// types, so declarations that differ only in Go types of one layout
// (unsafe.Pointer and *T, int and uintptr) pass.
func (p *Program) checkLinknames() error {
	tm := newTypeMapper(p.opts.Sizes)
	defs := map[string]*ssa.Function{}
	// Symbols declared without a body and without a directive: the C core
	// or assembly provides them under the package's name.
	declared := map[string]bool{}
	byPath := map[string]*ssa.Package{}
	for _, pkg := range p.pkgs {
		byPath[pkg.Pkg.Path()] = pkg
		for _, mem := range pkg.Members {
			fn, ok := mem.(*ssa.Function)
			if !ok {
				continue
			}
			if fn.TypeParams().Len() > 0 {
				declared[p.computeSymbol(fn)] = true // instances carry type arguments
				continue
			}
			if !p.bodyless(fn) {
				defs[p.computeSymbol(fn)] = fn
			} else if _, pull := p.linkname[fn]; !pull {
				declared[p.computeSymbol(fn)] = true
			}
		}
	}
	var errs []*Error
	for _, pkg := range p.pkgs {
		for _, mem := range pkg.Members {
			fn, ok := mem.(*ssa.Function)
			if !ok || !p.bodyless(fn) {
				continue
			}
			// A pull names its target (//go:linkname local target); a
			// declaration without a directive takes a push's symbol
			// (sync.runtime_Semacquire, defined in runtime).
			sym := p.computeSymbol(fn)
			def := defs[sym]
			if def == nil {
				// A pull of a package in the program that has no such
				// function fails at link time with only the symbol; say
				// which declaration wants it.
				if _, pull := p.linkname[fn]; pull && !declared[sym] {
					// A member of that name may itself pull another symbol
					// (marmot's reflect.typedmemmove is runtime.typedmemmove).
					if path, name, ok := splitSymbol(sym); ok && byPath[path] != nil {
						if _, isVar := byPath[path].Members[name].(*ssa.Global); isVar {
							continue
						}
						errs = append(errs, p.errorf(fn.Pos(), "//go:linkname %s %s: marmot's package %s does not define %s", fn.Name(), sym, path, name))
					}
				}
				continue
			}
			if def == fn {
				continue
			}
			if a, b := lowered(tm, fn), lowered(tm, def); a != b {
				e := p.errorf(fn.Pos(), "//go:linkname %s %s: the declaration %s%s (%s) does not match the definition %s%s at %s (%s)",
					fn.Name(), sym, fn.Name(), sigString(fn), a, def.Name(), sigString(def), p.fset.Position(def.Pos()), b)
				errs = append(errs, e)
			}
		}
	}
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

// splitSymbol splits "path.Name" at its last dot. For a method symbol
// (path.T.M, path.(*T).M) the path part names no package of the program,
// and the caller skips it.
func splitSymbol(sym string) (path, name string, ok bool) {
	i := strings.LastIndex(sym, ".")
	if i <= 0 || i == len(sym)-1 {
		return "", "", false
	}
	return sym[:i], sym[i+1:], true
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

// compatPushes are the symbols runtime pushes only for pullers outside the
// standard library (runtime/linkname_reflect.go; TestCompatPushesListed
// keeps the two in step).
var compatPushes = map[string]bool{
	"reflect.mapiterinit": true, "reflect.mapiternext": true, "reflect.mapiterkey": true, "reflect.mapiterelem": true,
	"reflect.mapaccess": true, "reflect.mapaccess_faststr": true, "reflect.mapassign": true, "reflect.mapassign0": true,
	"reflect.mapassign_faststr0": true, "reflect.maplen": true, "reflect.typedmemmove": true, "reflect.typedslicecopy": true,
	"reflect.unsafe_New": true, "reflect.unsafe_NewArray": true, "reflect.ifaceE2I": true,
}

// dropUnusedPushes removes from a whole-program build the functions that
// push a compatPushes symbol when nothing in the program declares it.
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
			if ok && compatPushes[sym] && !p.bodyless(fn) && !wanted[sym] {
				drop[fn] = true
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
