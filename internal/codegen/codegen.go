// Package codegen translates x/tools SSA to MLIR text, one module per Go
// package. Phase A: only the upstream llvm dialect is emitted, and Go
// semantics that are not plain instructions become calls into package
// runtime (lib/src/runtime).
package codegen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/marmot/internal/genapi"
	"github.com/Gaurav-Gosain/marmot/internal/loader"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/internal/target"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// Options configure code generation.
type Options struct {
	GOOS, GOARCH string
	Sizes        types.Sizes
	// FilePkgs maps each source file of the program (as positions name it)
	// to its package path; separate compilation keeps positions by it
	// (locs.go), whether the package was loaded from source or not.
	FilePkgs map[string]string
	// FileNames, when set, maps a source file (as positions name it) to the
	// name its locations record (-trimpath: no directory of this machine).
	FileNames map[string]string
	// TrimDirs, with FileNames, maps directories to their -trimpath names,
	// for files that only //line comments name (locs.go, trimDir).
	TrimDirs map[string]string
	// GoDialect emits the go dialect instead of the
	// equivalent llvm dialect sequences (Phase B, -dialect=go).
	GoDialect bool
	// Release enables release-only transforms (more devirtualization).
	Release bool
	// LineLocs: op locations carry the line only (column 1), for optimized
	// builds (locs.go). Tracebacks and DWARF line tables use lines; distinct
	// columns only add location aliases and DILocations.
	LineLocs      bool
	PCFragments   bool // file names must fit on one line in the PC fragment
	RelativeLines bool // resolve user helper locations at the ELF fragment link
	// NoptrSections puts package variables without pointers in sections the
	// collector does not scan (noptr.go).
	NoptrSections bool
	// GCVars gives each package variable with pointers a scan record
	// (noptr.go).
	GCVars bool
	// InitSections puts package initialization code in its own text
	// section (initsect.go).
	InitSections bool
	// HomeInstances emits large shared functions once (home.go); whole
	// program builds only.
	HomeInstances bool
	// MergedGOROOT is where the loader's GOROOT symlinks live; source
	// locations resolve them.
	MergedGOROOT string
	// StdPkgs holds the import paths of the standard library packages
	// (loader.IsStandard). Their functions get the "marmot-std" attribute.
	StdPkgs map[string]bool
	// XDefs sets string variables as the linker's -X does: "pkgpath.name"
	// to value (go test sets testing.testBinary to "1").
	XDefs map[string]string
	// Facts of packages loaded from export data (no syntax), by package
	// path: their linkname directives, dynamic imports and recover callers.
	Facts map[string]*loader.Facts
	// Separate generates each package's module from its own source and the
	// types it imports only: no whole-program method pruning, dead globals
	// or devirtualization (incremental builds cache modules by source).
	Separate bool
	// TypesInfo holds the type checker's records per package, for the
	// syntax-level facts that SSA does not keep (localTypeArgs). The driver
	// clears the records of packages without generics before NewProgram:
	// the program setup is the driver's peak of live memory.
	TypesInfo map[*types.Package]*types.Info
	// FMABlocked is the result of FMABlocked, computed before the driver
	// clears the records. Nil: NewProgram computes it from TypesInfo.
	FMABlocked map[token.Pos]bool
	// In Separate mode, what whole-program analysis would find from reflect
	// uses (see loader.Facts): every exported method kept, call adapters,
	// every access possibly aliased.
	KeepExported, ReflectCall, PunAll bool
	// AllocReport, when not nil, receives one JSON line per allocation
	// decision (allocreport.go). Writes are serialized by the Program.
	AllocReport io.Writer
	// GoForGoroutines keeps the goroutines of go for loops (mgo.ParallelFor
	// calls): the build's backend has no loop parallelizer (tier0, dev
	// builds), so the loop would otherwise run on one thread (gofor.go).
	GoForGoroutines bool
	// TextBudget, in bytes, bounds the module text that code generation
	// holds in flight (textBudget); 0 for no bound.
	TextBudget int64
	// Race: functions of the packages gc instruments for the race detector
	// get sanitize_thread, and the backend's ThreadSanitizer pass
	// instruments them (marmot build -race; race.go).
	Race bool
	// Reactor: a wasip1 reactor (-buildmode=c-shared): marmot_main runs the
	// package initializers and then parks the main goroutine for exported
	// calls (rt_wasm_reactor_park), as gc's c-shared mode does not run
	// main.main.
	Reactor bool
	// ReactorMain: a reactor that runs main.main before it parks (the
	// Workers target: main registers the handlers).
	ReactorMain bool
	// InitSnapshot emits the hooks and tables of the build-time init
	// snapshot (snapshot.go, MARMOT_INIT_SNAPSHOT=1).
	InitSnapshot bool
	// GPU: a -gpu build. Kernel funcs get the attribute and the markers of
	// their GPU version (gpukernel.go).
	GPU bool
}

