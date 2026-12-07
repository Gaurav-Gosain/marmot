package codegen

import (
	"fmt"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Build-time init snapshot (Options.InitSnapshot, MARMOT_INIT_SNAPSHOT=1).
//
// The driver runs the linked program once at build time (runner mode of
// runtime/core/src/snap.c). The package inits that read no input from
// outside the program are deterministic, so their result is the same at
// every start: the runner writes that heap, and the second link puts it in
// the executable. This file emits what the runner needs:
//
//   - each package init calls rt_snap_enter(&init$guard) after its imports'
//     inits and rt_snap_leave(&init$guard) before it returns;
//   - an access to a mutable variable of a start package calls
//     rt_snap_touch (the runner then cuts the snapshot before the package
//     whose init is running);
//   - a few runtime functions that read the clock, random numbers, the CPU
//     count or program counters call rt_snap_taint_name at entry, and
//     mapassign and the (*hmap).assign methods call rt_snap_map_assign
//     before they hash the key (the runner records maps and seeds new ones
//     from a counter; a snapshot map gets a seed of this run and a rehash at
//     its first insert);
//   - marmot_main passes the table of packages (init order, guards,
//     variables with pointer bitmaps) to rt_snap_main and runs the start
//     packages' inits itself, since a snapshot package's init returns at
//     its guard and no longer calls its imports' inits.
//
// Start packages read the environment by design (os.Args, os.Stdin, the
// time package's start, CPU features, GODEBUG). Their inits always run at
// start. Their inits write only their own variables (an audited rule), so
// running them ahead of the other inits changes nothing a program sees.

// isSnapStartPkg reports whether the package's init always runs at start.
func isSnapStartPkg(path string) bool {
	switch path {
	case "runtime", "internal/cpu", "golang.org/x/sys/cpu", "vendor/golang.org/x/sys/cpu",
		"internal/bytealg", "syscall", "os", "time", "internal/godebug", "internal/poll", "internal/testlog",
		"math/rand", "math/rand/v2", "crypto/rand", "os/signal":
		return true
	}
	return strings.HasPrefix(path, "runtime/") || strings.HasPrefix(path, "internal/runtime/") ||
		strings.HasPrefix(path, "internal/syscall/")
}

// snapRuntimeInternal reports whether the variables of the package are not
// instrumented: the runtime's own state (its functions read it on every
// path; what it holds of the environment is guarded by the taint hooks),
// and the CPU feature variables, which select an implementation but do not
// change a result. State an init derives from CPU features is covered by
// the start check instead: a snapshot binary runs every init when the CPU
// lacks a feature the build machine had (snap.c cpu_features).
func snapRuntimeInternal(path string) bool {
	switch path {
	case "runtime", "internal/cpu", "internal/bytealg", "golang.org/x/sys/cpu", "vendor/golang.org/x/sys/cpu":
		return true
	}
	return strings.HasPrefix(path, "internal/runtime/")
}

// snapTaintFuncs are the runtime functions that hand out an input from
// outside the program.
var snapTaintFuncs = map[string]bool{
	"rand": true, "fastrand": true, "fastrandn": true, "fastrand64": true,
	"internal_sync_runtime_rand": true, "sync_runtime_randn": true, "os_runtime_rand": true,
	"Gosched": true, "GC": true, "NumGoroutine": true, "GOMAXPROCS": true, "NumCPU": true,
	"Callers": true, "Caller": true, "ReadMemStats": true, "SetFinalizer": true,
	"selectgo": true, "time_now": true,
}

// snapScan finds the variables of start packages that change after their
// static initialization: stored at run time, or with their address taken
// beyond loads and stores. Only declared functions are scanned (no wrapper
// is created).
func (p *Program) snapScan() {
	p.snapMut = map[*ssa.Global]bool{}
	var visit func(fn *ssa.Function, isInit bool)
	visit = func(fn *ssa.Function, isInit bool) {
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				for _, op := range instr.Operands(nil) {
					g, ok := (*op).(*ssa.Global)
					if !ok || g.Pkg == nil || !isSnapStartPkg(g.Pkg.Pkg.Path()) || p.snapMut[g] {
						continue
					}
					if !snapReadOnlyUse(instr, g, isInit) {
						p.snapMut[g] = true
					}
				}
			}
		}
		for _, a := range fn.AnonFuncs {
			visit(a, false)
		}
	}
	for _, pkg := range p.prog.AllPackages() {
		if !isSnapStartPkg(pkg.Pkg.Path()) {
			continue
		}
		init := pkg.Func("init")
		for _, mem := range pkg.Members {
			switch mem := mem.(type) {
			case *ssa.Function:
				if mem.TypeParams() == nil {
					visit(mem, mem == init)
				}
			case *ssa.Type:
				named, ok := mem.Type().(*types.Named)
				if !ok || named.TypeParams() != nil {
					continue
				}
				for i := 0; i < named.NumMethods(); i++ {
					if fn := p.prog.FuncValue(named.Method(i)); fn != nil {
						visit(fn, false)
					}
				}
			}
		}
	}
}

