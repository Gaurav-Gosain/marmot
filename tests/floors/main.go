// Command floors checks the optimization floors of the bench programs. Each
// program is built with -release, the checkers on (MARMOT_PASSCHECK=all) and
// the allocation report on (MARMOT_ALLOC_REPORT). Its counts must meet the
// lines of tests/floors/floors.txt:
//
//	hellostd release deferelide >= 41
//	hellostd release heap_sites <= 812
//
// A floor (>=) is the number of decisions an optimization makes, summed over
// the modules of the build (MARMOT_PASSCHECK_LOG: escape, defer, deferelide,
// deadinit, staticload, buf, roconv, byvalue, region, noptr, bigval, bigread), and the
// stack, region and static sites of the allocation report. A ceiling (<=) is
// the number of heap sites of the report. The counts are static, so the lines
// are exact: an optimization that stops firing, or a site that moves to the
// heap, fails the check. This is the idea of rattle's quick-specialize corpus
// test.
//
// The run-time ceilings, mallocs and bytes, come from a second build with the
// tag marmot_allocstats (lib/src/runtime/allocstats.go), which prints the
// counts at exit. -update runs it 5 times and sets each ceiling 5% over the
// largest count, because map seeds and collection timing move the counts. The
// runs get a fixed environment and argv[0] (runEnv), so the counts do not
// depend on where the check runs.
//
//	go run ./tests/floors                  # the land set
//	go run ./tests/floors -set all         # every bench program
//	go run ./tests/floors -update          # write the measured counts as the lines
//	go run ./tests/floors -static          # no run-time ceilings
//
// A lower floor or a higher ceiling needs -update, and the land mail names
// it. Run it from the repository root; marmot comes from -marmot (default
// build/bin/marmot) and uses the environment as it is (MARMOT_ROOT and the
// rest).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	flMarmot   = flag.String("marmot", "build/bin/marmot", "the marmot to check")
	flPrograms = flag.String("programs", "bench/programs", "the bench programs")
	flFile     = flag.String("file", defaultFile, "the floors and ceilings")
	flSet      = flag.String("set", "land", "the programs: land, all, or a comma list")
	flUpdate   = flag.Bool("update", false, "write the measured counts of the programs as their lines")
	flJobs     = flag.Int("j", 2, "builds at the same time")
	flKeep     = flag.String("keep", "", "a directory for the logs and reports (default: a temporary one, removed)")
	flRuns     = flag.Int("runs", 0, "runs of each program for the run-time ceilings (default 1, and 5 with -update; 0 with -static)")
	flStatic   = flag.Bool("static", false, "only the static counts: no run-time ceilings")
)

// slack is the margin of the run-time ceilings over the largest count of the
// -update runs: map seeds and collection timing move them a little.
const slack = 0.05

// landSet is the set the land gates run: small and large programs, defers,
// closures, interfaces, maps, goroutines, reflection (json) and a big init.
var landSet = []string{"closure", "deferloop", "fmtout", "hellostd", "iface", "initbig", "jsonenc", "mapstruct", "regexpbench", "sha256", "wordfreq", "workerpool"}

// defaultFile holds the lines of platform.
const (
	defaultFile = "tests/floors/floors.txt"
	platform    = "linux/amd64"
)

// mode is the build the lines describe; the file has a column for it so that
// other modes can join later.
const mode = "release"

// decisions are the counts of MARMOT_PASSCHECK_LOG that are floors.
// escape_skipped is not one: it counts decisions the checker could not check.
var decisions = []string{"escape", "defer", "deferelide", "deadinit", "staticload", "buf", "roconv", "byvalue", "region", "noptr", "bigval", "bigread"}

// counted reports whether floors measures count: a line on any other name
// would read 0 forever, and a ceiling on it would never fail.
func counted(count string) bool {
	return slices.Contains(decisions, count) || slices.Contains([]string{"stack_sites", "heap_sites", "region_sites", "static_sites", "mallocs", "bytes"}, count)
}

