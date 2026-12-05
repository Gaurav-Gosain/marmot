package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// TestConvNilCheck checks that a slice to array pointer conversion with
// N > 0 needs no nil check where its result is used: the conversion checked
// len(s) >= N, and a slice of length 1 or more has a non-nil data pointer
// (linalg G2: two nil checks per iteration of a kernel loop). A conversion to
// a pointer to a zero-length array keeps its check: a nil slice gives nil.
func TestConvNilCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	const src = `package main

import "os"

//go:noinline
func kern(a, b []float32) float32 {
	var s float32
	for len(a) >= 6 && len(b) >= 16 {
		ap, bp := (*[6]float32)(a), (*[16]float32)(b)
		for i := range ap {
			s += ap[i] * bp[i]
		}
		a, b = a[6:], b[16:]
	}
	return s
}

//go:noinline
func zero(s []int) [0]int { return *(*[0]int)(s) }

func main() {
	x := make([]float32, len(os.Args)*32)
	println(kern(x, x))
	_ = zero(nil)
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/convnil\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	out := filepath.Join(dir, "main.mlir")
	cfg := Config{Root: root, Dir: dir, Output: out, OptLevel: "0", Emit: "mlir", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}
	if _, err := Build(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	body := func(fn string) string {
		text := string(data)
		i := strings.Index(text, mlir.Symbol(fn)+"(")
		for i >= 0 && !strings.Contains(text[max(0, strings.LastIndex(text[:i], "\n")):i], "llvm.func") {
			j := strings.Index(text[i+1:], mlir.Symbol(fn)+"(")
			if j < 0 {
				i = -1
				break
			}
			i += 1 + j
		}
		if i < 0 {
			t.Fatalf("no definition of %s in the module", fn)
		}
		end := strings.Index(text[i:], "\n  }")
		if end < 0 {
			t.Fatalf("no end of %s in the module", fn)
		}
		return text[i : i+end]
	}
	if n := strings.Count(body("main.kern"), "panicnil"); n != 0 {
		t.Errorf("main.kern has %d nil check panics; the converted pointers cannot be nil", n)
	}
	if n := strings.Count(body("main.zero"), "panicnil"); n == 0 {
		t.Error("main.zero has no nil check; (*[0]int)(s) of a nil slice is nil")
	}
}