// snapReadOnlyUse reports whether instr uses address v only to read it, or
// (in the package init) to store a value fixed at link time.
func snapReadOnlyUse(instr ssa.Instruction, v ssa.Value, isInit bool) bool {
	switch x := instr.(type) {
	case *ssa.DebugRef:
		return true
	case *ssa.UnOp:
		return x.Op == token.MUL && x.X == v
	case *ssa.Store:
		if x.Val == v {
			return false
		}
		switch val := x.Val.(type) {
		case *ssa.Const, *ssa.Global:
			return isInit
		case *ssa.Function:
			return isInit && len(val.FreeVars) == 0
		}
		return false
	case *ssa.FieldAddr, *ssa.IndexAddr:
		if x, ok := x.(*ssa.IndexAddr); ok && x.X != v {
			return true // v is the index (a loaded value), not an address
		}
		for _, r := range *x.(ssa.Value).Referrers() {
			if !snapReadOnlyUse(r, x.(ssa.Value), isInit) {
				return false
			}
		}
		return true
	}
	return false
}

// snapMutable reports whether reading start package variable g at build
// time can give another value than at run time.
func (p *Program) snapMutable(g *ssa.Global) bool {
	return p.snapMut[g]
}

// snapInitSetup finds where the package init calls rt_snap_enter: after
// the guard store and the calls of the imports' inits.
func (f *funcGen) snapInitSetup() {
	fn := f.fn
	if !f.m.p.opts.InitSnapshot || fn.Pkg == nil || fn != fn.Pkg.Func("init") || len(fn.Blocks) < 2 {
		return
	}
	guard, _ := fn.Pkg.Members["init$guard"].(*ssa.Global)
	if guard == nil {
		return
	}
	var last ssa.Instruction
	for _, instr := range fn.Blocks[1].Instrs {
		if st, ok := instr.(*ssa.Store); ok && st.Addr == ssa.Value(guard) {
			last = instr
			continue
		}
		if c, ok := instr.(*ssa.Call); ok {
			if callee := c.Call.StaticCallee(); callee != nil && callee.Pkg != nil && callee.Pkg != fn.Pkg &&
				callee == callee.Pkg.Func("init") {
				last = instr
				continue
			}
		}
		if _, ok := instr.(*ssa.DebugRef); ok {
			continue
		}
		break
	}
	if last == nil {
		return
	}
	f.snapGuard = guard
	f.snapEnterAfter = last
}

func (f *funcGen) snapCall(name string, arg string) {
	if arg == "" {
		f.m.declareRaw(name, nil, "", "")
		f.emit("llvm.call %s() : () -> ()", mlir.Symbol(name))
		return
	}
	f.m.declareRaw(name, []string{mlir.Ptr}, "", "")
	f.emit("llvm.call %s(%s) : (%s) -> ()", mlir.Symbol(name), arg, mlir.Ptr)
}

// snapBefore runs before instr is emitted.
func (f *funcGen) snapBefore(instr ssa.Instruction) {
	if f.snapInput {
		if _, ok := instr.(*ssa.Return); ok {
			f.m.declareRaw("rt_snap_input_end", nil, "", "")
			f.emit("llvm.call @rt_snap_input_end() : () -> ()")
		}
	}
	if f.snapGuard != nil {
		if _, ok := instr.(*ssa.Return); ok {
			f.snapCall("rt_snap_leave", f.value(f.snapGuard))
		}
	}
	for _, op := range instr.Operands(nil) {
		g, ok := (*op).(*ssa.Global)
		if !ok || g.Pkg == nil {
			continue
		}
		path := g.Pkg.Pkg.Path()
		if !isSnapStartPkg(path) || snapRuntimeInternal(path) {
			continue
		}
		if snapArgv0Read(instr, g) {
			continue
		}
		if _, isStore := instr.(*ssa.Store); isStore || f.m.p.snapMutable(g) {
			f.snapCall("rt_snap_touch", "")
			return
		}
	}
}

