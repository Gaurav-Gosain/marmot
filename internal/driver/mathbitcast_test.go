package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// TestMathBitCast checks that math.Float32bits, Float32frombits,
// Float64bits and Float64frombits are one bitcast at the call in a dev
// build, as in gc (a call in a loop body kept the loop scalar outside
// -release: linalg gaps G6), and that the program computes the same bits in
// dev and -release.
func TestMathBitCast(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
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

import (
	"fmt"
	"math"
)

//go:noinline
func roundtrip(xs []float32) (s uint32) {
	for i := range xs {
		b := math.Float32bits(xs[i]) ^ 0x80000000
		xs[i] = math.Float32frombits(b)
		s += b
	}
	return s
}

func main() {
	xs := []float32{1.5, -2, 0, float32(math.Inf(1))}
	fmt.Println(roundtrip(xs), xs, math.Float64bits(math.Copysign(0, -1)), math.Float64frombits(0x4009_21fb_5444_2d18))
}
`
	const want = "2134900736 [-1.5 2 -0 -Inf] 9223372036854775808 3.141592653589793\n"
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/bitcast\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	mod := filepath.Join(dir, "main.mlir")
	if _, err := Build(Config{Root: root, Dir: dir, Output: mod, OptLevel: "0", Emit: "mlir", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []string{"math.Float32bits", "math.Float32frombits", "math.Float64bits", "math.Float64frombits"} {
		if strings.Contains(string(data), "llvm.call "+mlir.Symbol(fn)+"(") {
			t.Errorf("the dev module calls %s; it should be a bitcast", fn)
		}
	}
	for _, release := range []bool{false, true} {
		exe := filepath.Join(dir, "prog")
		opt := "2"
		if release {
			opt = "3"
		}
		if _, err := Build(Config{Root: root, Dir: dir, Output: exe, OptLevel: opt, Emit: "exe", GC: "precise", Dialect: "llvm", Release: release,
			Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
			t.Fatalf("release=%v: %v", release, err)
		}
		got, err := exec.Command(exe).CombinedOutput()
		if err != nil || string(got) != want {
			t.Errorf("release=%v: the program printed %q (%v), want %q", release, got, err, want)
		}
	}
}
