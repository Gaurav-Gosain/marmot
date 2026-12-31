// Command marmot compiles Go programs to native executables through MLIR.
//
//	marmot build [flags] [packages]
//	marmot run [flags] package|files... [arguments]
//	marmot test [flags] [packages]
//	marmot fix, explain, cache, version, completion
//
// marmot --help lists the commands; marmot COMMAND -h its flags.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

func main() {
	stop := startProfile()
	if wd, err := os.Getwd(); err == nil {
		loadMarmotEnv(wd, os.Stderr)
	}
	code := run(os.Args[1:])
	stop()
	os.Exit(code)
}

// buildFlags are the flags of build and run.
type buildFlags struct {
	out, opt, trace, pgo, emit, tags, gc, target, dialect, buildmode, buildvcs  *string
	overlay, mod, asmflags                                                      *string
	strip, pgoGen, release, work, verbose, printCmd, nocache, allocs, allocsAll *bool
	static, trimpath, gpuRemarks, race, cover                                   *bool
	covermode, coverpkg                                                         *string
	gpu                                                                         *gpuFlag
	output                                                                      outputFlags
}

// gpuFlag is -gpu (PTX for sm_75, the oldest GPU generation supported) or
// -gpu=sm_XX, and ",strict" or "strict": a kernel func that cannot compile
// to PTX fails the build, and ",fast" or "fast": the math functions of
// package gpu run libdevice's code on the GPU.
type gpuFlag struct {
	arch   string
	strict bool
	fast   bool
}

func (g *gpuFlag) String() string   { return g.arch }
func (g *gpuFlag) IsBoolFlag() bool { return true }
func (g *gpuFlag) Set(s string) error {
	switch s {
	case "true":
		g.arch = "sm_75"
		return nil
	case "false":
		g.arch, g.strict, g.fast = "", false, false
		return nil
	}
	g.arch = "sm_75"
	for w := range strings.SplitSeq(s, ",") {
		if w == "strict" {
			g.strict = true
			continue
		}
		if w == "fast" {
			g.fast = true
			continue
		}
		n := strings.TrimPrefix(w, "sm_")
		if n == w || n == "" || strings.Trim(n, "0123456789") != "" {
			return fmt.Errorf("-gpu takes an NVIDIA architecture such as sm_75 or sm_86, strict and fast, not %q", s)
		}
		g.arch = w
	}
	return nil
}