// snapAfter runs after instr is emitted.
func (f *funcGen) snapAfter(instr ssa.Instruction) {
	if f.snapGuard != nil && instr == f.snapEnterAfter {
		f.snapCall("rt_snap_enter", f.value(f.snapGuard))
	}
}

// snapEntry runs at the start of the entry block: the runtime's taint and
// map hooks.
func (f *funcGen) snapEntry() {
	fn := f.fn
	if !f.m.p.opts.InitSnapshot || fn.Pkg == nil {
		return
	}
	if f.snapInputEntry() {
		return
	}
	if fn.Pkg.Pkg.Path() != "runtime" {
		return
	}
	// Map inserts: the hook runs before the key is hashed (snap.c
	// rt_snap_map_assign may change the seed and rehash through resize).
	var hm ssa.Value
	if recv := fn.Signature.Recv(); recv != nil {
		switch fn.Name() {
		case "assign32", "assign64", "assign128", "assignstr":
			if types.TypeString(recv.Type(), nil) == "*runtime.hmap" && len(fn.Params) > 0 {
				hm = fn.Params[0]
			}
		}
		if hm == nil {
			return
		}
	} else if fn.Name() == "mapassign" && len(fn.Params) == 3 {
		hm = fn.Params[1]
	}
	if hm != nil {
		resize := f.m.p.snapHmapResize()
		if resize == nil {
			return
		}
		sym := f.m.p.symbol(resize)
		f.m.declare(sym, resize)
		f.m.declareRaw("rt_snap_map_assign", []string{mlir.Ptr, mlir.Ptr}, "", "")
		rp := f.addressOf(sym)
		f.emit("llvm.call @rt_snap_map_assign(%s, %s) : (%s, %s) -> ()", f.value(hm), rp, mlir.Ptr, mlir.Ptr)
		return
	}
	if !snapTaintFuncs[fn.Name()] {
		return
	}
	name := fn.Name()
	f.m.declareRaw("rt_snap_taint_name", []string{mlir.Ptr, mlir.I64}, "", "")
	p := f.addressOf(f.m.stringData(name))
	n := f.constInt(int64(len(name)), mlir.I64)
	f.emit("llvm.call @rt_snap_taint_name(%s, %s) : (%s, i64) -> ()", p, n, mlir.Ptr)
}

// snapInitOrder is the order the package inits run in: x/tools' init
// functions call their imports' inits in import order before their own
// body (depth first, post order).
func snapInitOrder(prog *ssa.Program, main *ssa.Package) []*ssa.Package {
	var out []*ssa.Package
	seen := map[*ssa.Package]bool{}
	// An import whose types.Package is another instance than the SSA
	// package's (export data) is found by its path.
	byPath := map[string]*ssa.Package{}
	for _, p := range prog.AllPackages() {
		byPath[p.Pkg.Path()] = p
	}
	var visit func(p *ssa.Package)
	visit = func(p *ssa.Package) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, imp := range p.Pkg.Imports() {
			q := prog.Package(imp)
			if q == nil {
				q = byPath[imp.Path()]
			}
			visit(q)
		}
		out = append(out, p)
	}
	visit(main)
	return out
}

// snapAllPackages is snapInitOrder from main followed by every other
// package of the program that has an init, by path: an init that runs
// must have a table entry even when the import walk does not reach it.
func snapAllPackages(prog *ssa.Program, main *ssa.Package) []*ssa.Package {
	out := snapInitOrder(prog, main)
	seen := map[*ssa.Package]bool{}
	for _, p := range out {
		seen[p] = true
	}
	var rest []*ssa.Package
	for _, p := range prog.AllPackages() {
		if !seen[p] && p.Members["init$guard"] != nil {
			rest = append(rest, p)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].Pkg.Path() < rest[j].Pkg.Path() })
	return append(out, rest...)
}

