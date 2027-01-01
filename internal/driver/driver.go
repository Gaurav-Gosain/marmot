// Package driver runs the marmot pipeline: load, SSA, MLIR codegen per
// package, backend compilation to objects (cached), and linking.
package driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"github.com/Gaurav-Gosain/marmot/internal/specialize"
	"github.com/Gaurav-Gosain/marmot/internal/target"
	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// Config holds the build options from the command line.
type Config struct {
	// RecordInput receives source bytes before parsing or compilation.
	// Calls may overlap. Only the fix command needs these snapshots.
	RecordInput func(path string, data []byte)

	Root     string // repository root
	Dir      string // working directory
	Output   string // -o
	OptLevel string // -O
	OptSet   bool   // -O was given: compile with LLVM at that level, not tier0
	Emit     string // mlir, llvm, obj, exe, wat (wasip1/wasm: the linked module as text)
	Work     bool   // keep the work directory
	Verbose  bool
	PrintCmd bool // -x
	NoCache  bool
	GC       string
	Target   string
	Dialect  string
	Release  bool   // whole program optimization (-wpo) and all specializations
	Test     bool   // build the package's test binary (go list -test main)
	PGOGen   bool   // instrument for profile generation
	PGO      string // indexed profile to optimize with
	Strip    bool   // -s: no pc table
	TrimPath bool   // -trimpath: no directory of this machine in the output (trimNames)
	// BuildVCS: -buildvcs, auto (default), true or false: stamp the main
	// module's version control state into the build info (buildinfo.go).
	BuildVCS string
	Static   bool // -static: a static executable (Linux: musl)
	// GPU: -gpu, the NVIDIA architecture of the embedded PTX ("" without it).
	// GPUStrict: -gpu=strict, a kernel func that cannot compile to PTX
	// fails the build (also MARMOT_GPU_STRICT=1).
	// GPUFast: -gpu=fast, the math functions of package gpu run libdevice's
	// code on the GPU (also MARMOT_GPU_FAST=1; gpufast.go).
	// GPURemarks: -gpu-remarks, print the loop and GPU remarks.
	GPU        string
	GPUStrict  bool
	GPUFast    bool
	GPURemarks bool
	Race       bool // -race: the race detector (race.go)
	// Cover: -cover (cover.go). CoverMode: -covermode (set, count or
	// atomic; default set, atomic with -race). CoverPkgs: -coverpkg
	// patterns (default: the packages of Patterns).
	Cover     bool
	CoverMode string
	CoverPkgs []string
	// BuildMode: "exe" (default; position dependent on Linux) or "pie", a
	// position independent ELF executable (pie.go).
	BuildMode string
	Trace     string // -trace=full: release builds keep the inlined frames of each call site apart
	Tags      []string
	Patterns  []string
	// Overlay replaces or adds source files: absolute path to contents (as
	// go build -overlay). Builds with one skip the stamp and incremental
	// caches, which read files from disk.
	Overlay map[string][]byte
	// ModFlag is go build's -mod for go list (loader.Config.ModFlag).
	ModFlag string
	Stderr  io.Writer
	// AllErrors reports every load and type error (loader.Config.AllErrors).
	AllErrors bool
	// AllocReport receives the code generator's allocation report (one
	// JSON line per site); without it, $MARMOT_ALLOC_REPORT names a file
	// it is appended to, read per build. Set NoCache too: cached objects
	// skip the code generator.
	AllocReport io.Writer
	// Command is the command line of this process when running it again
	// makes the same build. A build without a change then links newer
	// background objects in another process (relink.go).
	Command []string
}

type build struct {
	fellBack bool // codegen compiled a function without a rejected decision (fallback.go)

	gpuLib         string        // the libdevice bitcode of a -gpu=fast build, or "" (gpufast.go)
	pins           *rootdir.Pins // pins of the cache entries this build reads (rootdir/pin.go)
	mgoErrs        error         // gen errors of .mgo files left out of the overlay (mgo.go)
	coverTestmain  string        // the overlay file that -cover adds to the test main (cover.go)
	cfg            Config
	closers        []func() error   // files opened for this build (the allocation report)
	vcsEarly       func() string    // the stamp's version control key, started at the top of run1 (vcsfast.go)
	epoch          string           // the round of background tier 1 this build links (relink.go)
	upMods         []string         // go.mod, go.sum, go.work of the build (buildStamp)
	up             *upInputs        // the source files of this build, for its up-to-date manifest (upfiles.go)
	keepLocals     bool             // link without -x (the first link of a pc table build)
	snapScript     string           // init snapshot builds: the linker script of the snapshot sections (snapshot.go)
	asmFuncs       []loader.AsmFunc // functions only in Go assembly (named when the link fails on one)
	lastOutput     string           // combined output of the last tool run (run)
	godebugDefault string           // the program's default GODEBUG (godebug.go), set before the link
	modKeys        []string         // per module: a key of its text, or ""
	stream         *backendStream   // backend compiling modules as they are written
	work           string
	start          time.Time
	goos           string // target
	hostImported   bool   // the program imports a host package: see hostPackages
	goarch         string
	testDir        string            // directory of the package under test
	mainPkg        string            // import path of the main package (pc table names)
	dylibs         []string          // from //go:cgo_import_dynamic
	cgoObjs        []string          // objects of the C side of cgo packages
	cgoLDFLAGS     []string          // #cgo LDFLAGS of the cgo packages
	cgoObjPkg      map[string]string // cgo object -> its package (marmot size's C origins)
	rtBitcode      string            // runtime bitcode with the cgo packages' C, when not the installed one
	out            string
	incr           bool // packages without a cached module are loaded from source, the others from export data
	allSource      bool // build1's last try: every package from source, still compiled separately
	try            int  // which try of build1 this is (0, 1, 2)
	keyMu          sync.Mutex
	escHash        map[string]string // package path -> its escape tags' hash (esctags.go), when tags are on
	tagKeys        []string          // per package: the escape tags of its imports its module is built against
	keyMemo        map[string]string // srcKey by package path
	keyBase        string
	progFlags      string // incremental builds: program flags the module keys assume
	logMu          sync.Mutex
	instanceIndex  map[string]int  // instance digest -> stable object in parts
	requiredFrags  map[string]bool // objects needed for relative lines through the final link
	partMu         sync.Mutex
	parts          []codegen.Module // modules after the first of packages split in parts
	partKeys       []string
	partIDs        []partID // which package and part each of parts is (linkOrder)

	// tagSource: packages loaded from source because an earlier try had no
	// escape tags for them (their imports' tags changed). tagMiss collects
	// such packages in this try (escapeTags).
	tagSource map[string]bool
	tagMiss   []string
	tagMu     sync.Mutex
}

func (b *build) haveBackend() bool {
	return fileExists(filepath.Join(b.cfg.Root, "build", "bin", "marmot-backend")) && os.Getenv("MARMOT_NO_BACKEND") == ""
}

func (b *build) logf(format string, args ...any) {
	if b.cfg.Verbose {
		b.logMu.Lock()
		defer b.logMu.Unlock()
		fmt.Fprintf(b.cfg.Stderr, "marmot: %6.0fms "+format+"\n", append([]any{float64(time.Since(b.start).Microseconds()) / 1000}, args...)...)
	}
}

// BuildTest builds the test binary of one package and returns it with the
// directory the tests must run in.
func BuildTest(cfg Config) (exe, dir string, err error) {
	cfg.Test = true
	if cfg.Target = ResolveTarget(cfg.Target); isJSTarget(cfg.Target) {
		cfg = jsConfig(cfg)
	}
	b, err := build1(cfg)
	if b != nil {
		dir = b.testDir
	}
	return b.out, dir, err
}

// Build compiles the packages and writes the output. It returns the output
// path.
func Build(cfg Config) (string, error) {
	cfg.Target = ResolveTarget(cfg.Target)
	// -o in a directory that does not exist yet: go build creates it, and
	// every writer below (the link, llvm-objcopy, -target web and workers)
	// expects it.
	if cfg.Output != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.Output), 0o755); err != nil {
			return "", err
		}
	}
	if cfg.Emit == "wat" {
		return buildWat(cfg)
	}
	if cfg.Target == "workers" {
		return buildWorkers(cfg)
	}
	if cfg.Target == "web" {
		return buildWeb(cfg)
	}
	if isJSTarget(cfg.Target) {
		return buildJS(cfg)
	}
	if dev := cfg.Output; dev != "" {
		if st, err := os.Stat(dev); err == nil && !st.Mode().IsRegular() && !st.IsDir() {
			return buildToDevice(cfg, dev)
		}
	}
	b, err := build1(cfg)
	if err != nil {
		return "", err
	}
	return b.out, nil
}

