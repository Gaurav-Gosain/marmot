// Command determinism checks that a build's bytes do not depend on the
// schedule or on the cache state. Each bench program is built in each mode
// several ways, and every binary must equal the first one, byte for byte:
//
//	base     MARMOT_MAX_JOBS=8, no cache
//	jobs1    MARMOT_MAX_JOBS=1, no cache
//	seedN    MARMOT_MAX_JOBS=8 and MARMOT_SCHED_SEED=N, no cache: the
//	         modules are generated in a shuffled order, each start delayed
//	cold     the cache, after marmot cache clean
//	warm     the cache again, as cold left it
//	trimmed  the cache after half of its files are removed
//
// The cache builds set MARMOT_TIER1=0. A difference names the axis and the
// sections that differ. This is the idea of rattle's orders.rt tests.
//
// The tier axis (dev only) checks background tier 1 another way: its builds
// may link tier-0 or tier-1 objects, so their bytes may differ. Every module
// of a build (marmot build -work keeps its files: the object, the rest part
// and the pc table fragments) must be all tier 0 (as a MARMOT_TIER1=0 build
// makes it) or all tier 1 (as a second MARMOT_TIER1=sync build makes it),
// never a third kind. Four MARMOT_TIER1=1 builds
// run one after the other, while the runner of the last one may still work.
//
//	go run ./tests/determinism                       # the land set, dev and release
//	go run ./tests/determinism -set all -seeds 5
//	go run ./tests/determinism -axes jobs,seed       # no cache axis
//
// Run it from the repository root of a private tree: the cache axis cleans
// and trims the cache of MARMOT_ROOT. marmot comes from -marmot (default
// build/bin/marmot).
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

var (
	flMarmot   = flag.String("marmot", "build/bin/marmot", "the marmot to check")
	flPrograms = flag.String("programs", "bench/programs", "the bench programs")
	flSet      = flag.String("set", "land", "the programs: land, all, or a comma list")
	flModes    = flag.String("modes", "dev,release", "the modes: dev, O2, release")
	flSeeds    = flag.Int("seeds", 3, "the MARMOT_SCHED_SEED values 1..N")
	flAxes     = flag.String("axes", "jobs,seed,cache,tier", "the axes: jobs, seed, cache, tier")
	flKeep     = flag.String("keep", "", "a directory for the binaries (default: a temporary one, removed)")
)

var landSet = []string{"closure", "deferloop", "fmtout", "hellostd", "iface", "initbig", "jsonenc", "mapstruct", "regexpbench", "sha256", "wordfreq", "workerpool"}

var modeFlags = map[string][]string{"dev": nil, "O2": {"-O", "2"}, "release": {"-release"}}

// variant is one way to build.
type variant struct {
	name  string
	env   []string
	cache bool
	pre   func() error // runs before the build
}

