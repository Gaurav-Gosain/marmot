// Command perfcmp compares two marmot builds on run time, CPU time, peak
// memory, startup, size and build time: the before/after check of SPEC 3c's
// regression rule. A and B are marmot roots (build/bin/marmot, build/lib,
// lib), or one root with different environments.
//
//	go run ./tests/perfcmp -a ROOT_BEFORE -b ROOT_AFTER
//	go run ./tests/perfcmp -a ROOT -b ROOT -b-env MARMOT_TIER0_MIR=1 -modes dev
//
// Each program is built once per side and mode. One untimed run per side
// checks stdout followed by stderr against the other side and, when present,
// bench/expected. A mismatch fails the program and skips its timed runs.
// Each passing program then runs -runs times with
// the sides alternating (A B, B A, ...) so drift in machine load hits both.
// A line is WORSE when B is slower than A by more than 2% in wall or CPU
// time, or uses more than 3% more memory; the geomean line gives the
// verdict for the whole set. Programs: hello and a subset of bench/programs
// (time), sketch rendering its pinned diagrams (time), tuios --version
// (startup). -target wasip1/wasm builds the programs for WASI and runs them
// under node (-node) with tests/wasm/run.mjs, without sketch and tuios; the
// header names node's path and version. A program whose first A run takes
// more than 5 s runs 4 rounds a side in all, the first one included, instead
// of a dropped warm-up round and -runs timed ones.
//
// A verdict needs a machine quiet enough to see 2%. Each mode prints a noise
// line, each side against itself (its odd runs over its even ones); with A=B
// the whole result is noise too. When a noise line is above 1.02, or the load
// went above half the CPUs at any point, the verdict is INCONCLUSIVE instead
// of WORSE or ok. A build or run that fails on either side, a ratio that is
// not a number, or a -programs name that is not here makes it FAILED, which
// comes before everything else: a comparison with a hole in it is never ok.
//
// -cpus (Linux) runs the timed programs on the listed CPUs only. A pinned program
// sees only those CPUs: its CPU count, and so its thread count, differ from an
// unpinned run. Compare A with B in the same run, not with numbers taken without
// -cpus. Each mode then prints how much other work ran on those CPUs during the
// timed runs (information only, not part of the verdict). perfcmp itself then runs
// off those CPUs and their SMT siblings, when any CPU is left.
//
// The SMT check (Linux): a run of at least 200 ms whose core (the CPU it ended on and
// its SMT siblings) had other work above 30% of a CPU during the run runs again, like
// a run that shared the LLC. Both checks share the same 2 retries a program. A run that
// still shares its core after them makes the try give no verdict.
//
// -retries N times a mode again when its try was too noisy or too loaded to judge, or
// kept a run that shared the LLC or its core after its retries,
// up to N more times, with the binaries already built. Before each retry perfcmp waits
// for the load to stay below a quarter of the CPUs for a minute (at most -retry-wait).
// Such a try carries no verdict: the first conclusive try of a mode decides
// it. A warning line gives the geomeans of earlier tries that leaned WORSE when a later
// try decides ok. With retries, a table at the end lists every try.
//
// MARMOT_BENCH_GATE (set by remote.sh for a job of class late) names a command that
// takes exclusive use of the host. perfcmp runs it after all builds, waits for it to
// print "ready", times, and closes its stdin when the timing ends, which gives the
// host back. Without the variable perfcmp times right after its builds.
//
// When the load passes half the CPUs, a run shares the LLC or its core, or a run uses 8%
// more cycles than the least of its side, perfcmp logs the outside
// load since its last sample (Linux): the 5 processes outside its own cgroup with the most
// CPU (pid, percent of one CPU, cgroup unit, the first 60 characters of the command
// line), the CPU of kswapd and the pages swapped in and out. It only adds log lines.
//
// Exit status: 0 ok, 1 WORSE, 2 usage, 3 no quiet window in -wait,
// 4 INCONCLUSIVE, 5 FAILED.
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
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	flA          = flag.String("a", "", "marmot root before (required)")
	flB          = flag.String("b", "", "marmot root after (required; may equal -a with -a-env/-b-env)")
	flAEnv       envFlag
	flBEnv       envFlag
	flModes      = flag.String("modes", "dev,release", "build modes: dev, O2, release")
	flRuns       = flag.Int("runs", 7, "runs per program and side")
	flProgs      = flag.String("programs", "", "comma separated programs (default: hello, the bench subset, sketch, tuios)")
	flTuios      = flag.String("tuios", envOr("MARMOT_TUIOS_SRC", ".work/lead/tuios-src"), "tuios source tree (holds sketch/ too; default $MARMOT_TUIOS_SRC)")
	flWork       = flag.String("work", "", "the binaries go in a new directory inside this one (default .work/perfcmp)")
	flKeep       = flag.Bool("keep", false, "keep the binaries")
	flCPUs       = flag.String("cpus", "", "Linux: run the timed programs on these CPUs only, like 0-3. A pinned program sees only these CPUs. Compare A with B, not with runs without -cpus")
	flIdent      = flag.Bool("skip-identical", false, "a program whose A and B binaries are byte-identical (once B's tree root path, if it has the length of A's, reads as A's) is not timed: its line says identical, and it is left out of the geomean and the verdict (not with A=B runs)")
	flRSSWrap    = flag.Bool("rsswrap", false, "Linux: measure peak RSS through rsswrap, a small C helper that forks each program (untimed runs), so small programs do not read perfcmp's own RSS")
	flWait       = flag.Duration("wait", 2*time.Hour, "how long to wait for the timing lock and a load below half the CPUs before giving up (0: no wait, no lock)")
	flRetries    = flag.Int("retries", 0, "time an INCONCLUSIVE mode again, with the same binaries, up to this many times (0: no retry)")
	flRetryWait  = flag.Duration("retry-wait", 10*time.Minute, "before a retry, wait at most this long for the load to stay below a quarter of the CPUs for a minute")
	flRetryTime  = flag.Duration("retry-time", 90*time.Minute, "start no retry once the timed runs took this long in total")
	flSamples    = flag.String("samples", "", "write every timed run to this file, one JSON object a line (for analysis)")
	flJitter     = flag.Int("layout-jitter", 0, "build each side at N text layouts (MARMOT_LAYOUT_PAD: 0 and N-1 multiples of 16 up to 4096) and compare the geomean over the layouts; a layout block per mode marks PLACEMENT (0 or 1: off)")
	flJitterSeed = flag.Int64("layout-seed", 0, "seed of the -layout-jitter pads (0: from the clock; the header names the seed and the pads)")
)

var timingLock = "/tmp/marmot-timing.lock" // a var for the tests

var pinned cpuSet // -cpus, nil for all CPUs

// benchSubset is the bench programs in the default set: compute, memory,
// maps, interfaces, goroutines and strings.
var benchSubset = []string{"nbody", "fannkuch", "bintrees", "mapstr", "iface", "pingpong", "strconcat", "quicksort", "spectralnorm", "matmul", "mat4", "vecnbody"}

type program struct {
	name, dir, pkg string
	args           []string
	kind           string // "time" or "startup"
	base           string // -layout-jitter: the program's own name ("" without jitter)
	pad            int    // -layout-jitter: MARMOT_LAYOUT_PAD of this copy's builds
}

type sample struct {
	wall, cpu   time.Duration
	rss         int64
	cycles, llc uint64   // user-mode counts, 0 without perf counters
	ran         int      // the CPU the run ended on, -1 when unknown
	busy        []uint64 // busy ticks of each CPU during the run, nil when unknown
}

type side struct {
	label, root string
	env         []string
}

func init() {
	flag.Var(&flAEnv, "a-env", "K=V for side A's builds and runs: space separated and repeatable. A word that starts with - joins the value before it.")
	flag.Var(&flBEnv, "b-env", "K=V for side B's builds and runs: space separated and repeatable. A word that starts with - joins the value before it.")
}