// buildToDevice builds to a temporary file and writes it to dev, an
// existing file that is not a regular one (-o /dev/null): the link steps
// rename and reread their output, which a device does not allow.
func buildToDevice(cfg Config, dev string) (string, error) {
	dir, err := os.MkdirTemp("", "marmot-out-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }() // best effort: a temp dir
	cfg.Output = filepath.Join(dir, filepath.Base(dev))
	b, err := build1(cfg)
	if err != nil {
		return "", err
	}
	src, err := os.Open(b.out)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }() // read only
	dst, err := os.OpenFile(dev, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close() // the copy's error is the one to report
		return "", err
	}
	return dev, dst.Close()
}

func build1(cfg Config) (*build, error) {
	if err := checkBuildMode(cfg.BuildMode, cfg.Target); err != nil {
		return nil, err
	}
	b := &build{cfg: cfg}
	if u := ssacheck.Unknown(os.Getenv(ssacheck.EnvVar)); len(u) > 0 {
		// A misspelled name would leave a -release build without its checkers.
		return nil, fmt.Errorf("%s names unknown checkers: %s. The known values are %s.", ssacheck.EnvVar, strings.Join(u, ", "), strings.Join(ssacheck.Known, ", "))
	}
	if verifyNote(cfg) {
		// The checkers run while packages compile; cached packages are not checked.
		fmt.Fprintln(cfg.Stderr, "marmot: MARMOT_PASSCHECK checks only the packages this build compiles. Add -nocache to check every package.")
	}
	out, err := b.run1()
	if errors.Is(err, loader.ErrInputsChanged) {
		b.logf("%v. Loading again", err)
		b = &build{cfg: cfg}
		out, err = b.run1()
	}
	if errors.Is(err, errIncrementalMiss) {
		// The program flags changed, or a cached module was removed.
		b.logf("%v; building again", err)
		b = &build{cfg: cfg, try: 1, tagSource: b.tagSourceNext()}
		out, err = b.run1()
	}
	if errors.Is(err, errIncrementalMiss) {
		// Every package from source, with no module from the cache to
		// miss. The build stays incremental (separate compilation, the
		// same module keys): a whole program build (MARMOT_INCREMENTAL=0)
		// drops functions that separate compilation keeps, so the
		// executable depended on whether a cache entry was removed during
		// the build (net/http: 5072408 against 6432952 bytes).
		b.logf("%v; loading every package from source", err)
		b = &build{cfg: cfg, try: 2, allSource: true}
		out, err = b.run1()
	}
	b.out = out
	return b, err
}

// verifyNote reports whether build1 says that the checkers skip cached packages. Only -v
// prints it: stderr carries the JSON lines of MARMOT_OUTPUT=json.
func verifyNote(cfg Config) bool {
	return ssacheck.FromEnv(cfg.Release).Any() && !cfg.NoCache && cfg.Verbose && cfg.Stderr != nil
}

