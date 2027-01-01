package codegen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/token"
	"go/types"
	"iter"
	"os"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Method pruning, like the gc linker's dead code elimination: a method's
// code is referenced from method tables and itabs only if some interface
// method call in the program uses its name and signature. Other entries
// are nil, so the method can be dead stripped. The analysis over-approximates
// (it scans every function the program could compile), which is safe.

// methodKey identifies a method by name and signature, as interface method
// calls and itab construction match them.
func (p *Program) methodKey(fn *types.Func) string {
	return methodName(fn) + p.canonical(stripRecv(fn.Type().(*types.Signature)))
}

// computeUsedMethods finds, by reachability from the program's roots, the
// interface method calls (name and signature) and the types whose values
// can be held in interfaces. Method code is kept for the pairs of both.
func (p *Program) computeUsedMethods() {
	p.punned = map[string]bool{}
	p.localPun = map[ssa.Value]bool{}
	p.globalRead = map[*ssa.Global]bool{}
	p.liveFuncs = nil
	used := map[string]bool{}
	ifaceTypes := map[string]bool{}
	var ifaceList []types.Type
	seen := map[*ssa.Function]bool{}
	var queue []*ssa.Function
	push := func(fn *ssa.Function) {
		if fn != nil && !seen[fn] {
			seen[fn] = true
			queue = append(queue, fn)
			p.liveFuncs = append(p.liveFuncs, fn)
			// Reflect method lookups, also when reached through the
			// reflect.Type interface, need every exported method.
			if p.isReflectMethodLookup(fn) {
				p.keepExported = true
			}
			if isReflectSigOp(fn) {
				p.sigOps = true
			}
		}
	}
	// Roots: main, package initializers, the runtime (called by generated
	// code and the C core), functions named by //go:linkname, and
	// //go:wasmexport functions (the host calls them; methods reached only
	// from an export were dropped from the itabs of -release builds).
	remote := map[string]bool{}
	for _, v := range p.linkname {
		remote[v] = true
	}
	for _, pkg := range p.pkgs {
		path := pkg.Pkg.Path()
		rootPkg := path == "runtime" || strings.HasPrefix(path, "internal/runtime/")
		for _, fn := range p.byPkg[pkg] {
			_, pushed := p.linkname[fn]
			if rootPkg || pushed || remote[p.symbol(fn)] || fn.Name() == "main" && path == p.mainPath ||
				fn.Synthetic == "package initializer" || strings.HasPrefix(fn.Name(), "init#") ||
				p.wasmExports[fn] != (wasmExportDirective{}) {
				push(fn)
			}
		}
	}
	// With MARMOT_CLOSURE_SIGS=1 the closure leaves out the parameter and
	// result types of func types until reflect can take a func type apart
	// or call through one (sigWalk); then the deferred signatures go in.
	lazySigs := os.Getenv("MARMOT_CLOSURE_SIGS") == "1"
	var deferred []*types.Signature
	sigWalk := func() bool { return !lazySigs || p.reflectCall || p.sigOps }
	deferSig := func(s *types.Signature) bool {
		if sigWalk() {
			return false
		}
		deferred = append(deferred, s)
		return true
	}
	addIface := func(t types.Type) {
		ifaceList = append(ifaceList, p.typeClosure(t, ifaceTypes, deferSig)...)
	}
	var ops []*ssa.Value
	var converted []types.Type
	scan := func(fn *ssa.Function) {
		for _, a := range fn.AnonFuncs {
			push(a)
		}
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				if c, ok := instr.(ssa.CallInstruction); ok {
					cc := c.Common()
					if cc.IsInvoke() {
						used[p.methodKey(cc.Method)] = true
						if m := cc.Method; (m.Name() == "In" || m.Name() == "Out") && m.Pkg() != nil && m.Pkg().Path() == "reflect" {
							p.sigOps = true // reflect.Type.In or Out
						}
					}
					if callee := cc.StaticCallee(); callee != nil {
						if callee.Pkg != nil && callee.Pkg.Pkg.Path() == "reflect" && callee.Name() == "NewAt" {
							p.punAll = true // pointers of any type to arbitrary memory
						}
						if p.isReflectMethodLookup(callee) {
							p.keepExported = true
						}
						if callee.Pkg != nil && callee.Pkg.Pkg.Path() == "reflect" &&
							(callee.Name() == "Call" || callee.Name() == "CallSlice") {
							p.reflectCall = true
						}
					}
				}
				if mi, ok := instr.(*ssa.MakeInterface); ok {
					addIface(mi.X.Type())
					converted = append(converted, mi.X.Type())
				}
				if cv, ok := instr.(*ssa.Convert); ok && isUnsafePointer(cv.X.Type()) {
					if pt, ok := cv.Type().Underlying().(*types.Pointer); ok {
						if onlyDereferenced(cv) {
							p.localPun[cv] = true // *(*T)(unsafe.Pointer(q)): only these accesses
						} else {
							p.addPunned(pt.Elem())
						}
					}
				}
				ops = instr.Operands(ops[:0])
				for _, o := range ops {
					if o == nil {
						continue
					}
					switch x := (*o).(type) {
					case *ssa.Function:
						push(x)
					case *ssa.Global:
						if !isInitWrite(fn, instr, x) {
							p.globalRead[x] = true
						}
					}
				}
			}
		}
	}
	// Fixpoint: reachable code adds used methods and interface types, whose
	// live methods are reachable code.
	done := 0
	for {
		for len(queue) > 0 {
			fn := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			scan(fn)
		}
		for ; done < len(ifaceList); done++ {
			t := ifaceList[done]
			if _, ok := t.Underlying().(*types.Interface); ok {
				continue
			}
			mset := p.prog.MethodSets.MethodSet(t)
			for method := range mset.Methods() {
				if isGenericMethod(method) {
					continue
				}
				m := method.Obj().(*types.Func)
				if used[p.methodKey(m)] || p.keepExported && m.Exported() {
					push(p.prog.MethodValue(method))
				}
			}
		}
		if len(deferred) > 0 && sigWalk() {
			// reflect became able to take func types apart: the signatures
			// left out so far go into the closure.
			for _, s := range deferred {
				for v := range s.Params().Variables() {
					addIface(v.Type())
				}
				for v := range s.Results().Variables() {
					addIface(v.Type())
				}
			}
			deferred = nil
			continue
		}
		if len(queue) == 0 {
			// New used names may enable methods of types already processed.
			before := len(seen)
			for _, t := range ifaceList {
				if _, ok := t.Underlying().(*types.Interface); ok {
					continue
				}
				mset := p.prog.MethodSets.MethodSet(t)
				for method := range mset.Methods() {
					if isGenericMethod(method) {
						continue
					}
					m := method.Obj().(*types.Func)
					if used[p.methodKey(m)] || p.keepExported && m.Exported() {
						push(p.prog.MethodValue(method))
					}
				}
			}
			if len(seen) == before {
				break
			}
		}
	}
	p.usedMethods = used
	p.ifaceTypes = ifaceTypes
	p.ifaceTypeList = converted
	p.implCache = map[string][]types.Type{}
	keys := make([]string, 0, len(used))
	for k := range used {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
	}
	if p.keepExported {
		h.Write([]byte("keepExported"))
	}
	if p.reflectCall {
		h.Write([]byte("reflectCall"))
	}
	if p.sigOps {
		h.Write([]byte("sigOps"))
	}
	if p.hasReflect {
		// Modules list their type descriptors for reflect only then
		// (emitTypelinks).
		h.Write([]byte("hasReflect"))
	}
	pkeys := make([]string, 0, len(p.punned))
	for k := range p.punned {
		pkeys = append(pkeys, k)
	}
	sort.Strings(pkeys)
	fmt.Fprintf(h, "punAll=%v %s\n", p.punAll, strings.Join(pkeys, ";"))
	tkeys := make([]string, 0, len(ifaceTypes))
	for k := range ifaceTypes {
		tkeys = append(tkeys, k)
	}
	sort.Strings(tkeys)
	for _, k := range tkeys {
		h.Write([]byte(k))
		h.Write([]byte{1})
	}
	p.usedMethodsHash = hex.EncodeToString(h.Sum(nil))[:16]
}