func main() {
	flag.Parse()
	if *flA == "" || *flB == "" {
		fmt.Fprintln(os.Stderr, "perfcmp: -a and -b are required")
		os.Exit(exitUsage)
	}
	if *flRuns < 1 {
		fmt.Fprintln(os.Stderr, "perfcmp: -runs must be 1 or more")
		os.Exit(exitUsage)
	}
	var err error
	if pinned, err = parseCPUs(*flCPUs); err != nil {
		fmt.Fprintln(os.Stderr, "perfcmp:", err)
		os.Exit(exitUsage)
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-sigs
		fmt.Fprintf(os.Stderr, "perfcmp: %v: cleaning up\n", sig)
		exit(128 + int(sig.(syscall.Signal)))
	}()
	repo, err := os.Getwd()
	check(err)
	if err := setupTarget(repo); err != nil {
		fmt.Fprintln(os.Stderr, "perfcmp:", err)
		os.Exit(exitUsage)
	}
	sides := []side{{"A", abs(*flA), flAEnv}, {"B", abs(*flB), flBEnv}}
	progs := programs(repo)
	var pads []int
	if *flJitter > 1 {
		seed := *flJitterSeed
		if seed == 0 {
			seed = time.Now().UnixNano()
		}
		pads = layoutPads(*flJitter, seed)
		progs = jitterProgs(progs, pads)
		fmt.Printf("layout jitter: pads %v (seed %d); each program is built and timed at each pad, and its ratio is the geomean over the pads\n", pads, seed)
	}
	// A -work directory is the caller's: the binaries go in a new directory inside it, and
	// only that one is removed.
	parent := *flWork
	if parent == "" {
		parent = filepath.Join(repo, ".work", "perfcmp")
	}
	check(os.MkdirAll(parent, 0o755))
	work, err := os.MkdirTemp(parent, "run-")
	check(err)
	if !*flKeep {
		atExit(func() { os.RemoveAll(work) })
	}
	_, err = readLoad()
	check(err)
	check(sketchInput(progs, abs(*flTuios), work))
	if *flRSSWrap {
		setupRSS(work)
	}
	if *flWait > 0 {
		if !takeLock(*flWait) {
			fmt.Fprintf(os.Stderr, "perfcmp: no quiet window with %s free in %v: not timing\n", timingLock, *flWait)
			exit(exitNoWindow)
		}
		atExit(dropLock)
	}
	fmt.Printf("perfcmp %s/%s, %d runs; A=%s %s; B=%s %s\n", runtime.GOOS, runtime.GOARCH, *flRuns,
		sides[0].root, strings.Join(sides[0].env, " "), sides[1].root, strings.Join(sides[1].env, " "))
	fmt.Printf("load at start: %s\n", loadavg())
	if c, err := openCounters(); err != nil {
		fmt.Printf("LLC check: off (%v)\n", err)
	} else {
		c.close()
		countersOn = true
		fmt.Printf("LLC check: on (a run with %d times the LLC misses of its side's least, and at least %d, runs again, at most %d times a program)\n", llcFactor, llcFloor, llcRetries)
	}
	if _, err := os.Stat(pressureLog); pressureLog == "" || err != nil {
		fmt.Printf("memory hold check: off (no queue hold log %q)\n", pressureLog)
	} else {
		fmt.Printf("memory hold check: on (%s)\n", pressureLog)
	}
	fmt.Printf("SMT check: on where the kernel reports SMT siblings (a run of at least %v whose core had other work above %d%% of a CPU runs again, within the same %d retries a program)\n", smtMinWall, smtBusy, llcRetries)
	if pinned != nil {
		fmt.Printf("cpus: the timed runs use CPUs %s only\n", *flCPUs)
		if off, err := moveOff(pinned); err != nil {
			fmt.Printf("cpus: perfcmp stays on every CPU (%v)\n", err)
		} else if off != "" {
			fmt.Printf("cpus: perfcmp itself runs on CPUs %s, off the timed CPUs and their SMT siblings\n", off)
		}
	}
	fmt.Println("rss: each binary runs as a fresh copy (new file, out of the page cache); rss from perfcmp before this is suspect")
	same := sides[0].root == sides[1].root && slices.Equal(sides[0].env, sides[1].env)
	var o outcome
	o.same = same
	for _, m := range missingProgs {
		o.failed = append(o.failed, m+": no such program here")
	}
	maxLoad := 0.0
	sampleLoad := func() {
		if l := load1(); l > maxLoad {
			maxLoad = l
		}
	}
	// Build every mode first (A and B), then time every mode: one build phase, then one
	// timed phase. The compiler uses every core, so builds between the timed modes would
	// put their load next to the timing; and a job that waits for exclusive use of the
	// machine only for its timed phase needs the builds done before it asks.
	modes := strings.Split(*flModes, ",")
	type built struct {
		bins  [2]string
		sizes [2]int64
		ok    bool
	}
	builds := make([][]built, len(modes))
	failRows := make([][]string, len(modes))
	for mi, mode := range modes {
		bs := make([]built, len(progs))
		for k, p := range progs {
			bs[k].ok = true
			for i, s := range sides {
				bin, _, err := build(s, p, mode, work)
				if err != nil {
					failRows[mi] = append(failRows[mi], fmt.Sprintf("%-12s build %s failed: %v", p.name, s.label, err))
					o.failed = append(o.failed, fmt.Sprintf("%s %s: build %s failed", p.name, mode, s.label))
					bs[k].ok = false
					break
				}
				bs[k].bins[i] = bin
				if st, err := os.Stat(bin); err == nil {
					bs[k].sizes[i] = st.Size()
				}
			}
			if !bs[k].ok {
				continue
			}
			if err := checkOutput(repo, p, sides, bs[k].bins); err != nil {
				failRows[mi] = append(failRows[mi], fmt.Sprintf("%-12s FAILED %v", p.name, err))
				o.failed = append(o.failed, fmt.Sprintf("%s %s: output check failed", p.name, mode))
				bs[k].ok = false
				continue
			}
			// The output check warmed these files. Give timing fresh copies
			// just as for a build without an output check.
			for i, bin := range bs[k].bins {
				if err := freshCopy(bin); err != nil {
					failRows[mi] = append(failRows[mi], fmt.Sprintf("%-12s build %s failed: fresh copy of %s: %v", p.name, sides[i].label, bin, err))
					o.failed = append(o.failed, fmt.Sprintf("%s %s: build %s failed", p.name, mode, sides[i].label))
					bs[k].ok = false
					break
				}
			}
		}
		builds[mi] = bs
	}
	if *flSamples != "" {
		f, err := os.Create(*flSamples)
		check(err)
		samplesOut = f
		atExit(func() { f.Close() })
	}
	giveBack := func() {}
	if g := os.Getenv("MARMOT_BENCH_GATE"); g != "" {
		release, err := takeGate(g)
		if err != nil {
			fmt.Fprintln(os.Stderr, "perfcmp:", err)
			exit(exitNoWindow)
		}
		atExit(release)
		giveBack = release
	}
	if waitSwap(os.Stdout) < 0 {
		fmt.Println("swap: off (the swap-in count cannot be read); perfcmp does not wait for swap")
	}
	// Time every mode, then time again the modes whose try was too noisy or too loaded to
	// judge, with the same binaries, up to -retries more times. Only a conclusive try decides
	// a mode; see outcome.verdict.
	o.cpus, o.modes, o.tries = runtime.NumCPU(), modes, make([][]try, len(modes))
	testNoisy := map[string]bool{} // PERFCMP_TEST_NOISY: modes whose first try counts as noisy (tests only)
	for _, m := range strings.Split(os.Getenv("PERFCMP_TEST_NOISY"), ",") {
		if m != "" {
			testNoisy[m] = true
		}
	}
	// timeMode times mode mi as try n. The 1 minute load lags about a minute, so a sample
	// in the first minute counts for prev too, the try timed just before it.
	timeMode := func(mi, n int, prev *try) try {
		mode := modes[mi]
		hdr := mode
		if n > 1 {
			hdr = fmt.Sprintf("%s (try %d)", mode, n)
		}
		start, modeLoad := time.Now(), 0.0
		seeLoad := func() {
			l := load1()
			maxLoad, modeLoad = max(maxLoad, l), max(modeLoad, l)
			if lim := float64(runtime.NumCPU()) / 2; l > lim {
				outsideReport(os.Stdout, fmt.Sprintf("load %.1f, above %.0f", l, lim))
			} else {
				outsideMark()
			}
			if prev != nil && time.Since(start) < time.Minute {
				prev.load = max(prev.load, l)
			}
		}
		fmt.Printf("\n== %s\n%-12s %10s %10s %7s %10s %10s %7s %9s %9s %7s %9s %9s %7s\n", hdr,
			"program", "wall A", "wall B", "B/A", "cpu A", "cpu B", "B/A", "rss A", "rss B", "B/A", "size A", "size B", "B/A")
		var lw, lc, lr []float64
		var jit []padResult          // -layout-jitter: each program copy's medians and ratio
		var nw, nc []float64         // per side and program: median of the odd runs over the even ones
		var busy, used, wall float64 // -cpus: busy time of those CPUs, the runs' CPU time, wall time (s)
		nIdent := 0                  // -skip-identical: programs left out as byte-identical
		var disturbedRuns []string   // runs that shared the LLC or their core after their retries
		var blind []string           // programs with fewer than 4 runs a side: no noise of their own
		lost0 := countersLost.Load()
		if n == 1 {
			for _, l := range failRows[mi] {
				fmt.Println(l)
			}
		}
		bs := builds[mi]
		// Let the load of the builds decay before timing: the load sampled during the
		// runs is the machine's, not perfcmp's own. After the first mode this returns at once.
		settle()
		for k, p := range progs {
			seeLoad()
			if !bs[k].ok {
				continue
			}
			if *flIdent && !same && sameBinary(bs[k].bins[0], bs[k].bins[1], sides[0].root, sides[1].root) {
				nIdent++
				fmt.Printf("%-12s identical: the A and B binaries are byte-identical (%s; tree root paths of equal length count as the same), not timed, not in the geomean or the verdict\n", p.name, mb(bs[k].sizes[0]))
				continue
			}
			bins, sizes, ok := bs[k].bins, bs[k].sizes, true
			var got [2][]sample
			runs := *flRuns
			if p.kind == "startup" {
				runs *= 5 // short runs: more samples
			}
			if p.base != "" {
				runs = jitterRuns(runs, len(pads))
			}
			note := ""
			rounds, keep0 := runs+1, false // by default the first round warms caches and is dropped
			b0, t0 := cpuBusy(pinned), time.Now()
			for r := 0; r < rounds; r++ {
				order := []int{0, 1}
				if r%2 == 1 {
					order = []int{1, 0}
				}
				for _, i := range order {
					sm, err := runOnce(sides[i], p, bins[i])
					if err != nil {
						fmt.Printf("%-12s run %s failed: %v\n", p.name, sides[i].label, err)
						o.failed = append(o.failed, fmt.Sprintf("%s %s: run %s failed", p.name, mode, sides[i].label))
						ok = false
						break
					}
					used += sm.cpu.Seconds()
					if r == 0 && i == 0 {
						rounds, keep0 = plan(runs, sm.wall)
					}
					kind := "timed"
					if r == 0 && !keep0 {
						kind = "warm-up"
					}
					logSample(mode, n, p.name, sides[i].label, r, kind, sm)
					if r > 0 || keep0 {
						got[i] = append(got[i], sm)
					}
				}
				if !ok {
					break
				}
			}
			if keep0 {
				note = fmt.Sprintf(" (%d runs: slow)", rounds)
			}
			for i, retries := 0, 0; ok && i < len(got); i++ {
				for {
					// A run that shared the LLC, or else a run whose core had other work, runs again.
					// Both share the budget of llcRetries runs a program.
					var what, why, kind, tag string
					var j int
					if d, lo := disturbed(got[i]); d >= 0 {
						j = d
						what = fmt.Sprintf("%-12s %s run %d had %d LLC misses, %.0f times the side's least (%d)", p.name, sides[i].label, j+1, got[i][j].llc, float64(got[i][j].llc)/float64(max(lo, 1)), lo)
						why, kind, tag = "shared the LLC", "llc-retry", ""
					} else if c, pct := coreShared(got[i]); c >= 0 {
						j = c
						what = fmt.Sprintf("%-12s %s run %d shared its core: other work used %.0f%% of a CPU there (limit %d%%)", p.name, sides[i].label, j+1, pct, smtBusy)
						why, kind, tag = "shared its core", "smt-retry", " (core)"
					} else {
						break
					}
					outsideReport(os.Stdout, fmt.Sprintf("%s %s run %d %s", p.name, sides[i].label, j+1, why), smtLine(got[i][j]))
					if retries == llcRetries {
						fmt.Printf("%s: no retry left, the run stays and this try of %s gives no verdict\n", what, mode)
						disturbedRuns = append(disturbedRuns, fmt.Sprintf("%s %s %s%s", p.name, mode, sides[i].label, tag))
						break
					}
					retries++
					sm, err := runOnce(sides[i], p, bins[i])
					if err != nil {
						fmt.Printf("%-12s run %s failed: %v\n", p.name, sides[i].label, err)
						o.failed = append(o.failed, fmt.Sprintf("%s %s: run %s failed", p.name, mode, sides[i].label))
						ok = false
						break
					}
					used += sm.cpu.Seconds()
					logSample(mode, n, p.name, sides[i].label, retries, kind, sm)
					fmt.Printf("%s: retry %d of %d replaces it (%s wall, was %s; %d LLC misses)\n", what, retries, llcRetries, ms(sm.wall), ms(got[i][j].wall), sm.llc)
					got[i][j] = sm
				}
			}
			for i := 0; ok && i < len(got); i++ {
				if j, lo := slowCycles(got[i]); j >= 0 {
					c := got[i][j].cycles
					fmt.Printf("%-12s %s run %d used %d cycles, %.1f%% more than the side's least (%d)\n", p.name, sides[i].label, j+1, c, 100*(float64(c)/float64(lo)-1), lo)
					outsideReport(os.Stdout, fmt.Sprintf("%s %s run %d used %.0f%% more cycles", p.name, sides[i].label, j+1, 100*(float64(c)/float64(lo)-1)), smtLine(got[i][j]))
				}
			}
			if b1 := cpuBusy(pinned); b0 >= 0 && b1 >= 0 {
				busy, wall = busy+b1-b0, wall+time.Since(t0).Seconds()
			}
			if !ok {
				continue
			}
			seeLoad()
			few := false
			for i := range got {
				if len(got[i]) >= 4 {
					ev, od := halves(got[i])
					nw, nc = append(nw, ratio(od.wall, ev.wall)), append(nc, ratio(od.cpu, ev.cpu))
				} else {
					few = true
				}
			}
			if few {
				// Its ratio is in the geomean, but the noise line knows nothing of it.
				blind = append(blind, p.name)
			}
			a, b := median(got[0]), median(got[1])
			if rssHelper != "" {
				for i, sd := range []*sample{&a, &b} {
					r, err := peakRSS(sides[i], p, bins[i])
					if err != nil {
						fmt.Printf("%-12s rss %s failed: %v\n", p.name, sides[i].label, err)
						o.failed = append(o.failed, fmt.Sprintf("%s %s: rss %s failed", p.name, mode, sides[i].label))
						ok = false
						break
					}
					sd.rss = r
				}
				if !ok {
					continue
				}
			}
			rw, rc, rr := ratio(b.wall, a.wall), ratio(b.cpu, a.cpu), float64(b.rss)/float64(a.rss)
			if bad := notFinite(rw, rc, rr); bad != "" {
				o.failed = append(o.failed, fmt.Sprintf("%s %s: %s ratio is not a number", p.name, mode, bad))
			}
			lw, lc, lr = append(lw, rw), append(lc, rc), append(lr, rr)
			mark := verdict(rw, rc, rr)
			fmt.Printf("%-12s %10s %10s %7.3f %10s %10s %7.3f %9s %9s %7.3f %9s %9s %7.3f %s%s\n", p.name,
				ms(a.wall), ms(b.wall), rw, ms(a.cpu), ms(b.cpu), rc, mb(a.rss), mb(b.rss), rr,
				mb(sizes[0]), mb(sizes[1]), float64(sizes[1])/float64(max(sizes[0], 1)), mark, note)
			if p.base != "" {
				jit = append(jit, padResult{prog: p.base, pad: p.pad, a: a.wall, b: b.wall, rw: rw})
			}
		}
		if len(jit) > 0 {
			printLayout(os.Stdout, jit)
		}
		if len(lw) == 0 && nIdent > 0 && len(o.failed) == 0 {
			fmt.Printf("%-12s every program measured (%d) is byte-identical on both sides: nothing to judge in %s\n", "geomean", nIdent, mode)
			return try{n: n, start: start, gw: 1, gc: 1, gr: 1, ew: 1, ec: 1, load: modeLoad, ident: true}
		}
		gw, gc, gr := geomean(lw), geomean(lc), geomean(lr)
		if len(lw) == 0 {
			o.failed = append(o.failed, fmt.Sprintf("%s: no program measured on both sides", mode))
		} else if bad := notFinite(gw, gc, gr); bad != "" {
			o.failed = append(o.failed, fmt.Sprintf("%s: the %s geomean is not a number", mode, bad))
		}
		mark := verdict(gw, gc, gr)
		fmt.Printf("%-12s %10s %10s %7.3f %10s %10s %7.3f %9s %9s %7.3f %s\n", "geomean", "", "", gw, "", "", gc, "", "", gr, mark)
		// The noise of this mode: each side against itself, the odd runs over the even
		// ones, geomean over programs, scaled to the full medians the verdict compares
		// (half the runs a side: sqrt 2 more spread). With A=B the result is noise too.
		ew, ec := noiseOf(nw), noiseOf(nc)
		if same {
			ew, ec = max(ew, spread(gw)), max(ec, spread(gc))
		}
		fmt.Printf("%-12s %10s %10s %7.3f %10s %10s %7.3f\n", "noise", "", "", ew, "", "", ec)
		lost := countersLost.Load() - lost0
		if lost > 0 {
			fmt.Printf("LLC check: off for %d runs (the perf counters did not open); this try of %s gives no verdict\n", lost, mode)
		}
		if len(blind) > 0 {
			fmt.Printf("no noise for %s: fewer than 4 runs a side (raise -runs); this try of %s gives no verdict\n", strings.Join(blind, ", "), mode)
		}
		if pinned != nil && wall > 0 {
			fmt.Printf("other work on CPUs %s during the timed runs: %.1f%% of one CPU (information only)\n", *flCPUs, 100*max(busy-used, 0)/wall)
		}
		t := try{n: n, start: start, gw: gw, gc: gc, gr: gr, ew: ew, ec: ec, load: modeLoad,
			worse: mark == "WORSE", forced: n == 1 && testNoisy[mode], disturbed: disturbedRuns, held: heldDuring(start, time.Now()), blind: blind, lost: lost}
		if t.held != "" {
			fmt.Printf("memory hold: %s; this try of %s gives no verdict\n", t.held, mode)
		}
		if *flRetries > 0 {
			// In the log before any wait: a run killed at its time limit keeps it.
			fmt.Printf("try %d of %s: %s\n", n, mode, t.result(o.cpus, t.conclusive(o.cpus)))
		}
		return t
	}
	pending := make([]int, len(modes))
	for i := range pending {
		pending[i] = i
	}
	var timed time.Duration
	for n := 1; ; n++ {
		t0 := time.Now()
		var prev *try
		for _, mi := range pending {
			o.tries[mi] = append(o.tries[mi], timeMode(mi, n, prev))
			prev = &o.tries[mi][len(o.tries[mi])-1]
		}
		round := time.Since(t0)
		timed += round
		if pending = o.undecided(); len(pending) == 0 || len(o.failed) > 0 || n > *flRetries {
			break
		}
		if timed > *flRetryTime {
			o.stopped = fmt.Sprintf("no retry: the timed runs took %v, more than -retry-time", timed.Round(time.Minute))
			break
		}
		if limit, ran := runTimeLeft(); !retryFits(round, *flRetryWait, limit, ran) {
			o.stopped = fmt.Sprintf("no retry: it would not end 5 minutes before the job's run time limit (%s s, %s s used)", strings.TrimSpace(limit), strings.TrimSpace(ran))
			break
		}
		if !quietFor(time.Minute, *flRetryWait) {
			o.stopped = fmt.Sprintf("no retry: the load did not stay below %d for a minute in %v", o.cpus/4, *flRetryWait)
			break
		}
	}
	giveBack() // the timed runs are over: other jobs may run again
	fmt.Printf("\nload at end: %s\n", loadavg())
	sampleLoad()
	if maxLoad > float64(o.cpus)/2 {
		fmt.Printf("warning: load reached %.1f, above half the %d CPUs: timings are noisy, rerun on a quiet machine\n", maxLoad, o.cpus)
	}
	if o.retried() {
		o.printTries()
	}
	for _, w := range o.warnings() {
		fmt.Println(w)
	}
	line, code := o.verdict()
	fmt.Println(line)
	exit(code)
}

