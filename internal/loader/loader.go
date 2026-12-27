// Package loader loads Go packages against marmot's merged GOROOT and builds
// x/tools SSA for them with generic functions instantiated.
package loader

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
	"github.com/Gaurav-Gosain/marmot/internal/target"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Config controls loading.
type Config struct {
	// RecordInput receives source bytes before parsing or compilation.
	// Calls may overlap. Only the fix command needs these snapshots.
	RecordInput func(path string, data []byte)

	Dir      string   // working directory for pattern resolution
	Root     string   // marmot repository root (holds lib/src and build/)
	Tags     []string // extra build tags; "marmot" is always added
	GOOS     string
	GOARCH   string
	Patterns []string
	Log      func(format string, args ...any) // optional progress log
	// Tests loads the test variant of the (single) package pattern; the
	// root becomes the generated "pkg.test" main package (go list -test).
	Tests bool
	// CC is the C compiler for cgo packages (required when the program uses
	// cgo; the driver passes LLVMTool("clang")), CCFlags flags it needs for
	// the target (cross builds).
	CC      string
	CCFlags []string
	// Overlay replaces or adds source files: absolute path to contents
	// (packages.Config.Overlay, as go build -overlay).
	Overlay map[string][]byte
	// TestmainFiles are files added to the generated test main package of a
	// Tests load (marmot test -cover); their text is in Overlay. The
	// packages they import must be in the program.
	TestmainFiles []string
	// ModFlag is go build's -mod (readonly, mod or vendor), "" for the go
	// command's default. It goes to go list in GOFLAGS.
	ModFlag string

	modCache modCacheFiles // setup's part of Overlay beneath GOMODCACHE
	// HostPackages: the program may import marmot's host packages (web,
	// workers); a module that does not require marmot gets them from Root
	// (hostmod.go).
	HostPackages bool
	// TypesOnly stops after type checking: Program has Packages, All, GOROOT and
	// RealGOROOT, no SSA, and package errors do not fail the load (they stay in each
	// package's Errors). For editor features over code that does not build yet.
	TypesOnly bool
	// AllErrors reports every load and type error: no caps per package or
	// overall, and no "could not import" follow-ons of a package that
	// already has errors.
	AllErrors bool
	// Incremental loads packages from cached export data where possible
	// (incremental.go); only packages that changed, or that NeedSource asks
	// for, are parsed, type checked and get SSA bodies.
	Incremental bool
	// NeedSource reports whether a package must be compiled this build (its
	// code is not cached); key is its IncrementalPackage.ModBase. It is not
	// asked about packages that are type checked from source anyway.
	NeedSource func(p *packages.Package, key string) bool
	// CacheDir holds the export data cache (default build/cache/types).
	CacheDir string
	// Listed receives all packages as soon as the file lists are known.
	// Incremental loads call it before reading sources. A full load
	// gets the lists and syntax together from go/packages.
	Listed func(all []*packages.Package, cgoPkgs map[string]*cgo.Package)
	// BeforeSSA runs after type checking on every package, dependencies
	// first; it may replace Syntax, Types and TypesInfo.
	BeforeSSA func(all []*packages.Package) error
	// AfterSSA runs after SSA is built, before code generation.
	AfterSSA func(prog *ssa.Program, pkgs []*ssa.Package) error
	// BuiltSSA, if set, runs once a package's SSA is built, concurrently
	// for different packages. The driver reads there what it still needs
	// of the package's type checker records and clears them, so that the
	// records of all packages are not live at once with all SSA.
	BuiltSSA func(p *packages.Package)
}