// Module is the MLIR text for one Go package (or the synthetic entry module).
type Module struct {
	Name string // import path, or "marmot:main" for the entry module
	Text *Text
	// Path is set instead of Text when the driver reuses the cached MLIR
	// file of an unchanged package (codegen skipped).
	Path string
	// FellBack is set before the driver sees the module, even in the
	// per-part callback. Its text must never use the ordinary cache key.
	FellBack bool
	// InstancePart holds shared definitions cached by their own text.
	InstancePart bool
	// InstanceKey names the pinned import source of part zero, if any.
	InstanceKey string
}

// Error is a compile error at a source position.
type Error struct {
	Pos token.Position
	Msg string
}

func (e *Error) Error() string {
	if e.Pos.IsValid() {
		return fmt.Sprintf("%s: %s", e.Pos, e.Msg)
	}
	return e.Msg
}

// Program holds whole-program state shared by all module generators.
// After NewProgram it is read only, so modules can be generated in parallel.
type Program struct {
	fb fallbackState // checker fallbacks (fallback.go)

	verifyOnce sync.Once                                // verifyEnv
	verifyEnvV *ssacheck.Env                            // what the escape checker needs (verifyenv.go)
	passcheck  ssacheck.Set                             // the per-compile checkers this compile runs (MARMOT_PASSCHECK)
	importTags atomic.Pointer[map[*ssa.Package]EscTags] // escape tags of the packages (esctags.go); nil: no tags
	tagAdd     sync.Mutex                               // serializes AddImportTags
	tagsFinal  bool                                     // SetImportTags ran
	wrDone     map[wrKey]bool                           // paramWritten summaries (roconv.go); guarded by escMu
	opts       Options
	allocMu    sync.Mutex // serializes writes to opts.AllocReport
	recMu      sync.Mutex
	recursive  map[*ssa.Function]bool // functions on a static recursion cycle of their package (appendstack.go)
	prog       *ssa.Program
	snapMut    map[*ssa.Global]bool // InitSnapshot: start package variables that change (snapshot.go)
	fset       *token.FileSet
	runtime    *ssa.Package
	pkgs       []*ssa.Package
	pkgOf      map[*types.Package]*ssa.Package // the packages of pkgs
	files      map[*types.Package][]*ast.File
	infos      map[*types.Package]*types.Info
	budget     *textBudget // module text in flight (Options.TextBudget)

	owner map[*ssa.Function]*ssa.Package // functions emitted as strong definitions
	home  homeSet                        // shared functions emitted once (home.go)
	byPkg map[*ssa.Package][]*ssa.Function
	// Packages loaded from export data, and their functions declared
	// without a body (bodyless).
	exportPkg    map[*ssa.Package]bool
	bodylessDecl map[*ssa.Function]bool
	linkname     map[*ssa.Function]string // symbol overrides from //go:linkname
	dynamic      map[string]string        // pkgpath.local -> C symbol from //go:cgo_import_dynamic
	pragmas      map[*ssa.Function]pragma
	marmotDirs   map[*ssa.Function]*marmotDirective // //marmot:fastmath and //marmot:target (marmotdirective.go)
	gpuKernels   map[*ssa.Function]*gpuKernel       // kernel funcs of a -gpu build (gpukernel.go)
	gpuDevice    map[*ssa.Function]*ssa.Package     // functions of other packages that kernels of a package call (gpukernel.go)
	noFuse       map[*ssa.Function]bool             // arm64: kernel funcs and the functions they call, never fused (gpukernel.go)
	loops        map[*token.File][]loopStmt         // loop statements of files with //marmot:unroll (unroll.go)
	wasmImports  map[*ssa.Function]wasmImport       // //go:wasmimport, by function
	// //go:wasmexport by function, the first function exporting each name,
	// and the functions with a //go:wasmimport line (with or without a body).
	wasmExports     map[*ssa.Function]wasmExportDirective
	wasmExportFirst map[string]*ssa.Function
	wasmImportLines map[*ssa.Function]bool

	mu   sync.Mutex
	syms sync.Map // *ssa.Function -> symbol (symbol)
	// Separate compilation: the package of each parsed file, and the
	// packages whose API exposes generic code (genapi, locs.go).
	hasReflect bool            // reflect is part of the program (type links)
	genericPkg map[string]bool // by package path

	goForSites sync.Map // *ssa.Function -> *ssa.Call: the ParallelFor call of a go for literal (gofor.go)

	escMu     sync.Mutex
	recWrap   map[*ssa.Function]bool
	locFiles  sync.Map // file name -> resolved name (locFile)
	esc       escapeState
	regions   regionState
	deep      deepState
	panicMemo map[panicKey]int
	byValue   map[*ssa.Function]map[int]bool
	ctorSlots map[*ssa.Function]*ctorSlot     // ctorslot.go; nil value: not a slot constructor
	slotPlans map[*ssa.Call][]ssa.Instruction // ctorslotptr.go: the zero points of slot calls

	realRootOnce sync.Once
	realRoot     string // the GOROOT the merged one links to (realGOROOT)

	usedMethods     map[string]bool // method keys called through interfaces
	usedMethodsHash string
	pruneFacts      bool // separate build with MARMOT_PRUNE_METHODS=1: modules record prunefacts.go facts
	// droppedPushes: per package, the symbols of the compatibility pushes
	// dropUnusedPushes removed. They differ between programs with the same
	// package source, so they enter PackageKey.
	droppedPushes map[*ssa.Package][]string
	keepExported  bool // reflect method lookups: keep all exported methods
	reflectCall   bool // reflect.Value.Call reachable: emit call adapters
	sigOps        bool // reflect Type.In, Out or MakeFunc reachable (typeClosure, MARMOT_CLOSURE_SIGS)

	ifaceTypes map[string]bool    // canonical names of types that can be in interfaces
	fmaBlocked map[token.Pos]bool // float multiplications under an explicit conversion

	ifaceTypeList []types.Type            // the types of ifaceTypes
	punned        map[string]bool         // types reached by unsafe.Pointer -> *T
	punAll        bool                    // reflect.NewAt reachable: every access is unsafe
	localPun      map[ssa.Value]bool      // conversions only dereferenced in place
	implCache     map[string][]types.Type // interface -> closed-world implementers
	mainPath      string                  // import path of the main package
	globalRead    map[*ssa.Global]bool    // globals read anywhere in the program
	liveFuncs     []*ssa.Function         // the functions computeUsedMethods reached
	deadInitUses  ssacheck.LazyGlobalUses // uses of globals in liveFuncs (MARMOT_PASSCHECK of MARMOT_DEADINIT)
	allUses       ssacheck.LazyGlobalUses // uses of globals in every function (MARMOT_PASSCHECK of static loads)
	varLinkname   map[string]bool         // pkgpath.name of variables named in //go:linkname
	globalLink    map[*ssa.Global]string  // //go:linkname local target for variables
	dylibs        map[string]bool         // libraries named by //go:cgo_import_dynamic

	methodTypesOnce sync.Once
	methodTypes     map[string][]int32 // method name -> types of ifaceTypeList that have one
}