// Exit statuses.
const (
	exitOK           = 0
	exitWorse        = 1
	exitUsage        = 2
	exitNoWindow     = 3
	exitInconclusive = 4
	exitFailed       = 5
)

// try is one timed pass over one mode.
type try struct {
	n          int       // 1 for the first try
	start      time.Time // when the try started
	gw, gc, gr float64   // geomeans B/A: wall, cpu, rss
	ew, ec     float64   // noise lines: wall, cpu
	load       float64   // the highest 1 minute load seen while the try ran
	worse      bool      // the geomean line said WORSE
	forced     bool      // PERFCMP_TEST_NOISY counted the try as noisy (tests only)
	disturbed  []string  // program, mode and side of a run that shared the LLC or its core after its retries
	held       string    // the queue's host memory holds during the try ("" for none)
	ident      bool      // -skip-identical left every program out: nothing to judge
	blind      []string  // programs timed with fewer than 4 runs a side: the noise line does not cover them
	lost       int64     // runs whose perf counters did not open although the LLC check is on
}

// countersOn: the perf counters opened at the start, so the header says the LLC check is on.
// countersLost counts the runs whose counters did not open after that.
var (
	countersOn   bool
	countersLost atomic.Int64
)

// retryNoise is the noise bar of a retry. The noise line comes from the same samples as
// the ratios, so the first of several tries under a bar tends to underestimate its noise;
// a retry must clear a stricter bar than the first try.
const retryNoise = 1.015