// newBuildFlags defines the flags of build and run. The same set drives
// parsing and the help text.
func newBuildFlags(name string) (*flag.FlagSet, *buildFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	b := &buildFlags{}
	b.out = fs.String("o", "", "output file")
	b.opt = fs.String("O", "", "optimization level: 0, 1, 2, 3, s, z (default 2, 3 with -release)")
	b.trace = fs.String("trace", "", "traceback detail of -release builds: full keeps the inlined frames of each call site apart (as dev builds do)")
	b.strip = fs.Bool("s", false, "omit the pc table (tracebacks without file:line)")
	b.race = fs.Bool("race", false, "enable the race detector (linux/amd64): reports data races as go build -race does, exit status 66 when one was found")
	b.cover = fs.Bool("cover", false, "build with coverage instrumentation: the program writes coverage data to $GOCOVERDIR (as go build -cover)")
	b.covermode = fs.String("covermode", "", "coverage mode: set, count or atomic (default set, atomic with -race); implies -cover")
	b.coverpkg = fs.String("coverpkg", "", "comma separated patterns of the packages to cover (default: the packages built); implies -cover")
	b.trimpath = fs.Bool("trimpath", false, "record no directory of this machine in the output: standard library files as runtime/proc.go, module files as module path plus file (as go build -trimpath)")
	b.pgoGen = fs.Bool("pgo-gen", false, "build an instrumented binary that writes marmot-<id>.profraw next to itself")
	b.pgo = fs.String("pgo", "", "profile guided optimization with this indexed profile (llvm-profdata merge -o FILE *.profraw)")
	b.release = fs.Bool("release", os.Getenv("MARMOT_RELEASE") == "1", "release build: whole program optimization, -O3, all specializations (default from $MARMOT_RELEASE=1)")
	b.emit = fs.String("emit", "exe", "output kind: mlir, llvm, obj, exe, or wat with -target wasip1/wasm")
	b.work = fs.Bool("work", false, "print and keep the temporary work directory")
	b.verbose = fs.Bool("v", false, "print progress and timing")
	b.tags = fs.String("tags", "", "comma separated build tags")
	b.printCmd = fs.Bool("x", false, "print the commands run")
	b.nocache = fs.Bool("nocache", false, "do not use the object cache")
	b.allocs = fs.Bool("allocs", false, "report the allocation sites of the main module: heap or stack, and why (rebuilds without the object cache)")
	b.allocsAll = fs.Bool("allocs-all", false, "like -allocs, for every package")
	b.gpu = &gpuFlag{}
	fs.Var(b.gpu, "gpu", "offload parallel loops and kernel funcs to an NVIDIA GPU when one is present at run time (PTX for sm_75, or -gpu=sm_XX; -gpu=strict fails the build when a kernel func cannot run on the GPU; -gpu=fast runs the gpu math functions with libdevice from the CUDA toolkit; MARMOT_GPU=0 at run time keeps the code on the CPU)")
	b.gpuRemarks = fs.Bool("gpu-remarks", false, "with -gpu: print, for each parallel loop, whether it became a GPU kernel and why not (rebuilds without the object cache)")
	b.static = fs.Bool("static", false, "link a static executable (Linux: with the musl C library, after marmot sysroot add -libc musl GOOS/GOARCH)")
	b.gc = fs.String("gc", "precise", "garbage collector: precise or none")
	b.buildvcs = fs.String("buildvcs", "auto", "stamp the main module's version control state into the build info: auto (in a git repository), true or false (as go build -buildvcs)")
	b.buildmode = fs.String("buildmode", "exe", "exe (on Linux at a fixed address), or pie: a position independent executable on Linux, with ASLR of the image")
	b.target = fs.String("target", "", "target triple (default: host)")
	b.dialect = fs.String("dialect", os.Getenv("MARMOT_DIALECT"), "MLIR dialect level: llvm or go (default: go with -release, llvm otherwise, or $MARMOT_DIALECT)")
	b.overlay = fs.String("overlay", "", "JSON file of source files to replace or add, as go build -overlay ({\"Replace\": {path: file}})")
	b.mod = fs.String("mod", "", "module mode of the go command: readonly, mod or vendor (as go build -mod)")
	b.asmflags = fs.String("asmflags", "", "accepted as go build takes it, and not used: marmot assembles no Go assembly outside the standard library")
	b.output = addOutputFlags(fs)
	return fs, b
}