func (b *build) run1() (string, error) {
	defer func() {
		for _, c := range b.closers {
			if err := c(); err != nil {
				fmt.Fprintln(b.cfg.Stderr, "marmot:", err)
			}
		}
		b.closers = nil
	}()
	cfg := b.cfg
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
		b.cfg.Stderr = os.Stderr
	}
	b.start = time.Now()
	if cfg.Emit == "exe" && !cfg.Test && buildInfoOn() {
		b.startVCSKey() // git status runs during the setup and checks below and the input listing
	}
	work, err := newWorkDir()
	if err != nil {
		return "", err
	}
	b.work = work
	if err := markWorkDir(work, cfg.Work); err != nil {
		return "", err
	}
	sweepWorkDirs(b.logf)
	defer func() {
		if before, after, err := TrimCache(cfg.Root, false); err == nil && before != after {
			b.logf("cache trimmed: %s -> %s", fmtMB(before), fmtMB(after))
		}
	}()
	// Trims by other builds keep what this one uses while it runs; the
	// registration ends before this build's own trim above.
	defer rootdir.BeginBuild(cfg.Root)()
	// The backend reads pins of cached modules, not the entries (pin.go).
	b.pins = rootdir.NewPins(cfg.Root)
	defer func() {
		b.logf("%s", b.pins.Summary())
		b.pins.End()
	}()
	if cfg.Work {
		fmt.Fprintf(cfg.Stderr, "WORK=%s\n", work)
	} else {
		defer func() { _ = os.RemoveAll(work) }() // best effort: the sweep removes what is left
		cleanupDirs.add(work)
		defer cleanupDirs.remove(work)
	}
	stop := handleSignals()
	defer stop()

	goos, goarch, err := parseTarget(cfg.Target)
	if err != nil {
		return "", err
	}
	b.goos, b.goarch = goos, goarch
	if err := checkArchLevel(goarch); err != nil {
		return "", err
	}
	if err := checkBackendFlags(); err != nil {
		return "", err
	}
	if goos == "darwin" && runtime.GOOS == "darwin" {
		setMacOSTarget() // macostarget.go: objects and link agree
	}
	if os.Getenv("MARMOT_MGO") == "1" {
		if err := b.mgoOverlay(); err != nil {
			return "", err
		}
		cfg.Overlay = b.cfg.Overlay
	}
	if cfg.Cover {
		if err := b.coverOverlay(); err != nil {
			return "", err
		}
		cfg.Overlay = b.cfg.Overlay
	}
	if b.staticNoCgo() {
		b.cfg.Static, cfg.Static = true, true
		b.logf("CGO_ENABLED=0: a static executable with musl (MARMOT_STATIC_NOCGO=1)")
	}
	if cfg.GPU != "" && goarch == "wasm" {
		return "", fmt.Errorf("-gpu needs a native target: %s/%s programs cannot load the CUDA driver", goos, goarch)
	}
	if cfg.GPURemarks && cfg.GPU == "" {
		return "", fmt.Errorf("-gpu-remarks reports on -gpu builds: add -gpu")
	}
	if err := b.checkGPUFast(); err != nil {
		return "", err
	}
	if err := b.checkRace(); err != nil {
		return "", err
	}
	if err := b.checkTraceV2(); err != nil {
		return "", err
	}
	if err := b.checkMSample(); err != nil {
		return "", err
	}
	if cfg.Static && goos != "linux" {
		return "", fmt.Errorf("-static links Linux executables (with musl); %s executables link the system C library dynamically: add -target linux/%s", goos, goarch)
	}
	// Before the compile: a missing runtime would fail only at the link.
	if err := b.checkRuntime(); err != nil {
		return "", err
	}
	// A clang from PATH of another LLVM than the backend fails on a flag, far from the cause.
	if err := b.checkPathLLVM(); err != nil {
		return "", err
	}
	// A damaged runtime library fails the link, or links wrong code.
	if err := b.checkRuntimeLib(); err != nil {
		return "", err
	}
	// A backend or runtime older than its sources fails far from the cause.
	if err := b.checkSources(); err != nil {
		return "", err
	}
	stamp := ""
	if cfg.Emit == "exe" && !cfg.Test {
		b.epoch = b.tier1Epoch()
		stamp = b.buildStamp(goos, goarch)
		if relinking() {
			if stamp == "" || !b.beginRelink() {
				return cfg.Output, nil
			}
			cfg.Output = b.cfg.Output
		}
		if out, ok := b.upToDate(stamp, cfg.Output); ok {
			b.logf("up to date (stamp %s)", stamp)
			return out, nil
		}
	}
	b.logf("lifetime transforms on: %s", codegen.LifetimeSummary())
	b.setMemoryLimit()
	if err := acquireSlot(b.logf); err != nil {
		return "", err
	}
	defer releaseSlot()
	// The FMA blocks, the one setup fact taken from the type checker's
	// records, are read as each package's SSA is built; then its records
	// are cleared (BuiltSSA), before all SSA is live: that is the
	// driver's largest live heap.
	var fmaMu sync.Mutex
	fmaBlocked := map[token.Pos]bool{}
	lcfg := loader.Config{
		RecordInput: cfg.RecordInput,
		Dir:         cfg.Dir, Root: cfg.Root, Tags: b.loaderTags(), GOOS: b.srcGOOS(), GOARCH: goarch, Patterns: cfg.Patterns,
		Log: b.logf, Tests: cfg.Test, AllErrors: cfg.AllErrors, Overlay: cfg.Overlay, ModFlag: cfg.ModFlag, HostPackages: b.hostPackages(), CC: llvmTool("clang"), CCFlags: b.cgoLoaderFlags(),
		TestmainFiles: b.coverTestmainFiles(),
		BeforeSSA: func(all []*packages.Package) error {
			clear(fmaBlocked) // a second load (host packages) starts again
			if !cfg.Race {
				dropRaceOff(all)
			}
			return specialize.BeforeSSA(&specialize.Input{Packages: all, Release: cfg.Release, GOOS: goos, GOARCH: goarch, Log: b.logf})
		},
		AfterSSA: func(prog *ssa.Program, pkgs []*ssa.Package) error {
			if wasmCastReport(goarch) {
				reportWasmCasts(os.Stderr, prog)
			}
			return specialize.AfterSSA(&specialize.Input{Prog: prog, Pkgs: pkgs, Release: cfg.Release, GOOS: goos, GOARCH: goarch, Log: b.logf})
		},
		BuiltSSA: func(p *packages.Package) {
			if p.Types == nil || p.TypesInfo == nil {
				return
			}
			blocked := codegen.FMABlocked(goarch, map[*types.Package][]*ast.File{p.Types: p.Syntax}, map[*types.Package]*types.Info{p.Types: p.TypesInfo})
			fmaMu.Lock()
			maps.Copy(fmaBlocked, blocked)
			fmaMu.Unlock()
			dropPkgTypesInfo(p)
		},
	}
	if b.incr = b.incremental(); b.incr {
		b.incrementalConfig(&lcfg)
	}
	var parsed *parsedFiles
	if !b.incr && stamp != "" {
		// go/packages returns syntax and file names together. Save the
		// first read, before any embed rewrites or a later edit.
		parsed = new(parsedFiles)
		lcfg.RecordInput = func(path string, src []byte) {
			parsed.record(path, src)
			if cfg.RecordInput != nil {
				cfg.RecordInput(path, src)
			}
		}
	}
	if b.incr || stamp != "" {
		// Freeze the executable inputs and source keys together, before
		// the incremental loader parses files and adds embed helpers.
		lcfg.Listed = func(all []*packages.Package, cg map[string]*cgo.Package) {
			if stamp != "" {
				b.recordUpInputs(all, cg)
			}
			for _, p := range all {
				b.srcKey(p)
			}
		}
	}
	lp, err := loader.Load(lcfg)
	// A program that imports a host package (web/fetch, vec) loads again with the host
	// packages, on every target; a build that imports none loads once, as before.
	if err != nil && !lcfg.HostPackages && loader.MissingHostPackage(err) {
		b.logf("host packages: the program imports one; loading again with them")
		b.hostImported = true
		lcfg.HostPackages = true
		// The first load listed the importers without the host packages:
		// their source keys miss that dependency.
		b.keyMu.Lock()
		clear(b.keyMemo)
		b.keyMu.Unlock()
		lp, err = loader.Load(lcfg)
	}
	if err != nil {
		return "", b.withMgoErrors(err)
	}
	if b.up != nil && b.up.err == nil {
		// Source keys for the module cache may precede the reads too.
		if why := b.up.m.filesChanged(parsed); why != "" {
			return "", fmt.Errorf("%w: %s", loader.ErrInputsChanged, why)
		}
	}
	b.logf("loaded %d packages", len(lp.All))
	for _, p := range lp.All {
		keepGenericInfo(p)
	}
	b.asmFuncs = loader.AsmFuncs(lp.All)
	if len(lp.Packages) != 1 {
		return "", fmt.Errorf("build of %d packages is not supported; name one main package", len(lp.Packages))
	}
	root := lp.Packages[0]
	if cfg.Test {
		// Tests run in the directory of the package under test.
		for _, p := range lp.All {
			if strings.HasSuffix(root.ID, ".test") && p.PkgPath == strings.TrimSuffix(root.PkgPath, ".test") && len(p.GoFiles) > 0 {
				b.testDir = filepath.Dir(p.GoFiles[0])
			}
		}
	}
	if root.Name != "main" && cfg.Emit == "exe" {
		return "", fmt.Errorf("%s is not a main package", root.PkgPath)
	}
	if err := b.prepareCgo(lp.Cgo); err != nil {
		return "", err
	}

	var keepExported, reflectCall bool
	if b.incr {
		keepExported, reflectCall = b.checkProgFlags(lp)
		if f := os.Getenv(StdFactsEnv); f != "" {
			if err := writeStdFacts(f, lp); err != nil {
				return "", err
			}
		}
	}
	files := map[*types.Package][]*ast.File{}
	var ssaPkgs []*ssa.Package
	splitInstances := b.instancePart() && root.Name == "main"
	splitUsers := splitInstances && os.Getenv("MARMOT_USER_PART") == "1"
	users := make(map[*ssa.Package]bool)
	for _, p := range lp.All {
		files[p.Types] = p.Syntax
		if sp := lp.SSAPkgs[p.Types]; sp != nil {
			ssaPkgs = append(ssaPkgs, sp)
			if splitUsers && mainModule(p) {
				users[sp] = true
			}
		}
	}
	filePkgs := map[string]string{}
	for _, p := range lp.All {
		for _, f := range append(append([]string(nil), p.GoFiles...), p.CompiledGoFiles...) {
			filePkgs[f] = p.PkgPath
		}
	}
	var fileNames, trimDirNames map[string]string
	if cfg.TrimPath {
		fileNames = trimNames(lp.GOROOT, lp.All)
		trimDirNames = trimDirs(lp.GOROOT, lp.All)
	}
	// The records of packages with generics stay, for localTypeArgs.
	infos := map[*types.Package]*types.Info{}
	for _, p := range lp.All {
		infos[p.Types] = p.TypesInfo
	}
	opts := codegen.Options{GOOS: goos, TypesInfo: infos, FMABlocked: fmaBlocked, GOARCH: goarch, Sizes: lp.Sizes, FilePkgs: filePkgs, FileNames: fileNames, TrimDirs: trimDirNames, GoDialect: cfg.Dialect == "go", Release: cfg.Release, GoForGoroutines: b.tier0(), LineLocs: !b.tier0() && cfg.OptLevel != "0" && os.Getenv("MARMOT_LOC_COLS") != "1", NoptrSections: true, GCVars: !b.tier0(), InitSections: initSections(goos), InitSnapshot: b.initSnapshot(), HomeInstances: b.homeInstances(), MergedGOROOT: lp.GOROOT, StdPkgs: stdPkgs(lp), XDefs: b.xdefs(),
		PCFragments:   b.pclnFrags(),
		RelativeLines: splitUsers && b.relativeLines(),
		Separate:      b.incr, Facts: incrementalFacts(lp), KeepExported: keepExported, ReflectCall: reflectCall,
		AllocReport: b.allocReport(), TextBudget: b.textBudget(), Race: cfg.Race, GPU: cfg.GPU != "", Reactor: reactorMode(cfg.BuildMode), ReactorMain: cfg.BuildMode == "workers"}
	cg, err := codegen.NewProgram(lp.SSA, ssaPkgs, files, opts)
	if err != nil {
		return "", err
	}
	b.mainPkg = cg.MainPath()
	mainSSA := lp.SSAPkgs[root.Types]

	// Generate MLIR for every package in parallel, skipping packages whose
	// inputs are unchanged since a previous build produced their object.
	pkgs := cg.Packages()
	n := len(pkgs)
	if root.Name == "main" {
		n++
	}
	mods := make([]codegen.Module, n)
	b.escapeTags(lp, cg, pkgs)
	if len(b.tagMiss) > 0 && !b.allSource {
		// A package loaded without its body has no cached tags for the
		// tags of its imports: the next try loads it from source, so the
		// output is that of a cold build.
		sort.Strings(b.tagMiss)
		return "", fmt.Errorf("%w: escape tags of %s", errIncrementalMiss, strings.Join(b.tagMiss, ", "))
	}
	if checkEscTags() && b.escHash != nil {
		if err := checkTagsSound(cg, lp, ssaPkgs, files, opts); err != nil {
			return "", err
		}
	}
	pkgKeys := b.packageKeys(lp, cg, pkgs)
	if b.canStream() {
		st, err := b.startStream(n)
		if err != nil {
			return "", err
		}
		b.stream = st
		defer func() {
			if b.stream != nil {
				b.stream.abort()
			}
		}()
	}
	cacheable := func(i int) bool {
		// Home instances: a module's text does not say which shared
		// functions it left to the instances module, so it is not reused.
		return i < len(pkgs) && pkgKeys[i] != "" && !cfg.NoCache && cfg.Emit != "mlir" && !b.homeInstances()
	}
	// Generation starts the largest packages first, so that none of them
	// is left running alone at the end.
	order := make([]int, n)
	cost := make([]int, n)
	for i := range order {
		order[i] = i
		if i < len(pkgs) {
			cost[i] = cg.PackageInstrs(pkgs[i])
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return cost[order[a]] > cost[order[b]] })
	seed := schedSeed()
	if seed != 0 {
		rand.New(rand.NewPCG(seed, 0)).Shuffle(n, func(a, b int) { order[a], order[b] = order[b], order[a] })
	}
	gen := func(need func(i int) bool) error {
		errs := make([]error, n)
		var wg sync.WaitGroup
		sem := make(chan struct{}, genJobs())
		for _, i := range order {
			if !need(i) || mods[i].Text != nil || mods[i].Path != "" {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				if seed != 0 {
					time.Sleep(schedDelay(seed, i))
				}
				var parts []codegen.Module
				var failed atomic.Bool // a part of package i failed to save in the cache
				switch {
				case i == len(pkgs):
					mods[i], errs[i] = cg.GenerateMain(mainSSA)
				// A named file has no package key. Without one spillParts
				// cannot pair its optimized importer with the instance text.
				case splitInstances && (pkgs[i] == mainSSA || users[pkgs[i]]) && cacheable(i) && cost[i] <= b.partInstrs()*3/2:
					var reason string
					pkg := pkgs[i]
					parts, reason, errs[i] = cg.GenerateInstanceParts(pkg, users[pkg])
					if users[pkg] {
						b.logf("user part: %s: %s", pkg.Pkg.Path(), reason)
					} else {
						b.logf("instance part: %s", reason)
					}
					if errs[i] == nil {
						mods[i], parts = parts[0], parts[1:]
					}
				case b.partInstrs() > 0:
					// Each part after the first is written out as soon as it is
					// generated (spillPart), so their texts are not all held.
					parts, errs[i] = cg.GenerateParts(pkgs[i], b.partInstrs(), func(c int, pm *codegen.Module) error {
						return b.spillPart(i, c, pm, cacheable(i), &failed, pkgKeys, n)
					})
					if errs[i] == nil {
						mods[i], parts = parts[0], parts[1:]
					}
				default:
					mods[i], errs[i] = cg.Generate(pkgs[i])
				}
				if errs[i] == nil {
					errs[i] = b.spillParts(i, &mods[i], parts, cacheable(i), &failed, pkgKeys, n)
				}
			}()
		}
		wg.Wait()
		codegen.WriteSSAStats()
		var msgs []string
		for _, e := range errs {
			if e != nil {
				msgs = append(msgs, e.Error())
			}
		}
		if len(msgs) > 0 {
			return fmt.Errorf("%s", strings.Join(msgs, "\n"))
		}
		return nil
	}
	if b.frontEnd() {
		// Only the root package's module.
		root := slices.Index(pkgs, mainSSA)
		if err := gen(func(i int) bool { return i == root }); err != nil {
			return "", err
		}
		b.reportFallbacks(cg)
		out := cfg.Output
		if out == "" {
			out = defaultOutput(lp.Packages[0], cfg.Emit)
		}
		return out, os.WriteFile(out, []byte(mods[root].Text.String()), 0o644)
	}
	// Modules without a package key (file arguments, the entry module) are
	// always generated; they are small.
	if err := gen(func(i int) bool { return !cacheable(i) }); err != nil {
		return "", err
	}
	skipped := 0
	b.tagKeys = b.moduleTagKeys(lp, pkgs)
	for i := range pkgs {
		if cacheable(i) {
			paths, esc, instanceKey, ok := b.cachedParts(pkgKeys[i])
			if ok && !b.tagsMatch(i, esc) {
				// Built against other escape tags of its imports: stale. A
				// package loaded without its body is then loaded from
				// source by the retry (checkIncremental). The new module
				// replaces the entry by a rename: nothing is removed that
				// another build may read.
				ok = false
			}
			if ok {
				mods[i] = codegen.Module{Name: pkgs[i].Pkg.Path(), Path: paths[0], InstanceKey: instanceKey}
				if b.stream != nil {
					b.stream.send(i, paths[0], b.moduleJobKey(i, pkgKeys[i], &mods[i]), pkgs[i].Pkg.Path())
				}
				for c, path := range paths[1:] {
					key := b.textKey(i, partKey(pkgKeys[i], esc, c+1))
					if instanceKey != "" {
						key = instanceKey // addPart shares one object across importers
					}
					b.addPart(codegen.Module{Name: pkgs[i].Pkg.Path(), Path: path}, key, n, partID{i, c + 1})
				}
				skipped++
			}
		}
	}
	b.logf("codegen skipped for %d unchanged packages", skipped)
	if err := b.checkIncremental(lp, pkgs, mods); err != nil {
		return "", err
	}
	if err := gen(func(i int) bool { return mods[i].Path == "" }); err != nil {
		return "", err
	}
	if err := b.addInstances(cg, n); err != nil {
		return "", err
	}
	// In parallel: the type aliasing and the write take about 1 s on a large
	// program's 350 MB of text.
	eachParallel(len(pkgs), func(i int) {
		if cacheable(i) && !mods[i].FellBack && mods[i].Path == "" {
			mods[i].Path = b.saveModule(pkgKeys[i], b.escSum(i), mods[i].Text.Segments())
		}
	})
	// The package key stands for a module's text (the MLIR cache relies on
	// that too), so the backend need not read and hash unchanged modules.
	b.modKeys = make([]string, len(mods))
	for i := range pkgs {
		if cacheable(i) && !mods[i].FellBack && mods[i].Path != "" {
			b.modKeys[i] = b.moduleJobKey(i, pkgKeys[i], &mods[i])
		}
	}
	mods = append(mods, b.parts...)
	b.modKeys = append(b.modKeys, b.partKeys...)
	b.logf("generated %d modules", len(mods))
	b.reportFallbacks(cg)

	defaultName := defaultOutput(root, cfg.Emit)
	out := cfg.Output
	if out == "" {
		out = defaultName
	}

	if cfg.Emit == "mlir" {
		// The root package's module.
		for i, p := range pkgs {
			if p == mainSSA {
				return out, os.WriteFile(out, []byte(mods[i].Text.String()), 0o644)
			}
		}
	}

	// What the link and the rest of this function need of the program is
	// taken here. The backend and the link tools then run in other processes
	// while the driver waits, and need none of it: drop it and give its
	// memory back beside them (linkdrop.go).
	mainIndex := slices.Index(pkgs, mainSSA)
	user := make([]bool, len(pkgs))
	for i, pkg := range pkgs {
		user[i] = users[pkg]
	}
	relativeLines := opts.RelativeLines
	links := cfg.Emit != "llvm" && cfg.Emit != "obj"
	var gobjs []string
	var infoText, infoVersion string
	if links {
		b.dylibs = cg.DynamicLibraries()
		if gobjs, err = b.goasmObjects(lp.GoAsm); err != nil {
			return "", err
		}
		b.godebugDefault = b.defaultGODEBUG(lp)
		infoText, infoVersion = b.buildInfoText(lp), goVersion(lp.GOROOT)
	}
	var alive []func() (string, bool)
	if linkDropCheck != nil {
		alive = weakRefs(lp, cg)
	}
	lp, cg, pkgs, mainSSA, root, files, infos, ssaPkgs, users = nil, nil, nil, nil, nil, nil, nil, nil, nil
	opts = codegen.Options{}
	freed := make(chan struct{})
	go func() {
		defer close(freed)
		freeProgram(b.logf)
	}()

	var objs []string
	if b.stream != nil {
		st := b.stream
		b.stream = nil
		objs, err = st.finish(b)
	} else {
		want := -1 // -emit llvm: only the root package's module
		if cfg.Emit == "llvm" {
			want = mainIndex
		}
		objs, err = b.compile(mods, cfg.Emit, want)
	}
	<-freed
	if err != nil {
		return "", err
	}
	// Record the objects before linkOrder changes their module indices.
	// A tier 1 importer can contain the helper's inlined locations. A
	// private spill has no instance key, but keeps the same part ID.
	var bases map[string]codegen.LineBase
	var required map[string]bool
	if relativeLines {
		bases = make(map[string]codegen.LineBase)
		required = make(map[string]bool)
		for i := range user {
			if user[i] {
				has, err := readLineBases(mods[i].Path, bases)
				if err != nil {
					return "", err
				}
				if has {
					required[objs[i]] = true
				}
			}
		}
		for _, j := range b.instanceIndex {
			if required[objs[b.partIDs[j].pkg]] {
				required[objs[n+j]] = true
			}
		}
	}
	objs = b.linkOrder(objs, n)
	if cfg.Emit == "exe" {
		objs = expandParts(objs, required)
	}
	if relativeLines {
		if err := b.resolveUserLines(objs, bases, required); err != nil {
			return "", err
		}
		b.requiredFrags = required
	}
	b.logf("compiled %d objects", len(objs))
	if !links && mainIndex >= 0 {
		return out, copyFile(objs[mainIndex], out)
	}
	objs = append(objs, b.cgoObjs...)
	objs = append(objs, gobjs...)
	if n, err := layoutPad(); err != nil {
		return "", err
	} else if pad, err := b.layoutPadObject(n); err != nil {
		return "", err
	} else if pad != "" {
		objs = append([]string{pad}, objs...) // first: everything after it moves by n
	}
	if infoText != "" {
		obj, err := b.buildInfoObject(infoVersion, infoText)
		if err != nil {
			return "", err
		}
		objs = append(objs, obj)
	}
	mods, b.parts = nil, nil
	if linkDropCheck != nil {
		linkDropCheck(len(alive), stillReachable(alive))
	}
	if err := b.link(objs, out); err != nil {
		return "", asmLinkError(err, b.asmFuncs)
	}
	if b.typeIndex() {
		if err := writeTypeIndex(out); err != nil {
			return "", fmt.Errorf("index type links: %w", err)
		}
	}
	b.logf("linked %s", out)
	if !b.fellBack {
		b.saveStamp(stamp, out, defaultName) // else the next build would copy the executable and print no warning
	}
	if relinking() {
		return out, nil
	}
	b.startTier1()
	b.stdAuto()
	return out, nil
}

