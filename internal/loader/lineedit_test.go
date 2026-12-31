package loader

import (
	"go/ast"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"
)

// lineEditProgram writes a program of four packages: main imports b and g,
// b imports a, and only main and g use generic code. The load it returns
// compiles main and what is not in the cache.
func lineEditProgram(t *testing.T) (dir string, write func(name, src string), load func() *Program) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	dir = t.TempDir()
	cache := t.TempDir()
	write = func(name, src string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module incr\n\ngo 1.24\n")
	write("a/a.go", "package a\n\nfunc Double(x int) int { return 2 * x }\n\ntype T struct{ N int }\n")
	write("b/b.go", "package b\n\nimport \"incr/a\"\n\nfunc Quad(x a.T) a.T { return a.T{N: a.Double(a.Double(x.N))} }\n")
	write("g/g.go", "package g\n\nimport \"strings\"\n\nfunc Map[T any](xs []T, f func(T) T) []T { for i := range xs { xs[i] = f(xs[i]) }; return xs }\n\ntype L[T any] struct{ v T }\n\nfunc (l *L[T]) Get() T { return l.v }\n\nfunc Plain() string { return strings.ToUpper(\"a\") }\n\nfunc Rec() any { return recover() }\n\nvar Up = Plain()\n")
	write("main.go", "package main\n\nimport (\n\t\"incr/a\"\n\t\"incr/b\"\n\t\"incr/g\"\n)\n\nfunc main() {\n\tprintln(g.Map([]int{1}, a.Double)[0], b.Quad(a.T{N: 1}).N, new(g.L[int]).Get(), g.Plain())\n}\n")
	return dir, write, func() *Program {
		t.Helper()
		lp, err := Load(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
			Patterns: []string{"."}, Incremental: true, CacheDir: cache,
			NeedSource: func(p *packages.Package, _ string) bool { return p.Name == "main" }})
		if err != nil {
			t.Fatal(err)
		}
		return lp
	}
}

// TestLineEditKeepsImporters: a line added to a function body moves the
// positions in the export data of a, and changes nothing that b depends on.
// A changed type of a does.
func TestLineEditKeepsImporters(t *testing.T) {
	_, write, load := lineEditProgram(t)
	load()
	write("a/a.go", "package a\n\nfunc Double(x int) int {\n\treturn 2 * x\n}\n\ntype T struct{ N int }\n")
	lp := load()
	if !lp.Incremental["incr/a"].FromSource {
		t.Error("the edited incr/a does not load from source")
	}
	if lp.Incremental["incr/b"].FromSource {
		t.Error("incr/b loads from source after an edit of a body in incr/a")
	}
	write("a/a.go", "package a\n\nfunc Double(x int) int {\n\treturn 2 * x\n}\n\ntype T struct{ N int; m int }\n")
	if lp = load(); !lp.Incremental["incr/b"].FromSource {
		t.Error("incr/b does not load from source after an edit of a type in incr/a")
	}
}

// TestOldFileKeepsKey: a load right after an edit fills the cache for the
// loads that come later, when the file is no longer new.
func TestOldFileKeepsKey(t *testing.T) {
	dir, write, load := lineEditProgram(t)
	write("a/a.go", "package a\n\nfunc Double(x int) int { return x + x }\n\ntype T struct{ N int }\n")
	first := load().Incremental["incr/a"]
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "a", "a.go"), old, old); err != nil {
		t.Fatal(err)
	}
	ip := load().Incremental["incr/a"]
	if ip.FromSource || ip.Key != first.Key || ip.ModBase != first.ModBase {
		t.Errorf("%+v after the file got old, want the entry of the first load %+v", ip, first)
	}
}

// TestGenericOnly: a package that main needs for its generic code only has
// no other bodies, and the facts of its first load.
func TestGenericOnly(t *testing.T) {
	_, _, load := lineEditProgram(t)
	first := load().Incremental["incr/g"]
	if !first.FromSource || first.GenericOnly {
		t.Fatalf("first load: %+v, want the whole source", first)
	}
	lp := load()
	ip := lp.Incremental["incr/g"]
	if !ip.FromSource || !ip.GenericOnly {
		t.Fatalf("second load: %+v, want the generic bodies", ip)
	}
	if ip.Key != first.Key || ip.ModBase != first.ModBase {
		t.Error("the keys of incr/g differ between the loads")
	}
	if len(ip.Facts.Bodyless) != 0 || len(ip.Facts.Recover) != 1 {
		t.Errorf("facts %+v, want the function that calls recover and none without a body", ip.Facts)
	}
	for _, sp := range lp.SSA.AllPackages() {
		if sp.Pkg.Path() == "incr/g" {
			if n := len(sp.Func("Plain").Blocks); n != 0 {
				t.Errorf("Plain has %d blocks, want none", n)
			}
			if len(sp.Func("Map").Blocks) == 0 || len(sp.Func("init").Blocks) == 0 {
				t.Error("Map or init has no blocks")
			}
		}
	}
}

// TestEmbedCheck: a package with //go:embed variables gives the same code
// whether its bodies are checked once (embedCheck) or a method expression of
// a generic type asks for the rewrite of the whole package.
func TestEmbedCheck(t *testing.T) {
	_, write, load := lineEditProgram(t)
	write("a/data.txt", "hello")
	const src = "package a\n\nimport (\n\t\"embed\"\n\t\"strings\"\n)\n\n//go:embed data.txt\nvar text string\n\n//go:embed data.txt\nvar FS embed.FS\n\ntype T struct{ N int }\n\ntype G[E any] struct{ e E }\n\nfunc (g G[E]) Get() E { return g.e }\n\nfunc Double(x int) int { return 2 * x * len(strings.ToUpper(text)) }\n"
	for _, tail := range []string{"", "\nvar get = G[int].Get\n", "\nfunc Method() int { f := G[int].Get; return f(G[int]{1}) }\n"} {
		write("a/a.go", src+tail)
		lp := load()
		ip := lp.Incremental["incr/a"]
		if !ip.FromSource || ip.GenericOnly {
			t.Fatalf("%q: %+v, want the whole source", tail, ip)
		}
		for _, p := range lp.All {
			if p.PkgPath != "incr/a" {
				continue
			}
			if n := len(p.CompiledGoFiles); n != 2 || len(p.Syntax) != 2 {
				t.Errorf("%q: files %v and %d syntax trees, want a.go and the helper", tail, p.CompiledGoFiles, len(p.Syntax))
			}
			for _, name := range []string{"text", "FS"} {
				if !initialized(p.Syntax[0], name) {
					t.Errorf("%q: %s has no initializer", tail, name)
				}
			}
		}
		for _, sp := range lp.SSA.AllPackages() {
			if sp.Pkg.Path() == "incr/a" && len(sp.Func("Double").Blocks) == 0 {
				t.Errorf("%q: Double has no blocks", tail)
			}
		}
	}
}

func initialized(f *ast.File, name string) bool {
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok {
			for _, s := range gd.Specs {
				if vs, ok := s.(*ast.ValueSpec); ok && vs.Names[0].Name == name {
					return len(vs.Values) == 1
				}
			}
		}
	}
	return false
}