func cmdBuild(args []string, run bool) int {
	name := "build"
	if run {
		name = "run"
	} else if os.Getenv("GO111MODULE") == "off" {
		// GOPATH mode, which marmot does not build. Turbopack builds its
		// own Go source parser this way, a tool it runs on the build
		// machine and never ships: gc builds it.
		return forwardGo(append([]string{"build"}, args...))
	}
	fs, b := newBuildFlags(name)
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return usageError(name, err)
	}
	if err := applyGOFLAGS(fs); err != nil {
		return usageError(name, err)
	}
	out, opt, trace, pgo, emit, tags, gc, target, dialect := b.out, b.opt, b.trace, b.pgo, b.emit, b.tags, b.gc, b.target, b.dialect
	strip, pgoGen, release, work, verbose, printCmd, nocache := b.strip, b.pgoGen, b.release, b.work, b.verbose, b.printCmd, b.nocache
	of := b.output
	rep := of.reporter(name)
	optSet := *opt != "" // an explicit -O level selects LLVM over tier0
	if *opt == "" {
		*opt = "2"
		if *release {
			*opt = "3"
		}
	}
	switch *opt {
	case "0", "1", "2", "3", "s", "z":
	default:
		return rep.Usage(fmt.Sprintf("marmot: bad -O level %q", *opt))
	}
	if *dialect == "" {
		*dialect = "llvm"
		if *release {
			*dialect = "go"
		}
	}
	switch *dialect {
	case "llvm", "go":
	default:
		return rep.Usage(fmt.Sprintf("marmot: bad -dialect %q", *dialect))
	}
	switch *emit {
	case "mlir", "llvm", "obj", "exe", "wat":
	default:
		return rep.Usage(fmt.Sprintf("marmot: bad -emit kind %q", *emit))
	}
	rest := fs.Args()
	var patterns, progArgs []string
	if run {
		// Go files, or a single package, then program arguments.
		i := 0
		for i < len(rest) && strings.HasSuffix(rest[i], ".go") {
			i++
		}
		if i == 0 && len(rest) > 0 {
			i = 1
		}
		patterns, progArgs = rest[:i], rest[i:]
		if *emit != "exe" {
			return rep.Usage("marmot run: -emit must be exe")
		}
	} else {
		patterns = rest
	}
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 2
	}
	wd, _ := os.Getwd()
	cfg := driver.Config{
		Root: root, Dir: wd, Output: *out, OptLevel: *opt, OptSet: optSet, Emit: *emit, Work: *work,
		Verbose: *verbose, PrintCmd: *printCmd, NoCache: *nocache, GC: *gc, Target: *target,
		Dialect: *dialect, Patterns: patterns, Stderr: os.Stderr, Release: *release, PGOGen: *pgoGen, PGO: *pgo, Strip: *strip, Trace: *trace,
		Static: *b.static, TrimPath: *b.trimpath, BuildMode: *b.buildmode, Race: *b.race, BuildVCS: *b.buildvcs,
		GPU: b.gpu.arch, GPUStrict: b.gpu.strict, GPUFast: b.gpu.fast, GPURemarks: *b.gpuRemarks,
		Cover: *b.cover || *b.covermode != "" || *b.coverpkg != "", CoverMode: *b.covermode,
	}
	if *b.coverpkg != "" {
		cfg.CoverPkgs = strings.Split(*b.coverpkg, ",")
	}
	if cfg.GPURemarks {
		cfg.NoCache = true // cached objects skip the passes that write the remarks
	}
	if *tags != "" {
		cfg.Tags = strings.Split(*tags, ",")
	}
	switch *b.mod {
	case "", "readonly", "mod", "vendor":
		cfg.ModFlag = *b.mod
	default:
		return rep.Usage(fmt.Sprintf("marmot: bad -mod %q (want readonly, mod or vendor)", *b.mod))
	}
	if *b.overlay != "" {
		if cfg.Overlay, err = readOverlay(*b.overlay); err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
	}
	if *printCmd {
		printMarmotEnv(os.Stderr)
	}
	cfg.AllErrors = rep.Mode == diag.ModeJSON
	var tmpDir string
	if run && *out == "" {
		tmpDir, err = os.MkdirTemp("", "marmot-run-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
		defer func() { _ = os.RemoveAll(tmpDir) }() // best effort: a temp dir
		cfg.Output = filepath.Join(tmpDir, "prog")
	}
	var allocPath string
	var aw *errWriter
	if *b.allocs || *b.allocsAll {
		af, done, err := allocReportFile()
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
		defer done()
		allocPath = af.Name()
		aw = &errWriter{w: af}
		cfg.AllocReport = aw
		cfg.NoCache = true // cached objects would skip the code generator's report
	}
	if self, err := os.Executable(); err == nil && !run {
		cfg.Command = append([]string{self}, os.Args[1:]...)
	}
	exe, err := driver.Build(cfg)
	if err != nil {
		return rep.Fail(err)
	}
	if allocPath != "" {
		if aw.err != nil {
			fmt.Fprintln(os.Stderr, "marmot: the allocation report is incomplete:", aw.err)
		}
		showAllocs(rep, allocPath, *b.allocsAll)
	}
	if !run {
		rep.OK(exe)
		return 0
	}
	cmd, err := programCmd(cfg.Target, cfg.Root, exe, progArgs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if rep.Mode == diag.ModeJSON && os.Getenv("MARMOT_OUTPUT") == "" {
		// Agent mode reaches the program: a panic is reported as JSON too.
		cmd.Env = append(os.Environ(), "MARMOT_OUTPUT=json")
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	// Forward termination signals so the program never outlives marmot.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for s := range sigs {
			_ = cmd.Process.Signal(s) // fails only when the child has exited
		}
	}()
	err = cmd.Wait()
	signal.Stop(sigs)
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			if code := ee.ExitCode(); code >= 0 {
				return code
			}
			return 1
		}
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	return 0
}