// runs returns the runs of each program for the run-time ceilings.
func runs() int {
	switch {
	case *flStatic:
		return 0
	case *flRuns > 0:
		return *flRuns
	case *flUpdate:
		return 5
	}
	return 1
}

// line is one floor or ceiling.
type line struct {
	prog, mode, count, op string
	val                   int64
}

func (l line) String() string {
	return fmt.Sprintf("%s %s %s %s %d", l.prog, l.mode, l.count, l.op, l.val)
}

func main() {
	// A checker reject fails the build here, never falls back (codegen
	// fallback.go): a fallback would hide the compiler bug.
	if os.Getenv("MARMOT_PASSCHECK_STRICT") == "" {
		os.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	}
	flag.Parse()
	if p := runtime.GOOS + "/" + runtime.GOARCH; p != platform && *flFile == defaultFile {
		fail(fmt.Errorf("%s holds the counts of %s, and this is %s. Give -file for another platform", defaultFile, platform, p))
	}
	progs, err := programs()
	if err != nil {
		fail(err)
	}
	keep := *flKeep
	if keep == "" {
		d, err := os.MkdirTemp("", "floors")
		if err != nil {
			fail(err)
		}
		defer os.RemoveAll(d)
		keep = d
	} else if err := os.MkdirAll(keep, 0o755); err != nil {
		fail(err)
	}
	marmot, err := filepath.Abs(*flMarmot)
	if err != nil {
		fail(err)
	}
	counts := make([]map[string]int64, len(progs))
	errs := make([]error, len(progs))
	var wg sync.WaitGroup
	sem := make(chan bool, max(*flJobs, 1))
	for i, p := range progs {
		wg.Go(func() {
			sem <- true
			defer func() { <-sem }()
			counts[i], errs[i] = measure(marmot, p, keep)
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			fail(fmt.Errorf("%s: %v", progs[i], err))
		}
	}
	old, err := readLines(*flFile)
	if err != nil && !(*flUpdate && os.IsNotExist(err)) {
		fail(err)
	}
	if *flUpdate {
		if err := update(*flFile, old, progs, counts); err != nil {
			fail(err)
		}
		fmt.Printf("floors: wrote the lines of %d programs to %s\n", len(progs), *flFile)
		return
	}
	bad := 0
	for i, p := range progs {
		n := 0
		for _, l := range old {
			if l.prog != p {
				continue
			}
			runtime := l.count == "mallocs" || l.count == "bytes"
			if runtime && runs() == 0 {
				continue
			}
			n++
			got := counts[i][l.count]
			if l.op == ">=" && got < l.val {
				fmt.Printf("FAIL %s %s: %s is %d, the floor is %d (%s)\n", p, mode, l.count, got, l.val, area(l.count))
				bad++
			}
			if l.op == "<=" && got > l.val {
				fmt.Printf("FAIL %s %s: %s is %d, the ceiling is %d (%s)\n", p, mode, l.count, got, l.val, area(l.count))
				bad++
			}
			if got != l.val && !runtime {
				// Better than the line: the line can go up (-update), and
				// should, so that the gain is kept.
				if (l.op == ">=" && got > l.val) || (l.op == "<=" && got < l.val) {
					fmt.Printf("note %s %s: %s is %d, the line says %d. Run -update to keep the gain.\n", p, mode, l.count, got, l.val)
				}
			}
		}
		if n == 0 {
			fmt.Printf("FAIL %s %s: %s has no lines. Run -update.\n", p, mode, *flFile)
			bad++
		}
	}
	if bad > 0 {
		fmt.Printf("floors: %d failures in %d programs\n", bad, len(progs))
		os.Exit(1)
	}
	fmt.Printf("floors: %d programs ok\n", len(progs))
}

// area names the switch a count belongs to, for the failure line.
func area(count string) string {
	switch count {
	case "escape", "stack_sites":
		return "escape analysis, MARMOT_ESCAPE_* and MARMOT_STACKCONV"
	case "heap_sites":
		return "a site moved to the heap"
	case "deferelide":
		return "MARMOT_DEFERELIDE"
	case "deadinit":
		return "MARMOT_DEADINIT"
	case "staticload":
		return "MARMOT_MAPLIT_ALL"
	case "buf":
		return "MARMOT_STACKCONV"
	case "roconv":
		return "MARMOT_ROCONV"
	case "byvalue":
		return "MARMOT_BYVALUE"
	case "region", "region_sites":
		return "MARMOT_REGIONS"
	case "static_sites":
		return "static initialization"
	case "mallocs", "bytes":
		return "run-time allocations, 5% slack"
	}
	return "the " + count + " checker"
}

func programs() ([]string, error) {
	switch *flSet {
	case "land":
		return landSet, nil
	case "all":
		ents, err := os.ReadDir(*flPrograms)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, e := range ents {
			if e.IsDir() {
				out = append(out, e.Name())
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("no programs in %s", *flPrograms)
		}
		return out, nil
	}
	return strings.Split(*flSet, ","), nil
}

// measure builds program p and returns its counts.
func measure(marmot, p, dir string) (map[string]int64, error) {
	logf := filepath.Join(dir, p+".passcheck")
	allocs := filepath.Join(dir, p+".allocs")
	for _, f := range []string{logf, allocs} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	cmd := exec.Command(marmot, "build", "-release", "--nocache", "--trimpath", "-buildvcs=false", "-o", filepath.Join(dir, p+".bin"), ".")
	cmd.Dir = filepath.Join(*flPrograms, p)
	cmd.Env = append(os.Environ(), "MARMOT_PASSCHECK=all", "MARMOT_PASSCHECK_LOG="+logf, "MARMOT_ALLOC_REPORT="+allocs, "MARMOT_TIER1=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("build: %v\n%s", err, out)
	}
	c := map[string]int64{}
	if err := passcheckCounts(logf, c); err != nil {
		return nil, err
	}
	if err := allocCounts(allocs, c); err != nil {
		return nil, err
	}
	if n := runs(); n > 0 {
		if err := runCounts(marmot, p, dir, n, c); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// runEnv is the whole environment of the runs of runCounts. GOMAXPROCS is
// pinned: the runtime allocates per P, so the counts would follow the
// number of cores of the host.
var runEnv = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "GOMAXPROCS=4"}

// runCounts builds p with the tag marmot_allocstats (lib/src/runtime/allocstats.go),
// runs it n times, and sets the largest mallocs and bytes of the runs. The
// spread of the runs goes to the output.
func runCounts(marmot, p, dir string, n int, c map[string]int64) error {
	bin := filepath.Join(dir, p+".hook")
	cmd := exec.Command(marmot, "build", "-release", "-tags", "marmot_allocstats", "--trimpath", "-buildvcs=false", "-o", bin, ".")
	cmd.Dir = filepath.Join(*flPrograms, p)
	cmd.Env = append(os.Environ(), "MARMOT_TIER1=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build with marmot_allocstats: %v\n%s", err, out)
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		return err
	}
	var lo, hi [2]int64
	for i := range n {
		// A fixed environment and argv[0]: the runtime copies both at start, so
		// their size is in the counts. With the caller's environment, a job
		// with a longer name (in TMPDIR and other paths) counted 64 more bytes.
		run := &exec.Cmd{Path: abs, Args: []string{p}, Env: runEnv, Dir: cmd.Dir}
		var stderr bytes.Buffer
		run.Stdout, run.Stderr = io.Discard, &stderr
		if err := run.Run(); err != nil {
			return fmt.Errorf("run: %v\n%s", err, stderr.Bytes())
		}
		var v [2]int64
		ok := false
		for ln := range strings.SplitSeq(stderr.String(), "\n") {
			if _, err := fmt.Sscanf(ln, "marmot: allocstats mallocs=%d bytes=%d", &v[0], &v[1]); err == nil {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("run: no allocstats line on standard error")
		}
		for k := range v {
			if i == 0 || v[k] < lo[k] {
				lo[k] = v[k]
			}
			if i == 0 || v[k] > hi[k] {
				hi[k] = v[k]
			}
		}
	}
	c["mallocs"], c["bytes"] = hi[0], hi[1]
	if n > 1 {
		fmt.Printf("spread %s: %d runs, mallocs %d..%d (%s), bytes %d..%d (%s)\n", p, n, lo[0], hi[0], pct(lo[0], hi[0]), lo[1], hi[1], pct(lo[1], hi[1]))
	}
	return nil
}

func pct(lo, hi int64) string {
	if lo == 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f%%", 100*float64(hi-lo)/float64(lo))
}

// passcheckCounts adds the counts of each "ssacheck MODULE k=v ..." line.
func passcheckCounts(path string, c map[string]int64) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no checker log (did the checkers run?): %v", err)
	}
	for _, ln := range strings.Split(string(data), "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 || f[0] != "ssacheck" {
			continue
		}
		for _, kv := range f[2:] {
			k, v, ok := strings.Cut(kv, "=")
			n, err := strconv.ParseInt(v, 10, 64)
			if !ok || err != nil {
				return fmt.Errorf("%s: bad field %q", path, kv)
			}
			c[k] += n
		}
	}
	return nil
}

