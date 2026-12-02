package loader

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestTestVariantTypes checks that an incremental test load type-checks each
// package against the variant it imports. A test build lists the plain
// package p and its test variant p [p.test], with one path. Types kept by
// path served the importers of both variants with whichever was checked
// last, so p_test or the test main could be checked against the plain p,
// without export_test.go's Exported (caddy: undefined: _test.TestX, at
// random). The test fixes the order that exposes it: the second load reads
// p [p.test] from export data (fast) and checks the plain p from source
// (slower), while p_test waits for s, a larger package, so the plain p is
// stored last before p_test and the test main are checked.
func TestTestVariantTypes(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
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
	funcs := func(pkg string, n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "package %s\n\n", pkg)
		for i := range n {
			fmt.Fprintf(&b, "func F%d(x int) int { y := x * %d; if y > %d { return y - x }; return y + %d }\n", i, i+1, i, i)
		}
		return b.String()
	}
	write("go.mod", "module tv\n\ngo 1.24\n")
	write("p/p.go", "package p\n\ntype T struct{ X int }\n\nfunc New() T { return T{1} }\n")
	write("p/big.go", funcs("p", 2000))
	write("p/export_test.go", "package p\n\nfunc Exported() T { return T{2} }\n")
	write("p/in_test.go", "package p\n\nimport \"testing\"\n\nfunc TestIn(t *testing.T) { _ = Exported() }\n")
	write("s/s.go", funcs("s", 12000))
	write("p/x_test.go", "package p_test\n\nimport (\n\t\"testing\"\n\n\t\"tv/p\"\n\t\"tv/s\"\n)\n\n"+
		"func TestX(t *testing.T) { v := p.Exported(); _ = s.F1(v.X) }\n")
	cache := t.TempDir()
	load := func(needSrc func(*packages.Package) bool) (*Program, error) {
		return Load(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"./p"}, Tests: true,
			Incremental: true, CacheDir: cache, NeedSource: func(p *packages.Package, key string) bool { return needSrc(p) }})
	}
	// Fill the cache: everything from source.
	if _, err := load(func(*packages.Package) bool { return true }); err != nil {
		t.Fatalf("first load: %v", err)
	}
	for i := range 3 {
		// The module from source, except the test variant of p; the
		// standard library from export data.
		lp, err := load(func(p *packages.Package) bool {
			return strings.HasPrefix(p.PkgPath, "tv") && p.ID != "tv/p [tv/p.test]"
		})
		if err != nil {
			t.Fatalf("load %d: %v", i, err)
		}
		// Each module package was checked against the types of the
		// variant it lists.
		for _, p := range lp.All {
			if p.Types == nil || !strings.HasPrefix(p.PkgPath, "tv") {
				continue
			}
			got := map[string]bool{}
			for _, imp := range p.Types.Imports() {
				for _, d := range p.Imports {
					if d.Types == imp {
						got[d.ID] = true
					}
				}
			}
			for _, d := range p.Imports {
				if d.Types != nil && strings.HasPrefix(d.PkgPath, "tv") && !got[d.ID] {
					t.Fatalf("load %d: %s was checked against another variant of %s", i, p.ID, d.ID)
				}
			}
		}
	}
}