// isReflectMethodLookup reports whether fn looks up methods by index or
// name through reflect, which needs every exported method.
func (p *Program) isReflectMethodLookup(fn *ssa.Function) bool {
	if fn.Pkg == nil || fn.Pkg.Pkg.Path() != "reflect" {
		return false
	}
	switch fn.Name() {
	case "Method", "MethodByName":
		return true
	}
	return false
}

// isReflectSigOp reports whether fn takes a func type apart (reflect's
// Type.In and Out) or makes values of a func type's parameter types
// (MakeFunc). Only then can reflect make a value whose type it found
// through a func signature (Value.Call is reflectCall).
func isReflectSigOp(fn *ssa.Function) bool {
	if fn.Pkg == nil || fn.Pkg.Pkg.Path() != "reflect" {
		return false
	}
	switch fn.Name() {
	case "In", "Out":
		return fn.Signature.Recv() != nil
	case "MakeFunc":
		return fn.Signature.Recv() == nil
	}
	return false
}

// typeClosure adds t and every type reflect can reach from it (elements,
// fields, pointers, signatures) to set, returning the newly added types.
// Like gc's UsedInIface marking, only these types need method code.
// deferSig(s) true leaves out the parameter and result types of the func
// type s: the caller adds them later (MARMOT_CLOSURE_SIGS).
func (p *Program) typeClosure(root types.Type, set map[string]bool, deferSig func(*types.Signature) bool) []types.Type {
	var added, stack []types.Type
	add := func(t types.Type) {
		t = types.Unalias(t)
		k := p.canonical(t)
		if !set[k] {
			set[k] = true
			stack = append(stack, t)
			added = append(added, t)
		}
	}
	add(root)
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		_, isNamed := t.(*types.Named)
		if isNamed || p.prog.MethodSets.MethodSet(t).Len() > 0 {
			if _, isPtr := t.Underlying().(*types.Pointer); !isPtr {
				add(types.NewPointer(t)) // ptrToThis: reflect.New, Addr
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			add(u.Elem())
		case *types.Slice:
			add(u.Elem())
		case *types.Array:
			add(u.Elem())
		case *types.Chan:
			add(u.Elem())
		case *types.Map:
			add(u.Key())
			add(u.Elem())
		case *types.Struct:
			for field := range u.Fields() {
				add(field.Type())
			}
		case *types.Signature:
			if deferSig(u) {
				break
			}
			for v := range u.Params().Variables() {
				add(v.Type())
			}
			for v := range u.Results().Variables() {
				add(v.Type())
			}
		}
		if p.keepExported {
			mset := p.prog.MethodSets.MethodSet(t)
			for method := range mset.Methods() {
				if !isGenericMethod(method) {
					add(stripRecv(method.Obj().Type().(*types.Signature)))
				}
			}
		}
	}
	return added
}