// spill writes module i to its file as soon as it is generated (the MLIR
// cache for a cacheable module, else the work directory) and drops its
// text, so the texts of all modules are never held at once.
func (b *build) spill(i int, m *codegen.Module, cacheable bool, keys []string) error {
	if b.cfg.Emit == "mlir" {
		return nil
	}
	if cacheable && !m.FellBack {
		if p := b.saveModule(keys[i], b.escSum(i), m.Text.Segments()); p != "" {
			m.Spilled(p)
			if b.stream != nil {
				b.stream.send(i, p, b.moduleJobKey(i, keys[i], m), m.Name)
			}
			return nil
		}
	}
	p := filepath.Join(b.work, fmt.Sprintf("m%03d.mlir", i))
	if err := writeModuleFile(p, b.moduleHead(m), m.Text.Segments()); err != nil {
		return err
	}
	m.Spilled(p)
	if b.stream != nil {
		b.stream.send(i, p, "", m.Name)
	}
	return nil
}

// moduleHead is the first line of module m's file in the work directory:
// its name with -work (writeModuleFile writes the aliased text after it).
func (b *build) moduleHead(m *codegen.Module) []byte {
	if b.cfg.Work {
		return []byte("// " + m.Name + "\n")
	}
	return nil
}

func defaultOutput(p *packages.Package, emit string) string {
	name := filepath.Base(p.PkgPath)
	if p.PkgPath == "command-line-arguments" && len(p.GoFiles) > 0 {
		name = strings.TrimSuffix(filepath.Base(p.GoFiles[0]), ".go")
	}
	switch emit {
	case "mlir":
		return name + ".mlir"
	case "llvm":
		return name + ".ll"
	case "obj":
		return name + ".o"
	}
	return name
}