func main() {
	flag.Parse()
	marmot, err := filepath.Abs(*flMarmot)
	if err != nil {
		fail(err)
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		root, _ = os.Getwd()
	}
	dir := *flKeep
	if dir == "" {
		d, err := os.MkdirTemp("", "determinism")
		if err != nil {
			fail(err)
		}
		defer os.RemoveAll(d)
		dir = d
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(err)
	}
	axes := strings.Split(*flAxes, ",")
	vs := []variant{{name: "base", env: []string{"MARMOT_MAX_JOBS=8"}}}
	if slices.Contains(axes, "jobs") {
		vs = append(vs, variant{name: "jobs1", env: []string{"MARMOT_MAX_JOBS=1"}})
	}
	if slices.Contains(axes, "seed") {
		for s := 1; s <= *flSeeds; s++ {
			vs = append(vs, variant{name: fmt.Sprintf("seed%d", s), env: []string{"MARMOT_MAX_JOBS=8", fmt.Sprintf("MARMOT_SCHED_SEED=%d", s)}})
		}
	}
	if slices.Contains(axes, "cache") {
		vs = append(vs,
			variant{name: "cold", cache: true, pre: func() error { return run(marmot, root, "cache", "clean") }},
			variant{name: "warm", cache: true},
			variant{name: "trimmed", cache: true, pre: func() error { return trimHalf(filepath.Join(root, "build", "cache")) }})
	}
	progs, err := programs()
	if err != nil {
		fail(err)
	}
	bad, total := 0, 0
	for _, p := range progs {
		for _, m := range strings.Split(*flModes, ",") {
			total++
			var first string
			var diffs []string
			for _, v := range vs {
				if v.pre != nil {
					if err := v.pre(); err != nil {
						fail(fmt.Errorf("%s %s %s: %v", p, m, v.name, err))
					}
				}
				out := filepath.Join(dir, fmt.Sprintf("%s.%s.%s", p, m, v.name))
				if err := build(marmot, p, m, v, out); err != nil {
					fail(fmt.Errorf("%s %s %s: %v", p, m, v.name, err))
				}
				if first == "" {
					first = out
					continue
				}
				if !sameFile(first, out) {
					diffs = append(diffs, fmt.Sprintf("%s (%s)", v.name, strings.Join(sectionDiffs(first, out), " ")))
				} else {
					_ = os.Remove(out)
				}
			}
			if m == "dev" && slices.Contains(axes, "tier") {
				if err := tierAxis(marmot, root, p, dir); err != nil {
					diffs = append(diffs, "tier: "+err.Error())
				}
			}
			if len(diffs) > 0 {
				bad++
				fmt.Printf("DIFFER %s %s: %s\n", p, m, strings.Join(diffs, ", "))
			} else {
				fmt.Printf("ok     %s %s: %d builds the same\n", p, m, len(vs))
				_ = os.Remove(first)
			}
		}
	}
	fmt.Printf("determinism: %d of %d program modes the same over %d builds each\n", total-bad, total, len(vs))
	if bad > 0 {
		os.Exit(1)
	}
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
		return out, nil
	}
	return strings.Split(*flSet, ","), nil
}

func build(marmot, p, mode string, v variant, out string) error {
	flags, ok := modeFlags[mode]
	if !ok {
		return fmt.Errorf("unknown mode %q", mode)
	}
	args := append([]string{"build"}, flags...)
	if !v.cache {
		args = append(args, "--nocache")
	}
	args = append(args, "--trimpath", "-buildvcs=false", "-o", out, ".")
	cmd := exec.Command(marmot, args...)
	cmd.Dir = filepath.Join(*flPrograms, p)
	cmd.Env = append(os.Environ(), "MARMOT_TIER1=0")
	cmd.Env = append(cmd.Env, v.env...)
	if o, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build: %v\n%s", err, o)
	}
	return nil
}