// methodLive reports whether the code of method fn of type t must be kept.
func (p *Program) methodLive(fn *types.Func, t types.Type) bool {
	if p.usedMethods == nil {
		return true
	}
	if t != nil && !p.ifaceTypes[p.canonical(types.Unalias(t))] {
		return false // values of t never reach an interface
	}
	if p.keepExported && fn.Exported() {
		return true
	}
	return p.usedMethods[p.methodKey(fn)]
}

// isInitWrite reports whether the use of global g by instr in fn only
// writes g: a store in g's package initializer, directly or through field
// and element addresses that are only stored to.
func isInitWrite(fn *ssa.Function, instr ssa.Instruction, g *ssa.Global) bool {
	if fn.Synthetic != "package initializer" || fn.Pkg != g.Pkg {
		return false
	}
	var onlyStores func(v ssa.Value) bool
	onlyStores = func(v ssa.Value) bool {
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.Store:
				if x.Addr != v {
					return false
				}
			case *ssa.FieldAddr:
				if !onlyStores(x) {
					return false
				}
			case *ssa.IndexAddr:
				if !onlyStores(x) {
					return false
				}
			case *ssa.DebugRef:
			default:
				return false
			}
		}
		return true
	}
	switch x := instr.(type) {
	case *ssa.Store:
		return x.Addr == ssa.Value(g)
	case *ssa.FieldAddr:
		return onlyStores(x)
	case *ssa.IndexAddr:
		return onlyStores(x)
	}
	return false
}

// globalDead reports whether package variable g is never read by the
// program, so its initialization can be dropped when it has no side effects.
func (p *Program) globalDead(g *ssa.Global) bool {
	if p.globalRead == nil || p.globalRead[g] || strings.Contains(g.Name(), "$") {
		return false
	}
	if p.linknamed(g) {
		return false // referenced by symbol name elsewhere
	}
	return true
}

// linknamed reports whether a //go:linkname names package variable g: its
// own directive, or another package's pull of its symbol. A pull names the
// symbol, which for the main package is main.X, not the import path
// (TestDeadInitLinknamePull).
func (p *Program) linknamed(g *ssa.Global) bool {
	if p.varLinkname[g.Pkg.Pkg.Path()+"."+g.Name()] || p.varLinkname[rtPath(g.Pkg.Pkg)+"."+g.Name()] {
		return true
	}
	t, ok := p.globalLink[g]
	return ok && p.varLinkname[t]
}

