package codegen

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// cShift reads "(uintptr_t)A << B" from the C runtime source: the value A<<B.
func cShift(t *testing.T, file, pattern string) int64 {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "runtime", "core", "src", file))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(pattern).FindSubmatch(src)
	if m == nil {
		t.Fatalf("%s: no match for %q: update the stack table (stacklimit.go) with the runtime", file, pattern)
	}
	a, _ := strconv.ParseInt(string(m[1]), 10, 64)
	b, _ := strconv.ParseInt(string(m[2]), 10, 64)
	return a << b
}

// TestStackLimitsFitRuntime checks the stack table against the C runtime:
// the wasm32 goroutine stack and stack check margin it assumes are the
// runtime's, and on every target the stack that frames can use holds at
// least four frame objects of the largest size.
func TestStackLimitsFitRuntime(t *testing.T) {
	stack := cShift(t, "sched.c", `#if RT_ARCH_WASM32[\s\S]*?static uintptr_t g_stacksize = \(uintptr_t\)(\d+) << (\d+);`)
	margin := cShift(t, "arch_wasm32.c", `#define RT_WASM_STACK_MARGIN \(\(uintptr_t\)(\d+) << (\d+)\)`)
	if stack != wasmGoroutineStack || margin != wasmStackMargin {
		t.Errorf("runtime wasm32 goroutine stack %d, margin %d; the table assumes %d and %d", stack, margin, wasmGoroutineStack, wasmStackMargin)
	}
	native := cShift(t, "sched.c", `#else\s+static uintptr_t g_stacksize = \(uintptr_t\)(\d+) << (\d+);`)
	if l := stackLimitsFor("amd64"); native < l.goroutineUsable {
		t.Errorf("runtime native goroutine stack %d, the table assumes %d", native, l.goroutineUsable)
	}
	for _, arch := range []string{"amd64", "arm64", "wasm"} {
		l := stackLimitsFor(arch)
		if l.objMax*4 > l.goroutineUsable {
			t.Errorf("%s: a frame object of %d bytes is over a quarter of the %d bytes frames can use", arch, l.objMax, l.goroutineUsable)
		}
		p := &Program{opts: Options{GOARCH: arch}}
		if p.maxStackVar() != l.objMax {
			t.Errorf("%s: maxStackVar %d, table %d", arch, p.maxStackVar(), l.objMax)
		}
	}
	// Native output must not change with the table: 64 KiB, as before it.
	if got := stackLimitsFor("amd64").objMax; got != 64<<10 {
		t.Errorf("native frame object limit %d, want 65536", got)
	}
}