func (t try) noisy() bool {
	bar := 1.02
	if t.n > 1 {
		bar = retryNoise
	}
	return t.forced || t.ew > bar || t.ec > bar
}

func (t try) loaded(cpus int) bool { return t.load > float64(cpus)/2 }

// result says what the try decided, for the tries table and the line after each try.
// "leaned WORSE" means the try's geomean line said WORSE (wall or cpu above 1.02, or rss
// above 1.03) although the try carries no verdict.
func (t try) result(cpus int, decides bool) string {
	if decides {
		if t.worse {
			return "decides: WORSE"
		}
		return "decides: ok"
	}
	var why []string
	if t.forced {
		why = append(why, "PERFCMP_TEST_NOISY")
	} else if t.noisy() {
		why = append(why, "noise")
	}
	if t.loaded(cpus) {
		why = append(why, fmt.Sprintf("load %.1f", t.load))
	}
	if len(t.disturbed) > 0 {
		why = append(why, "LLC or core shared: "+strings.Join(t.disturbed, ", "))
	}
	if t.held != "" {
		why = append(why, "memory hold")
	}
	if len(t.blind) > 0 {
		why = append(why, "too few runs: "+strings.Join(t.blind, ", "))
	}
	if t.lost > 0 {
		why = append(why, fmt.Sprintf("LLC check off for %d runs", t.lost))
	}
	s := "no verdict: " + strings.Join(why, ", ")
	if t.worse {
		s += "; leaned WORSE"
	}
	return s
}