// Program is the loaded and SSA built program.
type Program struct {
	SSA      *ssa.Program
	Packages []*packages.Package // the root packages
	All      []*packages.Package // every package in dependency order
	SSAPkgs  map[*types.Package]*ssa.Package
	GOROOT   string // the merged GOROOT
	// Incremental holds, by package path, the key, whether the package was
	// loaded from source, and its facts (incremental loads only).
	Incremental map[string]*IncrementalPackage
	RealGOROOT  string
	Sizes       types.Sizes
	// Cgo holds the C side of the cgo packages, by package path.
	Cgo map[string]*cgo.Package
	// GoAsm holds the assembler text of the Go assembly the importer takes
	// (MARMOT_GOASM=1), by package path: the driver assembles and links it.
	GoAsm map[string][]byte
}

// setup returns the go/packages configuration and patterns of a load.
func setup(cfg Config) (pcfg *packages.Config, patterns []string, goroot, realRoot string, mc modCacheFiles, err error) {
	if g := os.Getenv("MARMOT_MERGED_GOROOT"); g != "" {
		// A GOROOT with marmot's lib/src already merged in (the browser playground ships
		// one): no go command, no merge.
		goroot, realRoot = g, g
	} else {
		realRoot, err = goEnv("GOROOT")
		if err != nil {
			return nil, nil, "", "", mc, err
		}
		libSrc := filepath.Join(cfg.Root, "lib", "src")
		if v := os.Getenv("MARMOT_LIBSRC"); v != "" {
			libSrc = v
		}
		goroot, err = MergedGOROOTFor(realRoot, libSrc, filepath.Join(cfg.Root, "build"), cfg.GOOS)
		if err != nil {
			return nil, nil, "", "", mc, fmt.Errorf("merged GOROOT: %v", err)
		}
	}
	// purego selects the pure Go fallbacks of packages with assembly.
	tags := append([]string{"marmot", "purego", "noasm", "math_big_pure_go"}, cfg.Tags...)
	env := append(os.Environ(),
		"GOROOT="+goroot,
		"GOCACHE="+GoCache(cfg.Root),
		"CGO_ENABLED=0",
		"GOOS="+cfg.GOOS,
		"GOARCH="+cfg.GOARCH,
		"GOFLAGS="+goFlags(tags, cfg.ModFlag),
		"GOTOOLCHAIN=local",
	)
	pcfg = &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedImports |
			packages.NeedDeps | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo | packages.NeedTypesSizes | packages.NeedModule |
			packages.NeedEmbedFiles | packages.NeedEmbedPatterns,
		Dir:   cfg.Dir,
		Env:   env,
		Tests: cfg.Tests,
	}
	// -modfile goes on the command line of go list, not in GOFLAGS: go/packages asks the go
	// command its version with GO111MODULE=off, where -modfile is an error.
	if m := hostModFlag(cfg); m != "" {
		pcfg.BuildFlags = []string{"-modfile=" + m}
	}
	// The runtime is an implicit dependency of every program. go list cannot
	// mix .go files with package patterns, so for file lists an overlay file
	// that imports runtime joins the named files.
	patterns = append([]string{}, cfg.Patterns...)
	if len(patterns) > 0 && strings.HasSuffix(patterns[0], ".go") {
		for i, p := range patterns {
			if !filepath.IsAbs(p) {
				patterns[i] = filepath.Join(cfg.Dir, p)
			}
		}
		first := patterns[0]
		name, err := packageName(first, cfg.Overlay)
		if err != nil {
			return nil, nil, "", "", mc, err
		}
		extra := filepath.Join(filepath.Dir(first), "zz_marmot_runtime.go")
		pcfg.Overlay = map[string][]byte{extra: []byte("package " + name + "\n\nimport _ \"runtime\"\n")}
		patterns = append(patterns, extra)
	} else {
		patterns = append(patterns, "runtime")
	}
	for k, v := range cfg.Overlay {
		if pcfg.Overlay == nil {
			pcfg.Overlay = map[string][]byte{}
		}
		pcfg.Overlay[k] = v
	}
	if goasmOn() {
		setGoasmTarget(realRoot, cfg.GOOS, cfg.GOARCH)
	}
	if len(pcfg.Overlay) > 0 && !noGoCommand() {
		if dir, err := goEnv("GOMODCACHE"); err == nil {
			if pcfg.Overlay, mc, err = splitOverlay(pcfg.Overlay, dir); err != nil {
				return nil, nil, "", "", mc, err
			}
		}
	}
	return pcfg, patterns, goroot, realRoot, mc, nil
}