type pragma uint32

const (
	pragmaNoinline pragma = 1 << iota
	pragmaNosplit
	pragmaNoescape
	pragmaNoreturn
)

// NewProgram prepares code generation for all packages of prog.
func NewProgram(prog *ssa.Program, pkgs []*ssa.Package, files map[*types.Package][]*ast.File, opts Options) (*Program, error) {
	if opts.Sizes == nil {
		opts.Sizes = target.Sizes(opts.GOARCH)
	}
	// The main package is the one named main that no other package imports.
	// A test build of a package main has two: the generated test main and
	// the package under test, which the test main imports. gc compiles the
	// latter under its import path, so its symbols do not clash.
	imported := map[*types.Package]bool{}
	for _, pkg := range pkgs {
		for _, imp := range pkg.Pkg.Imports() {
			imported[imp] = true
		}
	}
	mainPath := ""
	for _, pkg := range pkgs {
		if pkg.Pkg.Name() == "main" {
			if imported[pkg.Pkg] {
				notMain.Store(pkg.Pkg, true)
				continue
			}
			mainPath = pkg.Pkg.Path()
		}
	}
	p := &Program{
		files:        files,
		infos:        opts.TypesInfo,
		budget:       newTextBudget(opts.TextBudget, opts.GoDialect),
		mainPath:     mainPath,
		opts:         opts,
		prog:         prog,
		fset:         prog.Fset,
		owner:        map[*ssa.Function]*ssa.Package{},
		byPkg:        map[*ssa.Package][]*ssa.Function{},
		exportPkg:    map[*ssa.Package]bool{},
		bodylessDecl: map[*ssa.Function]bool{},
		linkname:     map[*ssa.Function]string{},
		dynamic:      map[string]string{},
		varLinkname:  map[string]bool{},
		globalLink:   map[*ssa.Global]string{},
		dylibs:       map[string]bool{},
		pragmas:      map[*ssa.Function]pragma{},
		marmotDirs:   map[*ssa.Function]*marmotDirective{},
		gpuKernels:   map[*ssa.Function]*gpuKernel{},
		noFuse:       map[*ssa.Function]bool{},
		gpuDevice:    map[*ssa.Function]*ssa.Package{},
		wasmImports:  map[*ssa.Function]wasmImport{},

		wasmExports:     map[*ssa.Function]wasmExportDirective{},
		wasmExportFirst: map[string]*ssa.Function{},
		wasmImportLines: map[*ssa.Function]bool{},
		passcheck:       ssacheck.FromEnv(opts.Release),
	}
	p.fb = newFallbackState()
	for _, pkg := range pkgs {
		if pkg.Pkg.Path() == "runtime" {
			p.runtime = pkg
		}
		p.pkgs = append(p.pkgs, pkg)
	}
	if p.runtime == nil {
		return nil, fmt.Errorf("package runtime is not loaded")
	}
	p.pkgOf = map[*types.Package]*ssa.Package{}
	for _, pkg := range p.pkgs {
		p.pkgOf[pkg.Pkg] = pkg
		p.collect(pkg)
		// Not prog.ImportedPackage: the incremental loader creates packages
		// checked from source as not importable.
		if pkg.Pkg.Path() == "reflect" {
			p.hasReflect = true
		}
	}
	// The linkname check (and its gc-compatible redirects) and the drop of
	// unpulled compatibility pushes come before the whole-program analyses:
	// a dropped function is never emitted, so it must not widen the method,
	// pun and global-read sets that every other function is compiled with
	// (goccy's reflect compat functions, unpulled, changed the code of
	// errors.init, fmt and 100+ other functions in -release).
	if err := p.checkLinknames(); err != nil {
		return nil, err
	}
	if !opts.Separate {
		p.dropUnusedPushes()
	}
	if !p.opts.Separate {
		p.computeUsedMethods()
	} else {
		p.keepExported = p.opts.KeepExported
		p.pruneFacts = pruneFactsOn() && opts.GOARCH == "wasm" // only the wasm link reads them
		p.reflectCall = p.opts.ReflectCall
		p.punAll = true // no whole-program pun analysis: every access may alias
	}
	p.collectFMABlocks()
	if opts.GPU {
		p.findGPUKernels(p.pkgs, files)
	}
	if opts.GOARCH == "arm64" {
		p.findUnfused(p.pkgs, files)
	}
	if p.opts.Separate {
		p.genericPkg = map[string]bool{}
		for _, pkg := range p.pkgs {
			p.genericPkg[pkg.Pkg.Path()] = genapi.Exposed(pkg.Pkg)
		}
	}
	if opts.InitSnapshot {
		p.snapScan()
	}
	return p, nil
}

