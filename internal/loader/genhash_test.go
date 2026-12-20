package loader

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"
)

// genBase is a package whose API exposes generic code (Map), with what a
// generic body can read: an unexported helper, constant and struct type.
const genBase = `package g

const k = 3

type box struct{ v int }

func step(x int) int { return x + k }

func Map[T any](xs []T, f func(T) T) []T {
	b := box{v: step(0)}
	_ = b
	for i := range xs {
		xs[i] = f(xs[i])
	}
	return xs
}

func Other() int { return 1 }
`

// TestGenHashModBase: an edit of a package that exposes generic code
// changes the module key (ModBase) of a dependent exactly when the code the
// dependent compiles from the generic code can change. A non-generic body,
// a comment or lines added below the generic code do not change it. A
// generic body, a helper's signature, a constant or a struct type that a
// generic body uses does, and so does a directive on a helper
// (//go:noinline changes how a call compiles), and so does anything that
// moves the generic body's lines: instances carry them (pcln,
// runtime.Caller). TestGenericLinesRebuild checks the moved file case.
// Before GenHash, any edit of the package changed every dependent's key:
// a body edit in tuios internal/config rebuilt 81 of 580 objects.
func TestGenHashModBase(t *testing.T) {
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
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module gh\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport \"gh/g\"\n\nfunc main() { println(g.Map([]int{1}, func(x int) int { return x })[0]) }\n")
	write("g/g.go", genBase)
	cache := t.TempDir()
	modBase := func() string {
		t.Helper()
		lp, err := Load(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
			Patterns: []string{"."}, Incremental: true, CacheDir: cache,
			NeedSource: func(p *packages.Package, key string) bool { return p.Name == "main" }})
		if err != nil {
			t.Fatal(err)
		}
		return lp.Incremental["gh"].ModBase
	}
	base := modBase()
	for _, c := range []struct {
		name, old, new string
		same           bool
	}{
		{"non-generic body", "return 1", "return 2", true},
		{"comment", "func Other", "// Other is one.\nfunc Other", true},
		{"lines added below", "func Other() int { return 1 }\n", "func Other() int { return 1 }\n\n\n// end\n", true},
		{"lines added above", "const k = 3\n", "\n\n\nconst k = 3\n", false},
		{"line break in generic body", "xs[i] = f(xs[i])", "xs[i] =\n\t\t\tf(xs[i])", false},
		{"generic body", "xs[i] = f(xs[i])", "xs[i] = f(f(xs[i]))", false},
		{"helper signature", "func step(x int) int { return x + k }", "func step(x int) int64 { return int64(x + k) }", false},
		{"constant", "const k = 3", "const k = 4", false},
		{"struct type", "type box struct{ v int }", "type box struct{ v, w int }", false},
		{"helper directive", "func step(", "//go:noinline\nfunc step(", false},
	} {
		src := strings.Replace(genBase, c.old, c.new, 1)
		if src == genBase {
			t.Fatalf("%s: edit not applied", c.name)
		}
		if c.name == "helper signature" {
			src = strings.Replace(src, "box{v: step(0)}", "box{v: int(step(0))}", 1)
		}
		time.Sleep(10 * time.Millisecond)
		write("g/g.go", src)
		got := modBase()
		if (got == base) != c.same {
			t.Errorf("%s: dependent's module key same=%v, want %v", c.name, got == base, c.same)
		}
		time.Sleep(10 * time.Millisecond)
		write("g/g.go", genBase)
		base = modBase()
	}
}
