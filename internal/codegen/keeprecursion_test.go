package codegen

import (
	"go/token"
	"testing"
)

const keepRecursionSrc = `package p

func rec(n int) int {
	if n == 0 {
		return 0
	}
	return rec(n - 1)
}

func ping(n int) int {
	if n == 0 {
		return 0
	}
	return pong(n - 1)
}

func pong(n int) int { return ping(n) }

func plain(n int) int { return n + 1 }
`

// TestKeepRecursion checks which functions MARMOT_KEEP_RECURSION gives
// disable-tail-calls before the optimizer: those that call themselves (the
// only recursion LLVM's TailCallElim turns into a loop), outside the
// runtime and internal packages. The behavior is checked by
// tests/run/frames (frames_calls's recursion) in -release with the switch.
func TestKeepRecursion(t *testing.T) {
	pkg, err := rvBuild(token.NewFileSet(), nil, "p.go", keepRecursionSrc)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"rec": true, "ping": false, "pong": false, "plain": false} {
		if got := selfRecursive(pkg.Func(name)); got != want {
			t.Errorf("selfRecursive(%s) = %v, want %v", name, got, want)
		}
	}
	if runtimeFrames(pkg.Func("rec")) {
		t.Error("a user package's function counts as runtime code")
	}
}