// compile turns modules into object files (or .ll for -emit llvm), reusing
// cached objects keyed by the MLIR text and the flags. With want >= 0 the
// backend writes only module want's output: the other modules still give
// their summaries and bodies (from its cache), so that output is the same.
func (b *build) compile(mods []codegen.Module, emit string, want int) ([]string, error) {
	backend := filepath.Join(b.cfg.Root, "build", "bin", "marmot-backend")
	haveBackend := b.haveBackend()
	if b.cfg.Dialect == "go" && !haveBackend {
		return nil, fmt.Errorf("-dialect=go needs build/bin/marmot-backend")
	}
	ext := ".o"
	if emit == "llvm" {
		ext = ".ll"
	}
	objs := make([]string, len(mods))
	ins := make([]string, len(mods))
	werrs := make([]error, len(mods))
	eachParallel(len(mods), func(i int) {
		m := mods[i]
		ins[i] = m.Path
		if m.Text != nil {
			ins[i] = filepath.Join(b.work, fmt.Sprintf("m%03d.mlir", i))
			werrs[i] = writeModuleFile(ins[i], b.moduleHead(&m), m.Text.Segments())
		}
		objs[i] = filepath.Join(b.work, fmt.Sprintf("m%03d%s", i, ext))
	})
	for _, err := range werrs {
		if err != nil {
			return nil, err
		}
	}
	if haveBackend {
		// The backend caches every step ("Batch driver and
		// cache"); it needs all modules for cross-package summaries.
		var list strings.Builder
		for i := range mods {
			out := objs[i]
			if want >= 0 && i != want {
				out = "-" // no output
			}
			if i < len(b.modKeys) && b.modKeys[i] != "" {
				fmt.Fprintf(&list, "%s %s %s\n", ins[i], out, b.modKeys[i])
			} else {
				fmt.Fprintf(&list, "%s %s\n", ins[i], out)
			}
		}
		listFile := filepath.Join(b.work, "jobs.txt")
		if err := os.WriteFile(listFile, []byte(list.String()), 0o644); err != nil {
			return nil, err
		}
		emitKind := "obj"
		if emit == "llvm" {
			emitKind = "llvm"
		}
		if rt := b.rtLib("rtcore.bc"); fileExists(rt) {
			if err := b.checkRuntimeBitcode(rt); err != nil {
				return nil, err
			}
		}
		if err := b.run(backend, b.backendArgs(emitKind, listFile)...); err != nil {
			names := make(map[string]string, len(mods))
			for i, m := range mods {
				names[ins[i]] = m.Name
			}
			return nil, errors.New(inputNames(err.Error(), names))
		}
		b.logBackendTimes()
		return objs, nil
	}
	// Fallback without the backend: mlir-translate and clang per module.
	var wg sync.WaitGroup
	errs := make([]error, len(mods))
	sem := make(chan struct{}, maxJobs())
	for i := range mods {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			ll := strings.TrimSuffix(objs[i], ext) + ".ll"
			if emit == "llvm" {
				ll = objs[i]
			}
			if err := b.run(llvmTool("mlir-translate"), "--mlir-to-llvmir", ins[i], "-o", ll); err != nil {
				errs[i] = err
				return
			}
			if emit != "llvm" {
				errs[i] = b.run(llvmTool("clang"), "-c", "-O"+b.cfg.OptLevel, "-Wno-override-module", "-o", objs[i], "-x", "ir", ll)
			}
		})
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	return objs, nil
}

func (b *build) link(objs []string, out string) error {
	rt := b.rtLib("librtcore.a")
	if err := b.checkRuntime(); err != nil {
		return err
	}
	if b.goarch == "wasm" {
		return b.linkWasm(objs, rt, out)
	}
	if b.cfg.Static {
		if ok, err := b.linkCross(objs, rt, out); ok {
			return err
		}
		return fmt.Errorf("-static needs the musl sysroot of %s/%s and ld.lld: %s", b.goos, b.goarch, b.crossLinkNote())
	}
	if b.cross() {
		if ok, err := b.linkCross(objs, rt, out); ok {
			return err // an executable for the target, linked here
		}
		b.logf("cross build: a bundle to link on the target; for an executable here: %s", b.crossLinkNote())
		return b.linkBundle(objs, rt, out)
	}
	if checkLinksOn() && b.goos != "darwin" {
		if err := checkLinkOrderRecords(objs); err != nil {
			return err
		}
	}
	if b.initSnapshot() && b.snapScript == "" {
		return b.linkSnapshot(objs, out, b.link)
	}
	if b.wantPcln() {
		return b.linkWithPcln(objs, func(extra []string, o string) error {
			return b.link1(objs, rt, o, extra)
		}, out)
	}
	return b.link1(objs, rt, out, nil)
}

// link1 runs the linker once.
func (b *build) link1(objs []string, rt, out string, extra []string) error {
	return b.link1Run(b.link1Args(objs, rt, out, extra), objs, out)
}