// conclusive: the try can judge 2%. Only a conclusive try gives a mode its verdict.
func (t try) conclusive(cpus int) bool {
	return t.ident || !t.noisy() && !t.loaded(cpus) && len(t.disturbed) == 0 && t.held == "" && len(t.blind) == 0 && t.lost == 0
}

// outcome is what a run found; verdict turns it into the last line and the exit status.
type outcome struct {
	failed  []string // builds or runs that failed, ratios that are not numbers
	same    bool     // A=B
	cpus    int
	modes   []string
	tries   [][]try // per mode, in the order they ran
	stopped string  // why retries stopped before -retries, "" when they did not
}

// decider is the index of the try that decides mode mi (its first conclusive try), or -1.
func (o outcome) decider(mi int) int {
	for i, t := range o.tries[mi] {
		if t.conclusive(o.cpus) {
			return i
		}
	}
	return -1
}

// undecided lists the modes without a conclusive try.
func (o outcome) undecided() []int {
	var u []int
	for mi := range o.modes {
		if o.decider(mi) < 0 {
			u = append(u, mi)
		}
	}
	return u
}

// retried: some mode was timed more than once.
func (o outcome) retried() bool {
	for _, ts := range o.tries {
		if len(ts) > 1 {
			return true
		}
	}
	return false
}

// tryCount is the most tries any mode had.
func (o outcome) tryCount() int {
	n := 0
	for _, ts := range o.tries {
		n = max(n, len(ts))
	}
	return n
}

// verdict: FAILED before anything else (a comparison with a hole in it is never ok), then
// INCONCLUSIVE (a mode without a conclusive try: too loaded or too noisy to judge 2%, or a
// run that shared the LLC after its LLC retries), then
// WORSE, then ok. A noisy or loaded try carries no verdict, even after a retry: a mode is
// WORSE or ok by its first conclusive try only.
func (o outcome) verdict() (string, int) {
	if len(o.failed) > 0 {
		return fmt.Sprintf("verdict: FAILED (%d %s, so B was not judged against A: %s)", len(o.failed), plural(len(o.failed), "failure", "failures"), strings.Join(o.failed, "; ")), exitFailed
	}
	worse := false
	for mi := range o.modes {
		if d := o.decider(mi); d >= 0 && o.tries[mi][d].worse {
			worse = true
		}
	}
	if und := o.undecided(); len(und) > 0 {
		load, noisy, names := 0.0, false, []string{}
		var dist, held []string
		for _, mi := range und {
			last := o.tries[mi][len(o.tries[mi])-1]
			if last.loaded(o.cpus) {
				load = max(load, last.load)
			}
			noisy = noisy || last.noisy()
			dist = append(dist, last.disturbed...)
			if last.held != "" {
				held = append(held, o.modes[mi]+": "+last.held)
			}
			worse = worse || last.worse
			names = append(names, o.modes[mi])
		}
		why := []string{}
		if load > 0 {
			why = append(why, fmt.Sprintf("the load reached %.1f on %d CPUs", load, o.cpus))
		}
		if noisy {
			why = append(why, "the noise line of a mode is above 1.02, the 2% the rule judges")
		}
		if len(dist) > 0 {
			why = append(why, fmt.Sprintf("other work shared the LLC or the core of a run after %d retries: %s", llcRetries, strings.Join(dist, ", ")))
		}
		if len(held) > 0 {
			why = append(why, strings.Join(held, "; "))
		}
		if n := o.tryCount(); n > 1 {
			why = append(why, fmt.Sprintf("%s after %d tries", strings.Join(names, ", "), n))
		}
		if o.stopped != "" {
			why = append(why, o.stopped)
		}
		would := "ok"
		if worse {
			would = "WORSE"
		}
		return fmt.Sprintf("verdict: INCONCLUSIVE (%s; this run cannot judge the 2%% rule, it would have said %s; rerun on a quiet machine, the Linux host through at.sh)%s", strings.Join(why, ", and "), would, o.hookNote()), exitInconclusive
	}
	by := ""
	if o.retried() {
		var d []string
		for mi, m := range o.modes {
			d = append(d, fmt.Sprintf("%s by try %d", m, o.decider(mi)+1))
		}
		by = " (decided: " + strings.Join(d, ", ") + o.leans() + ")"
	}
	by += o.hookNote()
	if o.same {
		return "verdict: ok (A=B: the noise is within the rule, this machine can judge it now)" + by, exitOK
	}
	if worse {
		return "verdict: WORSE (a geomean of B is more than 2% slower or 3% bigger in memory than A; lines marked WORSE show where)" + by, exitWorse
	}
	return "verdict: ok (no line worse than the noise rule)" + by, exitOK
}

// warnings: a mode that a later try decided ok after an earlier, noisy try leaned WORSE.
// The noisy try carries no verdict and the exit status stays; the line gives its geomeans
// for review.
func (o outcome) warnings() []string {
	var w []string
	for mi, m := range o.modes {
		d := o.decider(mi)
		if d <= 0 || o.tries[mi][d].worse {
			continue
		}
		leaned := false
		var g []string
		for _, t := range o.tries[mi][:d] {
			leaned = leaned || t.worse
			g = append(g, fmt.Sprintf("try %d wall %.3f cpu %.3f rss %.3f", t.n, t.gw, t.gc, t.gr))
		}
		if leaned {
			w = append(w, fmt.Sprintf("warning: %s: an earlier noisy try leaned WORSE (%s); a noisy try carries no verdict, try %d decides ok", m, strings.Join(g, "; "), d+1))
		}
	}
	return w
}

// leans lists, for the verdict line, the earlier tries that leaned WORSE in a mode a later
// try decided ok: "; dev try 1 leaned WORSE: wall 1.041 cpu 1.039 rss 1.000". Scripts read
// the last line only, so the lean must be there and not only in a warning above it.
func (o outcome) leans() string {
	s := ""
	for mi, m := range o.modes {
		d := o.decider(mi)
		if d <= 0 || o.tries[mi][d].worse {
			continue
		}
		for _, t := range o.tries[mi][:d] {
			if t.worse {
				s += fmt.Sprintf("; %s try %d leaned WORSE: wall %.3f cpu %.3f rss %.3f", m, t.n, t.gw, t.gc, t.gr)
			}
		}
	}
	return s
}

// hookNote marks a verdict that PERFCMP_TEST_NOISY changed: such a run is a test of the
// retry path and never a gate.
func (o outcome) hookNote() string {
	for _, ts := range o.tries {
		for _, t := range ts {
			if t.forced {
				return " (test hook PERFCMP_TEST_NOISY on: not a gate result)"
			}
		}
	}
	return ""
}

// printTries prints every try of every mode and what it decided.
func (o outcome) printTries() {
	fmt.Printf("\ntries (a noisy or loaded try carries no verdict; the first conclusive try decides its mode):\n")
	fmt.Printf("%-8s %3s %8s %6s %7s %7s %7s %7s %7s  %s\n", "mode", "try", "start", "load", "noise w", "noise c", "wall", "cpu", "rss", "result")
	for mi, m := range o.modes {
		d := o.decider(mi)
		for i, t := range o.tries[mi] {
			res := t.result(o.cpus, i == d)
			fmt.Printf("%-8s %3d %8s %6.1f %7.3f %7.3f %7.3f %7.3f %7.3f  %s\n", m, t.n, t.start.Format("15:04:05"), t.load, t.ew, t.ec, t.gw, t.gc, t.gr, res)
		}
	}
}

