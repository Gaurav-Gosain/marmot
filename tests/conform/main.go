// Command conform runs the marmot conformance suite.
//
// Each test is a single-file package main, tests/<tree>/<area>/NAME.go, with goldens next to it:
//
//	NAME.out   normalized stdout
//	NAME.err   normalized stderr (optional, absent when empty)
//	NAME.exit  exit status (optional, absent when 0)
//
// Normalization of stderr keeps everything up to and including the first line that starts with
// "panic: " or "fatal error: ". Stack traces and goroutine dumps are dropped because marmot only
// prints the message. Goldens are produced by the stock Go toolchain with -update.
//
// Run from the repo root: go run ./tests/conform
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/target"
	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

type result struct {
	Name     string  `json:"name"`
	Dir      string  `json:"dir"`
	Status   string  `json:"status"` // pass, fail
	Reason   string  `json:"reason,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Known    bool    `json:"known_failure,omitempty"`
	Seconds  float64 `json:"seconds"`
	Unexpect bool    `json:"unexpected_pass,omitempty"`
}

type outcome struct {
	stdout, stderr string
	exit           int
	timedOut       bool
	livelock       bool // killed at its CPU time bound
}

var (
	flRun     = flag.String("run", "", "regexp: only run tests whose path matches")
	flDir     = flag.String("dir", "", "only run tests under this directory (relative to tests/, e.g. run/core)")
	flJ       = flag.Int("j", 4, "parallel jobs (at most 4)")
	flUpdate  = flag.Bool("update", false, "regenerate goldens with the stock Go toolchain")
	flV       = flag.Bool("v", false, "print every test, with diff detail for failures")
	flJSON    = flag.String("json", "", "write JSON results to this file (default tests/results.json)")
	flO       = flag.String("O", "", "optimization level passed to marmot build -O")
	flKeep    = flag.Bool("keep", false, "keep the per-test work directory")
	flTimeout = flag.Duration("timeout", 20*time.Second, "run timeout per test")
	flBuildTO = flag.Duration("build-timeout", 300*time.Second, "compile timeout per test")
	flCPUMult = flag.Int("cpu-mult", 4, "a test run that uses more CPU time than this multiple of its run timeout is killed as a livelock (0: no bound)")
	flNoWrite = flag.Bool("nowrite", false, "do not write results.json and RESULTS.md")
	flMatrix  = flag.Bool("matrix", false, "run every program at -O0, -O2 and -Oz (plus any -bflags variations); results are named NAME@CONFIG")
	flBFlags  = flag.String("bflags", "", "with -matrix: extra configs as label=FLAGS pairs separated by ';', run at -O2 with MARMOT_BACKEND_FLAGS=FLAGS")
	flModes   = flag.String("modes", "", "comma list of build modes to run every program in: dev, release, gcstress, poison, stress, lifetime, evalorder, cards, O0, O1, O2, O3, Os, Oz; results are named NAME@MODE")
	flLive    = flag.Bool("live", false, "run against the live tree instead of a snapshot (other workers may be mid-edit)")
	flRoot    = flag.String("root", "", "the marmot root to test (its build/bin, build/lib and lib; default this tree)")
	flTarget  = flag.String("target", "", "build every program with -target (wasip1/wasm programs run under node tests/wasm/run.mjs)")
	flWasmRun = flag.String("wasm-runner", "node", "with -target wasip1/...: run the programs under node (tests/wasm/run.mjs) or wasmtime (from PATH)")
	flSkips   = flag.Int("max-skips", 0, "world tests that may be skipped (modules not in the cache and offline, or a missing requirement) before the run fails; -1: no limit")
)

func main() {
	// A checker reject fails the build here, never falls back (codegen
	// fallback.go): a fallback would hide the compiler bug.
	if os.Getenv("MARMOT_PASSCHECK_STRICT") == "" {
		os.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	}
	// Tier0 dev builds skip the MLIR verifier; the gates keep it on, so a
	// malformed module from the frontend fails here.
	if os.Getenv("MARMOT_VERIFY") == "" {
		os.Setenv("MARMOT_VERIFY", "1")
	}
	// Plain compiler output whoever runs the harness (marmot switches to
	// JSON under coding agents).
	os.Setenv("MARMOT_OUTPUT", "plain")
	flag.Parse()
	root, err := repoRoot()
	check(err)
	// Keep Go and marmot build caches inside the project so they can be cleaned together.
	if os.Getenv("GOCACHE") == "" {
		os.Setenv("GOCACHE", filepath.Join(root, ".work", "gocache"))
	}
	testsDir := filepath.Join(root, "tests")
	check(os.MkdirAll(filepath.Join(root, ".work"), 0o755))
	// Each run gets its own directory so concurrent runs do not collide.
	work, err := os.MkdirTemp(filepath.Join(root, ".work"), "conform-")
	check(err)
	var snapDir string
	cleanup := func() {
		if !*flKeep {
			os.RemoveAll(work)
			if snapDir != "" {
				os.RemoveAll(snapDir)
			}
		}
	}
	defer cleanup()
	// Clean up the work directory and snapshot when killed by a signal as well.
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sigc
		cleanup()
		os.Exit(130)
	}()

	var filter *regexp.Regexp
	if *flRun != "" {
		filter, err = regexp.Compile(*flRun)
		check(err)
	}
	tests, skips, err := discover(testsDir, *flDir, filter)
	check(err)
	for _, s := range skips {
		fmt.Println("skip " + s)
	}
	if *flSkips >= 0 && len(skips) > *flSkips {
		// A skipped test is not a pass: a gate that skips tests checks less than it says.
		fmt.Fprintf(os.Stderr, "conform: %d world tests skipped, more than -max-skips %d. Fill the module cache, or set -max-skips.\n", len(skips), *flSkips)
		os.Exit(1)
	}
	if len(tests) == 0 {
		// A run that tests nothing is not a pass (a typo in -run or -dir).
		fmt.Fprintln(os.Stderr, "conform: no test matches -run and -dir")
		os.Exit(1)
	}

	if *flUpdate {
		update(root, testsDir, work, tests)
		return
	}

	gitSHA := gitHead(root)
	mroot := root
	if *flRoot != "" {
		mroot, err = filepath.Abs(*flRoot)
		check(err)
	}
	snapRoot := mroot
	if !*flLive {
		snapRoot, err = snapshot(mroot, gitSHA)
		check(err)
		snapDir = snapRoot
	}
	marmot := filepath.Join(snapRoot, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		fmt.Fprintf(os.Stderr, "conform: %s not found (run make frontend); every test will fail\n", marmot)
	}
	known := loadKnown(filepath.Join(testsDir, "known_failures.txt"))

	configs, err := buildConfigs(*flModes, *flMatrix, *flBFlags, *flO)
	if err != nil {
		fmt.Fprintln(os.Stderr, "conform:", err)
		os.Exit(2)
	}
	type job struct {
		test string
		cfg  config
	}
	var jobs []job
	for _, t := range tests {
		for _, c := range configs {
			jobs = append(jobs, job{t, c})
		}
	}
	results := make([]result, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, min(max(*flJ, 1), 4))
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = runOne(snapRoot, testsDir, work, marmot, j.test, j.cfg)
			results[i].Known = len(coveredBy(known, knownKeys(j.test, j.cfg.knownLabel(), *flTarget), false)) > 0
		}()
	}
	wg.Wait()

	unexpected := 0
	var covered []knownRun
	for i, j := range jobs {
		covered = append(covered, coveredBy(known, knownKeys(j.test, j.cfg.knownLabel(), *flTarget), results[i].Status == "pass")...)
	}
	stale := staleKeys(covered)
	unexpected += len(stale)
	for i := range results {
		r := &results[i]
		if r.Status == "fail" && !r.Known {
			unexpected++
		}
		if r.Status == "pass" && r.Known {
			r.Unexpect = true
		}
		switch {
		case r.Status == "fail" && (!r.Known || *flV):
			tag := "FAIL"
			if r.Known {
				tag = "known"
			}
			fmt.Printf("%s %s: %s\n", tag, r.Name, r.Reason)
			if *flV && r.Detail != "" {
				fmt.Println(indent(r.Detail))
			}
		case r.Status == "pass" && r.Unexpect:
			fmt.Printf("note %s passes but is listed in known_failures.txt\n", r.Name)
		case *flV:
			fmt.Printf("ok   %s\n", r.Name)
		}
	}
	for _, k := range stale {
		fmt.Printf("FAIL %s: listed in known_failures.txt, but every run of it here passes. Remove the line, or narrow it to the configs that fail (NAME@wasm/dev).\n", k)
	}
	printSummary(results)

	if !*flNoWrite && *flRun == "" && *flDir == "" {
		jsonPath := *flJSON
		if jsonPath == "" {
			jsonPath = filepath.Join(testsDir, "results.json")
		}
		writeJSON(jsonPath, results, gitSHA)
		check(os.WriteFile(filepath.Join(testsDir, "RESULTS.md"), []byte(resultsMD(results, gitSHA)), 0o644))
	} else if *flJSON != "" {
		writeJSON(*flJSON, results, gitSHA)
	}
	if unexpected > 0 {
		cleanup()
		os.Exit(1)
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "conform:", err)
		os.Exit(2)
	}
}

func repoRoot() (string, error) {
	if r := os.Getenv("MARMOT_ROOT"); r != "" {
		return r, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "cmd", "marmot")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("cannot find the repository root (a directory with cmd/marmot) above %s", dir)
		}
	}
}

// discover returns test names relative to tests/, without the .go suffix, sorted, and the world
// tests it skips with the reason. A tree it cannot read is an error, not an empty tree.
func discover(testsDir, dir string, filter *regexp.Regexp) (out, skips []string, err error) {
	for _, tree := range []string{"run", "goroot"} {
		base := filepath.Join(testsDir, tree)
		err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") {
				return nil
			}
			rel, _ := filepath.Rel(testsDir, p)
			rel = strings.TrimSuffix(filepath.ToSlash(rel), ".go")
			if dir != "" && !inDirs(rel, dir) {
				return nil
			}
			if filter != nil && !filter.MatchString(rel) {
				return nil
			}
			out = append(out, rel)
			return nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("reading the tests: %w", err)
		}
	}
	// world tier: tests/world/NAME is a module directory with main.go and golden.* files.
	ents, err := os.ReadDir(filepath.Join(testsDir, "world"))
	if err != nil {
		return nil, nil, fmt.Errorf("reading the tests: %w", err)
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		rel := "world/" + e.Name()
		if dir != "" && !inDirs(rel, dir) && !inDirs(rel+"/x", dir) {
			continue
		}
		if filter != nil && !filter.MatchString(rel) {
			continue
		}
		if _, err := os.Stat(filepath.Join(testsDir, rel, "main.go")); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, nil, fmt.Errorf("reading the tests: %w", err)
		}
		if !modulesAvailable(filepath.Join(testsDir, rel)) {
			skips = append(skips, rel+": its modules are not in the module cache and cannot be downloaded (offline?)")
			continue
		}
		if missing := missingRequirement(filepath.Join(testsDir, rel)); missing != "" {
			skips = append(skips, rel+": needs "+missing)
			continue
		}
		out = append(out, rel)
	}
	sort.Strings(out)
	return out, skips, nil
}

// goldenBase returns the path prefix of the golden files and the build target for a test.
// Single file tests keep NAME.out next to NAME.go. World tests keep golden.out in the module dir.
func goldenBase(testsDir, name string) (golden string, srcDir string, target string) {
	if strings.HasPrefix(name, "world/") {
		d := filepath.Join(testsDir, name)
		return filepath.Join(d, "golden"), d, "."
	}
	return filepath.Join(testsDir, name), testsDir, filepath.Join(testsDir, name+".go")
}

func loadKnown(path string) map[string]bool {
	m := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSuffix(strings.TrimSpace(line), ".go")
		if line != "" {
			m[line] = true
		}
	}
	return m
}

// awakeTimeout is a context that ends after d of time this process was
// awake, and a report of whether it ended so. remote.sh freezes light jobs
// while a bench times; on the thaw the wall clock has jumped, and a plain
// deadline failed every compile and run in flight ("compile timeout" in a
// frozen -release leg). The clock is sampled every 250 ms; a gap of over 2 s
// between samples is time spent frozen and does not count.
func awakeTimeout(d time.Duration) (context.Context, context.CancelFunc, func() bool) {
	ctx, cancel := context.WithCancel(context.Background())
	var expired atomic.Bool
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		used, last := time.Duration(0), time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if gap := now.Sub(last); gap < 2*time.Second {
					used += gap
				}
				last = now
				if used >= d {
					expired.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel, expired.Load
}

// execute runs a command with a timeout and captures output.
func execute(timeout time.Duration, dir string, env []string, name string, args ...string) (outcome, error) {
	return executeCPU(timeout, 0, dir, env, name, args...)
}

// executeCPU is execute with a bound on the CPU time of the command (0: none).
// The wall timeout alone misses a livelock in a job the host freezes and
// thaws (the wall clock runs while frozen, so such jobs raise or drop it), and
// a test spinning on all its Ps costs CPU time at a multiple of the wall
// time. The bound is RLIMIT_CPU, set by a shell that then execs the command,
// so the kernel kills it; outcome.livelock reports a run that used the bound.
func executeCPU(timeout, cpu time.Duration, dir string, env []string, name string, args ...string) (outcome, error) {
	ctx, cancel, expired := awakeTimeout(timeout)
	defer cancel()
	if cpu > 0 {
		secs := int64((cpu + time.Second - 1) / time.Second)
		args = append([]string{"-c", `ulimit -t "$1" 2>/dev/null; shift; exec "$@"`, "sh", fmt.Sprint(secs), name}, args...)
		name = "/bin/sh"
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = time.Second
	killGroupOnCancel(cmd)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	o := outcome{stdout: so.String(), stderr: se.String()}
	if cpu > 0 && cmd.ProcessState != nil && cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime() >= cpu-time.Second {
		o.livelock = true
		o.exit = -1
		return o, nil
	}
	if expired() {
		o.timedOut = true
		o.exit = -1
		return o, nil
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			o.exit = ee.ExitCode()
			return o, nil
		}
		return o, err
	}
	return o, nil
}

// normStderr keeps stderr up to and including the first panic or fatal error line.
func normStderr(s string) string {
	lines := strings.SplitAfter(s, "\n")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l)
		if strings.HasPrefix(l, "panic: ") || strings.HasPrefix(l, "fatal error: ") {
			if !strings.HasSuffix(l, "\n") {
				b.WriteString("\n")
			}
			break
		}
	}
	return b.String()
}

func hasGCStress(env []string) bool {
	for _, e := range env {
		if strings.HasPrefix(e, "MARMOT_GCSTRESS=") {
			return true
		}
	}
	return false
}

// gcstressEnv is env with MARMOT_GCSTRESS=1 replaced by the interval in the
// program's .gcstress golden, when it has one: a program that allocates too
// much for a collection at every slow-path allocation collects at every Nth.
func gcstressEnv(env []string, gbase string) []string {
	b, err := os.ReadFile(golden(gbase, ".gcstress"))
	if err != nil {
		return env
	}
	n := strings.TrimSpace(string(b))
	out := make([]string, len(env))
	for i, e := range env {
		if e == "MARMOT_GCSTRESS=1" {
			e = "MARMOT_GCSTRESS=" + n
		}
		out[i] = e
	}
	return out
}

type config struct {
	label   string
	o       string
	env     []string
	release bool
}

// knownLabel is the mode a run of c is in, for known_failures.txt keys: its
// label, or for the config of a run without -modes or -matrix the mode it
// builds in (dev, or O2 for -O 2). With the empty label a NAME@wasm/dev line
// never matched a run without -modes, so a gate that named no mode showed a
// listed failure as new.
func (c config) knownLabel() string {
	switch {
	case c.label != "":
		return c.label
	case c.o != "":
		return "O" + c.o
	case c.release:
		return "release"
	}
	return "dev"
}

// buildConfigs returns the configs of -modes, -matrix with -bflags, or -O. A mode or a -bflags
// entry it does not know is an error: a dropped mode would pass without running.
func buildConfigs(modes string, matrix bool, bflags, o string) ([]config, error) {
	if modes != "" {
		var cs []config
		for _, m := range strings.Split(modes, ",") {
			switch {
			case m == "dev":
				cs = append(cs, config{label: "dev"})
			case m == "release":
				cs = append(cs, config{label: "release", release: true})
			case m == "gcstress":
				// collect at every allocation opportunity: finds objects freed while still reachable
				cs = append(cs, config{label: "gcstress", env: []string{"MARMOT_GCSTRESS=1"}})
			case m == "poison":
				// freed memory is filled with a poison pattern, so a use after free shows at once
				cs = append(cs, config{label: "poison", env: []string{"MARMOT_POISON=1"}})
			case m == "evalorder":
				// the gc evaluation order scheduler switched on
				cs = append(cs, config{label: "evalorder", env: []string{"MARMOT_EVALORDER=1"}})
			case m == "lifetime":
				// every lifetime transform (in-place reuse, regions, frame regions) switched on
				cs = append(cs, config{label: "lifetime", env: []string{"MARMOT_LIFETIME=all"}})
			case m == "cards":
				// card marking (-O 2) with the mark running beside the program and
				// every cycle verified: a store that needed a card and got none
				// leaves a reachable object unmarked
				cs = append(cs, config{label: "cards", o: "2", env: []string{"MARMOT_WB=cards", "MARMOT_GC_CONC=1", "MARMOT_GC_VERIFY=1", "GOGC=10"}})
			case m == "cardstub", m == "cardstub-release":
				// the card barrier as a call of the backend's register stub
				// (tier0 lowers it in dev, LLVM in -release), verified as cards
				cs = append(cs, config{label: m, release: m == "cardstub-release", env: []string{"MARMOT_WB=cardstub", "MARMOT_GC_CONC=1", "MARMOT_GC_VERIFY=1", "GOGC=10"}})
			case m == "stress":
				cs = append(cs, config{label: "stress", env: []string{"MARMOT_GCSTRESS=1", "MARMOT_POISON=1"}})
			case slices.Contains([]string{"O0", "O1", "O2", "O3", "Os", "Oz"}, m):
				cs = append(cs, config{label: m, o: strings.ToLower(m[1:])})
			default:
				return nil, fmt.Errorf("-modes: unknown mode %q (known: dev, release, gcstress, poison, stress, lifetime, evalorder, cards, cardstub, cardstub-release, O0, O1, O2, O3, Os, Oz)", m)
			}
		}
		return cs, nil
	}
	if !matrix {
		return []config{{o: o}}, nil
	}
	cs := []config{{label: "O0", o: "0"}, {label: "O2", o: "2"}, {label: "Oz", o: "z"}}
	for _, kv := range strings.Split(bflags, ";") {
		if kv == "" {
			continue
		}
		label, flags, ok := strings.Cut(kv, "=")
		if !ok || label == "" {
			return nil, fmt.Errorf("-bflags: %q is not LABEL=FLAGS", kv)
		}
		cs = append(cs, config{label: label, o: "2", env: []string{"MARMOT_BACKEND_FLAGS=" + flags}})
	}
	return cs, nil
}

// parseExit reads a .exit golden: one decimal exit code.
func parseExit(b []byte) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, fmt.Errorf("the .exit golden %q is not an exit code", strings.TrimSpace(string(b)))
	}
	return n, nil
}

func runOne(root, testsDir, work, marmot, name string, cfg config) result {
	start := time.Now()
	display := name
	if cfg.label != "" {
		display = name + "@" + cfg.label
	}
	r := result{Name: display, Dir: filepath.ToSlash(filepath.Dir(name)), Status: "fail"}
	defer func() { r.Seconds = time.Since(start).Seconds() }()

	gbase, srcDir, src := goldenBase(testsDir, name)
	wantOut, err := os.ReadFile(golden(gbase, ".out"))
	if err != nil {
		r.Reason, r.Detail = "no golden", "missing "+gbase+".out (run go run ./tests/conform -update)"
		return r
	}
	wantErr, _ := os.ReadFile(golden(gbase, ".err"))
	wantExit := 0
	if b, err := os.ReadFile(golden(gbase, ".exit")); err == nil {
		if wantExit, err = parseExit(b); err != nil {
			r.Reason, r.Detail = "bad golden", err.Error()
			return r
		}
	}

	tdir := filepath.Join(work, strings.ReplaceAll(display, "/", "_"))
	os.RemoveAll(tdir)
	check(os.MkdirAll(tdir, 0o755))
	if !*flKeep {
		defer os.RemoveAll(tdir)
	}
	exe := filepath.Join(tdir, "prog")
	args := []string{"build", "-o", exe}
	if *flTarget != "" {
		args = append(args, "-target", *flTarget)
	}
	if cfg.release {
		args = append(args, "-release")
	}
	if cfg.o != "" {
		args = append(args, "-O", cfg.o)
	}
	args = append(args, src)
	bto := *flBuildTO
	if strings.HasPrefix(name, "world/") {
		bto *= 5 // real modules can take minutes to compile on a cold object cache
	}
	bo, err := execute(bto, buildDir(root, srcDir, name), append(append([]string{"MARMOT_ROOT=" + root, "MARMOT_CACHE_MAX_MB=512"}, tier1Off()...), cfg.env...), marmot, args...)
	if err != nil {
		r.Reason, r.Detail = "compile error", err.Error()
		return r
	}
	if bo.timedOut {
		r.Reason = "compile timeout"
		return r
	}
	if bo.exit != 0 {
		r.Reason = "compile error"
		r.Detail = firstLines(bo.stdout+bo.stderr, 12)
		return r
	}
	if strings.HasPrefix(*flTarget, "wasip1/") {
		if d := framesOver(exe); d != "" {
			r.Reason, r.Detail = "frame over the limit", d
			return r
		}
	}
	runEnv, rto := gcstressEnv(cfg.env, gbase), *flTimeout
	if hasGCStress(runEnv) {
		rto *= 10 // collections at slow-path allocations
	}
	run, runArgs := exe, []string(nil)
	if strings.HasPrefix(*flTarget, "wasip1/") {
		run, runArgs = "node", []string{filepath.Join(testsDir, "wasm", "run.mjs"), exe}
		if *flWasmRun == "wasmtime" {
			// The environment, as run.mjs gives it; no directories.
			run, runArgs = "wasmtime", []string{"run", "-S", "inherit-env=y", exe}
		}
	}
	ro, err := executeCPU(rto, rto*time.Duration(*flCPUMult), tdir, runEnv, run, runArgs...)
	if err != nil {
		r.Reason, r.Detail = "crash", err.Error()
		return r
	}
	if ro.livelock {
		r.Reason = fmt.Sprintf("livelock (CPU time above %d times the %s run timeout)", *flCPUMult, rto)
		return r
	}
	if ro.timedOut {
		r.Reason = "timeout"
		return r
	}
	gotErr := normStderr(ro.stderr)
	switch {
	case ro.exit < 0 || ro.exit > 255 || (ro.exit != wantExit && ro.exit >= 128):
		r.Reason = fmt.Sprintf("crash (exit %d, want %d)", ro.exit, wantExit)
		r.Detail = firstLines(ro.stderr, 8)
	case ro.stdout != string(wantOut):
		r.Reason = "wrong output"
		r.Detail = diff(string(wantOut), ro.stdout)
	case gotErr != string(wantErr):
		r.Reason = "wrong stderr"
		r.Detail = diff(string(wantErr), gotErr)
	case ro.exit != wantExit:
		r.Reason = fmt.Sprintf("wrong exit status %d, want %d", ro.exit, wantExit)
	default:
		r.Status = "pass"
	}
	return r
}

// update regenerates goldens with the stock toolchain.
func update(root, testsDir, work string, tests []string) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, min(max(*flJ, 1), 4))
	var mu sync.Mutex
	failed := 0
	for _, name := range tests {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := updateOne(testsDir, work, name); err != nil {
				mu.Lock()
				failed++
				fmt.Printf("update %s: %v\n", name, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("updated %d goldens, %d failed\n", len(tests)-failed, failed)
	if failed > 0 {
		os.RemoveAll(work)
		os.Exit(1)
	}
}

func updateOne(testsDir, work, name string) error {
	gbase, srcDir, src := goldenBase(testsDir, name)
	tdir := filepath.Join(work, "ref_"+strings.ReplaceAll(name, "/", "_"))
	os.RemoveAll(tdir)
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tdir)
	exe := filepath.Join(tdir, "ref")
	bo, err := execute(*flBuildTO, srcDir, refEnv(name, srcDir), "go", "build", "-o", exe, src)
	if err != nil {
		return err
	}
	if bo.exit != 0 {
		return fmt.Errorf("go build failed: %s", firstLines(bo.stdout+bo.stderr, 6))
	}
	ro, err := execute(*flTimeout, tdir, nil, exe)
	if err != nil {
		return err
	}
	if ro.timedOut {
		return fmt.Errorf("stock go run timed out")
	}
	base := gbase
	write := func(ext, content string) error {
		if content == "" {
			err := os.Remove(golden(base, ext))
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		return os.WriteFile(golden(base, ext), []byte(content), 0o644)
	}
	if err := os.WriteFile(golden(base, ".out"), []byte(ro.stdout), 0o644); err != nil {
		return err
	}
	if err := write(".err", normStderr(ro.stderr)); err != nil {
		return err
	}
	exit := ""
	if ro.exit != 0 {
		exit = fmt.Sprintf("%d\n", ro.exit)
	}
	return write(".exit", exit)
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "...")
	}
	return strings.Join(lines, "\n")
}

// diff reports the first differing line with a little context.
func diff(want, got string) string {
	w := strings.Split(want, "\n")
	g := strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl || (i >= len(w)) != (i >= len(g)) {
			return fmt.Sprintf("line %d:\n  want: %q\n  got:  %q", i+1, wl, gl)
		}
	}
	return "outputs differ"
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}

type tally struct{ pass, fail, known int }

func tallies(results []result) (map[string]*tally, []string) {
	m := map[string]*tally{}
	var dirs []string
	for _, r := range results {
		t := m[r.Dir]
		if t == nil {
			t = &tally{}
			m[r.Dir] = t
			dirs = append(dirs, r.Dir)
		}
		switch {
		case r.Status == "pass":
			t.pass++
		case r.Known:
			t.known++
		default:
			t.fail++
		}
	}
	sort.Strings(dirs)
	return m, dirs
}

func printSummary(results []result) {
	m, dirs := tallies(results)
	var tp, tf, tk int
	for _, d := range dirs {
		t := m[d]
		n := t.pass + t.fail + t.known
		fmt.Printf("%-24s %4d/%-4d pass  %d fail  %d known\n", d, t.pass, n, t.fail, t.known)
		tp += t.pass
		tf += t.fail
		tk += t.known
	}
	fmt.Printf("%-24s %4d/%-4d pass  %d fail  %d known\n", "total", tp, tp+tf+tk, tf, tk)
}

func resultsMD(results []result, sha string) string {
	m, dirs := tallies(results)
	var b strings.Builder
	b.WriteString("# Conformance results\n\nGenerated by `go run ./tests/conform`. Do not edit. Compiler tree: git `" + sha + "`.\n\n")
	b.WriteString("| Directory | Pass | Total | Fail | Known failure |\n| --- | --- | --- | --- | --- |\n")
	var tp, tf, tk int
	for _, d := range dirs {
		t := m[d]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d |\n", d, t.pass, t.pass+t.fail+t.known, t.fail, t.known)
		tp += t.pass
		tf += t.fail
		tk += t.known
	}
	fmt.Fprintf(&b, "| total | %d | %d | %d | %d |\n", tp, tp+tf+tk, tf, tk)
	reasons := map[string]int{}
	for _, r := range results {
		if r.Status == "fail" {
			key := r.Reason
			if i := strings.Index(key, " ("); i >= 0 {
				key = key[:i]
			}
			reasons[key]++
		}
	}
	if len(reasons) > 0 {
		b.WriteString("\n## Failures by reason\n\n| Reason | Count |\n| --- | --- |\n")
		var keys []string
		for k := range reasons {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "| %s | %d |\n", k, reasons[k])
		}
	}
	return b.String()
}

func writeJSON(path string, results []result, sha string) {
	out := struct {
		Git     string   `json:"git"`
		Results []result `json:"results"`
	}{sha, results}
	data, err := json.MarshalIndent(out, "", "  ")
	check(err)
	check(os.WriteFile(path, append(data, '\n'), 0o644))
}

// killGroupOnCancel runs cmd in its own process group and kills the whole group when the
// context ends, so children of a hung compile or test never outlive it.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func gitHead(root string) string {
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// snapshot copies what the compiler needs (build/bin, build/lib, lib/) into
// .work/tests/tree-SHA-PID so a long run is not disturbed by edits to the working tree.
// It smoke tests the copy with a hello program and removes older snapshots.
func snapshot(root, sha string) (string, error) {
	base := filepath.Join(root, ".work", "tests")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	olds, _ := filepath.Glob(filepath.Join(base, "tree-*"))
	for _, o := range olds {
		// Remove only snapshots whose owning process (the pid in the name) is gone.
		name := filepath.Base(o)
		pid := 0
		if i := strings.LastIndexByte(name, '-'); i >= 0 {
			fmt.Sscan(name[i+1:], &pid)
		}
		if pid <= 0 || syscall.Kill(pid, 0) != nil {
			os.RemoveAll(o)
		}
	}
	snap := filepath.Join(base, fmt.Sprintf("tree-%s-%d", sha, os.Getpid()))
	for _, d := range []string{"build/bin", "build/lib", "lib"} {
		dst := filepath.Join(snap, d)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if out, err := exec.Command("cp", "-R", filepath.Join(root, d), dst).CombinedOutput(); err != nil {
			return "", fmt.Errorf("snapshot copy %s: %v: %s", d, err, out)
		}
	}
	hello := filepath.Join(snap, "hello.go")
	if err := os.WriteFile(hello, []byte("package main\n\nfunc main() { println(\"hello\") }\n"), 0o644); err != nil {
		return "", err
	}
	exe := filepath.Join(snap, "hello")
	marmot := filepath.Join(snap, "build", "bin", "marmot")
	b, err := execute(*flBuildTO, snap, []string{"MARMOT_ROOT=" + snap, "MARMOT_CACHE_MAX_MB=512"}, marmot, "build", "-o", exe, hello)
	if err != nil || b.timedOut || b.exit != 0 {
		return "", fmt.Errorf("snapshot smoke test failed to build (the tree may be mid-edit, retry or use -live): %s", firstLines(b.stdout+b.stderr, 6))
	}
	r, err := execute(*flTimeout, snap, nil, exe)
	if err != nil || r.timedOut || r.exit != 0 || !strings.Contains(r.stderr, "hello") {
		return "", fmt.Errorf("snapshot smoke test failed to run (exit %d): %s", r.exit, firstLines(r.stderr, 4))
	}
	return snap, nil
}

// inDirs reports whether rel is under one of the comma separated directories in dirs.
func inDirs(rel, dirs string) bool {
	for _, d := range strings.Split(dirs, ",") {
		if d != "" && strings.HasPrefix(rel, strings.TrimSuffix(d, "/")+"/") {
			return true
		}
	}
	return false
}

// A world test with a file named "network" does not vendor its modules
// (mattn/go-sqlite3 would put megabytes of C in the repository): they come
// from the module cache, downloaded at the pinned versions in its go.sum.

func usesNetwork(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "network"))
	return err == nil
}

// modulesAvailable reports whether a network world test's modules are in
// the module cache or can be downloaded; other tests are always available.
func modulesAvailable(dir string) bool {
	if !usesNetwork(dir) {
		return true
	}
	cmd := exec.Command("go", "mod", "download")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	return cmd.Run() == nil
}

// missingRequirement runs the commands of a world test's "requires" file
// (one per line, # comments) and returns the first that fails, or "". A
// test that binds a C library names it there: pkg-config --exists raylib.
func missingRequirement(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "requires"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if exec.Command(f[0], f[1:]...).Run() != nil {
			return l
		}
	}
	return ""
}

// refEnv is the environment of the stock Go build of a test. A single
// file test can set GOFLAGS for it with a first line
// "//conform:goflags FLAGS" (a test that needs -ldflags=-checklinkname=0
// to reach a runtime internal by linkname, which gc's linker refuses).
func refEnv(name, srcDir string) []string {
	if strings.HasPrefix(name, "world/") && !usesNetwork(srcDir) {
		return []string{"GOFLAGS=-mod=vendor"}
	}
	if b, err := os.ReadFile(filepath.Join(srcDir, name+".go")); err == nil {
		first, _, _ := strings.Cut(string(b), "\n")
		if f, ok := strings.CutPrefix(first, "//conform:goflags "); ok {
			return []string{"GOFLAGS=" + strings.TrimSpace(f)}
		}
	}
	return nil
}

// buildDir is the working directory for a compile: the module directory for world tests,
// the compiler tree otherwise.
func buildDir(root, srcDir, name string) string {
	if strings.HasPrefix(name, "world/") {
		return srcDir
	}
	return root
}

// tier1Off keeps background tier 1 out of the runs (it would compete for
// cores with the builds being measured) unless MARMOT_TIER1 is set.
func tier1Off() []string {
	if os.Getenv("MARMOT_TIER1") != "" {
		return nil
	}
	return []string{"MARMOT_TIER1=0"}
}

// golden is the expected-output file base+ext, or base+ext+"."+GOARCH when
// that exists: gc's own results differ by architecture where the spec
// leaves them open (gc fuses x*y+z into FMA on arm64, not with GOAMD64=v1).
func golden(base, ext string) string {
	// A -target build checks against its architecture's golden first
	// (NAME.out.wasm: sizes of pointers differ there).
	if _, arch, ok := strings.Cut(*flTarget, "/"); ok {
		if t := base + ext + "." + arch; fileExists(t) {
			return t
		}
	}
	a := base + ext + "." + runtime.GOARCH
	if _, err := os.Stat(a); err == nil {
		return a
	}
	return base + ext
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// framesOver lists the functions of a linked wasm module whose stack frame
// is larger than a wasm32 goroutine stack allows (target.WasmFrameMax), or
// returns "" when there are none. Such a frame overflows the stack of a
// goroutine that calls a few of them in a chain. A module that the reader
// cannot decode is a failure too.
func framesOver(exe string) string {
	b, err := os.ReadFile(exe)
	if err != nil {
		return err.Error()
	}
	fs, err := wasmfile.Frames(b)
	if err != nil {
		return "read frames: " + err.Error()
	}
	var over []string
	for _, f := range fs {
		if f.Bytes > target.WasmFrameMax() {
			over = append(over, fmt.Sprintf("%s: %d bytes, limit %d", f.Name, f.Bytes, target.WasmFrameMax()))
		}
	}
	return strings.Join(over, "\n")
}