// tierAxis checks that every module of the MARMOT_TIER1=1 builds of p is its
// tier-0 or its tier-1 module: all of its files (the object, the rest part,
// the pc table fragments) come from the same tier.
func tierAxis(marmot, root, p, dir string) error {
	objs := func(tier string) (map[string]map[string][32]byte, error) {
		cmd := exec.Command(marmot, "build", "-work", "--trimpath", "-buildvcs=false", "-o", filepath.Join(dir, p+".tier"), ".")
		cmd.Dir = filepath.Join(*flPrograms, p)
		cmd.Env = append(os.Environ(), "MARMOT_TIER1="+tier)
		o, err := cmd.CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("build MARMOT_TIER1=%s: %v\n%s", tier, err, o)
		}
		var work string
		for ln := range strings.SplitSeq(string(o), "\n") {
			if w, ok := strings.CutPrefix(ln, "WORK="); ok {
				work = strings.TrimSpace(w)
			}
		}
		if work == "" {
			return nil, fmt.Errorf("build MARMOT_TIER1=%s: no WORK= line", tier)
		}
		defer os.RemoveAll(work)
		// Every file of a module: its object, the rest part (.1.o) and the
		// pc table fragments (.pcln), keyed by the module (mNNN.o).
		files, _ := filepath.Glob(filepath.Join(work, "m*.o*"))
		m := map[string]map[string][32]byte{}
		for _, f := range files {
			d, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			name := filepath.Base(f)
			mod, _, _ := strings.Cut(name, ".o")
			if m[mod+".o"] == nil {
				m[mod+".o"] = map[string][32]byte{}
			}
			m[mod+".o"][name] = sha256.Sum256(d)
		}
		if len(m) == 0 {
			return nil, fmt.Errorf("build MARMOT_TIER1=%s: no module files in %s", tier, work)
		}
		return m, nil
	}
	clean := func() error { return run(marmot, root, "cache", "clean") }
	if err := clean(); err != nil {
		return err
	}
	t0, err := objs("0")
	if err != nil {
		return err
	}
	if err := clean(); err != nil {
		return err
	}
	if _, err := objs("sync"); err != nil {
		return err
	}
	t1, err := objs("sync")
	if err != nil {
		return err
	}
	if err := clean(); err != nil {
		return err
	}
	var bad []string
	for round := range 4 {
		got, err := objs("1")
		if err != nil {
			return err
		}
		for mod, fs := range got {
			if !maps.Equal(fs, t0[mod]) && !maps.Equal(fs, t1[mod]) {
				bad = append(bad, fmt.Sprintf("build %d %s [%s]", round+1, mod, whichTier(fs, t0[mod], t1[mod])))
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("modules of neither tier: %s", strings.Join(bad, " "))
	}
	return nil
}

// whichTier names, for each file of a module, the tier whose file it equals.
func whichTier(fs, t0, t1 map[string][32]byte) string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(fs)) {
		w := "neither"
		switch fs[name] {
		case t0[name]:
			w = "t0"
		case t1[name]:
			w = "t1"
		}
		out = append(out, name+"="+w)
	}
	for _, name := range slices.Sorted(maps.Keys(t0)) {
		if _, ok := fs[name]; !ok {
			out = append(out, name+"=missing(t0 has it)")
		}
	}
	return strings.Join(out, " ")
}

func run(name, dir string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if o, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %v\n%s", name, strings.Join(args, " "), err, o)
	}
	return nil
}

// trimHalf removes every second file of the cache, in a fixed shuffled
// order, as a trim that left some entries of a key and not others.
func trimHalf(dir string) error {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slices.Sort(files)
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(files), func(a, b int) { files[a], files[b] = files[b], files[a] })
	for _, f := range files[:len(files)/2] {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}

func sameFile(a, b string) bool {
	da, err1 := os.ReadFile(a)
	db, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(da, db)
}

// sectionDiffs names the sections of two binaries whose bytes differ.
func sectionDiffs(a, b string) []string {
	sa, sb := sections(a), sections(b)
	if sa == nil || sb == nil {
		return []string{"not a binary"}
	}
	var out []string
	for name, h := range sa {
		if sb[name] != h {
			out = append(out, name)
		}
	}
	for name := range sb {
		if _, ok := sa[name]; !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		out = []string{"headers"}
	}
	return out
}

// sections returns the hash of each section of an ELF or Mach-O file.
func sections(path string) map[string][32]byte {
	m := map[string][32]byte{}
	if f, err := elf.Open(path); err == nil {
		defer f.Close()
		for _, s := range f.Sections {
			if d, err := s.Data(); err == nil {
				m[s.Name] = sha256.Sum256(d)
			}
		}
		return m
	}
	if f, err := macho.Open(path); err == nil {
		defer f.Close()
		for _, s := range f.Sections {
			if d, err := s.Data(); err == nil {
				m[s.Seg+","+s.Name] = sha256.Sum256(d)
			}
		}
		return m
	}
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "determinism:", err)
	os.Exit(2)
}