// collect finds the functions defined by pkg and its pragmas.
func (p *Program) collect(pkg *ssa.Package) {
	var add func(fn *ssa.Function)
	add = func(fn *ssa.Function) {
		if fn == nil || p.owner[fn] != nil {
			return
		}
		if fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
			return // generic: only instances are compiled
		}
		p.owner[fn] = pkg
		p.byPkg[pkg] = append(p.byPkg[pkg], fn)
		for _, a := range fn.AnonFuncs {
			add(a)
		}
	}
	names := make([]string, 0, len(pkg.Members))
	for n := range pkg.Members {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		switch m := pkg.Members[n].(type) {
		case *ssa.Function:
			if !optItabCache && pkg.Pkg.Path() == "runtime" && itabCacheRuntime[n] {
				continue // only the per-site itab caches call these (itabcache.go)
			}
			add(m)
		case *ssa.Type:
			named, ok := m.Type().(*types.Named)
			if !ok || named.TypeParams().Len() > 0 {
				continue
			}
			for method := range named.Methods() {
				add(p.prog.FuncValue(method))
			}
		}
	}
	// Pragmas and linknames from the syntax.
	for _, fn := range p.byPkg[pkg] {
		decl, ok := fn.Syntax().(*ast.FuncDecl)
		if !ok || decl.Doc == nil {
			continue
		}
		for _, c := range decl.Doc.List {
			p.parseDirective(fn, c.Text)
		}
	}
	p.scanUnroll(pkg)
	if facts := p.opts.Facts[pkg.Pkg.Path()]; facts != nil {
		p.applyFacts(pkg, facts)
	}
	// //go:linkname directives may appear anywhere in a file.
	for _, f := range p.files[pkg.Pkg] {
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if strings.HasPrefix(c.Text, "//go:cgo_import_dynamic ") {
					fs := strings.Fields(c.Text)
					if len(fs) >= 3 {
						p.dynamic[pkg.Pkg.Path()+"."+fs[1]] = fs[2]
					}
					if len(fs) >= 4 {
						p.dylibs[strings.Trim(fs[3], `"`)] = true
					}
					continue
				}
				if !strings.HasPrefix(c.Text, "//go:linkname ") {
					continue
				}
				fs := strings.Fields(c.Text)
				if len(fs) < 2 {
					continue
				}
				if len(fs) >= 3 {
					p.varLinkname[fs[2]] = true // a variable of another package, by symbol
				}
				if g, ok := pkg.Members[fs[1]].(*ssa.Global); ok {
					p.varLinkname[pkg.Pkg.Path()+"."+g.Name()] = true
					if len(fs) >= 3 {
						// Both declarations name one symbol (gc): the
						// variable takes the target's symbol.
						p.globalLink[g] = fs[2]
					}
					continue
				}
				fn, ok := pkg.Members[fs[1]].(*ssa.Function)
				if !ok {
					continue
				}
				if len(fs) >= 3 {
					p.linkname[fn] = fs[2]
				}
			}
		}
	}
}