var samplesOut *os.File

// logSample writes one run to -samples. kind is warm-up (round 0, dropped), timed, or
// llc-retry or smt-retry (a run again for a timed run that shared the LLC or its core;
// round is then the retry). core_other_pct is the other work on the core of the run in
// percent of a CPU, -1 when unknown.
func logSample(mode string, try int, prog, side string, round int, kind string, s sample) {
	if samplesOut == nil {
		return
	}
	b, _ := json.Marshal(map[string]any{"mode": mode, "try": try, "program": prog, "side": side,
		"round": round, "kind": kind, "wall_ns": s.wall.Nanoseconds(), "cpu_ns": s.cpu.Nanoseconds(), "rss": s.rss,
		"cycles": s.cycles, "llc": s.llc, "cpu": s.ran, "core_other_pct": coreOther(s)})
	samplesOut.Write(append(b, '\n'))
}

// retryFits reports whether a retry that takes as long as the last round, after a wait
// of at most wait, ends 5 minutes before the job's run time limit. remote.sh sets
// MARMOT_RUN_LIMIT (seconds) and MARMOT_RAN_FILE, the run time so far, which counts from
// when the job holds its locks and stops while a bench freezes the job. limit and ran are
// those two values as text; an empty or bad value puts no limit.
func retryFits(round, wait time.Duration, limit, ran string) bool {
	l, err1 := strconv.Atoi(strings.TrimSpace(limit))
	r, err2 := strconv.Atoi(strings.TrimSpace(ran))
	if err1 != nil || err2 != nil || l <= 0 {
		return true
	}
	return wait+round+5*time.Minute <= time.Duration(l-r)*time.Second
}

// runTimeLeft reads MARMOT_RUN_LIMIT and the MARMOT_RAN_FILE for retryFits.
func runTimeLeft() (limit, ran string) {
	limit = os.Getenv("MARMOT_RUN_LIMIT")
	if f := os.Getenv("MARMOT_RAN_FILE"); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			ran = string(b)
		} else {
			ran = "0" // no tick yet
		}
	}
	return limit, ran
}