// testFlags are passed to the test binary as -test.NAME; boolean ones take
// no value.
var testFlags = map[string]bool{
	"run": false, "skip": false, "bench": false, "benchtime": false, "count": false, "cpu": false,
	"timeout": false, "parallel": false, "list": false, "shuffle": false,
	"v": true, "short": true, "failfast": true, "benchmem": true,
}

// cmdTest implements marmot test [build flags] [test flags] [packages].
func cmdTest(args []string) int {
	for i, a := range args {
		if a == "-watch" || a == "--watch" {
			return cmdWatch(append([]string{"test"}, append(append([]string{}, args[:i]...), args[i+1:]...)...))
		}
	}
	var buildArgs, testArgs, pkgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			pkgs = append(pkgs, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		val := ""
		hasVal := false
		if j := strings.IndexByte(name, '='); j >= 0 {
			name, val, hasVal = name[:j], name[j+1:], true
		}
		name = strings.TrimPrefix(name, "test.")
		if isBool, ok := testFlags[name]; ok {
			if !isBool && !hasVal && i+1 < len(args) {
				i++
				val, hasVal = args[i], true
			}
			if hasVal {
				testArgs = append(testArgs, "-test."+name+"="+val)
			} else {
				testArgs = append(testArgs, "-test."+name)
			}
			continue
		}
		buildArgs = append(buildArgs, a)
		// Build flags with a value.
		switch name {
		case "o", "O", "tags", "dialect", "gc", "target", "emit", "pgo", "color", "overlay", "schedule", "covermode", "coverpkg", "coverprofile":
			if !hasVal && i+1 < len(args) {
				i++
				buildArgs = append(buildArgs, args[i])
			}
		}
	}
	if len(pkgs) == 0 {
		pkgs = []string{"."}
	}
	testArgs = withTestTimeout(testArgs)
	status := 0
	for _, p := range expandTestPatterns(pkgs) {
		if p.noTests {
			fmt.Printf("?   \t%s\t[no test files]\n", p.path)
			continue
		}
		if c := testOne(buildArgs, p.path, testArgs); c != 0 {
			status = c
		}
	}
	return status
}

// defaultTestTimeout is the -timeout of a test binary when the command line
// has none, as go test: a test that hangs panics with every goroutine's stack
// instead of holding its job until an outer limit kills it. -timeout 0 turns
// the limit off.
const defaultTestTimeout = "10m0s"

// withTestTimeout adds -test.timeout=defaultTestTimeout to the test binary's
// arguments unless they have a -test.timeout.
func withTestTimeout(testArgs []string) []string {
	for _, a := range testArgs {
		if a == "-test.timeout" || strings.HasPrefix(a, "-test.timeout=") {
			return testArgs
		}
	}
	return append([]string{"-test.timeout=" + defaultTestTimeout}, testArgs...)
}

type testPkg struct {
	path    string
	noTests bool
}

// expandTestPatterns turns patterns with "..." into the packages they
// match (go list), as go test does; other patterns stay as they are.
func expandTestPatterns(pats []string) []testPkg {
	var out []testPkg
	for _, p := range pats {
		if !strings.Contains(p, "...") {
			out = append(out, testPkg{path: p})
			continue
		}
		args := []string{"list", "-e", "-f", "{{.ImportPath}} {{len .TestGoFiles}} {{len .XTestGoFiles}}"}
		ov, done := mgoListOverlay(p)
		if ov != "" {
			args = append(args, "-overlay="+ov)
		}
		cmd := exec.Command("go", append(args, p)...)
		data, err := cmd.Output()
		done()
		if err != nil {
			out = append(out, testPkg{path: p}) // let the build report the error
			continue
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			f := strings.Fields(line)
			if len(f) != 3 {
				continue
			}
			out = append(out, testPkg{path: f[0], noTests: f[1] == "0" && f[2] == "0"})
		}
	}
	return out
}