func (p *Program) parseDirective(fn *ssa.Function, text string) {
	if strings.HasPrefix(text, "//marmot:") && p.parseMarmotDirective(fn, text) {
		return
	}
	switch strings.Fields(text)[0] {
	case "//go:noinline":
		p.pragmas[fn] |= pragmaNoinline
	case "//go:nosplit":
		p.pragmas[fn] |= pragmaNosplit
	case "//go:noescape":
		p.pragmas[fn] |= pragmaNoescape
	case "//go:wasmimport":
		p.wasmImportLines[fn] = true
		if fs := strings.Fields(text); len(fs) == 3 && len(fn.Blocks) == 0 {
			p.wasmImports[fn] = wasmImport{fs[1], fs[2]}
		}
	case "//go:wasmexport":
		fs := strings.Fields(text)
		if len(fs) != 2 {
			p.wasmExports[fn] = wasmExportDirective{usage: true}
			break
		}
		p.wasmExports[fn] = wasmExportDirective{name: fs[1]}
		if _, ok := p.wasmExportFirst[fs[1]]; !ok && fn.Signature.Recv() == nil {
			p.wasmExportFirst[fs[1]] = fn
		}
	}
}

// symbol returns the link name of fn.
func (p *Program) symbol(fn *ssa.Function) string {
	if s, ok := p.syms.Load(fn); ok {
		return s.(string)
	}
	s, _ := p.syms.LoadOrStore(fn, p.computeSymbol(fn))
	return s.(string)
}