// Load loads the packages and builds SSA for all of them.
func Load(cfg Config) (*Program, error) {
	pcfg, patterns, goroot, realRoot, mc, err := setup(cfg)
	if err != nil {
		return nil, err
	}
	cfg.modCache = mc
	t0 := time.Now()
	if goasmOn() {
		if err := goasmPrepass(pcfg, patterns); err != nil {
			fmt.Fprintf(os.Stderr, "marmot: MARMOT_GOASM: %v. marmot keeps the pure Go files of every package.\n", err)
		}
	}
	var pkgs []*packages.Package
	var incr map[*packages.Package]*IncrementalPackage
	var cgoPkgs map[string]*cgo.Package
	if cfg.Incremental {
		roots, _, res, _, cg, err := loadIncremental(cfg, pcfg, patterns, confSig(cfg, goroot, pcfg), cfg.NeedSource)
		if err != nil {
			return nil, err
		}
		pkgs, incr, cgoPkgs = roots, res, cg
	} else if cfg.GOARCH == "wasm" || len(goasmSwapFiles()) > 0 || len(mc.files) > 0 {
		// (Also a load with the assembly file swap: goasmAddImports adds
		// import edges between go list and the type check. And a load
		// with overlay files beneath GOMODCACHE, which the go command
		// refuses: addModCacheFiles adds them.)
		// go/packages type-checks with gc's wasm sizes (8-byte pointers):
		// load every package from source with marmot's (target.Sizes), so
		// unsafe.Sizeof and the layout agree with the 4-byte pointers.
		// Only the incremental loader applies an overlay beneath
		// GOMODCACHE (modCacheFiles): load every package from source too.
		cfg.Incremental = true
		roots, _, _, _, cg, err := loadIncremental(cfg, pcfg, patterns, confSig(cfg, goroot, pcfg),
			func(*packages.Package, string) bool { return true })
		if err != nil {
			return nil, err
		}
		pkgs, cgoPkgs = roots, cg
	} else {
		if pkgs, err = loadFull(pcfg, patterns, cfg.RecordInput); err != nil {
			return nil, err
		}
		var all []*packages.Package
		packages.Visit(pkgs, nil, func(p *packages.Package) { all = append(all, p) })
		if usesCgo(all, pcfg.Env) || len(cfg.TestmainFiles) > 0 {
			// cgo packages need the incremental loader's file handling:
			// load through it, every package from source. So do added
			// test main files (addTestmainFiles).
			// The driver did not ask for an incremental load: lp.Incremental
			// stays unset (no per-package facts or keys).
			cfg.Incremental = true
			roots, _, _, _, cg, err := loadIncremental(cfg, pcfg, patterns, confSig(cfg, goroot, pcfg),
				func(*packages.Package, string) bool { return true })
			if err != nil {
				return nil, err
			}
			pkgs, cgoPkgs = roots, cg
		} else if cfg.Listed != nil {
			cfg.Listed(all, nil)
		}
	}
	if cfg.Log != nil {
		cfg.Log("go list + type check: %v", time.Since(t0).Round(time.Millisecond))
	}
	userRuntime := false
	for _, p := range cfg.Patterns {
		if p == "runtime" {
			userRuntime = true
		}
	}
	if cfg.Tests {
		// Keep only the generated test main (and the runtime): the plain and
		// test variants of the package share a path and must not both be
		// compiled.
		var roots []*packages.Package
		for _, p := range pkgs {
			if strings.HasSuffix(p.ID, ".test") && p.Name == "main" || p.ID == "runtime" {
				roots = append(roots, p)
			}
		}
		pkgs = roots
	}
	if cfg.TypesOnly {
		if len(pkgs) == 0 {
			return nil, fmt.Errorf("no packages matched %v", cfg.Patterns)
		}
		var all []*packages.Package
		packages.Visit(pkgs, nil, func(p *packages.Package) { all = append(all, p) })
		return &Program{Packages: pkgs, All: all, GOROOT: goroot, RealGOROOT: realRoot}, nil
	}
	var errs []string
	var all []*packages.Package
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		all = append(all, p)
		for _, e := range p.Errors {
			if cfg.AllErrors && followOn(p, e) {
				continue
			}
			errs = append(errs, e.Error())
		}
	})
	if len(errs) > 0 {
		if len(errs) > 20 && !cfg.AllErrors {
			errs = append(errs[:20], fmt.Sprintf("too many errors (%d)", len(errs)))
		}
		return nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("no packages matched %v", cfg.Patterns)
	}
	if cfg.BeforeSSA != nil {
		if err := cfg.BeforeSSA(all); err != nil {
			return nil, err
		}
	}
	t1 := time.Now()
	var prog *ssa.Program
	var ssaPkgs []*ssa.Package
	if cfg.Incremental {
		prog, ssaPkgs, err = buildSSAIncremental(pkgs, all, cfg.BuiltSSA)
	} else {
		prog, ssaPkgs, err = buildSSA(pkgs, cfg.BuiltSSA)
	}
	if err != nil {
		return nil, err
	}
	if cfg.AfterSSA != nil {
		if err := cfg.AfterSSA(prog, prog.AllPackages()); err != nil {
			return nil, err
		}
	}
	if cfg.Log != nil {
		cfg.Log("ssa: %v", time.Since(t1).Round(time.Millisecond))
	}
	if cfg.Tests {
		var roots []*packages.Package
		for _, p := range pkgs {
			if p.Name == "main" {
				roots = append(roots, p)
			}
		}
		if len(roots) == 0 {
			return nil, fmt.Errorf("no test files in %v", cfg.Patterns)
		}
		pkgs = roots
	} else if !userRuntime {
		var roots []*packages.Package
		for _, p := range pkgs {
			if p.PkgPath != "runtime" {
				roots = append(roots, p)
			}
		}
		pkgs = roots
	}
	m := map[*types.Package]*ssa.Package{}
	for _, p := range prog.AllPackages() {
		m[p.Pkg] = p
	}
	_ = ssaPkgs
	sizes := pkgs[0].TypesSizes
	if sizes == nil {
		sizes = target.Sizes(cfg.GOARCH)
	}
	lp := &Program{SSA: prog, Packages: pkgs, All: all, SSAPkgs: m, GOROOT: goroot, RealGOROOT: realRoot, Sizes: sizes}
	lp.GoAsm = goasmTexts(all)
	if incr != nil {
		// By path, from the packages the program compiles: a test build
		// also loaded the plain package (p next to p [p.test]), and ranging
		// over incr gave either variant's entry at random.
		lp.Incremental = map[string]*IncrementalPackage{}
		for _, p := range all {
			if ip := incr[p]; ip != nil {
				lp.Incremental[p.PkgPath] = ip
			}
		}
	}
	lp.Cgo = cgoPkgs
	return lp, nil
}