// mgoListOverlay returns a go -overlay file that shows go list the
// packages of .mgo files the pattern reaches (MARMOT_MGO=1), or "", and a
// function that removes it.
func mgoListOverlay(pattern string) (string, func()) {
	none := func() {}
	if os.Getenv("MARMOT_MGO") != "1" {
		return "", none
	}
	over, err := mgo.ListOverlay(".", []string{pattern})
	if err != nil || len(over) == 0 {
		return "", none
	}
	tmp, err := os.MkdirTemp("", "marmot-mgo-list")
	if err != nil {
		return "", none
	}
	done := func() { os.RemoveAll(tmp) }
	p, err := mgo.WriteOverlay(over, tmp)
	if err != nil {
		done()
		return "", none
	}
	return p, done
}

// exploreFlag is -explore with an optional value: -explore alone is
// random:1000.
type exploreFlag struct{ val string }

func (f *exploreFlag) String() string   { return f.val }
func (f *exploreFlag) IsBoolFlag() bool { return true }
func (f *exploreFlag) Set(s string) error {
	if s == "true" {
		s = "random"
	}
	if s == "false" {
		s = ""
	}
	f.val = s
	return nil
}

// testBuildFlags are the build flags marmot test takes.
type testBuildFlags struct {
	explore                           exploreFlag
	schedule                          *string
	opt, tags, dialect, out, overlay  *string
	target                            *string
	printCmd, work, release, compile  *bool
	race                              *bool
	cover                             *bool
	covermode, coverpkg, coverprofile *string
	output                            outputFlags
}

func newTestFlags() (*flag.FlagSet, *testBuildFlags) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	t := &testBuildFlags{}
	t.opt = fs.String("O", "", "optimization level: 0, 1, 2, 3, s, z")
	t.tags = fs.String("tags", "", "comma separated build tags")
	t.target = fs.String("target", "", "target os/arch (default: GOOS and GOARCH, else the host); js/wasm tests run under Node.js")
	t.printCmd = fs.Bool("x", false, "print the commands run")
	t.work = fs.Bool("work", false, "print and keep the temporary work directory")
	t.release = fs.Bool("release", os.Getenv("MARMOT_RELEASE") == "1", "release build")
	t.dialect = fs.String("dialect", os.Getenv("MARMOT_DIALECT"), "MLIR dialect level: llvm or go")
	t.out = fs.String("o", "", "write the test binary here and do not run it")
	t.compile = fs.Bool("c", false, "write the test binary (to -o, default pkg.test) and do not run it, as go test -c")
	t.race = fs.Bool("race", false, "enable the race detector (linux/amd64), as go test -race")
	t.cover = fs.Bool("cover", false, "enable coverage analysis: the test prints the percentage of statements it covers (as go test -cover)")
	t.covermode = fs.String("covermode", "", "coverage mode: set, count or atomic (default set, atomic with -race); implies -cover")
	t.coverpkg = fs.String("coverpkg", "", "comma separated patterns of the packages to cover (default: the package under test); implies -cover")
	t.coverprofile = fs.String("coverprofile", "", "write a coverage profile to this file when the tests pass; implies -cover")
	t.overlay = fs.String("overlay", "", "JSON file of source files to replace or add, as go build -overlay ({\"Replace\": {path: file}})")
	fs.Var(&t.explore, "explore", "explore schedules of synctest bubbles: random or pct, with an optional number of runs (random:1000, pct:500). It stops at the first failing schedule and prints how to replay it")
	t.schedule = fs.String("schedule", "", "run synctest bubbles under one explored schedule, as printed by -explore (random:17)")
	t.output = addOutputFlags(fs)
	return fs, t
}