// allocCounts adds the sites of the allocation report by where.
func allocCounts(path string, c map[string]int64) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no allocation report: %v", err)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var rec struct {
			Where string `json:"where"`
		}
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			return fmt.Errorf("%s: %v", path, err)
		}
		if rec.Where == "" {
			// A renamed field would leave every _sites count at 0.
			return fmt.Errorf("%s: a record without \"where\": %s", path, sc.Bytes())
		}
		c[rec.Where+"_sites"]++
	}
	return sc.Err()
}

// linesOf returns the lines for the counts c of program p.
func linesOf(p string, c map[string]int64) []line {
	var out []line
	for _, k := range append(slices.Clone(decisions), "stack_sites", "region_sites", "static_sites") {
		if c[k] > 0 {
			out = append(out, line{p, mode, k, ">=", c[k]})
		}
	}
	out = append(out, line{p, mode, "heap_sites", "<=", c["heap_sites"]})
	if runs() > 0 {
		for _, k := range []string{"mallocs", "bytes"} {
			out = append(out, line{p, mode, k, "<=", int64(math.Ceil(float64(c[k]) * (1 + slack)))})
		}
	}
	return out
}

func readLines(path string) ([]line, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []line
	for i, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		f := strings.Fields(ln)
		if len(f) != 5 || (f[3] != ">=" && f[3] != "<=") {
			return nil, fmt.Errorf("%s:%d: want PROGRAM MODE COUNT >=|<= N", path, i+1)
		}
		n, err := strconv.ParseInt(f[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, i+1, err)
		}
		if f[1] != mode {
			return nil, fmt.Errorf("%s:%d: mode %s: floors checks %s only", path, i+1, f[1], mode)
		}
		if !counted(f[2]) {
			return nil, fmt.Errorf("%s:%d: floors does not measure %s", path, i+1, f[2])
		}
		out = append(out, line{f[0], f[1], f[2], f[3], n})
	}
	return out, nil
}

// update replaces the lines of progs with their measured counts and keeps the
// lines of the other programs.
func update(path string, old []line, progs []string, counts []map[string]int64) error {
	var all []line
	for _, l := range old {
		keepRuntime := runs() == 0 && (l.count == "mallocs" || l.count == "bytes")
		if !slices.Contains(progs, l.prog) || l.mode != mode || keepRuntime {
			all = append(all, l)
		}
	}
	for i, p := range progs {
		all = append(all, linesOf(p, counts[i])...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].prog != all[j].prog {
			return all[i].prog < all[j].prog
		}
		return all[i].mode < all[j].mode
	})
	var b strings.Builder
	b.WriteString("# Optimization floors of the bench programs: go run ./tests/floors checks them.\n")
	b.WriteString("# PROGRAM MODE COUNT >= N is a floor and <= N is a ceiling. The counts are exact.\n")
	b.WriteString("# go run ./tests/floors -update writes them. A lower floor needs a line in the land mail.\n")
	for _, l := range all {
		b.WriteString(l.String() + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "floors:", err)
	os.Exit(2)
}