// snapTable defines marmot.snaptab, the packages of the program in init
// order (snap.c snap_pkg), and returns its length. The packages the
// runtime's init initializes (before rt_snap_main) count as start packages.
func (m *moduleGen) snapTable(order []*ssa.Package) int {
	rtInit := map[*ssa.Package]bool{}
	for _, p := range snapInitOrder(m.p.prog, m.p.runtime) {
		rtInit[p] = true
	}
	pkgT := mlir.Struct(mlir.Ptr, mlir.Ptr, mlir.I64, mlir.I64, mlir.Ptr, mlir.I64)
	globT := mlir.Struct(mlir.Ptr, mlir.I64, mlir.Ptr)
	sizes := m.p.opts.Sizes
	ps := ptrSize(sizes)
	var pkgs []cv
	nbits := 0
	for i, pkg := range order {
		guard, _ := pkg.Members["init$guard"].(*ssa.Global)
		if guard == nil {
			continue
		}
		names := make([]string, 0, len(pkg.Members))
		for n, mem := range pkg.Members {
			if _, ok := mem.(*ssa.Global); ok {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		var globs []cv
		for _, n := range names {
			g := pkg.Members[n].(*ssa.Global)
			t := g.Type().(*types.Pointer).Elem()
			size := sizes.Sizeof(t)
			if size == 0 || m.p.globalDead(g) {
				continue
			}
			bits := cNull()
			if words := ptrWords(t, sizes); len(words) > 0 {
				nw := (size + ps - 1) / ps
				bm := make([]cv, (nw+7)/8)
				raw := make([]int64, len(bm))
				for _, w := range words {
					raw[w/8] |= 1 << (w % 8)
				}
				for j, x := range raw {
					bm[j] = cInt(x, mlir.I8)
				}
				nbits++
				sym := fmt.Sprintf("marmot.snapbits.%d", nbits)
				m.constGlobal(sym, "private", true, cArray(mlir.I8, bm...))
				bits = cAddr(sym)
			}
			globs = append(globs, cAgg(globT, cAddr(m.globalRef(g)), cI64(size), bits))
		}
		gsym := cNull()
		if len(globs) > 0 {
			sym := fmt.Sprintf("marmot.snapglobs.%d", i)
			m.constGlobal(sym, "private", true, cArray(globT, globs...))
			gsym = cAddr(sym)
		}
		path := pkg.Pkg.Path()
		flags := int64(0)
		// A package without an init body was loaded from export data: its
		// unexported variables are unknown here, so it runs at start.
		if isSnapStartPkg(path) || rtInit[pkg] || pkg.Func("init") == nil || pkg.Func("init").Blocks == nil {
			flags = 1
		}
		pkgs = append(pkgs, cAgg(pkgT, cAddr(m.globalRef(guard)), cAddr(m.stringData(path)), cI64(int64(len(path))),
			cI64(flags), gsym, cI64(int64(len(globs)))))
	}
	m.constGlobal("marmot.snaptab", "private", true, cArray(pkgT, pkgs...))
	return len(pkgs)
}

// snapHmapResize is runtime.(*hmap).resize, which rt_snap_map_assign calls
// to rehash a map under a new seed.
func (p *Program) snapHmapResize() *ssa.Function {
	if p.runtime == nil {
		return nil
	}
	obj, _ := p.runtime.Pkg.Scope().Lookup("hmap").(*types.TypeName)
	if obj == nil {
		return nil
	}
	return p.prog.LookupMethod(types.NewPointer(obj.Type()), p.runtime.Pkg, "resize")
}

// snapInputEntry starts an input function: one whose result depends on the
// environment only through the keys it names. The runner records the key
// (snap.c rt_snap_input_env) and does not cut on the reads inside; the
// snapshot then holds only where the key has the same value at start.
//
//   - syscall.Getenv(key) reads key (os.Getenv and os.LookupEnv call it);
//   - internal/godebug's (*Setting).Value reads GODEBUG (the //go:debug
//     defaults are fixed in the executable).
func (f *funcGen) snapInputEntry() bool {
	fn := f.fn
	path := fn.Pkg.Pkg.Path()
	switch {
	case path == "syscall" && fn.Name() == "Getenv" && fn.Signature.Recv() == nil && len(fn.Params) == 1:
		s := f.value(fn.Params[0])
		p, n := f.extractRaw(s, tString, 0), f.extractRaw(s, tString, 1)
		f.m.declareRaw("rt_snap_input_env", []string{mlir.Ptr, mlir.I64}, "", "")
		f.emit("llvm.call @rt_snap_input_env(%s, %s) : (%s, i64) -> ()", p, n, mlir.Ptr)
	case path == "internal/godebug" && fn.Name() == "Value" && fn.Signature.Recv() != nil &&
		types.TypeString(fn.Signature.Recv().Type(), nil) == "*internal/godebug.Setting":
		f.m.declareRaw("rt_snap_input_godebug", nil, "", "")
		f.emit("llvm.call @rt_snap_input_godebug() : () -> ()")
	default:
		return false
	}
	f.snapInput = true
	return true
}

// snapArgv0Read reports whether instr loads os.Args only to read os.Args[0].
// The runner's os.Args[0] is a sentinel, and the snapshot holds string
// headers that point at it as patch slots filled at start (snap.c
// argv0_header); any other read of os.Args (its length, other elements)
// depends on the command line and cuts the snapshot.
func snapArgv0Read(instr ssa.Instruction, g *ssa.Global) bool {
	if g.Pkg.Pkg.Path() != "os" || g.Name() != "Args" {
		return false
	}
	load, ok := instr.(*ssa.UnOp)
	if !ok || load.Op != token.MUL || load.X != g {
		return false
	}
	refs := load.Referrers()
	if refs == nil || len(*refs) == 0 {
		return false
	}
	for _, r := range *refs {
		if _, dbg := r.(*ssa.DebugRef); dbg {
			continue
		}
		if snapArgsLenZero(r, load) {
			continue
		}
		ia, ok := r.(*ssa.IndexAddr)
		if !ok || ia.X != load {
			return false
		}
		c, ok := ia.Index.(*ssa.Const)
		if !ok || c.Int64() != 0 {
			return false
		}
		if !snapArgv0Uses(ia) {
			return false
		}
	}
	return true
}

// snapArgsLenZero reports whether r is len(load) whose result is only
// compared with the constant 0 (flag's init: len(os.Args) == 0). The runner
// has one argument, and apply in snap.c runs every init when this run has
// none, so the comparison decides the same way in both.
func snapArgsLenZero(r ssa.Instruction, load ssa.Value) bool {
	call, ok := r.(*ssa.Call)
	if !ok || len(call.Call.Args) != 1 || call.Call.Args[0] != load {
		return false
	}
	if b, ok := call.Call.Value.(*ssa.Builtin); !ok || b.Name() != "len" {
		return false
	}
	for _, u := range *call.Referrers() {
		if _, dbg := u.(*ssa.DebugRef); dbg {
			continue
		}
		bo, ok := u.(*ssa.BinOp)
		if !ok {
			return false
		}
		switch bo.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		default:
			return false
		}
		other := bo.Y
		if other == call {
			other = bo.X
		}
		if k, ok := other.(*ssa.Const); !ok || k.Value == nil || k.Int64() != 0 {
			return false
		}
	}
	return true
}

// snapArgv0Uses reports whether the element address ia (&os.Args[0]) is
// only loaded, and each loaded string only passed to a function that
// stores it as it is (flag.NewFlagSet, (*flag.FlagSet).Init), which takes
// neither its bytes nor its length during init. A user variable could have
// its length taken (len gives the sentinel's), so a store cuts. Reads of
// the bytes later, through FlagSet.Name, fault in the runner (snap.c argv0
// trap).
func snapArgv0Uses(ia *ssa.IndexAddr) bool {
	for _, r := range *ia.Referrers() {
		if _, dbg := r.(*ssa.DebugRef); dbg {
			continue
		}
		ld, ok := r.(*ssa.UnOp)
		if !ok || ld.Op != token.MUL {
			return false
		}
		for _, u := range *ld.Referrers() {
			switch u := u.(type) {
			case *ssa.DebugRef:
			case *ssa.Call:
				fn := u.Call.StaticCallee()
				if fn == nil || fn.Pkg == nil || fn.Pkg.Pkg.Path() != "flag" {
					return false
				}
				if name := fn.RelString(nil); name != "flag.NewFlagSet" && name != "(*flag.FlagSet).Init" {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}