// link1Args is the clang arguments of link1.
func (b *build) link1Args(objs []string, rt, out string, extra []string) []string {
	args := []string{"-o", out}
	args = append(args, objs...)
	args = append(args, rt)
	args = append(args, b.raceLinkArgs()...)
	args = append(args, "-lpthread")
	if b.cfg.PGOGen {
		args = append(args, "-fprofile-generate")
	}
	args = append(args, linkLibraries(b.dylibs)...)
	if runtime.GOOS != "darwin" {
		// Before the user's flags: a -pie or -no-pie in #cgo LDFLAGS or
		// MARMOT_LDFLAGS comes later and wins (clang takes the last one),
		// as in the cross link.
		args = append(args, b.pieArgs(pieLink{clang: linuxLinker()})...)
	}
	args = append(args, b.cgoLDFLAGS...)
	// MARMOT_LDFLAGS: extra linker flags (measurements, for example
	// -Wl,--icf=all).
	args = append(args, strings.Fields(os.Getenv("MARMOT_LDFLAGS"))...)
	if mp := os.Getenv("MARMOT_LINKMAP"); mp != "" && runtime.GOOS == "darwin" {
		args = append(args, "-Wl,-map,"+mp)
	}
	if runtime.GOOS == "darwin" {
		// Only main is exported: every other symbol becomes local and -x
		// drops it from the symbol table (Go symbol names are long).
		args = append(args, "-Wl,-dead_strip")
		if !keepSymbols() {
			if !b.keepLocals {
				args = append(args, "-Wl,-x")
			}
			args = append(args, "-Wl,-exported_symbol,_main")
			if !b.wantPcln() {
				args = append(args, "-Wl,-S") // no debug map
			}
		}
	} else {
		// start-stop-gc: __start_marmot_tlinks does not keep the type link
		// entries alive, so an entry goes with its dead descriptor (each is
		// SHF_LINK_ORDER on that descriptor's section).
		args = append(args, "-Wl,--gc-sections", "-Wl,-z,start-stop-gc")
		args = append(args, linuxLinker()...)
		if linkerFallback() {
			b.logf("link: no ld.lld found: clang's default linker links (MARMOT_LD=bfd selects it without this line)")
		}
		args = append(args, b.noptrLinkArgs()...)
		args = append(args, b.snapLinkArgs()...)
		if !b.wantPcln() && !keepSymbols() {
			args = append(args, "-s")
		}
	}
	if o := b.cfg.OptLevel; o != "s" && o != "z" {
		// Keep parallel GC in programs that never start a goroutine (rtcore).
		if runtime.GOOS == "darwin" {
			args = append(args, "-Wl,-u,_rt_gc_parallel_enable")
		} else {
			args = append(args, "-Wl,-u,rt_gc_parallel_enable")
		}
	}
	return append(args, extra...)
}

// testBeforeLink, when a test sets it, runs once the link arguments are
// made, right before the linker starts: TestTrimDuringLink trims the cache
// there, as another process may.
var testBeforeLink func(root string)

// link1Run links with args: through the cached ld command when there is
// one, else through clang.
func (b *build) link1Run(args, objs []string, out string) error {
	if testBeforeLink != nil {
		testBeforeLink(b.cfg.Root)
	}
	if os.Getenv("MARMOT_LINK_VIA_CLANG") == "" {
		if ld, ok := b.ldCommand(args, objs, out); ok {
			if err := b.run(ld[0], ld[1:]...); err == nil {
				return nil
			}
			// A stale template (SDK or toolchain update): drop it and let
			// clang link, which also reports the real error if any.
			b.dropLdCache()
		}
	}
	c := linkClang(b.cfg.Root)
	return b.run(c.prog, c.args(args...)...)
}

// wpo reports whether the backend compiles all modules as one program
// (cross-package inlining, dead code removal): release builds only (
// "Two build modes"). Objects then depend on every module, so the object
// cache key covers all of them.
func (b *build) wpo() bool {
	switch os.Getenv("MARMOT_WPO") {
	case "0":
		return false
	case "1":
		return b.cfg.Emit == "exe"
	}
	return b.cfg.Release && b.cfg.Emit == "exe"
}

// toolTimeout bounds every external tool run.
func toolTimeout() time.Duration {
	if v := os.Getenv("MARMOT_TOOL_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return 10 * time.Minute
}

// toolTimeoutFor is the deadline of a run of the tool at path: none (0) for
// marmot-backend unless MARMOT_TOOL_TIMEOUT is set. The backend limits
// itself per job in CPU time (Watchdog.cpp) and dies with marmot; a flat
// deadline for the whole batch killed slow but healthy builds (a cold
// tuios -release takes 330 s of backend at two jobs, more on a busy
// machine).
func toolTimeoutFor(path string) time.Duration {
	if filepath.Base(path) == "marmot-backend" && os.Getenv("MARMOT_TOOL_TIMEOUT") == "" {
		return 0
	}
	return toolTimeout()
}

// toolContext is a context with the deadline of toolTimeoutFor(path).
func toolContext(path string) (context.Context, context.CancelFunc) {
	if d := toolTimeoutFor(path); d > 0 {
		return context.WithTimeout(context.Background(), d)
	}
	return context.WithCancel(context.Background())
}

// backendArgs are the marmot-backend arguments for a batch of jobs read
// from the file batch ("-": stdin).
func (b *build) backendArgs(emitKind, batch string) []string {
	jobs := maxJobs()
	if batch == "-" {
		jobs = genJobs()
	}
	args := []string{"-O", b.cfg.OptLevel, "--emit=" + emitKind, "--batch=" + batch, "-j", fmt.Sprint(jobs)}
	if b.wpo() {
		args = append(args, "-wpo")
	}
	if b.cfg.Race {
		args = append(args, "-race")
	}
	if b.cfg.PGOGen {
		out := b.cfg.Output
		if out == "" {
			out = "."
		}
		dir, _ := filepath.Abs(filepath.Dir(out))
		args = append(args, "-pgo-gen="+filepath.Join(dir, "marmot-%m.profraw"))
	}
	if b.cfg.PGO != "" {
		p, _ := filepath.Abs(b.cfg.PGO)
		args = append(args, "-pgo="+p)
	}
	if !b.cfg.NoCache {
		args = append(args, "-cache-dir", filepath.Join(b.cfg.Root, "build", "cache", "backend"))
		if b.tier1() {
			args = append(args, "-tier1-spool", b.tier1Spool())
			if tier1Sync() {
				args = append(args, "-tier1-spool-cached")
			}
		}
	}
	if b.rtBitcode != "" {
		args = append(args, "--rt-bitcode="+b.rtBitcode)
	} else if bc := b.rtLib("rtcore.bc"); fileExists(bc) {
		args = append(args, "--rt-bitcode="+bc)
	}
	if b.cross() {
		args = append(args, "--target="+b.goos+"/"+b.goarch)
	}
	if b.goarch == "wasm" {
		// (The backend turns on the setjmp lowering for wasm itself.)
		// LLVM 22's WebAssembly FastISel (-O0 code generation) addresses
		// memory with a GEP's i64 index as it is, which wasm32 rejects
		// (i32.load8_u of an i64): selection DAG instead.
		args = append(args, "-fast-isel=false")
		if b.wasmSIMD() {
			args = append(args, wasmfile.SIMDBackendArg)
		}
		// The frame chain names functions as gc does: the main package
		// is main (as marmot-pcln -main-pkg names it on other targets).
		if wasmFrames() && b.mainPkg != "" {
			args = append(args, "-wasm-frames-main="+b.mainPkg)
		}
	}
	if cpu := b.amd64CPU(); cpu != "" && !backendFlagSet("mcpu") {
		args = append(args, "-mcpu="+cpu)
	}
	if attr := b.arm64Attr(); attr != "" && !backendFlagSet("mattr") {
		args = append(args, "-mattr="+attr)
	}
	// x86-64 builds other than dev: no branch crosses or ends on a 32-byte
	// boundary, so a hot loop's macro-fused cmp+jcc does not take the JCC
	// erratum slowdown of Skylake-derived cores (bench iface at -O 2 ran 17%
	// slower when a smaller runtime moved its loop onto a boundary). The
	// padding adds about 2% code. MARMOT_BRANCH_ALIGN=0 turns it off.
	if b.goarch == "amd64" && !b.tier0() && os.Getenv("MARMOT_BRANCH_ALIGN") != "0" &&
		!strings.Contains(os.Getenv("MARMOT_BACKEND_FLAGS"), "branches-within-32B") {
		args = append(args, "-x86-branches-within-32B-boundaries")
	}
	if b.cfg.GPU != "" {
		args = append(args, "-gpu="+b.cfg.GPU)
		if b.gpuStrict() {
			args = append(args, "-gpu-strict")
		}
		if p := b.gpuLibdevice(); p != "" {
			args = append(args, "-gpu-libdevice="+p)
		}
		if b.cfg.GPURemarks {
			args = append(args, "-loops-remarks")
			os.Setenv("MARMOT_GPU_REMARKS", "1") // the backend's kernel compiler reads it
		}
	}
	args = append(args, b.backendBuildArgs(b.cfg.Emit)...)
	if b.cfg.Verbose {
		args = append(args, "-time")
	}
	return args
}

// wasmSIMD reports whether a wasip1/wasm build uses the 128-bit SIMD
// instructions (simd128): MARMOT_WASM_SIMD=1 turns them on. LLVM then
// vectorizes loops and lowers vector intrinsics to v128 code, and wasm-ld
// names simd128 in the target_features section, which wasm-opt reads. Every
// current browser, node, workerd and wasmtime runs such modules. An engine
// without SIMD (Safari before 16.4) rejects the whole module when it
// compiles it: no run-time check is possible inside one module. A -mattr in
// MARMOT_BACKEND_FLAGS wins (the backend takes the option once).
func (b *build) wasmSIMD() bool {
	return b.goarch == "wasm" && os.Getenv("MARMOT_WASM_SIMD") == "1" && !backendFlagSet("mattr")
}

// amd64CPU is the x86-64 level GOAMD64 asks for beyond v1 (the backend's
// default, as gc's): v3 adds AVX2 and FMA, so the code no longer runs on
// CPUs without them, and float results may change where multiply and add
// fuse (as with gc). "" for v1 and other architectures.
func (b *build) amd64CPU() string {
	if b.goarch != "amd64" {
		return ""
	}
	switch v := os.Getenv("GOAMD64"); v {
	case "v2", "v3", "v4":
		return "x86-64-" + v
	}
	return ""
}

// arm64Attr is the backend's -mattr for GOARM64 beyond the default v8.0
// (target.ARM64Level.LLVMFeatures): the code then needs a CPU with those
// features. "" for v8.0 and other architectures; checkArchLevel rejects an
// invalid value before the build starts.
func (b *build) arm64Attr() string {
	if b.goarch != "arm64" {
		return ""
	}
	l, err := target.ParseGOARM64(os.Getenv("GOARM64"))
	if err != nil {
		return ""
	}
	return l.LLVMFeatures()
}

// checkArchLevel rejects a GOAMD64 or GOARM64 value that gc rejects, with
// gc's message, for a build of that architecture.
func checkArchLevel(goarch string) error {
	switch goarch {
	case "amd64":
		_, err := target.ParseGOAMD64(os.Getenv("GOAMD64"))
		return err
	case "arm64":
		_, err := target.ParseGOARM64(os.Getenv("GOARM64"))
		return err
	}
	return nil
}

// checkBackendFlags rejects a response file (a word @path) in
// MARMOT_BACKEND_FLAGS. LLVM expands it after it reads the variable, so the
// options in the file would reach the backend unseen by the driver: the
// -mcpu=native check, the -mcpu and -mattr the driver derives from GOAMD64
// and GOARM64, and the build stamp, which records only the path and so
// returns an executable built from other options.
func checkBackendFlags() error {
	for _, w := range backendFlagWords(os.Getenv("MARMOT_BACKEND_FLAGS")) {
		if strings.HasPrefix(w, "@") {
			return fmt.Errorf("MARMOT_BACKEND_FLAGS: %s is a response file, and marmot does not read response files. Write the options in MARMOT_BACKEND_FLAGS", w)
		}
	}
	return nil
}

// backendFlagSet reports whether MARMOT_BACKEND_FLAGS sets the backend
// option name: a word -name or --name, alone (the value follows) or with
// =value. A path or value that only contains the name does not count.
func backendFlagSet(name string) bool {
	_, ok := backendFlag(name)
	return ok
}

// backendFlag is the value MARMOT_BACKEND_FLAGS gives the backend option
// name (the last setting, as the backend reads it), and whether it sets it.
// A value-taking option written without = takes the next word, whatever it
// is, as LLVM's command line parser does.
func backendFlag(name string) (string, bool) {
	ws := backendFlagWords(os.Getenv("MARMOT_BACKEND_FLAGS"))
	val, set := "", false
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		if !strings.HasPrefix(w, "-") {
			continue
		}
		n, v, hasVal := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(w, "-"), "-"), "=")
		if n != name {
			continue
		}
		if !hasVal && i+1 < len(ws) {
			i++
			v = ws[i]
		}
		val, set = v, true
	}
	return val, set
}

