package loader

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestCgoGraph loads a module whose cgo packages import each other: a chain
// (main -> a -> internal/c -> d), a diamond (main -> a and b -> internal/c), a
// module path without a dot as std has, and a plain Go package that only a cgo
// file imports. go list runs with cgo off, so it does not see these imports;
// the loader lists the missing packages again, and those use cgo too. Before,
// that ran once, so a cgo package that only another cgo package imported kept
// go list's view: "build constraints exclude all Go files" (issue #2).
func TestCgoGraph(t *testing.T) {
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
	write("go.mod", "module cgograph\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport \"C\"\n\nimport (\n\t\"cgograph/a\"\n\t\"cgograph/b\"\n)\n\nfunc main() { println(a.F() + b.G()) }\n")
	write("a/a.go", "package a\n\nimport \"C\"\n\nimport \"cgograph/internal/c\"\n\nfunc F() int { return int(C.int(1)) + c.H() }\n")
	write("b/b.go", "package b\n\nimport \"C\"\n\nimport \"cgograph/internal/c\"\n\nfunc G() int { return int(C.int(2)) + c.H() }\n")
	write("internal/c/c.go", "package c\n\n// static int three(void) { return 3; }\nimport \"C\"\n\nimport \"cgograph/d\"\n\nfunc H() int { return int(C.three()) + d.K }\n")
	write("d/d.go", "package d\n\nconst K = 4\n")
	for _, incr := range []bool{false, true} {
		cfg := Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"."}, CC: "clang"}
		if incr {
			cfg.Incremental, cfg.CacheDir = true, t.TempDir()
			cfg.NeedSource = func(p *packages.Package, key string) bool { return true }
		}
		lp, err := Load(cfg)
		if err != nil {
			t.Fatalf("incremental=%v: %v", incr, err)
		}
		byPath := map[string]*packages.Package{}
		for _, p := range lp.All {
			byPath[p.PkgPath] = p
		}
		for _, path := range []string{"cgograph", "cgograph/a", "cgograph/b", "cgograph/internal/c", "cgograph/d"} {
			p := byPath[path]
			switch {
			case p == nil:
				t.Errorf("incremental=%v: %s not loaded", incr, path)
			case len(p.Errors) > 0:
				t.Errorf("incremental=%v: %s: %v", incr, path, p.Errors)
			case len(p.GoFiles) == 0:
				t.Errorf("incremental=%v: %s has no Go files", incr, path)
			}
		}
		if m := byPath["cgograph"]; m != nil && (m.Imports["cgograph/a"] == nil || m.Imports["cgograph/b"] == nil) {
			t.Errorf("incremental=%v: main does not import a and b: %v", incr, m.Imports)
		}
		if a, b := byPath["cgograph/a"], byPath["cgograph/b"]; a != nil && b != nil && a.Imports["cgograph/internal/c"] != b.Imports["cgograph/internal/c"] {
			t.Errorf("incremental=%v: a and b import two copies of internal/c", incr)
		}
	}
}