func goEnv(name string) (string, error) {
	// One go env per variable and process (on by default; MARMOT_FASTSTART=0
	// turns it off). A
	// build asked twice for GOROOT (the up-to-date stamp, then the load),
	// about 5 ms each. The key holds what go env reads from the
	// environment, so a daemon serving builds with another environment
	// asks again.
	key := ""
	if os.Getenv("MARMOT_FASTSTART") != "0" {
		key = name + "\x00" + os.Getenv("GOROOT") + "\x00" + os.Getenv("PATH") + "\x00" + os.Getenv("GOTOOLCHAIN") + "\x00" + os.Getenv("GOENV") + "\x00" + os.Getenv(name)
		if v, ok := goEnvMemo.Load(key); ok {
			return v.(string), nil
		}
	}
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %v", name, err)
	}
	v := strings.TrimSpace(string(out))
	if key != "" {
		goEnvMemo.Store(key, v)
	}
	return v, nil
}

var goEnvMemo sync.Map // go env results by variable and environment (MARMOT_FASTSTART=0: none)

// goFlags is the GOFLAGS of marmot's go list: the build tags, and -mod
// when the build sets one.
//
// -buildvcs=false: the loader reads package lists, not build info, and in a git checkout
// go list otherwise stamps the main package's version control state for each call (seven
// git processes for a -release build of hello in the marmot repository). marmot stamps
// version control itself (buildinfo.go, vcsfast.go).
func goFlags(tags []string, mod string) string {
	s := "-buildvcs=false -tags=" + strings.Join(tags, ",")
	if mod != "" {
		s += " -mod=" + mod
	}
	return s
}

