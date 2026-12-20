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
// may link tier-0 or tier-1 objects, so their bytes may differ. Every object
// a build links (marmot build -work keeps them) must be an entry of the
// backend cache, and its pc table fragment the one of the same key: the
// tier-0 or the tier-1 object of its key, never a third kind.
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
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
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
	// A checker reject fails the build here, never falls back (codegen
	// fallback.go): a fallback would hide the compiler bug.
	if os.Getenv("MARMOT_PASSCHECK_STRICT") == "" {
		os.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	}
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
	if err := checkAxes(axes, strings.Split(*flModes, ","), *flSeeds); err != nil {
		fmt.Fprintln(os.Stderr, "determinism:", err)
		os.Exit(2)
	}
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
			variant{name: "cold", cache: true, pre: func() error { return cleanCache(marmot, root) }},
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
			tierNote := ""
			if m == "dev" && slices.Contains(axes, "tier") {
				t1, err := tierAxis(marmot, root, p, dir)
				if err != nil {
					diffs = append(diffs, "tier: "+err.Error())
				} else if t1 == 0 {
					// No tier-1 object linked: the axis compared nothing.
					diffs = append(diffs, "tier: the 4 builds linked no tier-1 object, so the axis tested nothing")
				}
				tierNote = fmt.Sprintf(", %d tier-1 objects linked", t1)
			}
			if len(diffs) > 0 {
				bad++
				fmt.Printf("DIFFER %s %s: %s\n", p, m, strings.Join(diffs, ", "))
			} else {
				fmt.Printf("ok     %s %s: %d builds the same%s\n", p, m, len(vs), tierNote)
				_ = os.Remove(first)
			}
		}
	}
	fmt.Printf("determinism: %d of %d program modes the same over %d builds each\n", total-bad, total, len(vs))
	if bad > 0 {
		os.Exit(1)
	}
}

