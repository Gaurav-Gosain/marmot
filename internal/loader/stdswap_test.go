package loader

import (
	"bufio"
	"fmt"
	"go/build"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stdTargets are the targets whose std file sets TestStdFileSets compares.
var stdTargets = []string{"linux/amd64", "linux/arm64", "darwin/arm64"}

// marmotTags are the tags the loader sets on every build (loader.go Load).
var marmotTags = []string{"marmot", "purego", "noasm", "math_big_pure_go"}

// TestStdFileSets is the catcher of a std package that marmot builds from
// other code than gc without anyone deciding it. marmot sets purego and noasm
// on every build, so a package with assembly for a target runs its pure Go
// fallback unless lib/src has an overlay for it. Every such package and
// target needs a line in tests/stdswap.txt:
//
//	PACKAGE TARGETS KIND REASON
//
// TARGETS is a comma list or *. KIND is overlay (lib/src gives the package
// code of its own for the target), perf (the pure Go fallback is constant
// time and only slower: REASON says why it is constant time) or security
// (the fallback is variable time: it must have an overlay, or the test
// fails) or runtime (marmot's runtime, C core or compiler gives the code the
// assembly gives in gc: REASON says which). An assembly file without a TEXT
// symbol (a stub that allows bodyless declarations) does not count. A package that needs a line and has none, a line that matches no
// such package, and an overlay line without an overlay all fail.
// STDSWAP_UPDATE=1 prints the missing lines with KIND unknown.
func TestStdFileSets(t *testing.T) {
	lib, err := filepath.Abs(filepath.Join("..", "..", "lib", "src"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(build.Default.GOROOT, "src")
	if _, err := os.Stat(filepath.Join(src, "crypto")); err != nil {
		t.Fatalf("no Go source at %s: %v", src, err)
	}
	listPath := filepath.Join("..", "..", "tests", "stdswap.txt")
	lines, err := readStdSwap(listPath)
	if err != nil {
		t.Fatal(err)
	}
	need := map[string]bool{} // "pkg target" that need a line
	err = filepath.WalkDir(src, func(dir string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(src, dir)
		rel = filepath.ToSlash(rel)
		if n := d.Name(); rel != "." && (n == "testdata" || n == "cmd" && rel == "cmd" || strings.HasPrefix(n, "_") || strings.HasPrefix(n, ".")) {
			return filepath.SkipDir
		}
		for _, tg := range stdTargets {
			goos, goarch, _ := strings.Cut(tg, "/")
			if stdUsesAsm(dir, goos, goarch) {
				need[rel+" "+tg] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, l := range lines {
		matched := false
		for _, tg := range stdTargets {
			if l.targets != "*" && !slices.Contains(strings.Split(l.targets, ","), tg) {
				continue
			}
			key := l.pkg + " " + tg
			if !need[key] {
				continue
			}
			matched = true
			covered[key] = true
			goos, goarch, _ := strings.Cut(tg, "/")
			has := overlayFor(filepath.Join(lib, filepath.FromSlash(l.pkg)), goos, goarch)
			switch l.kind {
			case "overlay":
				if !has {
					t.Errorf("%s:%d: %s %s: KIND overlay, but lib/src has no overlay file for the target", listPath, l.n, l.pkg, tg)
				}
			case "security":
				if !has {
					t.Errorf("%s:%d: %s %s: the pure Go fallback is variable time and marmot builds it: add an overlay", listPath, l.n, l.pkg, tg)
				}
			}
		}
		if !matched {
			t.Errorf("%s:%d: %s %s matches no std package with assembly for those targets: remove the line", listPath, l.n, l.pkg, l.targets)
		}
	}
	var missing []string
	for key := range need {
		if !covered[key] {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 && os.Getenv("STDSWAP_UPDATE") == "1" {
		for _, m := range missing {
			fmt.Printf("%s unknown\n", m)
		}
	}
	for _, m := range missing {
		t.Errorf("%s has assembly that marmot does not build: add a line to %s", m, listPath)
	}
	if len(need) < 20 {
		t.Fatalf("%d std package targets with assembly, want at least 20: the walk or the tags are wrong", len(need))
	}
}

// stdUsesAsm reports whether gc builds a .s file of dir with a TEXT symbol
// for the target. marmot builds no .s file of a std package.
func stdUsesAsm(dir, goos, goarch string) bool {
	gc := build.Default
	gc.GOOS, gc.GOARCH, gc.CgoEnabled = goos, goarch, false
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".s") {
			continue
		}
		if ok, _ := gc.MatchFile(dir, n); !ok {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && hasText(b) {
			return true
		}
	}
	return false
}

func hasText(b []byte) bool {
	for l := range strings.Lines(string(b)) {
		if strings.HasPrefix(strings.TrimSpace(l), "TEXT") {
			return true
		}
	}
	return false
}

// overlayFor reports whether dir (a lib/src directory) has a Go file of its
// own that marmot builds for the target.
func overlayFor(dir, goos, goarch string) bool {
	mm := build.Default
	mm.GOOS, mm.GOARCH, mm.CgoEnabled = goos, goarch, false
	mm.BuildTags = marmotTags
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if ok, _ := mm.MatchFile(dir, n); ok {
			return true
		}
	}
	return false
}

type stdSwapLine struct {
	n                          int
	pkg, targets, kind, reason string
}

func readStdSwap(path string) ([]stdSwapLine, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []stdSwapLine
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		fs := strings.Fields(l)
		if len(fs) < 3 {
			return nil, fmt.Errorf("%s:%d: want PACKAGE TARGETS KIND REASON", path, n)
		}
		s := stdSwapLine{n: n, pkg: fs[0], targets: fs[1], kind: fs[2], reason: strings.Join(fs[3:], " ")}
		switch s.kind {
		case "overlay", "security":
		case "perf", "runtime":
			if s.reason == "" {
				return nil, fmt.Errorf("%s:%d: a %s line needs a reason", path, n, s.kind)
			}
		default:
			return nil, fmt.Errorf("%s:%d: KIND %q: want overlay, perf, security or runtime", path, n, s.kind)
		}
		out = append(out, s)
	}
	return out, sc.Err()
}