// goFlagsTags is the build tags of GOFLAGS value flags, as goFlags writes them. The listers
// that do not run the go command (go/build in the browser, cgo's file match) read the tags
// here, so that they read every form goFlags writes.
func goFlagsTags(flags string) []string {
	var tags []string
	for f := range strings.FieldsSeq(flags) {
		if strings.HasPrefix(f, "--") {
			f = f[1:] // the go command takes -flag and --flag
		}
		if t, ok := strings.CutPrefix(f, "-tags="); ok {
			tags = nil
			for tag := range strings.SplitSeq(t, ",") {
				if tag != "" {
					tags = append(tags, tag)
				}
			}
		}
	}
	return tags
}

// packageName is the package clause of file, read from the overlay when it
// replaces or adds the file (go build -overlay can name files that exist
// only there).
func packageName(file string, overlay map[string][]byte) (string, error) {
	var src any
	if b, ok := overlay[file]; ok {
		src = b
	}
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	return f.Name.Name, nil
}

// buildSSA builds SSA for all packages, turning builder panics into errors.
func buildSSA(pkgs []*packages.Package, built func(*packages.Package)) (prog *ssa.Program, ssaPkgs []*ssa.Package, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error building SSA: %v", r)
		}
	}()
	prog, ssaPkgs = ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	// Debug references (expression -> value) for packages outside GOROOT:
	// codegen needs them to order variable reads after calls like gc does.
	user := map[string]bool{}
	byType := map[*types.Package]*packages.Package{}
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if !IsStandard(p) {
			user[p.PkgPath] = true
		}
		if p.Types != nil {
			byType[p.Types] = p
		}
	})
	for _, p := range prog.AllPackages() {
		if user[p.Pkg.Path()] {
			p.SetDebugMode(true)
		}
	}
	buildAll(prog, byType, built)
	return prog, ssaPkgs, nil
}

// buildAll builds the SSA of every package like prog.Build (in parallel,
// at most GOMAXPROCS at once) and calls built after each package of byType
// is built. Without built it is prog.Build.
func buildAll(prog *ssa.Program, byType map[*types.Package]*packages.Package, built func(*packages.Package)) {
	if built == nil {
		prog.Build()
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, sp := range prog.AllPackages() {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			sp.Build()
			if p := byType[sp.Pkg]; p != nil {
				built(p)
			}
		}()
	}
	wg.Wait()
}