// backendFlagWords splits MARMOT_BACKEND_FLAGS into words as the backend
// does (cl::ParseCommandLineOptions with an environment variable uses
// LLVM's TokenizeGNUCommandLine): spaces, tabs and newlines separate words,
// a backslash takes the next character as it is, and ' or " quote a run of
// characters, in which a backslash also takes the next character.
// -mcpu="native" is the word -mcpu=native.
func backendFlagWords(s string) []string {
	var out []string
	var tok strings.Builder
	white := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	for i := 0; i < len(s); i++ {
		if tok.Len() == 0 {
			for i < len(s) && white(s[i]) {
				i++
			}
			if i == len(s) {
				break
			}
		}
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			tok.WriteByte(s[i])
		case c == '"' || c == '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				tok.WriteByte(s[i])
			}
		case white(c):
			out = append(out, tok.String())
			tok.Reset()
		default:
			tok.WriteByte(c)
		}
	}
	if tok.Len() > 0 {
		out = append(out, tok.String())
	}
	return out
}

// logBackendTimes prints the backend's phase totals (-time).
func (b *build) logBackendTimes() {
	b.printRemarks()
	if !b.cfg.Verbose {
		return
	}
	for l := range strings.SplitSeq(b.lastOutput, "\n") {
		if strings.HasPrefix(l, "sum of jobs") || strings.HasPrefix(l, "batch:") || strings.HasPrefix(l, "startup") || strings.HasPrefix(l, "tier0:") {
			b.logf("backend: %s", strings.Join(strings.Fields(l), " "))
		}
	}
}

// gpuStrict: -gpu=strict or MARMOT_GPU_STRICT=1 in a -gpu build.
func (b *build) gpuStrict() bool {
	return b.cfg.GPU != "" && (b.cfg.GPUStrict || os.Getenv("MARMOT_GPU_STRICT") == "1")
}

// printRemarks prints the backend's loop and GPU remarks ("loops: ..." and
// "gpu: ..." lines), which it writes only when asked: MARMOT_BACKEND_FLAGS
// with -loops-remarks, or MARMOT_GPU_REMARKS set. A kernel func that runs
// on the CPU in a -gpu build ("gpu: kernel ...") is always reported.
func (b *build) printRemarks() {
	all := b.cfg.GPURemarks || strings.Contains(os.Getenv("MARMOT_BACKEND_FLAGS"), "-loops-remarks") ||
		os.Getenv("MARMOT_GPU_REMARKS") != ""
	if !all && b.cfg.GPU == "" {
		return
	}
	for l := range strings.SplitSeq(b.lastOutput, "\n") {
		if strings.HasPrefix(l, "gpu: kernel ") || all && (strings.HasPrefix(l, "loops: ") || strings.HasPrefix(l, "gpu: ")) {
			fmt.Fprintln(b.cfg.Stderr, l)
		}
	}
}