// quietFor waits until the 1 minute load has stayed below a quarter of the CPUs for hold,
// at most wait. It reports whether that happened.
func quietFor(hold, wait time.Duration) bool {
	limit := float64(runtime.NumCPU()) / 4
	fmt.Fprintf(os.Stderr, "perfcmp: retry: waiting for the load to stay below %.0f for %v (now %.1f)\n", limit, hold, load1())
	var since time.Time
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(5 * time.Second) {
		if load1() >= limit {
			since = time.Time{}
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		if time.Since(since) >= hold {
			return true
		}
	}
	return false
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// notFinite names the first of wall, cpu, rss that is NaN or infinite, or "".
func notFinite(w, c, r float64) string {
	for i, x := range []float64{w, c, r} {
		if math.IsNaN(x) || math.IsInf(x, 0) || x <= 0 {
			return [...]string{"wall", "cpu", "rss"}[i]
		}
	}
	return ""
}

// cleanups run on every exit: the end of main, exit, check and a signal.
// os.Exit skips deferred calls, so nothing here relies on defer.
var (
	cleanMu  sync.Mutex
	cleanups []func()
)

func atExit(f func()) {
	cleanMu.Lock()
	cleanups = append(cleanups, f)
	cleanMu.Unlock()
}

func exit(code int) {
	cleanMu.Lock()
	for i := len(cleanups) - 1; i >= 0; i-- {
		cleanups[i]()
	}
	cleanups = nil
	os.Exit(code)
}

// takeGate runs the gate command (sh CMD), waits until it prints "ready", and returns
// the function that gives the gate back: it closes the command's stdin and waits for it
// to end. The function is safe to call more than once.
func takeGate(cmd string) (func(), error) {
	fmt.Fprintf(os.Stderr, "perfcmp: builds done; waiting for exclusive use of the host (%s)\n", cmd)
	c := exec.Command("sh", cmd)
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("gate command %s: %v", cmd, err)
	}
	var once sync.Once
	held := false
	release := func() {
		once.Do(func() {
			in.Close()
			io.Copy(io.Discard, out)
			c.Wait()
			if held {
				fmt.Fprintln(os.Stderr, "perfcmp: timing done; the host is free for other jobs")
			}
		})
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if strings.TrimSpace(line) != "ready" {
		release()
		return nil, fmt.Errorf("gate command %s did not print ready (got %q, %v)", cmd, line, err)
	}
	held = true
	fmt.Fprintln(os.Stderr, "perfcmp: the host is ours; timing")
	return release, nil
}

// dropLock removes the timing lock if this process holds it.
func dropLock() {
	b, err := os.ReadFile(filepath.Join(timingLock, "owner"))
	if err == nil && string(b) == lockOwner() {
		os.RemoveAll(timingLock)
	}
}

// lockOwner is the owner file's text: the start time, so a person can judge
// a stale lock at a glance, and the pid as the last word (healLock reads it).
// Fixed for the life of the process, so dropLock can compare it.
var lockOwner = sync.OnceValue(func() string {
	return fmt.Sprintf("perfcmp started %s pid %d\n", time.Now().Format(time.RFC3339), os.Getpid())
})

// missingProgs are -programs names perfcmp cannot find (no such bench program, or
// sketch and tuios without a tuios tree, named or in the default set); each makes
// the verdict FAILED.
var missingProgs []string

func programs(repo string) []program {
	tu := abs(*flTuios)
	all := []program{{name: "hello", dir: repo, pkg: "./bench/programs/hello", kind: "startup"}}
	for _, b := range benchSubset {
		all = append(all, program{name: b, dir: repo, pkg: "./bench/programs/" + b, kind: "time"})
	}
	if _, err := os.Stat(filepath.Join(tu, "sketch", "cmd", "sketch")); err == nil {
		all = append(all, program{name: "sketch", dir: filepath.Join(tu, "sketch"), pkg: "./cmd/sketch", args: []string{"@sketch.md", "-f", "svg"}, kind: "time"})
	} else if *flProgs == "" && !wasmMode() {
		// A default program that is not timed makes the verdict FAILED: name the
		// programs with -programs to leave it out.
		missingProgs = append(missingProgs, "sketch (no "+filepath.Join(tu, "sketch", "cmd", "sketch")+"; set -tuios or MARMOT_TUIOS_SRC, or name the programs with -programs)")
	}
	if _, err := os.Stat(filepath.Join(tu, "cmd", "tuios")); err == nil {
		all = append(all, program{name: "tuios", dir: tu, pkg: "./cmd/tuios", args: []string{"--version"}, kind: "startup"})
	} else if *flProgs == "" && !wasmMode() {
		missingProgs = append(missingProgs, "tuios (no tuios tree at "+tu+"; set -tuios or MARMOT_TUIOS_SRC, or name the programs with -programs)")
	}
	if wasmMode() {
		all = slices.DeleteFunc(all, func(p program) bool { return !wasmProgram(p) })
	}
	if *flProgs == "" {
		return all
	}
	want := strings.Split(*flProgs, ",")
	var out []program
	for _, p := range all {
		if slices.Contains(want, p.name) {
			out = append(out, p)
		}
	}
	for _, w := range want {
		if !slices.ContainsFunc(all, func(p program) bool { return p.name == w }) {
			if slices.Contains(benchNames(repo), w) {
				out = append(out, program{name: w, dir: repo, pkg: "./bench/programs/" + w, kind: "time"})
			} else {
				missingProgs = append(missingProgs, w)
			}
		}
	}
	return out
}

func benchNames(repo string) []string {
	es, _ := os.ReadDir(filepath.Join(repo, "bench", "programs"))
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return n
}

// buildJobs caps the parallelism of the builds (MARMOT_MAX_JOBS): the CPUs of a queue job.
const buildJobs = 8

func build(s side, p program, mode, work string) (string, time.Duration, error) {
	bin := filepath.Join(work, fmt.Sprintf("%s-%s-%s", p.name, mode, s.label)+binSuffix())
	marmot := filepath.Join(s.root, "build", "bin", "marmot")
	args := append([]string{"build", "-o", bin}, targetBuildArgs()...)
	args = append(args, noVCSArgs(marmot)...)
	switch mode {
	case "release":
		args = append(args, "-release")
	case "O2":
		args = append(args, "-O", "2")
	case "dev":
	default:
		return "", 0, fmt.Errorf("unknown mode %q", mode)
	}
	args = append(args, p.pkg)
	cmd := exec.Command(marmot, args...)
	cmd.Dir = p.dir
	// MARMOT_MAX_SECONDS (the backend's hang guard, default 300 s) and MARMOT_TOOL_TIMEOUT (the
	// driver's limit per tool run, default 10m) are raised for builds only, so a large -release
	// build (tuios) on a loaded machine is not killed. The build is not timed for the verdict.
	// -a-env and -b-env can still set them.
	// MARMOT_MAX_JOBS: at most buildJobs MLIR workers and backend jobs (default: every core). A
	// queue job has 8 CPUs, so more workers add memory, not speed. It does not change the code,
	// and MARMOT_MAX_JOBS in the environment or -a-env and -b-env win over it.
	env := []string{"MARMOT_ROOT=" + s.root, "MARMOT_OUTPUT=plain", "CGO_ENABLED=0", "MARMOT_TIER1=0", "MARMOT_MAX_SECONDS=1800", "MARMOT_TOOL_TIMEOUT=30m"}
	if p.base != "" {
		env = append(env, fmt.Sprintf("MARMOT_LAYOUT_PAD=%d", p.pad))
	}
	if os.Getenv("MARMOT_MAX_JOBS") == "" {
		env = append(env, fmt.Sprintf("MARMOT_MAX_JOBS=%d", min(runtime.NumCPU(), buildJobs)))
	}
	cmd.Env = append(os.Environ(), append(env, s.env...)...)
	key := ""
	if *flBinCache != "" {
		k, err := binKey(s.root, p.dir, p.pkg, mode, args, cmd.Env)
		if err != nil {
			fmt.Printf("bincache: no key for %s %s %s (%v): building\n", p.name, mode, s.label, err)
		} else if ok, err := cacheGet(*flBinCache, k, bin); err == nil && ok {
			fmt.Printf("bincache: %s %s %s from %s\n", p.name, mode, s.label, k)
			return bin, 0, nil
		} else {
			key = k
		}
	}
	t0 := time.Now()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", 0, fmt.Errorf("%v: %s", err, lastLines(out, 4))
	}
	d := time.Since(t0)
	if key != "" {
		if err := cachePut(*flBinCache, key, bin, *flBinCacheMax); err != nil {
			fmt.Printf("bincache: keeping %s %s %s failed: %v\n", p.name, mode, s.label, err)
		}
	}
	return bin, d, nil
}

func programCommand(s side, p program, bin string) *exec.Cmd {
	name, args := progArgv(p, bin)
	cmd := exec.Command(name, args...)
	cmd.Dir = p.dir
	cmd.Env = append(os.Environ(), s.env...)
	return cmd
}

func runOnce(s side, p program, bin string) (sample, error) {
	cmd := programCommand(s, p, bin)
	// The counters count the child through inherit: open them on this thread, fork
	// from it, and keep it locked until the child is reaped. Without counters
	// (no perf, or not Linux) cycles and llc stay 0 and the LLC check is off.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pc, err := openCounters()
	if err != nil && countersOn {
		// The header said the LLC check is on: a run without it is not checked.
		countersLost.Add(1)
	}
	defer pc.close()
	k0 := cpuTicks()
	c0, l0 := pc.read()
	t0 := time.Now()
	if err := startPinned(cmd, pinned); err != nil {
		return sample{}, err
	}
	ran := lastCPU(cmd.Process.Pid)
	if err := cmd.Wait(); err != nil {
		return sample{}, err
	}
	wall := time.Since(t0)
	c1, l1 := pc.read()
	busy := ticksSince(k0, cpuTicks())
	cycles, llc := c1-c0, l1-l0
	ru, _ := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	var cpu time.Duration
	var rss int64
	if ru != nil {
		cpu = time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
		rss = ru.Maxrss
		if runtime.GOOS == "linux" {
			rss *= 1024 // KiB there, bytes on darwin
		}
	}
	return sample{wall: wall, cpu: cpu, rss: rss, cycles: cycles, llc: llc, ran: ran, busy: busy}, nil
}

// slowWall and slowRounds: a program whose first A run takes more than slowWall
// runs slowRounds rounds a side in all. A run that long warms its own caches, so
// the first round is a timed sample, and 4 samples a side give a median that one
// slow run cannot move and the odd and even halves the noise line needs.
const (
	slowWall   = 5 * time.Second
	slowRounds = 4
)

// plan returns how many rounds a program runs and whether round 0 is a timed
// sample, from -runs and the wall time of its first A run. A program at or under
// slowWall runs runs+1 rounds and drops round 0. A slower one runs at most
// slowRounds rounds and keeps round 0. With -runs 1 nothing changes.
func plan(runs int, first time.Duration) (rounds int, keep0 bool) {
	if runs > 1 && first > slowWall {
		return min(runs, slowRounds), true
	}
	return runs + 1, false
}

// llcFactor, llcFloor and llcRetries: a run whose LLC misses are at least
// llcFactor times the least of its side, and at least llcFloor, shared the last
// level cache with other work (matmul: 600 M misses next to a memory-heavy job,
// 10 M alone). It runs again, at most llcRetries times a program. The floor keeps
// short programs, whose few misses vary a lot, out of the check.
const (
	llcFactor  = 10
	llcFloor   = 1_000_000
	llcRetries = 2
)

// disturbed returns the index of the first sample whose LLC misses are at least
// llcFactor times the least of ss and at least llcFloor, or -1, and that least.
// Without perf counters every count is 0 and nothing is disturbed.
func disturbed(ss []sample) (int, uint64) {
	if len(ss) == 0 {
		return -1, 0
	}
	lo := ss[0].llc
	for _, s := range ss {
		lo = min(lo, s.llc)
	}
	for i, s := range ss {
		if s.llc >= llcFloor && s.llc >= llcFactor*lo {
			return i, lo
		}
	}
	return -1, lo
}

func median(ss []sample) sample {
	w := make([]time.Duration, len(ss))
	c := make([]time.Duration, len(ss))
	r := make([]int64, len(ss))
	for i, s := range ss {
		w[i], c[i], r[i] = s.wall, s.cpu, s.rss
	}
	slices.Sort(w)
	slices.Sort(c)
	slices.Sort(r)
	return sample{wall: w[len(w)/2], cpu: c[len(c)/2], rss: r[len(r)/2]}
}

// halves splits a side's runs into the even and odd ones and returns their medians.
func halves(ss []sample) (even, odd sample) {
	var e, o []sample
	for i, s := range ss {
		if i%2 == 0 {
			e = append(e, s)
		} else {
			o = append(o, s)
		}
	}
	return median(e), median(o)
}

// noiseOf turns self ratios into a noise factor at least 1: the geomean of their
// spread, scaled by 1/sqrt 2 since each half has half the runs.
func noiseOf(rs []float64) float64 {
	if len(rs) == 0 {
		return 1
	}
	s := 0.0
	for _, r := range rs {
		s += math.Abs(math.Log(r))
	}
	return math.Exp(s / float64(len(rs)) / math.Sqrt2)
}

// spread is a ratio's distance from 1 as a factor at least 1.
func spread(r float64) float64 { return math.Exp(math.Abs(math.Log(r))) }

func ratio(b, a time.Duration) float64 { return float64(b) / float64(max(a, 1)) }

func verdict(w, c, r float64) string {
	switch {
	case w > 1.02 || c > 1.02 || r > 1.03:
		return "WORSE"
	case w < 0.98 && c < 0.98 && r <= 1.03:
		return "better"
	}
	return ""
}

func geomean(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, x := range xs {
		s += math.Log(x)
	}
	return math.Exp(s / float64(len(xs)))
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1fms", float64(d)/1e6) }
func mb(n int64) string         { return fmt.Sprintf("%.1fM", float64(n)/(1<<20)) }

// envFlag is -a-env or -b-env: K=V settings, space separated, and the flag can repeat.
// A word that starts with '-' and not with NAME= belongs to the value before it, so
// 'MARMOT_BACKEND_FLAGS=-loop-align=64 -max-bytes-for-alignment=15' is one setting
// with a space in its value. Any other word must be NAME=VALUE: a stray word is an
// error, never a silent extra variable (a gate once measured B without the second flag).
type envFlag []string

func (e *envFlag) String() string { return strings.Join(*e, " ") }

func (e *envFlag) Set(s string) error {
	kvs, err := parseEnv(s)
	if err != nil {
		return err
	}
	*e = append(*e, kvs...)
	return nil
}

// parseEnv splits one -a-env or -b-env value into K=V settings (see envFlag).
func parseEnv(s string) ([]string, error) {
	var kvs []string
	for w := range strings.FieldsSeq(s) {
		if envName(w) {
			kvs = append(kvs, w)
			continue
		}
		if len(kvs) == 0 || !strings.HasPrefix(w, "-") {
			return nil, fmt.Errorf("%q is not NAME=VALUE, and it is not a flag that continues the value before it", w)
		}
		kvs[len(kvs)-1] += " " + w
	}
	return kvs, nil
}

// envName reports whether w starts with NAME=, NAME being a shell variable name.
func envName(w string) bool {
	k, _, ok := strings.Cut(w, "=")
	if !ok || k == "" {
		return false
	}
	for i, c := range k {
		if c != '_' && !('A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || i > 0 && '0' <= c && c <= '9') {
			return false
		}
	}
	return true
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func abs(p string) string {
	a, err := filepath.Abs(p)
	check(err)
	return a
}

func loadavg() string {
	if runtime.GOOS == "linux" {
		b, _ := os.ReadFile("/proc/loadavg")
		f := strings.Fields(string(b))
		if len(f) < 3 {
			return ""
		}
		return strings.Join(f[:3], " ")
	}
	out, _ := exec.Command("sysctl", "-n", "vm.loadavg").Output()
	return strings.Trim(strings.TrimSpace(string(out)), "{} ")
}

func lastLines(b []byte, n int) string {
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return string(bytes.Join([][]byte{[]byte(strings.Join(ls, "\n"))}, nil))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "perfcmp:", err)
		fmt.Println("verdict: FAILED (perfcmp stopped: " + err.Error() + ")")
		exit(exitFailed)
	}
}

// sketchInput writes sketch.md into work: every pinned diagram of sketch's
// tests as one Markdown file, a fixed input across runs and machines.
// Only selected programs need inputs. Jitter copies keep the original
// arguments even though their names carry a pad suffix.
func sketchInput(progs []program, tuios, work string) error {
	if !slices.ContainsFunc(progs, func(p program) bool { return slices.Contains(p.args, "@sketch.md") }) {
		return nil
	}
	ms, _ := filepath.Glob(filepath.Join(tuios, "sketch", "text", "testdata", "pinned", "*.mmd"))
	if len(ms) == 0 {
		return fmt.Errorf("no sketch input: %s matches no file", filepath.Join(tuios, "sketch", "text", "testdata", "pinned", "*.mmd"))
	}
	var b strings.Builder
	for _, m := range ms {
		src, err := os.ReadFile(m)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "```mermaid\n%s\n```\n\n", src)
	}
	return os.WriteFile(filepath.Join(work, "sketch.md"), []byte(b.String()), 0o644)
}