func testOne(buildArgs []string, pkg string, testArgs []string) int {
	fs, t := newTestFlags()
	fs.SetOutput(io.Discard)
	if err := fs.Parse(buildArgs); err != nil {
		return usageError("test", err)
	}
	opt, tags, printCmd, work, release, dialect, out, of := t.opt, t.tags, t.printCmd, t.work, t.release, t.dialect, t.out, t.output
	rep := of.reporter("test")
	if *printCmd {
		printMarmotEnv(os.Stderr)
	}
	if *t.compile && *out == "" {
		// As go test -c: ELEM.test, ELEM the last element of the package.
		dir := filepath.Clean(pkg)
		if dir == "." || dir == ".." {
			if abs, err := filepath.Abs(dir); err == nil {
				dir = abs
			}
		}
		*out = filepath.Base(dir) + ".test"
	}
	var overlay map[string][]byte
	if *t.overlay != "" {
		var err error
		if overlay, err = readOverlay(*t.overlay); err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 2
		}
	}
	optSet := *opt != "" // an explicit -O level selects LLVM over tier0
	if *opt == "" {
		*opt = "2"
		if *release {
			*opt = "3"
		}
	}
	if *dialect == "" {
		*dialect = "llvm"
		if *release {
			*dialect = "go"
		}
	}
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 2
	}
	wd, _ := os.Getwd()
	exe := *out
	var tmp string
	if exe == "" {
		tmp, err = os.MkdirTemp("", "marmot-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
		defer func() { _ = os.RemoveAll(tmp) }() // best effort: a temp dir
		exe = filepath.Join(tmp, "pkg.test")
	}
	cfg := driver.Config{
		Root: root, Dir: wd, Output: exe, OptLevel: *opt, OptSet: optSet, Emit: "exe", Work: *work,
		PrintCmd: *printCmd, Dialect: *dialect, Release: *release, Patterns: []string{pkg}, Stderr: os.Stderr,
		AllErrors: rep.Mode == diag.ModeJSON, Overlay: overlay, Race: *t.race, Target: *t.target,
		Cover: *t.cover || *t.covermode != "" || *t.coverpkg != "" || *t.coverprofile != "", CoverMode: *t.covermode,
	}
	if *t.coverpkg != "" {
		cfg.CoverPkgs = strings.Split(*t.coverpkg, ",")
	}
	if *t.coverprofile != "" {
		// The test binary runs in the package directory: the profile path
		// is from the directory of the command, as go test has it.
		p, err := filepath.Abs(*t.coverprofile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 2
		}
		testArgs = append(append([]string{}, testArgs...), "-test.coverprofile="+p)
	}
	if *tags != "" {
		cfg.Tags = strings.Split(*tags, ",")
	}
	var exStrategy string
	var exRuns int
	if t.explore.val != "" && driver.IsJSTarget(driver.ResolveTarget(*t.target)) {
		fmt.Fprintln(os.Stderr, "marmot: -explore runs native test binaries only, not js/wasm")
		return 2
	}
	if t.explore.val != "" {
		var ok bool
		if exStrategy, exRuns, ok = parseExplore(t.explore.val); !ok {
			fmt.Fprintln(os.Stderr, "marmot: -explore is random or pct, with an optional number of runs (random:1000)")
			return 2
		}
	}
	if t.explore.val != "" || *t.schedule != "" {
		// The exploration hooks of the runtime are compiled in only
		// with this tag.
		cfg.Tags = append(cfg.Tags, "marmotexplore")
	}
	start := time.Now()
	exe, dir, err := driver.BuildTest(cfg)
	if err != nil {
		rep.Fail(err)
		if rep.Mode != diag.ModeJSON {
			fmt.Printf("FAIL\t%s [build failed]\n", pkg)
		}
		return 1
	}
	if *out != "" {
		return 0
	}
	if dir == "" {
		dir = wd
	}
	if t.explore.val != "" {
		s := exploreSchedules(exStrategy, exRuns, exe, dir, testArgs)
		if s == "" {
			if rep.Mode != diag.ModeJSON {
				fmt.Printf("ok  \t%s\t%.3fs\t(%s: every schedule passed)\n", pkg, time.Since(start).Seconds(), t.explore.val)
			}
			if rep.Mode == diag.ModeJSON {
				diag.WriteResult(rep.W, diag.Result{Command: "test", OK: true, DurationMs: time.Since(start).Milliseconds()})
			}
			return 0
		}
		// Replay the failing schedule through the normal output.
		*t.schedule = s
		defer fmt.Fprintf(os.Stderr, "marmot: failing schedule %s; replay with marmot test %s-schedule=%s %s\n", s, runFlag(testArgs), s, pkg)
	}
	cmd, err := programCmd(*t.target, root, exe, testArgs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	cmd.Dir = dir
	if rep.Mode == diag.ModeJSON {
		return runTestJSON(rep, cmd, pkg, start, *t.schedule)
	}
	if rep.Mode == diag.ModeHuman {
		return runTestHuman(rep, cmd, pkg, start, *t.schedule)
	}
	if *t.schedule != "" {
		cmd.Env = append(os.Environ(), "MARMOT_EXPLORE="+*t.schedule)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	elapsed := time.Since(start).Seconds()
	if err != nil {
		fmt.Printf("FAIL\t%s\t%.3fs%s\n", pkg, elapsed, exitSignal(err))
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() > 0 {
			return ee.ExitCode()
		}
		return 1
	}
	fmt.Printf("ok  \t%s\t%.3fs\n", pkg, elapsed)
	return 0
}

// exitSignal is " (signal: NAME)" when err is the exit of a process that a
// signal ended (a test binary killed with SIGQUIT or SIGKILL), else "".
func exitSignal(err error) string {
	ee, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return ""
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return " (signal: " + ws.Signal().String() + ")"
	}
	return ""
}

// parseExplore reads an -explore value: random or pct, with an optional
// number of runs (default 1000).
func parseExplore(spec string) (strategy string, n int, ok bool) {
	strategy, n = spec, 1000
	if s, count, has := strings.Cut(spec, ":"); has {
		v, err := strconv.Atoi(count)
		if err != nil || v <= 0 {
			return "", 0, false
		}
		strategy, n = s, v
	}
	return strategy, n, strategy == "random" || strategy == "pct"
}

// exploreSchedules runs the test binary under n schedules of strategy and
// returns the first that fails, "" when all pass.
func exploreSchedules(strategy string, n int, exe, dir string, testArgs []string) string {
	for seed := 1; seed <= n; seed++ {
		s := fmt.Sprintf("%s:%d", strategy, seed)
		cmd := exec.Command(exe, testArgs...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "MARMOT_EXPLORE="+s, "MARMOT_OUTPUT=plain")
		if err := cmd.Run(); err != nil {
			return s
		}
	}
	return ""
}

// runFlag is the -run of testArgs for the replay command, "" when none.
func runFlag(testArgs []string) string {
	for _, a := range testArgs {
		if v, ok := strings.CutPrefix(a, "-test.run="); ok {
			return "-run '" + v + "' "
		}
	}
	return ""
}

func cmdCache(args []string) int {
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	mb := func(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }
	switch {
	case len(args) == 0:
		size, n := driver.CacheSize(root)
		fmt.Printf("%s/build/cache: %s in %d files (cap %d MB)\n", root, mb(size), n, capMB())
	case args[0] == "trim":
		before, after, err := driver.TrimCache(root, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
		fmt.Printf("cache: %s -> %s\n", mb(before), mb(after))
	case args[0] == "clean":
		if err := driver.CleanCache(root); err != nil {
			fmt.Fprintln(os.Stderr, "marmot:", err)
			return 1
		}
	default:
		return usageError("cache", fmt.Errorf("unknown cache command %q (want trim or clean)", args[0]))
	}
	return 0
}

func capMB() int64 {
	if v, err := strconv.ParseInt(os.Getenv("MARMOT_CACHE_MAX_MB"), 10, 64); err == nil && v >= 0 {
		return v
	}
	return driver.DefaultCacheMB
}

// errWriter keeps the first error of its writer.
type errWriter struct {
	mu  sync.Mutex
	w   io.Writer
	err error
}

func (e *errWriter) Write(p []byte) (int, error) {
	n, err := e.w.Write(p)
	if err != nil {
		e.mu.Lock()
		if e.err == nil {
			e.err = err
		}
		e.mu.Unlock()
	}
	return n, err
}