// InputFiles lists every Go file the build of cfg.Patterns reads (all
// packages and dependencies, the runtime included, and outside std the cgo
// and C files go list leaves out without cgo), using the merged
// GOROOT. It is cheap compared with Load and is used for up-to-date checks.
func InputFiles(cfg Config) ([]string, string, error) {
	realRoot, err := goEnv("GOROOT")
	if err != nil {
		return nil, "", err
	}
	libSrc := filepath.Join(cfg.Root, "lib", "src")
	if v := os.Getenv("MARMOT_LIBSRC"); v != "" {
		libSrc = v
	}
	goroot, err := MergedGOROOTFor(realRoot, libSrc, filepath.Join(cfg.Root, "build"), cfg.GOOS)
	if err != nil {
		return nil, "", err
	}
	tags := append([]string{"marmot", "purego", "noasm", "math_big_pure_go"}, cfg.Tags...)
	env := append(os.Environ(), "GOROOT="+goroot, "GOCACHE="+GoCache(cfg.Root), "CGO_ENABLED=0", "GOOS="+cfg.GOOS,
		"GOARCH="+cfg.GOARCH, "GOFLAGS="+goFlags(tags, cfg.ModFlag), "GOTOOLCHAIN=local")
	var modFile []string
	if m := hostModFlag(cfg); m != "" {
		modFile = []string{"-modfile=" + m}
	}
	list := func(patterns ...string) (string, error) {
		cmd := exec.Command("go", append(append(append([]string{"list", "-e", "-deps"}, modFile...), "-f",
			"{{.Dir}}{{range .GoFiles}}\t{{.}}{{end}}{{range .EmbedFiles}}\t{{.}}{{end}}{{if not .Standard}}{{range .IgnoredGoFiles}}\t{{.}}{{end}}{{range .IgnoredOtherFiles}}\t{{.}}{{end}}{{range .HFiles}}\t{{.}}{{end}}{{end}}{{if .Error}}\tERROR{{end}}"), patterns...)...)
		cmd.Dir = cfg.Dir
		cmd.Env = env
		out, err := cmd.Output()
		return string(out), err
	}
	patterns := append([]string{}, cfg.Patterns...)
	var outs []string
	if len(patterns) > 0 && strings.HasSuffix(patterns[0], ".go") {
		for i, p := range patterns {
			if !filepath.IsAbs(p) {
				patterns[i] = filepath.Join(cfg.Dir, p)
			}
		}
		a, err := list(patterns...)
		if err != nil {
			return nil, "", err
		}
		b, err := list("runtime")
		if err != nil {
			return nil, "", err
		}
		outs = []string{a, b}
	} else {
		a, err := list(append(patterns, "runtime")...)
		if err != nil {
			return nil, "", err
		}
		outs = []string{a}
	}
	var files []string
	for _, out := range outs {
		for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
			fs := strings.Split(line, "\t")
			if len(fs) == 0 || fs[0] == "" {
				continue
			}
			for _, f := range fs[1:] {
				if f == "ERROR" {
					return nil, "", fmt.Errorf("package errors")
				}
				files = append(files, filepath.Join(fs[0], f))
			}
		}
	}
	return files, goroot, nil
}

// IsStandard reports whether p is a standard library package: no module
// and a standard import path.
func IsStandard(p *packages.Package) bool {
	return p.Module == nil && isStd(p.PkgPath)
}

// isStd reports whether path looks like a standard library import path
// (no dot in the first element).
func isStd(path string) bool {
	first := path
	if before, _, ok := strings.Cut(path, "/"); ok {
		first = before
	}
	return !strings.Contains(first, ".") && path != "command-line-arguments"
}

// GoCache is the Go build cache for the go commands marmot runs: inside
// marmot's own cache (build/cache, under its size cap and cleaned by marmot
// cache trim and clean), not the user's Go cache, which grew by gigabytes
// because every merged GOROOT path gets its own entries. MARMOT_GOCACHE
// overrides it.
func GoCache(root string) string {
	return hostmod.GoCache(root)
}

