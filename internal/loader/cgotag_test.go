package loader

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestCgoTagFiles checks that the loader selects the files of a cgo package as gc does with CGO_ENABLED=1: go list
// runs with cgo off, so its view keeps files with //go:build !cgo and drops those with //go:build cgo. The package
// p imports "C" and has both kinds of plain file, of in-package test file and of external test file (go-sqlite3's
// TempFilename is in a //go:build cgo test file). The loader's files are compared with gc's go list lists.
func TestCgoTagFiles(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("needs clang for cgo")
	}
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module cgotag\n\ngo 1.24\n")
	write("p.go", "package p\n\n// static int seven(void) { return 7; }\nimport \"C\"\n\nfunc Seven() int { return int(C.seven()) }\n")
	write("tag_cgo.go", "//go:build cgo\n\npackage p\n\nfunc Tag() string { return \"cgo\" }\n")
	write("tag_nocgo.go", "//go:build !cgo\n\npackage p\n\nfunc Tag() string { return \"nocgo\" }\n")
	// cgo_test.go imports dep, which nothing else imports: go list's cgo-off view misses it, so the cgo pass lists
	// it again. dep has tests of its own, which a test build must not take in (go-sqlite3: "build of 3 packages").
	write("cgo_test.go", "//go:build cgo\n\npackage p\n\nimport (\n\t\"testing\"\n\n\t\"cgotag/dep\"\n)\n\nfunc tempName() string { return dep.Name() }\n\nfunc TestCgoOnly(t *testing.T) { _ = tempName() }\n")
	write("dep/dep.go", "package dep\n\nfunc Name() string { return \"cgo\" }\n")
	write("dep/dep_test.go", "package dep\n\nimport \"testing\"\n\nfunc TestName(t *testing.T) { _ = Name() }\n")
	write("nocgo_test.go", "//go:build !cgo\n\npackage p\n\nimport \"testing\"\n\nfunc tempName() string { return \"nocgo\" }\n\nfunc TestNoCgo(t *testing.T) {}\n")
	write("in_test.go", "package p\n\nimport \"testing\"\n\nfunc TestIn(t *testing.T) { _ = tempName() + Tag() }\n")
	write("x_test.go", "package p_test\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { _ = helperX() }\n")
	write("xcgo_test.go", "//go:build cgo\n\npackage p_test\n\nimport (\n\t\"testing\"\n\n\t\"cgotag\"\n)\n\nfunc helperX() int { return p.Seven() }\n\nfunc TestXCgo(t *testing.T) {}\n")
	write("xnocgo_test.go", "//go:build !cgo\n\npackage p_test\n\nfunc helperX() int { return 0 }\n")

	// gc's lists with cgo on. The cgo file p.go is in CgoFiles; the loader compiles cgo's output for it instead.
	cmd := exec.Command("go", "list", "-f", "{{join .GoFiles \" \"}}|{{join .TestGoFiles \" \"}}|{{join .XTestGoFiles \" \"}}", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "GOFLAGS=-mod=mod", "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	gcGo, gcTest, gcXTest := strings.Fields(parts[0]), strings.Fields(parts[1]), strings.Fields(parts[2])
	want := map[bool]map[string][]string{
		false: {"p": gcGo},
		true:  {"p.test": slices.Concat(gcGo, gcTest), "p_test": gcXTest},
	}
	if !slices.Contains(gcGo, "tag_cgo.go") || slices.Contains(gcTest, "nocgo_test.go") {
		t.Fatalf("go list with cgo on: %q", out)
	}
	// The tests gc's test binary runs with cgo on.
	cmd = exec.Command("go", "test", "-list", ".", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "GOFLAGS=-mod=mod", "GOWORK=off", "CC=clang")
	out, err = cmd.Output()
	if err != nil {
		t.Fatalf("go test -list: %v\n%s", err, out)
	}
	var gcTests []string
	for _, l := range strings.Fields(string(out)) {
		if strings.HasPrefix(l, "Test") {
			gcTests = append(gcTests, l)
		}
	}
	slices.Sort(gcTests)
	if !slices.Contains(gcTests, "TestCgoOnly") || slices.Contains(gcTests, "TestNoCgo") {
		t.Fatalf("go test -list with cgo on: %v", gcTests)
	}
	testName := regexp.MustCompile(`"(Test\w+)"`)

	// With Tests the loader keeps only the test main's graph, so the plain package comes from a load without.
	for _, c := range []struct{ tests, incr bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		tests, incr := c.tests, c.incr
		cfg := Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"."}, Tests: tests, CC: "clang"}
		if incr {
			cfg.Incremental, cfg.CacheDir = true, t.TempDir()
			cfg.NeedSource = func(p *packages.Package, key string) bool { return true }
		}
		lp, err := Load(cfg)
		if err != nil {
			t.Fatalf("tests=%v incremental=%v: %v", tests, incr, err)
		}
		// One program: one main package in a test build, and one package for dep (its tests are not part of it).
		var mains, deps []string
		for _, p := range lp.All {
			if p.Name == "main" {
				mains = append(mains, p.ID)
			}
			if p.PkgPath == "cgotag/dep" || strings.HasPrefix(p.PkgPath, "cgotag/dep.") || p.PkgPath == "cgotag/dep_test" {
				deps = append(deps, p.ID)
			}
		}
		if tests && len(mains) != 1 {
			t.Errorf("tests=%v incremental=%v: main packages %v, want one", tests, incr, mains)
		}
		// The test main registers the tests gc runs: go list writes it from
		// its cgo-off view (go-sqlite3 ran 4 of 110 tests).
		for _, p := range lp.All {
			if p.Name != "main" || !tests {
				continue
			}
			var got []string
			for _, f := range p.CompiledGoFiles {
				src, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range testName.FindAllStringSubmatch(string(src), -1) {
					got = append(got, m[1])
				}
			}
			slices.Sort(got)
			got = slices.Compact(got)
			if !slices.Equal(got, gcTests) {
				t.Errorf("tests=%v incremental=%v: the test main registers %v, gc runs %v", tests, incr, got, gcTests)
			}
		}
		// Only a cgo test file imports dep: a load without tests has none.
		if tests && (len(deps) != 1 || deps[0] != "cgotag/dep") || !tests && len(deps) != 0 {
			t.Errorf("tests=%v incremental=%v: dep packages %v, want [cgotag/dep] with tests, none without", tests, incr, deps)
		}
		got := map[string][]string{}
		for _, p := range lp.All {
			var kind string
			switch {
			case p.PkgPath == "cgotag" && !strings.Contains(p.ID, " ["):
				kind = "p"
			case p.PkgPath == "cgotag":
				kind = "p.test"
			case p.PkgPath == "cgotag_test":
				kind = "p_test"
			default:
				continue
			}
			// Only the package's own files: cgo's generated files live elsewhere.
			var names []string
			for _, f := range p.GoFiles {
				if filepath.Dir(f) == dir && filepath.Base(f) != overlayName {
					names = append(names, filepath.Base(f))
				}
			}
			got[kind] = names
		}
		for kind, w := range want[tests] {
			g := got[kind]
			slices.Sort(g)
			w = slices.Clone(w)
			slices.Sort(w)
			if !slices.Equal(g, w) {
				t.Errorf("tests=%v incremental=%v: %s: files %v, gc (CGO_ENABLED=1) has %v", tests, incr, kind, g, w)
			}
		}
	}
}