func load1() float64 {
	l, _ := readLoad()
	return l
}

// readLoad is the 1 minute load. Without it no try is ever "loaded", so main
// stops when it cannot read it.
func readLoad() (float64, error) {
	s := loadavg()
	var l float64
	if _, err := fmt.Sscanf(s, "%f", &l); err != nil {
		return 0, fmt.Errorf("cannot read the load average (%q)", s)
	}
	return l, nil
}

// healLock clears a timing lock its owner left behind: the owner file's last
// word is the holder's pid, and when no such process exists (kill -0 fails)
// the lock is moved aside and the takeover logged. A lock with no owner file
// is stale after a minute (the holder writes it right after mkdir). The move
// is a rename, so of two runs healing at once only one moves it; a run that
// finds it moved a lock someone took meanwhile puts it back.
func healLock() {
	fi, err := os.Stat(timingLock)
	if err != nil {
		return
	}
	owner, err := os.ReadFile(filepath.Join(timingLock, "owner"))
	why := ""
	switch {
	case err != nil && time.Since(fi.ModTime()) > time.Minute:
		why = "no owner file for " + time.Since(fi.ModTime()).Round(time.Second).String()
	case err == nil:
		f := strings.Fields(string(owner))
		if len(f) == 0 {
			return
		}
		pid, perr := strconv.Atoi(f[len(f)-1])
		if perr != nil || pid <= 0 || syscall.Kill(pid, 0) != syscall.ESRCH {
			return // not a pid, or the process exists (or belongs to someone else)
		}
		why = fmt.Sprintf("owner %q is gone", strings.TrimSpace(string(owner)))
	default:
		return
	}
	aside := fmt.Sprintf("%s.stale.%d", timingLock, os.Getpid())
	if os.Rename(timingLock, aside) != nil {
		return // someone else moved or released it first
	}
	if now, _ := os.ReadFile(filepath.Join(aside, "owner")); string(now) != string(owner) {
		_ = os.Rename(aside, timingLock) // a fresh lock replaced the stale one: not ours to move
		return
	}
	os.RemoveAll(aside)
	fmt.Fprintf(os.Stderr, "perfcmp: took over the stale timing lock %s: %s\n", timingLock, why)
}

// settle waits, at most 5 minutes, until the 1 minute load average is below a quarter of
// the CPUs, so the timing does not start inside the load of perfcmp's own builds.
var settle = func() {
	limit := float64(runtime.NumCPU()) / 4
	end := time.Now().Add(5 * time.Minute)
	if l := load1(); l >= limit {
		fmt.Fprintf(os.Stderr, "perfcmp: builds done, waiting for the load to fall below %.0f (now %.1f)\n", limit, l)
	}
	for load1() >= limit && time.Now().Before(end) {
		time.Sleep(5 * time.Second)
	}
}

// takeLock waits until the load is below half the CPUs and the shared
// timing lock can be created (mkdir), then holds it: timing runs on this
// machine never overlap.
func takeLock(wait time.Duration) bool {
	end := time.Now().Add(wait)
	said := false
	for time.Now().Before(end) {
		healLock()
		if load1() < float64(runtime.NumCPU())/2 && os.Mkdir(timingLock, 0o755) == nil {
			_ = os.WriteFile(filepath.Join(timingLock, "owner"), []byte(lockOwner()), 0o644)
			return true
		}
		if !said {
			fmt.Fprintf(os.Stderr, "perfcmp: waiting for load below %d and %s (now %.1f)\n", runtime.NumCPU()/2, timingLock, load1())
			said = true
		}
		time.Sleep(30 * time.Second)
	}
	return false
}