func (b *build) run(name string, args ...string) error {
	if b.cfg.PrintCmd {
		fmt.Fprintln(b.cfg.Stderr, name+" "+strings.Join(args, " "))
	}
	ctx, cancel := toolContext(name)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf
	startGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	children.add(cmd.Process.Pid)
	err := cmd.Wait()
	children.remove(cmd.Process.Pid)
	killGroup(cmd.Process.Pid) // stragglers in the tool's group
	outb := outBuf.Bytes()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%s timed out after %v", filepath.Base(name), toolTimeoutFor(name))
	}
	b.lastOutput = string(outb)
	if err != nil {
		return fmt.Errorf("%s failed: %v\n%s", filepath.Base(name), err, toolMessage(string(outb)))
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// envTarget is the target that GOOS and GOARCH in the environment select, as
// for the go command: "" when both are unset or name the host, else
// GOOS/GOARCH (an unset one is the host's). GOOS=js GOARCH=wasm is the js
// target.
func envTarget() string {
	goos, goarch := os.Getenv("GOOS"), os.Getenv("GOARCH")
	if goos == "" && goarch == "" {
		return ""
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	if goos == runtime.GOOS && goarch == runtime.GOARCH {
		return ""
	}
	return goos + "/" + goarch
}

// parseTarget turns "-target os/arch" (or "") into GOOS and GOARCH.
func parseTarget(t string) (string, string, error) {
	if t == "" {
		return runtime.GOOS, runtime.GOARCH, nil
	}
	parts := strings.Split(t, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("bad -target %q: want os/arch, for example linux/amd64", t)
	}
	switch t {
	case "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64", "wasip1/wasm":
		return parts[0], parts[1], nil
	}
	why := ""
	if t == envTarget() {
		why = " from GOOS and GOARCH"
	}
	return "", "", fmt.Errorf("unsupported -target %q%s (darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, wasip1/wasm, js/wasm, web, workers)", t, why)
}

// cross reports whether the target differs from the host.
func (b *build) cross() bool { return b.goos != runtime.GOOS || b.goarch != runtime.GOARCH }

// rtLib returns the runtime core library file for the target.
func (b *build) rtLib(name string) string {
	if b.cfg.Race {
		return filepath.Join(b.cfg.Root, "build", "lib", "race", name) // race.go
	}
	if b.traceV2() && !b.cfg.Static && !b.cross() {
		return filepath.Join(b.cfg.Root, "build", "lib", "tracev2", name) // tracev2.go
	}
	if b.msample() && !b.cfg.Static && !b.cross() {
		return filepath.Join(b.cfg.Root, "build", "lib", "msample", name) // msample.go
	}
	if b.cfg.Static {
		// The runtime of static builds is compiled against musl.
		return filepath.Join(b.cfg.Root, "build", "lib", b.goos+"-"+b.goarch+"-musl", name)
	}
	if b.cross() {
		return filepath.Join(b.cfg.Root, "build", "lib", b.goos+"-"+b.goarch, name)
	}
	if b.initSnapshot() {
		return filepath.Join(b.cfg.Root, "build", "lib", "snap", name) // make -C runtime/core snap
	}
	return filepath.Join(b.cfg.Root, "build", "lib", name)
}

// checkRuntime fails when an executable build has no runtime core library
// for its target, and names the make command that builds it.
func (b *build) checkRuntime() error {
	if b.cfg.Emit != "exe" {
		return nil
	}
	if rt := b.rtLib("librtcore.a"); !fileExists(rt) {
		if b.cfg.Race || ((b.traceV2() || b.msample()) && !b.cfg.Static && !b.cross()) {
			return fmt.Errorf("%s is missing; run %q in %s", rt, b.rtMake(), b.cfg.Root)
		}
		return fmt.Errorf("%s is missing; run %s", rt, b.runtimeAddCommand())
	}
	return nil
}

// rtMake is the make command that builds the runtime core library that
// rtLib names.
func (b *build) rtMake() string {
	switch {
	case b.cfg.Race:
		return "make -C runtime/core race"
	case b.traceV2() && !b.cfg.Static && !b.cross():
		return "make -C runtime/core tracev2"
	case b.msample() && !b.cfg.Static && !b.cross():
		return "make -C runtime/core msample"
	case b.cfg.Static:
		return fmt.Sprintf("make -C runtime/core GOOS=%s GOARCH=%s LIBC=musl", b.goos, b.goarch)
	case b.cross():
		return fmt.Sprintf("make -C runtime/core GOOS=%s GOARCH=%s", b.goos, b.goarch)
	}
	return "make rtcore"
}

// linkBundle writes, for a cross build, a directory at out holding the
// objects, the runtime core library and link.sh, to link on the target.
func (b *build) linkBundle(objs []string, rt, out string) error {
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	var names []string
	for i, o := range objs {
		name := fmt.Sprintf("m%03d.o", i)
		if err := copyFile(o, filepath.Join(out, name)); err != nil {
			return err
		}
		names = append(names, name)
	}
	if err := copyFile(rt, filepath.Join(out, "librtcore.a")); err != nil {
		return err
	}
	noptr := ""
	if b.goos != "darwin" {
		if err := os.WriteFile(filepath.Join(out, "noptr.ld"), []byte(noptrScript), 0o644); err != nil {
			return err
		}
		noptr = " -Wl,-T,noptr.ld"
	}
	if b.goos != "darwin" {
		for _, a := range b.pieArgs(pieLink{bundle: true}) {
			noptr += " " + a
		}
	}
	exe := filepath.Base(out)
	script := fmt.Sprintf(`#!/bin/sh
# Link the %s/%s program built by marmot: sh link.sh [output]
# The output defaults to %s inside this directory; a relative path is
# relative to the current directory.
set -e
dir="$(cd "$(dirname "$0")" && pwd)"
out="${1:-$dir/%s}"
case "$out" in /*) ;; *) out="$PWD/$out" ;; esac
cd "$dir"
# -z start-stop-gc needs lld or GNU ld (gold, the default of some clangs,
# rejects it).
ld=
if command -v ld.lld >/dev/null 2>&1; then ld=-fuse-ld=lld
elif command -v ld.bfd >/dev/null 2>&1; then ld=-fuse-ld=bfd
fi
${CC:-clang} $ld -o "$out" %s librtcore.a -lpthread -Wl,--gc-sections -Wl,-z,start-stop-gc%s -s%s
`, b.goos, b.goarch, exe, exe, strings.Join(names, " "), noptr, shellArgs(b.cgoLDFLAGS))
	return os.WriteFile(filepath.Join(out, "link.sh"), []byte(script), 0o755)
}

// linkLibraries turns //go:cgo_import_dynamic library paths into linker
// arguments: -framework NAME for system frameworks, the path itself for
// other dylibs; libSystem is linked anyway. Unused ones are dropped by
// -dead_strip_dylibs.
func linkLibraries(libs []string) []string {
	var args []string
	seen := map[string]bool{}
	for _, l := range libs {
		if strings.Contains(l, "libSystem") || strings.HasPrefix(l, "/usr/lib/libc.") {
			continue
		}
		var a []string
		if before, _, ok := strings.Cut(l, ".framework/"); ok && runtime.GOOS == "darwin" {
			name := filepath.Base(before)
			a = []string{"-framework", name}
		} else if runtime.GOOS == "darwin" && strings.HasPrefix(l, "/usr/lib/lib") {
			// /usr/lib/libresolv.9.dylib -> -lresolv (the file is only in
			// the dyld shared cache).
			name := strings.TrimPrefix(filepath.Base(l), "lib")
			if i := strings.IndexByte(name, '.'); i > 0 {
				name = name[:i]
			}
			a = []string{"-l" + name}
		} else {
			continue // other platforms: libc only for now
		}
		k := strings.Join(a, " ")
		if !seen[k] {
			seen[k] = true
			args = append(args, a...)
		}
	}
	if len(args) > 0 && runtime.GOOS == "darwin" {
		args = append(args, "-Wl,-dead_strip_dylibs")
	}
	return args
}

// expandParts replaces an object the backend split into groups by the
// objects listed in its OUT.parts file (OUT first; "Large
// modules"). Each output inherits its module's fragment requirement.
func expandParts(objs []string, required map[string]bool) []string {
	var out []string
	for _, o := range objs {
		data, err := os.ReadFile(o + ".parts")
		if err != nil {
			out = append(out, o)
			continue
		}
		for l := range strings.SplitSeq(string(data), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				if required[o] {
					required[l] = true
				}
				out = append(out, l)
			}
		}
	}
	return out
}

// xdefs are the string variables set at build time, as go's linker -X:
// test binaries report testing.Testing() true, as go test builds them.
func (b *build) xdefs() map[string]string {
	if b.cfg.Test {
		return map[string]string{"testing.testBinary": "1"}
	}
	return nil
}

// writeXDefs adds the build-time string variables to a cache key.
func (b *build) writeXDefs(w io.Writer) {
	x := b.xdefs()
	keys := make([]string, 0, len(x))
	for k := range x {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "X %s=%q\n", k, x[k])
	}
}

// stdPkgs returns the import paths of the standard library packages of the
// load.
func stdPkgs(lp *loader.Program) map[string]bool {
	m := map[string]bool{}
	for _, p := range lp.All {
		if loader.IsStandard(p) {
			m[p.PkgPath] = true
		}
	}
	return m
}

// moduleTextVersion changes when the driver changes module text after
// codegen (aliasTypes), so keys made from package keys change with it. The
// work file and the cached file of a module have the same text.
const moduleTextVersion = "t1"

// allocReport returns the writer of the allocation report for this build:
// the configured one, or the file $MARMOT_ALLOC_REPORT names (opened per
// build, appended to, closed when the build ends).
func (b *build) allocReport() io.Writer {
	if b.cfg.AllocReport != nil {
		return b.cfg.AllocReport
	}
	p := os.Getenv("MARMOT_ALLOC_REPORT")
	if p == "" {
		return nil
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	b.closers = append(b.closers, f.Close)
	return f
}

// dropPkgTypesInfo clears the type checker's records of p if it declares
// no generic function or type: once p's SSA is built, code generation reads
// type info only for the FMA blocks (read first) and for the local types of
// generic functions (localTypeArgs). On tuios the records are about 0.35 GB
// of the 1.33 GB largest live heap, at the end of the SSA build.
func dropPkgTypesInfo(p *packages.Package) {
	if p.TypesInfo == nil || p.Types == nil || declaresGeneric(p.Types) {
		return
	}
	*p.TypesInfo = types.Info{}
}

// declaresGeneric reports whether pkg declares a generic function or type.
func declaresGeneric(pkg *types.Package) bool {
	sc := pkg.Scope()
	for _, name := range sc.Names() {
		switch o := sc.Lookup(name).(type) {
		case *types.Func:
			if o.Signature().TypeParams().Len() > 0 {
				return true
			}
		case *types.TypeName:
			if n, ok := o.Type().(*types.Named); ok && n.TypeParams().Len() > 0 {
				return true
			}
		}
	}
	return false
}

// initSections reports whether package init code goes in its own text
// section (codegen/initsect.go). On by default for ELF and macOS targets
// since their gates (perfcmp dev, O2 and release, exit 0, on each host);
// MARMOT_INITSECT=0 turns it off. ios keeps it opt-in (MARMOT_INITSECT=1).
func initSections(goos string) bool {
	switch os.Getenv("MARMOT_INITSECT") {
	case "0":
		return false
	case "1":
		return true
	}
	return goos != "ios"
}