func (p *Program) computeSymbol(fn *ssa.Function) string {
	if ln, ok := p.linkname[fn]; ok {
		return ln
	}
	if fn.Origin() != nil && len(fn.TypeArgs()) > 0 {
		var b strings.Builder
		b.WriteString(p.computeSymbol(fn.Origin()))
		b.WriteByte('[')
		for i, t := range fn.TypeArgs() {
			if i > 0 {
				b.WriteByte(',')
			}
			p.writeCanonical(&b, t)
		}
		b.WriteByte(']')
		return b.String()
	}
	if fn.Parent() != nil {
		// Anonymous function: name is parent$N.
		return p.computeSymbol(fn.Parent()) + strings.TrimPrefix(fn.Name(), fn.Parent().Name())
	}
	// A body-less libc_X_trampoline (darwin syscall packages) is the C
	// symbol its //go:cgo_import_dynamic directive names: every reference,
	// including function values, goes straight to it.
	if p.bodyless(fn) && fn.Pkg != nil && strings.HasSuffix(fn.Name(), "_trampoline") {
		if c, ok := p.dynamic[fn.Pkg.Pkg.Path()+"."+strings.TrimSuffix(fn.Name(), "_trampoline")]; ok {
			return c
		}
	}
	// Functions of packages loaded from export data are marked synthetic
	// ("from type information") but are the declared functions.
	declared := fn.Synthetic == "" || strings.HasPrefix(fn.Synthetic, "from type information")
	if declared && fn.Pkg == nil {
		if obj, ok := fn.Object().(*types.Func); ok && obj.Pkg() != nil {
			return p.declaredSymbol(fn, obj.Pkg())
		}
	}
	if fn.Pkg != nil && declared {
		return p.declaredSymbol(fn, fn.Pkg.Pkg)
	}
	// Synthetic functions (wrappers, thunks, instances): the SSA name with
	// full package paths is unique and stable across modules, except for
	// wrappers of unexported methods: (T).m promoted from two embedded
	// types of different packages has one SSA name for two methods, so
	// the method's package is added.
	name := fn.String()
	if obj, ok := fn.Object().(*types.Func); ok && obj != nil && !obj.Exported() && obj.Pkg() != nil {
		name += "@" + obj.Pkg().Path()
	}
	return name
}

// MainPath returns the import path of the main package, or "".
func (p *Program) MainPath() string { return p.mainPath }

// Package returns the SSA packages to compile, in dependency order.
func (p *Program) Packages() []*ssa.Package { return p.pkgs }

func (p *Program) errorf(pos token.Pos, format string, args ...any) *Error {
	return &Error{Pos: p.fset.Position(pos), Msg: fmt.Sprintf(format, args...)}
}

// mustRuntimeFunc returns the runtime function with the given name.
func (p *Program) runtimeFunc(name string) *ssa.Function {
	fn, _ := p.runtime.Members[name].(*ssa.Function)
	return fn
}

var _ = mlir.Ptr

// gDeferOffset returns the byte offset of the _defer field of runtime.g.
func (p *Program) gDeferOffset() (int64, bool) {
	obj := p.runtime.Pkg.Scope().Lookup("g")
	if obj == nil {
		return 0, false
	}
	st, ok := obj.Type().Underlying().(*types.Struct)
	if !ok {
		return 0, false
	}
	offs := p.opts.Sizes.Offsetsof(structFields(st))
	for i := 0; i < st.NumFields(); i++ {
		if st.Field(i).Name() == "_defer" {
			return offs[i], true
		}
	}
	return 0, false
}