// PackageKey returns the whole-program facts that the module of pkg depends
// on beyond its own sources and dependencies: method pruning, the set of
// its package variables whose initialization is dropped, and the
// compatibility pushes of pkg that dropUnusedPushes removed.
func (p *Program) PackageKey(pkg *ssa.Package) string {
	var dead []string
	for name, m := range pkg.Members {
		if g, ok := m.(*ssa.Global); ok && p.globalDead(g) {
			dead = append(dead, name)
		}
	}
	sort.Strings(dead)
	key := p.usedMethodsHash + "|" + strings.Join(dead, ",")
	if d := p.droppedPushes[pkg]; len(d) > 0 {
		// The package's object lacks these pushes: a program that pulls one
		// must not reuse it (linkname_add after a program without the pull
		// linked against a runtime with no runtime.add).
		d = slices.Sorted(slices.Values(d))
		key += "|dropped " + strings.Join(d, ",")
	}
	return key
}

// implementers returns the concrete types converted to interfaces by
// reachable code that implement interface type iface, in a stable order.
// ok is false when there are more than max. Used for guarded
// devirtualization only: values made by reflect fall back to dispatch.
func (p *Program) implementers(iface types.Type, max int) ([]types.Type, bool) {
	key := p.canonical(iface)
	p.mu.Lock()
	r, ok := p.implCache[key]
	p.mu.Unlock()
	if ok {
		return r, len(r) <= max
	}
	it := iface.Underlying().(*types.Interface)
	var out []types.Type
	seen := map[string]bool{}
	for t := range p.withMethodsOf(it) {
		if !types.Implements(t, it) {
			continue
		}
		k := p.canonical(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
		if len(out) > 8 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return p.canonical(out[i]) < p.canonical(out[j]) })
	p.mu.Lock()
	p.implCache[key] = out
	p.mu.Unlock()
	return out, len(out) <= max
}

// withMethodsOf yields, in the order of ifaceTypeList, the concrete types that
// have a method with the rarest of the method names of it. Only those can
// implement it. types.Implements for each of the 5,000 types of a large program and each
// of its interfaces took half the time of code generation.
func (p *Program) withMethodsOf(it *types.Interface) iter.Seq[types.Type] {
	p.methodTypesOnce.Do(func() {
		p.methodTypes = map[string][]int32{}
		for i, t := range p.ifaceTypeList {
			if types.IsInterface(t) {
				continue
			}
			for sel := range p.prog.MethodSets.MethodSet(t).Methods() {
				name := sel.Obj().Name()
				p.methodTypes[name] = append(p.methodTypes[name], int32(i))
			}
		}
	})
	if it.NumMethods() == 0 {
		return func(yield func(types.Type) bool) {
			for _, t := range p.ifaceTypeList {
				if !types.IsInterface(t) && !yield(t) {
					return
				}
			}
		}
	}
	least := p.methodTypes[it.Method(0).Name()]
	for m := range it.Methods() {
		if ts := p.methodTypes[m.Name()]; len(ts) < len(least) {
			least = ts
		}
	}
	return func(yield func(types.Type) bool) {
		for _, i := range least {
			if !yield(p.ifaceTypeList[i]) {
				return
			}
		}
	}
}

// Type punning (for the loop optimizer's alias analysis): every
// type reached by a conversion unsafe.Pointer -> *T, with all its field and
// element types. Loads and stores of such types carry go.unsafe, since the
// memory behind them may hold values of another type.

func (p *Program) addPunned(t types.Type) {
	k := p.canonical(t)
	if p.punned[k] {
		return
	}
	p.punned[k] = true
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for field := range u.Fields() {
			p.addPunned(field.Type())
		}
	case *types.Array:
		p.addPunned(u.Elem())
	}
}

// isPunned reports whether accesses of type t need go.unsafe.
func (p *Program) isPunned(t types.Type) bool {
	if p.punAll {
		return true
	}
	if p.punned == nil {
		return false
	}
	return p.punned[p.canonical(t)]
}

// onlyDereferenced reports whether pointer v is only loaded from or stored
// through directly (the value reinterpretation idiom), so it cannot reach
// other code.
func onlyDereferenced(v ssa.Value) bool {
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.UnOp:
			if x.Op != token.MUL || x.X != v {
				return false
			}
		case *ssa.Store:
			if x.Addr != v || x.Val == v {
				return false
			}
		case *ssa.DebugRef:
		default:
			return false
		}
	}
	return true
}