// checkAxes rejects an axis it does not know and a mode that no axis compares: such a run builds
// each program once and reports "the same".
func checkAxes(axes, modes []string, seeds int) error {
	for _, a := range axes {
		if !slices.Contains([]string{"jobs", "seed", "cache", "tier"}, a) {
			return fmt.Errorf("-axes: unknown axis %q (known: jobs, seed, cache, tier)", a)
		}
	}
	if slices.Contains(axes, "seed") && seeds < 1 {
		return fmt.Errorf("-axes seed needs -seeds 1 or more")
	}
	builds := slices.ContainsFunc(axes, func(a string) bool { return a == "jobs" || a == "seed" || a == "cache" })
	for _, m := range modes {
		if !builds && !(m == "dev" && slices.Contains(axes, "tier")) {
			return fmt.Errorf("no axis compares mode %s: the tier axis runs in dev only", m)
		}
	}
	return nil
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

// tierAxis checks the module files of four MARMOT_TIER1=1 builds of p, run
// one after the other after a clean cache, while the runner of a build may
// still work. Every object (mNNN.o, and the rest part mNNN.o.1.o) must be the
// data of a backend cache entry, and its pc table fragment (.pcln) must be
// the fragment of the same key: the tier-0 or the tier-1 object of its key
// with its own table, never a third kind. A tier-0 object that the first
// build did not link fails too: a module text changed between the builds.
// It returns the number of tier-1 objects the builds linked: with none,
// the axis did not test tier 1 (the runner uses idle cores only).
func tierAxis(marmot, root, p, dir string) (int, error) {
	t1 := 0
	if err := cleanCache(marmot, root); err != nil {
		return 0, err
	}
	var bad []string
	// The tier-0 objects of the first build, which compiles every module at
	// tier 0 after the clean: a later build may link tier-1 objects in their
	// place, but a tier-0 object that the first build did not link means
	// that a module text (or its compile) changed. Parts get their module
	// numbers as their packages finish (parts.go linkOrder), so a module
	// name does not identify a part: the check goes by content.
	first := map[[32]byte]bool{}
	for round := range 4 {
		cmd := exec.Command(marmot, "build", "-work", "--trimpath", "-buildvcs=false", "-o", filepath.Join(dir, p+".tier"), ".")
		cmd.Dir = filepath.Join(*flPrograms, p)
		cmd.Env = append(os.Environ(), "MARMOT_TIER1=1")
		o, err := cmd.CombinedOutput()
		if err != nil {
			return t1, fmt.Errorf("build %d: %v\n%s", round+1, err, o)
		}
		var work string
		for ln := range strings.SplitSeq(string(o), "\n") {
			if w, ok := strings.CutPrefix(ln, "WORK="); ok {
				work = strings.TrimSpace(w)
			}
		}
		if work == "" {
			return t1, fmt.Errorf("build %d: no WORK= line", round+1)
		}
		files, _ := filepath.Glob(filepath.Join(work, "m*.o*"))
		hashes := map[string][32]byte{}
		for _, f := range files {
			d, err := os.ReadFile(f)
			if err != nil {
				return t1, err
			}
			hashes[filepath.Base(f)] = sha256.Sum256(d)
		}
		_ = os.RemoveAll(work)
		keys, frags, t0keys, err := cacheIndex(filepath.Join(root, "build", "cache", "backend"))
		if err != nil {
			return t1, err
		}
		n := 0
		for name, h := range hashes {
			if !strings.HasSuffix(name, ".o") {
				continue
			}
			n++
			ks := keys[h]
			if len(ks) == 0 {
				bad = append(bad, fmt.Sprintf("build %d %s: not a cache entry", round+1, name))
				continue
			}
			// A tier-0 entry has a t0parts file; a rest part (.1.o) is
			// tier 0 too and has a key of its own.
			tier0 := strings.HasSuffix(name, ".1.o") || slices.ContainsFunc(ks, func(k string) bool { return t0keys[k] })
			switch {
			case tier0 && round == 0:
				first[h] = true
			case tier0 && !first[h]:
				bad = append(bad, fmt.Sprintf("build %d %s: a tier-0 object that the first build did not link", round+1, name))
			case !tier0:
				t1++
			}
			ph, ok := hashes[name+".pcln"]
			if !ok {
				bad = append(bad, fmt.Sprintf("build %d %s: no pc table fragment (.pcln) next to it", round+1, name))
				continue
			}
			if !slices.ContainsFunc(ks, func(k string) bool { return frags[k] == ph }) {
				bad = append(bad, fmt.Sprintf("build %d %s: the fragment is not the one of its key", round+1, name))
			}
		}
		if n == 0 {
			return t1, fmt.Errorf("build %d: no module objects in %s", round+1, work)
		}
	}
	if len(bad) > 0 {
		slices.Sort(bad)
		return t1, fmt.Errorf("%s", strings.Join(bad, "; "))
	}
	return t1, nil
}

// cleanCache waits for the tier-1 runners of earlier builds and cleans the
// cache. A runner removes a spooled module (build/cache/tier1/*.mlir) only
// after it stores the object, so an empty spool means nothing is pending; a
// runner that still exits can leave a file, so the clean is tried again.
func cleanCache(marmot, root string) error {
	spool := filepath.Join(root, "build", "cache", "tier1", "*.mlir")
	for range 600 {
		if m, _ := filepath.Glob(spool); len(m) == 0 {
			break
		}
		time.Sleep(time.Second)
	}
	var err error
	for range 10 {
		if err = run(marmot, root, "cache", "clean"); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return err
}

// cacheIndex reads the backend cache, DIR/XX/KEY.KIND. Each entry holds its
// data and a check of 20 bytes that ends in MCK1 (WholeProgram.cpp
// withCheck). It returns the keys of each object by the hash of its data,
// and the hash of the fragment of each key.
func cacheIndex(dir string) (map[[32]byte][]string, map[string][32]byte, map[string]bool, error) {
	keys := map[[32]byte][]string{}
	frags := map[string][32]byte{}
	t0 := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		key, kind, ok := strings.Cut(name, ".")
		if ok && kind == "t0parts" {
			t0[key] = true
		}
		if !ok || (kind != "o" && kind != "pcln") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil || len(b) < 20 || string(b[len(b)-4:]) != "MCK1" {
			return nil // being written, or not an entry
		}
		h := sha256.Sum256(b[:len(b)-20])
		if kind == "o" {
			keys[h] = append(keys[h], key)
		} else {
			frags[key] = h
		}
		return nil
	})
	return keys, frags, t0, err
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
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(files) < 2 {
		// The trimmed build would be the warm build again.
		return fmt.Errorf("the cache %s has %d files, nothing to trim", dir, len(files))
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