// DynamicLibraries returns the libraries named by //go:cgo_import_dynamic
// directives (framework or dylib paths), sorted.
func (p *Program) DynamicLibraries() []string {
	var out []string
	for l := range p.dylibs {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// applyFacts records what collect reads from syntax, for a package loaded
// from export data.
func (p *Program) applyFacts(pkg *ssa.Package, f *loader.Facts) {
	for k, v := range f.Dynamic {
		p.dynamic[pkg.Pkg.Path()+"."+k] = v
	}
	for _, d := range f.Dylibs {
		p.dylibs[d] = true
	}
	for _, ln := range f.Linknames {
		if ln[1] != "" {
			p.varLinkname[ln[1]] = true
		}
		if g, ok := pkg.Members[ln[0]].(*ssa.Global); ok {
			p.varLinkname[pkg.Pkg.Path()+"."+g.Name()] = true
			if ln[1] != "" {
				p.globalLink[g] = ln[1]
			}
			continue
		}
		if fn, ok := pkg.Members[ln[0]].(*ssa.Function); ok && ln[1] != "" {
			p.linkname[fn] = ln[1]
		}
	}
	for _, name := range f.Recover {
		if fn := lookupFunc(p.prog, pkg, name); fn != nil {
			externalRecover.Store(fn, true)
		}
	}
	p.exportPkg[pkg] = true
	for _, name := range f.Bodyless {
		if fn := lookupFunc(p.prog, pkg, name); fn != nil {
			p.bodylessDecl[fn] = true
		}
	}
}

// bodyless reports whether fn is declared without a body (assembly, or
// provided by the C runtime core). Functions of packages loaded from export
// data have no SSA body either; the facts tell which of them were declared
// without one.
func (p *Program) bodyless(fn *ssa.Function) bool {
	if len(fn.Blocks) > 0 {
		return false
	}
	if fn.Pkg != nil && p.exportPkg[fn.Pkg] {
		return p.bodylessDecl[fn]
	}
	return true
}

// lookupFunc finds "F" or "T.M" in pkg (value or pointer receiver).
func lookupFunc(prog *ssa.Program, pkg *ssa.Package, name string) *ssa.Function {
	tn, mn, ok := strings.Cut(name, ".")
	if !ok {
		return pkg.Func(name)
	}
	t, ok := pkg.Members[tn].(*ssa.Type)
	if !ok {
		return nil
	}
	for _, rt := range []types.Type{t.Type(), types.NewPointer(t.Type())} {
		if sel := prog.MethodSets.MethodSet(rt).Lookup(pkg.Pkg, mn); sel != nil {
			return prog.MethodValue(sel)
		}
	}
	return nil
}

// externalRecover holds functions without bodies (loaded from export data)
// that call recover.
var externalRecover sync.Map

// declaredSymbol is the symbol of a declared function or method of pkg.
func (p *Program) declaredSymbol(fn *ssa.Function, pkg *types.Package) string {
	path := rtPath(pkg)
	if recv := fn.Signature.Recv(); recv != nil {
		rt := recv.Type()
		ptr := ""
		if pt, ok := rt.(*types.Pointer); ok {
			rt = pt.Elem()
			ptr = "*"
		}
		name := types.TypeString(rt, func(*types.Package) string { return "" })
		if ptr != "" {
			return fmt.Sprintf("%s.(*%s).%s", path, name, fn.Name())
		}
		return fmt.Sprintf("%s.%s.%s", path, name, fn.Name())
	}
	return path + "." + fn.Name()
}

// sameUnit reports whether an analysis of from may use the body or a
// summary of fn. In separate compilation (incremental dev builds) a
// module's code may depend only on the bodies of its own package and of
// shared functions (wrappers and instances, which every module that uses
// them compiles itself): a function of another package is unknown, whether
// or not its package happens to be loaded from source in this build. The
// rule depends only on the two functions, not on the module asking, so
// memoized summaries stay valid for every module.
func (p *Program) sameUnit(from, fn *ssa.Function) bool {
	if !p.opts.Separate {
		return true
	}
	if from == nil || fn == nil {
		return false
	}
	o := p.owner[fn]
	return o == nil || o == p.owner[from]
}

// calleeFor is the static callee of c when an analysis of from may look
// into it (sameUnit), else nil.
func (p *Program) calleeFor(from *ssa.Function, c *ssa.CallCommon) *ssa.Function {
	fn := c.StaticCallee()
	if fn == nil || !p.sameUnit(from, fn) {
		return nil
	}
	return fn
}
