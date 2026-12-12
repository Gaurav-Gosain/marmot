package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestCPUPause checks that cpu.Pause is the spin-wait hint of gc's
// procyield in the function that calls it: PAUSE on amd64, YIELD on arm64,
// in dev (tier 0) and -release builds. A spin handoff between two
// goroutines computes what gc computes. Before, a spin loop without Go asm
// had no hint at all: numgo's pure-Go SpinPause called runtime.Gosched.
func TestCPUPause(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	insn := map[string]string{"amd64": "pause", "arm64": "yield"}[runtime.GOARCH]
	if insn == "" {
		t.Skip("no spin-wait hint on " + runtime.GOARCH)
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
	cpuSrc, err := os.ReadFile(filepath.Join(root, "cpu", "cpu.go"))
	if err != nil {
		t.Fatal(err)
	}
	const src = `package main

import (
	"fmt"
	"runtime"
	"sync/atomic"

	"github.com/Gaurav-Gosain/marmot/cpu"
)

var turn atomic.Int32

// spinWait spins until turn is want. After many rounds it yields, so the
// program ends on one processor too.
//
//go:noinline
func spinWait(want int32) {
	for n := 0; turn.Load() != want; n++ {
		cpu.Pause()
		if n&(1<<16-1) == 1<<16-1 {
			runtime.Gosched()
		}
	}
}

func main() {
	const rounds = 2000
	done := make(chan int)
	go func() {
		s := 0
		for range rounds {
			spinWait(1)
			s++
			turn.Store(0)
		}
		done <- s
	}()
	for range rounds {
		spinWait(0)
		turn.Store(1)
	}
	fmt.Println(<-done, turn.Load())
}
`
	dir := t.TempDir()
	prog, stub := filepath.Join(dir, "prog"), filepath.Join(dir, "marmot")
	for name, text := range map[string]string{
		filepath.Join(prog, "go.mod"):     "module example.com/pause\n\ngo 1.24\n\nrequire github.com/Gaurav-Gosain/marmot v0.0.0\n\nreplace github.com/Gaurav-Gosain/marmot => ../marmot\n",
		filepath.Join(prog, "main.go"):    src,
		filepath.Join(stub, "go.mod"):     "module github.com/Gaurav-Gosain/marmot\n\ngo 1.24\n",
		filepath.Join(stub, "cpu/cpu.go"): string(cpuSrc),
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_KEEP_SYMBOLS", "1")
	for _, release := range []bool{false, true} {
		exe := filepath.Join(dir, "spin")
		opt := "2"
		if release {
			opt = "3"
		}
		if _, err := Build(Config{Root: root, Dir: prog, Output: exe, OptLevel: opt, Emit: "exe", GC: "precise", Dialect: "llvm", Release: release,
			Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
			t.Fatalf("release=%v: %v", release, err)
		}
		got, err := exec.Command(exe).CombinedOutput()
		if err != nil || string(got) != "2000 0\n" {
			t.Errorf("release=%v: the program printed %q (%v), want \"2000 0\\n\"", release, got, err)
		}
		dis, err := exec.Command(llvmTool("llvm-objdump"), "-d", "--no-show-raw-insn", exe).Output()
		if err != nil {
			t.Fatalf("llvm-objdump: %v", err)
		}
		body, found := "", false
		for _, fn := range strings.Split(string(dis), "\n\n") {
			// Mach-O symbols carry a leading underscore.
			if strings.Contains(fn, "<main.spinWait>:") || strings.Contains(fn, "<_main.spinWait>:") {
				body, found = fn, true
			}
		}
		if !found {
			t.Fatalf("release=%v: no main.spinWait in the binary", release)
		}
		if !strings.Contains(body, insn) {
			t.Errorf("release=%v: main.spinWait has no %s instruction:\n%s", release, insn, body)
		}
	}
}
