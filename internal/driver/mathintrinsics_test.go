package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// TestMathIntrinsics checks that math.Sqrt, Abs and Copysign are one
// instruction, as in gc: the dev module has no call of them, the program
// computes gc's results in dev (tier 0) and -release, and the -release
// binary has the square root instruction. Before, math.Sqrt ran Go's
// software loop, 60 to 120 times slower than gc (numgo's ufunc.Sqrt).
func TestMathIntrinsics(t *testing.T) {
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
func roots(n int) (bad int, sum float64) {
	for i := 1; i <= n; i++ {
		x := float64(i)
		if math.Sqrt(x*x) != x {
			bad++
		}
		sum += math.Sqrt(x)
	}
	return bad, sum
}

// sqrtBits prints a NaN as NaN: its bits differ between Go's software
// loop and the instructions (gc's too).
func sqrtBits(x float64) any {
	if s := math.Sqrt(x); !math.IsNaN(s) {
		return math.Float64bits(s)
	}
	return "NaN"
}

//go:noinline
func edges(xs []float64) {
	for _, x := range xs {
		fmt.Println(sqrtBits(x), math.Float64bits(math.Abs(x)), math.Float64bits(math.Copysign(1.5, x)))
	}
}

func main() {
	bad, sum := roots(100000)
	fmt.Println(bad, sum > 2.108e7 && sum < 2.109e7, math.Float64bits(math.Sqrt(2)))
	edges([]float64{0, math.Copysign(0, -1), 0.25, -4, math.Inf(1), math.Inf(-1)})
	f := math.Sqrt
	fmt.Println(f(16))
}
`
	const want = "0 true 4609047870845172685\n" +
		"0 0 4609434218613702656\n" +
		"9223372036854775808 0 13832806255468478464\n" +
		"4602678819172646912 4598175219545276416 4609434218613702656\n" +
		"NaN 4616189618054758400 13832806255468478464\n" +
		"9218868437227405312 9218868437227405312 4609434218613702656\n" +
		"NaN 9218868437227405312 13832806255468478464\n" +
		"4\n"
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/mathintr\n\ngo 1.24\n", "main.go": src} {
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
	for _, fn := range []string{"math.Sqrt", "math.sqrt", "math.Abs", "math.Copysign"} {
		if strings.Contains(string(data), "llvm.call "+mlir.Symbol(fn)+"(") {
			t.Errorf("the dev module calls %s; it should be an LLVM intrinsic", fn)
		}
	}
	for _, intr := range []string{"llvm.sqrt.f64", "llvm.fabs.f64", "llvm.copysign.f64"} {
		if !strings.Contains(string(data), intr) {
			t.Errorf("the dev module has no %s", intr)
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
		if !release {
			continue
		}
		insn := map[string]string{"amd64": "sqrtsd", "arm64": "fsqrt"}[runtime.GOARCH]
		if insn == "" {
			continue
		}
		dis, err := exec.Command(llvmTool("llvm-objdump"), "-d", "--no-show-raw-insn", exe).Output()
		if err != nil {
			t.Fatalf("llvm-objdump: %v", err)
		}
		if !strings.Contains(string(dis), insn) {
			t.Errorf("the -release binary has no %s instruction", insn)
		}
	}
}
