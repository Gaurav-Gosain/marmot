package codegen

import (
	"fmt"
	"go/token"
	"go/types"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// moduleGen builds the MLIR module for one package. Not safe for concurrent use.
type moduleGen struct {
	vc  ssacheck.Counts // decisions checked (MARMOT_PASSCHECK)
	p   *Program
	pkg *ssa.Package // nil for the entry module
	// laterPart is set for the parts of a package after the first: the
	// first part defines the package's own type descriptors (and their
	// method tables and wrappers), the others declare them.
	laterPart bool
	// helpers, set for the parts after the first, collects the shared code
	// (linkonce type descriptors and functions: instances, wrappers) the
	// part uses: the part declares it, and the package's helper part
	// defines it once (helperpart.go).
	helpers *helperSet
	// imports collects only imported generic roots in the first part.
	imports *helperSet
	// instances: the module of GenerateInstances (home.go), which defines
	// the shared functions the others declare.
	instances bool
	tm        *typeMapper

	defs         textBuf           // definitions: globals and functions
	spare        [][]byte          // storage of written function buffers, for reuse
	used         []cv              // llvm.used entries
	compilerUsed []cv              // llvm.compiler.used entries (kept by LLVM, not by ld)
	tlinks       []string          // unnamed composite type descriptors defined here
	gcvars       []gcvar           // package variables with pointers, for their scan records (noptr.go)
	locs         map[locKey]int    // location aliases (locs.go)
	locPos       map[token.Pos]int // position -> index in locs
	locRef       []string          // index -> " loc(#locN)"
	locTF        *token.File       // file of the last position looked up
	locName      string            // its name and the quoted resolved name
	locQuoted    string
	locFiles     map[string]string // file name -> quoted resolved name
	locLast      token.Pos         // the last position looked up and its suffix
	locLastRef   string
	locDefs      textBuf
	relative     *relativeLoc
	decls        map[string]string
	defined      map[string]bool
	queue        []*ssa.Function
	strs         map[string]string
	nstr         int
	regionQueue  []*ssa.Function
	slotQueue    []*ssa.Function // slot clones to emit (ctorslot.go)
	static       *staticInit
	errs         []error
	// Checker fallback (fallback.go): the families off per function (by
	// symbol), and the rejects of this pass.
	safe map[string]family
	fb   []fallbackReq

	// method pruning facts of the module's code (prunefacts.go)
	pruneInvokes     map[string]bool
	pruneKE, pruneRC bool
}

func (p *Program) newModule(pkg *ssa.Package) *moduleGen {
	return &moduleGen{
		p:       p,
		pkg:     pkg,
		tm:      newTypeMapper(p.opts.Sizes),
		decls:   map[string]string{},
		defined: map[string]bool{},
		strs:    map[string]string{},
	}
}

// Generate returns the MLIR module for pkg.
func (p *Program) Generate(pkg *ssa.Package) (Module, error) {
	defer p.budget.release(p.budget.acquire(p.PackageInstrs(pkg)))
	return p.withFallback(func(safe map[string]family) (Module, error) {
		return p.generate(pkg, safe, nil)
	})
}

// withSafe sets the families off for a later pass of withFallback.
func (m *moduleGen) withSafe(safe map[string]family) *moduleGen {
	m.safe = safe
	return m
}

func (p *Program) generate(pkg *ssa.Package, safe map[string]family, imports *helperSet) (Module, error) {
	m := p.newModule(pkg).withSafe(safe)
	m.imports = imports
	m.static = m.analyzeStaticInit(pkg)
	// Globals.
	names := make([]string, 0, len(pkg.Members))
	for n := range pkg.Members {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if g, ok := pkg.Members[n].(*ssa.Global); ok {
			m.global(g)
		}
	}
	for _, fn := range p.byPkg[pkg] {
		if imports != nil && imports.users[fn] {
			continue
		}
		m.function(fn, false)
	}
	m.emitOwnTypes(pkg, names)
	for m.drain(); len(m.regionQueue) > 0 || len(m.slotQueue) > 0; m.drain() {
		m.drainRegions()
	}
	m.static.emitObjects()
	m.keepWriteOnlyGlobals(pkg, names)
	if imports != nil {
		for _, fn := range imports.adapters {
			target := p.symbol(fn)
			if len(imports.fns) == 0 && len(imports.users) == 0 {
				m.funcValueWrapper(fn, target)
			} else {
				params, ret := m.signature(fn)
				m.declareRaw(target+"$fv", append(params, tP), ret, "")
			}
		}
	}
	return m.finish(pkg.Pkg.Path())
}

// GenerateParts returns the MLIR modules for pkg: one module, or for a
// package with more than partInstrs SSA instructions, several, each with a
// contiguous run of its functions (in member order, closures after their
// function) of about partInstrs instructions, generated in parallel. The
// first part also holds the globals, the package init, the static data and
// the package's type descriptors. Shared code (instances, wrappers) is
// linkonce, so it may repeat across the parts.
//
// done, if not nil, is called with each part after the first as soon as it is
// generated (index i from 1), from the goroutine that generated it, so the
// caller can write the part out and drop its text instead of holding the text
// of every part until the last is done. done may change the module (for
// example set Path and clear Text); the result holds it as done left it.
func (p *Program) GenerateParts(pkg *ssa.Package, partInstrs int, done func(i int, m *Module) error) ([]Module, error) {
	fns := p.byPkg[pkg]
	total := p.PackageInstrs(pkg)
	if partInstrs <= 0 || total <= partInstrs*3/2 {
		m, err := p.Generate(pkg)
		return []Module{m}, err
	}
	k := (total + partInstrs - 1) / partInstrs
	per := (total + k - 1) / k
	var parts [][]*ssa.Function
	var cur []*ssa.Function
	n := 0
	for _, fn := range fns {
		cur = append(cur, fn)
		n += funcInstrs(fn)
		if n >= per && len(parts) < k-1 {
			parts = append(parts, cur)
			cur, n = nil, 0
		}
	}
	if len(cur) > 0 || len(parts) == 0 {
		parts = append(parts, cur)
	}
	mods := make([]Module, len(parts))
	errs := make([]error, len(parts))
	sets := make([]*helperSet, len(parts))
	var wg sync.WaitGroup
	for i := range parts {
		if i > 0 && !noHelperPart {
			sets[i] = newHelperSet()
		}
		wg.Go(func() {
			// Part 0 stays in memory until the last part is done (the
			// driver writes it last), but returns its budget now: holding it
			// could leave the other parts of its package waiting for it.
			held := p.budget.acquire(instrsOf(parts[i]))
			defer func() { p.budget.release(held) }()
			mods[i], errs[i] = p.withFallback(func(safe map[string]family) (Module, error) {
				if safe != nil && sets[i] != nil {
					sets[i] = newHelperSet() // what the second pass uses
				}
				return p.generatePart(pkg, parts[i], i == 0, pkg.Pkg.Path(), sets[i], safe)
			})
			if errs[i] == nil && i > 0 && done != nil {
				errs[i] = done(i, &mods[i])
			}
		})
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	if h := mergeHelpers(sets[1:]); h != nil {
		hm, err := p.withFallback(func(safe map[string]family) (Module, error) {
			return p.generateHelpers(pkg, h, safe)
		})
		if err != nil {
			return nil, err
		}
		mods = append(mods, hm)
	}
	return mods, nil
}

// PackageInstrs is the number of SSA instructions in the functions of pkg,
// an estimate of the cost of generating it.
func (p *Program) PackageInstrs(pkg *ssa.Package) int {
	n := 0
	for _, fn := range p.byPkg[pkg] {
		n += funcInstrs(fn)
	}
	return n
}

func funcInstrs(fn *ssa.Function) int {
	n := 1
	for _, b := range fn.Blocks {
		n += len(b.Instrs)
	}
	return n
}

// generatePart emits fns of pkg as one module; the first part also holds
// the globals, the static data and the package init.
func (p *Program) generatePart(pkg *ssa.Package, fns []*ssa.Function, first bool, name string, helpers *helperSet, safe map[string]family) (Module, error) {
	m := p.newModule(pkg).withSafe(safe)
	m.laterPart = !first
	m.helpers = helpers
	if first {
		m.static = m.analyzeStaticInit(pkg)
	} else {
		m.static = &staticInit{}
	}
	names := make([]string, 0, len(pkg.Members))
	for n := range pkg.Members {
		names = append(names, n)
	}
	sort.Strings(names)
	init := pkg.Func("init")
	if first {
		for _, n := range names {
			if g, ok := pkg.Members[n].(*ssa.Global); ok {
				m.global(g)
			}
		}
		if init != nil {
			m.function(init, false)
		}
	}
	for _, fn := range fns {
		if fn == init {
			continue
		}
		m.function(fn, false)
	}
	if first {
		m.emitOwnTypes(pkg, names)
	}
	for m.drain(); len(m.regionQueue) > 0 || len(m.slotQueue) > 0; m.drain() {
		m.drainRegions()
	}
	if first {
		m.static.emitObjects()
		m.keepWriteOnlyGlobals(pkg, names)
	}
	return m.finish(name)
}

// GenerateMain returns the entry module that defines marmot_main.
func (p *Program) GenerateMain(mainPkg *ssa.Package) (Module, error) {
	m := p.newModule(nil)
	m.static = &staticInit{}
	var b strings.Builder
	b.WriteString("  llvm.func @marmot_main() {\n")
	call := func(fn *ssa.Function) {
		if fn == nil {
			return
		}
		sym := p.symbol(fn)
		m.declare(sym, fn)
		// no_inline: marmot_main has no debug locations, so Go code that LTO
		// inlined into it lost its frames (Caller and tracebacks in
		// -release showed runtime.main in place of main.main and what was
		// inlined into it). gc never inlines main.main into runtime.main.
		fmt.Fprintf(&b, "    llvm.call %s() {no_inline} : () -> ()\n", mlir.Symbol(sym))
	}
	call(p.runtime.Func("init"))
	if p.opts.InitSnapshot {
		// snapshot.go: the package table and the snapshot (marmot_snapdata,
		// from the driver's snap.o: nil in the runner link) go to the
		// runtime, then the start packages' inits run.
		order := snapInitOrder(p.prog, mainPkg)
		n := m.snapTable(snapAllPackages(p.prog, mainPkg))
		m.declareRaw("rt_snap_main", []string{mlir.Ptr, mlir.I64, mlir.Ptr, mlir.Ptr, mlir.Ptr, mlir.Ptr}, "", "")
		m.declareRaw("rt_snap_done", nil, "", "")
		m.decls["marmot_snapdata"] = "  llvm.mlir.global external @marmot_snapdata() {addr_space = 0 : i32} : !llvm.ptr\n"
		fmt.Fprintf(&b, "    %%snap_tab = llvm.mlir.addressof @marmot.snaptab : !llvm.ptr\n")
		fmt.Fprintf(&b, "    %%snap_n = llvm.mlir.constant(%d : i64) : i64\n", n)
		fmt.Fprintf(&b, "    %%snap_dp = llvm.mlir.addressof @marmot_snapdata : !llvm.ptr\n")
		fmt.Fprintf(&b, "    %%snap_d = llvm.load %%snap_dp : !llvm.ptr -> !llvm.ptr\n")
		fmt.Fprintf(&b, "    %%snap_z = llvm.mlir.addressof %s : !llvm.ptr\n", mlir.Symbol(m.zeroBase()))
		// runtime.hashkey: string keys hash with seed^hashkey, and hashkey
		// differs from run to run (snap.c apply).
		hk, _ := p.runtime.Members["hashkey"].(*ssa.Global)
		if hk == nil {
			return Module{}, fmt.Errorf("init snapshot: runtime.hashkey not found")
		}
		fmt.Fprintf(&b, "    %%snap_hk = llvm.mlir.addressof %s : !llvm.ptr\n", mlir.Symbol(m.globalRef(hk)))
		// os.Args: the runner moves the bytes of os.Args[0] to a page no
		// one may read (snap.c argv0 trap). Nil when os is not linked in.
		var args *ssa.Global
		for _, pkg := range order {
			if pkg.Pkg.Path() == "os" {
				args, _ = pkg.Members["Args"].(*ssa.Global)
			}
		}
		if args != nil {
			fmt.Fprintf(&b, "    %%snap_args = llvm.mlir.addressof %s : !llvm.ptr\n", mlir.Symbol(m.globalRef(args)))
		} else {
			b.WriteString("    %snap_args = llvm.mlir.zero : !llvm.ptr\n")
		}
		b.WriteString("    llvm.call @rt_snap_main(%snap_tab, %snap_n, %snap_d, %snap_z, %snap_hk, %snap_args) : (!llvm.ptr, i64, !llvm.ptr, !llvm.ptr, !llvm.ptr, !llvm.ptr) -> ()\n")
		for _, pkg := range order {
			if pkg != p.runtime && pkg != mainPkg && isSnapStartPkg(pkg.Pkg.Path()) {
				call(pkg.Func("init"))
			}
		}
		call(mainPkg.Func("init"))
		b.WriteString("    llvm.call @rt_snap_done() : () -> ()\n")
	} else {
		call(mainPkg.Func("init"))
	}
	// Package initialization ran on the main thread (rt_main_init_done,
	// sched.c), as in gc's runtime.main; main.main need not. wasm has one
	// thread and no such lock.
	if p.opts.GOARCH != "wasm" {
		m.declareRaw("rt_main_init_done", nil, "", "")
		b.WriteString("    llvm.call @rt_main_init_done() : () -> ()\n")
	}
	main := mainPkg.Func("main")
	if main == nil {
		return Module{}, fmt.Errorf("%s: no function main (main package loaded without it)", mainPkg.Pkg.Path())
	}
	if !p.opts.Reactor || p.opts.ReactorMain {
		call(main)
	}
	if p.opts.Reactor {
		m.declareRaw("rt_wasm_reactor_park", nil, "", "")
		b.WriteString("    llvm.call @rt_wasm_reactor_park() : () -> ()\n")
	}
	b.WriteString("    llvm.return\n  }\n")
	if k := m.wbKind(); k != 0 {
		// The runtime holds a weak rt_wb_kind of 0 and runs concurrent
		// marking (MARMOT_GC_CONC=1) only when the program has barriers.
		fmt.Fprintf(&b, "  llvm.mlir.global external constant @rt_wb_kind(%d : i8) {addr_space = 0 : i32} : i8\n", k)
	}
	m.defs.WriteString(b.String())
	return m.finish("marmot:main")
}

func (m *moduleGen) errorf(err error) {
	m.errs = append(m.errs, err)
}

// drain emits queued shared functions (instances and wrappers).
func (m *moduleGen) drain() {
	for len(m.queue) > 0 {
		fn := m.queue[0]
		m.queue = m.queue[1:]
		m.function(fn, true)
	}
}

func (m *moduleGen) finish(name string) (Module, error) {
	if m.p.passcheck.Any() {
		ssacheck.Log(name, &m.vc)
	}
	if len(m.errs) == 0 && len(m.fb) > 0 {
		return Module{}, &fallbackErr{reqs: m.fb}
	}
	if len(m.errs) > 0 {
		var sb []string
		for _, e := range m.errs {
			sb = append(sb, e.Error())
		}
		return Module{}, fmt.Errorf("%s", strings.Join(sb, "\n"))
	}
	m.emitTypelinks()
	m.emitPruneFacts()
	m.emitGCVars()
	m.emitUsed()
	keys := make([]string, 0, len(m.decls))
	size := 0
	for k, d := range m.decls {
		if !m.defined[k] {
			keys = append(keys, k)
			size += len(d)
		}
	}
	sort.Strings(keys)
	// The text keeps the chunks of locDefs and defs as they are: no joined
	// copy (see Text). The declarations go in one piece.
	out := &Text{}
	// Method pruning is whole-program: modules depend on its result.
	if m.p.usedMethodsHash != "" {
		out.add([]byte(fmt.Sprintf("// methods: %s\n", m.p.usedMethodsHash)))
	}
	// Location aliases come first: the parser then resolves each op's
	// loc(#locN) at once instead of through a forward reference.
	for _, c := range m.locDefs.chunks {
		out.add(c)
	}
	attrs := m.p.moduleAttrs()
	decls := make([]byte, 0, len("module {\n")+len(attrs)+size)
	decls = append(decls, "module"+attrs+" {\n"...)
	for _, k := range keys {
		decls = append(decls, m.decls[k]...)
	}
	out.add(decls)
	for _, c := range m.defs.chunks {
		out.add(c)
	}
	out.add([]byte("}\n"))
	return Module{Name: name, Text: out}, nil
}

// funcRef makes fn available in this module under its symbol and returns the
// symbol. Shared functions are queued for a local linkonce_odr copy.
func (m *moduleGen) funcRef(fn *ssa.Function) string {
	sym := m.p.symbol(fn)
	if m.defined[sym] {
		return sym
	}
	// A function of another package that a kernel of this package calls:
	// a local copy, for the kernel's device code (gpukernel.go).
	if pkg := m.p.gpuDevice[fn]; pkg != nil && pkg == m.pkg {
		m.defined[sym] = true
		m.queue = append(m.queue, fn)
		return sym
	}
	if owner := m.p.owner[fn]; owner == nil && len(fn.Blocks) > 0 {
		if m.imports != nil && m.importedInstance(fn, sym) {
			m.declare(sym, fn)
			return sym
		}
		if m.homed(fn) {
			m.declare(sym, fn)
			return sym
		}
		if m.helpers != nil {
			m.helpers.addFunc(sym, fn)
			m.declare(sym, fn)
			return sym
		}
		m.defined[sym] = true
		m.queue = append(m.queue, fn)
		return sym
	}
	if m.p.opts.GOARCH == "wasm" && len(fn.Blocks) == 0 && isCSymbol(sym) && cWordSig(fn) {
		return m.cWordWrapper(sym, fn)
	}
	m.declare(sym, fn)
	return sym
}

// declare records an external declaration for fn.
func (m *moduleGen) declare(sym string, fn *ssa.Function) {
	if _, ok := m.decls[sym]; ok {
		return
	}
	params, ret := m.signature(fn)
	var b strings.Builder
	fmt.Fprintf(&b, "  llvm.func %s(", mlir.Symbol(sym))
	for i, t := range params {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(t)
		if isCSymbol(sym) {
			b.WriteString(extAttr(t, fn, i))
		}
	}
	b.WriteString(")")
	if ret != "" {
		b.WriteString(" -> " + ret)
	}
	if a := m.funcAttrs(fn, sym, true); a != "" {
		b.WriteString(" attributes {" + a + "}")
	}
	b.WriteString("\n")
	m.decls[sym] = b.String()
}

// declareRaw records a declaration with explicit types (C runtime helpers).
func (m *moduleGen) declareRaw(sym string, params []string, ret string, attrs string) {
	if _, ok := m.decls[sym]; ok {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  llvm.func %s(%s)", mlir.Symbol(sym), strings.Join(params, ", "))
	if ret != "" {
		b.WriteString(" -> " + ret)
	}
	if attrs != "" {
		b.WriteString(" attributes {" + attrs + "}")
	}
	b.WriteString("\n")
	m.decls[sym] = b.String()
}

// isCSymbol reports whether sym names a C function (runtime core), which
// needs C ABI argument extension attributes.
func isCSymbol(sym string) bool {
	return !strings.ContainsAny(sym, "./()$[")
}

// extAttr returns the zeroext/signext attribute C expects for small integer
// parameter i of fn.
func extAttr(t string, fn *ssa.Function, i int) string {
	switch t {
	case mlir.I1, mlir.I8, mlir.I16:
		pt := fn.Signature.Params().At(i).Type()
		if isSigned(pt) {
			return " {llvm.signext}"
		}
		return " {llvm.zeroext}"
	}
	return ""
}

// signature returns the LLVM parameter types and result type of fn,
// including the receiver and the hidden closure parameter.
func (m *moduleGen) signature(fn *ssa.Function) ([]string, string) {
	var params []string
	sig := fn.Signature
	pt := m.paramType
	if isCSymbol(m.p.symbol(fn)) {
		pt = m.tm.valType // the C ABI (floatref.go)
		// Calls through func values and itabs pass by-reference
		// parameters by signature alone, so a C symbol must not take one.
		for _, t := range sigParamTypes(sig) {
			if m.byRef(t) {
				panic(fmt.Sprintf("codegen: C symbol %s takes the float aggregate %s by value, and MARMOT_FLOATREF passes it by reference", m.p.symbol(fn), t))
			}
		}
	}
	if r := sig.Recv(); r != nil {
		params = append(params, pt(r.Type()))
	}
	for v := range sig.Params().Variables() {
		params = append(params, pt(v.Type()))
	}
	if len(fn.FreeVars) > 0 {
		params = append(params, tP)
	}
	return params, m.tm.valType(sig.Results())
}

// sigTypes returns the LLVM parameter types and result of a signature as
// called through a func value (with the trailing closure parameter).
func (m *moduleGen) sigTypes(sig *types.Signature, closure bool) ([]string, string) {
	var params []string
	if r := sig.Recv(); r != nil {
		params = append(params, m.paramType(r.Type()))
	}
	for v := range sig.Params().Variables() {
		params = append(params, m.paramType(v.Type()))
	}
	if closure {
		params = append(params, tP)
	}
	return params, m.tm.valType(sig.Results())
}

// funcAttrs returns the attributes of fn's definition, or with decl of a
// declaration. In separate compilation a declaration carries only what the
// name tells: another package's pragmas and body are unknown there.
func (m *moduleGen) funcAttrs(fn *ssa.Function, sym string, decl bool) string {
	var attrs []string
	local := !decl || !m.p.opts.Separate
	pr := pragma(0)
	if local {
		pr = m.p.pragmas[fn]
	}
	goFor := local && len(fn.Blocks) > 0 && m.p.isGoForBody(fn)
	if pr&pragmaNoinline != 0 || goFor {
		attrs = append(attrs, "no_inline")
	}
	var pass []string
	if goFor {
		// The backend's loop parallelizer takes the iterations of this
		// function's loop as independent (gofor.go).
		pass = append(pass, `"marmot-go-for"`)
	}
	if isNoreturn(fn) {
		pass = append(pass, `"noreturn"`)
	}
	if fn.Pkg != nil && fn.Pkg.Pkg.Path() == "runtime" && isPanicSite(fn.Name(), isNoreturn(fn)) {
		pass = append(pass, `"nomerge"`)
	}
	if sym == "rt_setjmp" {
		pass = append(pass, `"returns_twice"`)
	}
	if local && len(fn.Blocks) > 0 {
		if callsRecover(fn) || callsGetcallerfp(fn) || m.p.isRecoverWrapper(fn) {
			// gorecover walks frame records: keep this frame and its record,
			// and keep the machine outliner (on at -Os/-Oz) away from it.
			pass = append(pass, `["disable-tail-calls", "true"]`, `["frame-pointer", "all"]`, `"nooutline"`)
		} else {
			// Frame records are required by the Darwin ABI and by recover.
			pass = append(pass, `["frame-pointer", "non-leaf"]`)
			if keepRecursion(m.p.opts.GOARCH) && selfRecursive(fn) && !runtimeFrames(fn) {
				// MARMOT_KEEP_RECURSION (on by default, off on wasm): as for gc, each level of a self
				// recursion keeps its frame. Set before the optimizer, so
				// that TailCallElim (which honors it) does not turn the
				// recursion into a loop; the backend sets it after the
				// optimizer for every Go function with line info.
				pass = append(pass, `["disable-tail-calls", "true"]`)
			}
		}
	}
	if local && len(fn.Blocks) > 0 && m.p.stdFunc(fn) {
		// For the backend's cost policies only; no pass reads it to change code.
		pass = append(pass, `"marmot-std"`)
	}
	if m.p.opts.Race && local && len(fn.Blocks) > 0 && raceInstrumented(fn) {
		pass = append(pass, `"sanitize_thread"`)
	} else if m.p.opts.Race && local && len(fn.Blocks) > 0 && raceAtomicsOnly(fn) {
		// The backend leaves these atomics instrumented; every other
		// function without sanitize_thread gets no instrumentation at all.
		pass = append(pass, `"marmot-race-atomics"`)
	}
	if optGCPtr && local && len(fn.Blocks) > 0 && m.p.conservativeFunc(fn) {
		pass = append(pass, `"marmot-conservative-stack"`)
	}
	if local && len(fn.Blocks) > 0 {
		pass = append(pass, m.p.marmotPassthrough(fn)...)
		pass = append(pass, m.p.gpuKernelPassthrough(fn)...)
	}
	if len(pass) > 0 {
		attrs = append(attrs, "passthrough = ["+strings.Join(pass, ", ")+"]")
	}
	return strings.Join(attrs, ", ")
}

var noreturnRuntime = map[string]bool{
	"panicindex": true, "panicslice": true, "panicnil": true, "panicdivide": true,
	"panicshift": true, "panicmakeslicelen": true, "panicunsafe": true,
	"gopanic": true, "panicTypeAssert": true, "goexit": true,
	"panicslice3": true, "panicmakeslicecap": true, "panicnildottype": true,
	"panicoverflow": true, "panicunsafeslicelen": true, "panicdottype": true,
}

func isNoreturn(fn *ssa.Function) bool {
	return fn.Pkg != nil && fn.Pkg.Pkg.Path() == "runtime" && noreturnRuntime[fn.Name()]
}

// global emits a package level variable.
func (m *moduleGen) global(g *ssa.Global) {
	sym := m.globalSym(g)
	m.defined[sym] = true
	t := m.tm.memType(g.Type().(*types.Pointer).Elem())
	if v, ok := m.p.opts.XDefs[g.Pkg.Pkg.Path()+"."+g.Name()]; ok && isString(g.Type().(*types.Pointer).Elem()) {
		var data cv
		if v == "" {
			data = cNull()
		} else {
			data = cAddr(m.stringData(v))
		}
		m.constGlobal(sym, "external", false, cStruct(data, cI64(int64(len(v)))))
		return
	}
	if img := m.static.images[g]; img != nil && !m.static.dynamic[g] {
		m.constGlobalIn(sym, "external", false, m.static.value(img), m.noptrSection(g, sym, false))
		m.noteGCVar(g, sym)
		return
	}
	// libc_X_trampoline_addr: assembly (DATA) stores the address of the
	// trampoline for libc_X there (golang.org/x/sys/unix on darwin); marmot
	// calls the C symbol of libc_X's //go:cgo_import_dynamic directly.
	if name := g.Name(); strings.HasSuffix(name, "_trampoline_addr") {
		local := strings.TrimSuffix(name, "_trampoline_addr")
		if c, ok := m.p.dynamic[g.Pkg.Pkg.Path()+"."+local]; ok && t == mlir.I64 {
			m.declareRaw(c, nil, "", "")
			// A pointer-typed global (same bits as the uintptr) keeps the
			// initializer a plain address, which tier0 also emits.
			fmt.Fprintf(&m.defs, "  llvm.mlir.global external %s() {addr_space = 0 : i32, alignment = 8 : i64} : !llvm.ptr {\n    %%0 = llvm.mlir.addressof %s : !llvm.ptr\n    llvm.return %%0 : !llvm.ptr\n  }\n",
				mlir.Symbol(sym), mlir.Symbol(c))
			return
		}
	}
	linkage := "external"
	if m.p.linknamed(g) || m.p.varLinkname[sym] {
		// Another package may define the same symbol (//go:linkname):
		// a zero definition is a common symbol, so the one with an
		// initializer (or any one) wins at link time.
		linkage = "common"
		if m.p.opts.GOARCH == "wasm" {
			linkage = "weak" // wasm objects have no common symbols
		}
	}
	attrs := "addr_space = 0 : i32"
	// A common symbol has no section: the linker places it.
	if sec := m.noptrSection(g, sym, true); sec != "" && linkage == "external" {
		attrs += ", section = " + mlir.Quote(sec)
	}
	if linkage == "external" {
		m.noteGCVar(g, sym)
	}
	fmt.Fprintf(&m.defs, "  llvm.mlir.global %s %s() {%s} : %s {\n    %%0 = llvm.mlir.zero : %s\n    llvm.return %%0 : %s\n  }\n",
		linkage, mlir.Symbol(sym), attrs, mlir.Data(t), mlir.Data(t), mlir.Data(t))
}

func (m *moduleGen) globalSym(g *ssa.Global) string {
	if t, ok := m.p.globalLink[g]; ok {
		return t
	}
	return rtPath(g.Pkg.Pkg) + "." + g.Name()
}

// globalRef makes a global available and returns its symbol.
func (m *moduleGen) globalRef(g *ssa.Global) string {
	sym := m.globalSym(g)
	if !m.defined[sym] {
		if _, ok := m.decls[sym]; !ok {
			t := m.tm.memType(g.Type().(*types.Pointer).Elem())
			m.decls[sym] = fmt.Sprintf("  llvm.mlir.global external %s() {addr_space = 0 : i32} : %s\n", mlir.Symbol(sym), t)
		}
	}
	return sym
}

// stringData returns the symbol of a private constant holding s.
func (m *moduleGen) stringData(s string) string {
	if sym, ok := m.strs[s]; ok {
		return sym
	}
	sym := fmt.Sprintf(".str.%d", m.nstr)
	m.nstr++
	m.strs[s] = sym
	m.defined[sym] = true
	fmt.Fprintf(&m.defs, "  llvm.mlir.global private unnamed_addr constant %s(%s) {addr_space = 0 : i32}\n",
		mlir.Symbol(sym), mlir.Quote(s))
	return sym
}

// keepWriteOnlyGlobals lists in llvm.used the package variables that hold
// pointers, are never read and are still stored at run time. Whole program
// optimization would otherwise delete them with their stores, and the
// objects they keep alive (os.Stdout and its finalizer) would be collected.
func (m *moduleGen) keepWriteOnlyGlobals(pkg *ssa.Package, names []string) {
	var keep []cv
	for _, n := range names {
		g, ok := pkg.Members[n].(*ssa.Global)
		if !ok || strings.Contains(n, "$") || m.p.globalRead[g] {
			continue
		}
		et := g.Type().(*types.Pointer).Elem()
		if len(ptrWords(et, m.p.opts.Sizes)) == 0 {
			continue
		}
		if img := m.static.images[g]; img != nil && !m.static.dynamic[g] {
			continue // static data has no finalizers
		}
		if m.p.globalDead(g) && !m.storedAtRunTime(g) {
			continue
		}
		keep = append(keep, cAddr(m.globalSym(g)))
	}
	m.used = append(m.used, keep...)
}

// emitUsed writes llvm.used (kept from dead stripping and whole program
// optimization) once per module.
func (m *moduleGen) emitUsed() {
	m.emitUsedList("llvm.used", m.used)
	m.emitUsedList("llvm.compiler.used", m.compilerUsed)
}

func (m *moduleGen) emitUsedList(name string, es []cv) {
	if len(es) == 0 {
		return
	}
	var b strings.Builder
	t := mlir.Array(int64(len(es)), mlir.Ptr)
	fmt.Fprintf(&b, "  llvm.mlir.global appending @%s() {addr_space = 0 : i32, section = \"llvm.metadata\"} : %s {\n", name, t)
	n := 0
	v := writeCV(&b, &n, cAgg(t, es...))
	fmt.Fprintf(&b, "    llvm.return %s : %s\n  }\n", v, t)
	m.defs.WriteString(b.String())
}

// emitTypelinks lists the unnamed composite type descriptors this module
// defines in a section the linker concatenates (Mach-O __DATA,__marmot_tlinks,
// ELF marmot_tlinks), so reflect can find them by structure (SliceOf,
// PtrTo of unnamed types) and stay pointer-identical with static types.
// Only when reflect is part of the program.
func (m *moduleGen) emitTypelinks() {
	if len(m.tlinks) == 0 || !m.p.hasReflect {
		return
	}
	// One entry per global, kept in LLVM by llvm.compiler.used (which does
	// not mark it no_dead_strip). On darwin the section is live_support: ld
	// keeps an entry only when the descriptor it points to is live for
	// another reason, so the table does not keep every descriptor (and the
	// method code it names) alive. A descriptor nothing else uses has no
	// values and needs no identity with one reflect builds. On linux the
	// backend links each entry's section to its descriptor's
	// (SHF_LINK_ORDER), for the same effect with lld.
	sec := "marmot_tlinks"
	if m.p.opts.GOOS == "darwin" {
		sec = "__DATA,__marmot_tlinks,regular,live_support"
	}
	var b strings.Builder
	for i, s := range m.tlinks {
		name := fmt.Sprintf("marmot.tlink.%d", i)
		fmt.Fprintf(&b, "  llvm.mlir.global internal constant @%s() {addr_space = 0 : i32, alignment = 8 : i64, section = %q} : !llvm.ptr {\n", name, sec)
		n := 0
		v := writeCV(&b, &n, cAddr(s))
		fmt.Fprintf(&b, "    llvm.return %s : !llvm.ptr\n  }\n", v)
		m.compilerUsed = append(m.compilerUsed, cAddr(name))
	}
	m.defs.WriteString(b.String())
}

// storedAtRunTime reports whether package init still stores into g.
func (m *moduleGen) storedAtRunTime(g *ssa.Global) bool {
	init := m.pkg.Func("init")
	if init == nil {
		return false
	}
	for _, b := range init.Blocks {
		for _, instr := range b.Instrs {
			st, ok := instr.(*ssa.Store)
			if !ok || m.static.skip[instr] {
				continue
			}
			if root, _, _ := addrPath(st.Addr); root == ssa.Value(g) {
				return true
			}
		}
	}
	return false
}

// callsGetcallerfp reports whether fn uses the getcallerfp intrinsic (the
// runtime's panic loop, whose frame address recover compares against).
func callsGetcallerfp(fn *ssa.Function) bool {
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if c, ok := instr.(ssa.CallInstruction); ok {
				if callee := c.Common().StaticCallee(); callee != nil && callee.Name() == "getcallerfp" &&
					callee.Pkg != nil && callee.Pkg.Pkg.Path() == "runtime" {
					return true
				}
			}
		}
	}
	return false
}

// instrsOf is the instruction count of a part's functions.
func instrsOf(fns []*ssa.Function) int {
	n := 0
	for _, fn := range fns {
		n += funcInstrs(fn)
	}
	return n
}