// confSig hashes what every package key depends on besides its files.
func confSig(cfg Config, goroot string, pcfg *packages.Config) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s %s %s %q %v\n", goroot, cfg.GOOS, cfg.GOARCH, cfg.Tags, cfg.Tests)
	if goasmOn() {
		h.Write([]byte("goasm\n")) // the declarations it gives bodies
		goasmSwapSig(h)
	}
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			fmt.Fprintf(h, "%s %d %d\n", exe, st.Size(), st.ModTime().UnixNano())
		}
	}
	// cfg.Overlay too: setup keeps files beneath GOMODCACHE out of
	// pcfg.Overlay (splitOverlay).
	over := copyOverlay(pcfg.Overlay, cfg.Overlay)
	var names []string
	for n := range over {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := sha256.Sum256(over[n])
		fmt.Fprintf(h, "%s %x\n", n, s[:8])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// loadFull loads and type checks every package with go/packages.
func loadFull(pcfg *packages.Config, patterns []string, record func(string, []byte)) ([]*packages.Package, error) {
	if swap := goasmSwapFiles(); len(swap) > 0 || record != nil {
		// The assembly importer's file swap (goasmswap.go) goes to the parser.
		pcfg.ParseFile = func(fset *token.FileSet, name string, src []byte) (*ast.File, error) {
			if record != nil {
				record(name, src) // the file on disk, not its replacement
			}
			if data, ok := swap[name]; ok {
				src = data
			}
			return parser.ParseFile(fset, name, src, parser.AllErrors|parser.ParseComments|parser.SkipObjectResolution)
		}
	}
	pkgs, err := packages.Load(pcfg, patterns...)
	if err != nil {
		return nil, err
	}
	// //go:embed: give the embed variables initializers and load again.
	var embedAll []*packages.Package
	packages.Visit(pkgs, nil, func(p *packages.Package) { embedAll = append(embedAll, p) })
	over, _, err := embedOverlays(embedAll, true)
	if err != nil {
		return nil, err
	}
	if over != nil {
		// The edited sources go to the parser, not to the go command (no
		// overlays beneath GOMODCACHE); the file list stays the same.
		parse := pcfg.ParseFile
		pcfg.ParseFile = func(fset *token.FileSet, name string, src []byte) (*ast.File, error) {
			if data, ok := over[name]; ok {
				src = data
			}
			if parse != nil {
				return parse(fset, name, src)
			}
			return parser.ParseFile(fset, name, src, parser.AllErrors|parser.ParseComments|parser.SkipObjectResolution)
		}
		if pkgs, err = packages.Load(pcfg, patterns...); err != nil {
			return nil, err
		}
	}
	return pkgs, nil
}

// buildSSAIncremental builds SSA bodies for the packages loaded from source;
// packages imported from export data get members without bodies.
func buildSSAIncremental(roots, all []*packages.Package, built func(*packages.Package)) (prog *ssa.Program, ssaPkgs []*ssa.Package, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error building SSA: %v", r)
		}
	}()
	var fset *token.FileSet
	for _, p := range all {
		if p.Fset != nil {
			fset = p.Fset
			break
		}
	}
	prog = ssa.NewProgram(fset, ssa.InstantiateGenerics)
	byPkg := map[*packages.Package]*ssa.Package{}
	created := map[*types.Package]bool{}
	for _, p := range all {
		if p.Types == nil || created[p.Types] {
			continue
		}
		created[p.Types] = true
		var sp *ssa.Package
		if p.Syntax != nil {
			sp = prog.CreatePackage(p.Types, p.Syntax, p.TypesInfo, false)
			if p.Module != nil || p.PkgPath == "command-line-arguments" || !isStd(p.PkgPath) {
				sp.SetDebugMode(true)
			}
		} else {
			sp = prog.CreatePackage(p.Types, nil, nil, true)
		}
		byPkg[p] = sp
	}
	byType := map[*types.Package]*packages.Package{}
	for p := range byPkg {
		byType[p.Types] = p
	}
	buildAll(prog, byType, built)
	for _, r := range roots {
		ssaPkgs = append(ssaPkgs, byPkg[r])
	}
	return prog, ssaPkgs, nil
}

// followOn reports whether e is a "could not import" type error of p for an
// import that has errors of its own, which are reported there.
func followOn(p *packages.Package, e packages.Error) bool {
	if e.Kind != packages.TypeError || !strings.Contains(e.Msg, "could not import ") {
		return false
	}
	for path, q := range p.Imports {
		if len(q.Errors) > 0 && strings.Contains(e.Msg, "could not import "+path+" ") {
			return true
		}
	}
	return false
}
