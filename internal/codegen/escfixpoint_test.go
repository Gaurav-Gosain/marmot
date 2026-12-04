package codegen

import (
	"go/token"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const escFixpointSrc = `package p

// sort.Slice's shape: less goes into a recursive helper that only calls it.
func sortLike(n int, less func(i, j int) bool) { rec(less, 0, n) }

func rec(less func(i, j int) bool, lo, hi int) {
	if hi-lo < 2 {
		return
	}
	_ = less(lo, hi-1)
	rec(less, lo+1, hi)
}

var sink func(i, j int) bool

// A recursive function that stores its parameter at the bottom.
func recStore(f func(i, j int) bool, n int) {
	if n == 0 {
		sink = f
		return
	}
	recStore(f, n-1)
}

// Mutual recursion that only calls f, and one that stores it.
func ping(f func(i, j int) bool, n int) {
	if n > 0 {
		pong(f, n-1)
	}
}

func pong(f func(i, j int) bool, n int) {
	_ = f(n, n)
	ping(f, n)
}

func pingS(f func(i, j int) bool, n int) {
	if n > 0 {
		pongS(f, n-1)
	}
}

func pongS(f func(i, j int) bool, n int) {
	if n == 1 {
		sink = f
	}
	pingS(f, n)
}
`

// TestEscapeFixpoint checks the least fixed point of escape summaries
// (MARMOT_ESC_FIXPOINT): a parameter that reaches a recursive cycle and is
// only called there does not escape (sort.Slice's less: protobuf's
// FieldRanges.lazyInit allocated its receiver's closure cell on every call),
// and one that a function in the cycle stores still escapes. Without the
// switch, recursion counts as escaping, as before.
func TestEscapeFixpoint(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escFixpointSrc)
	if err != nil {
		t.Fatal(err)
	}
	save := optEscFixpoint
	defer func() { optEscFixpoint = save }()
	fn := func(name string) *ssa.Function {
		f := pkg.Func(name)
		if f == nil {
			t.Fatalf("no function %s", name)
		}
		return f
	}
	for _, c := range []struct {
		fn            string
		fixpoint, old bool // escapes with and without the switch
	}{
		{"sortLike", false, true},
		{"rec", false, true},
		{"recStore", true, true},
		{"ping", false, true},
		{"pong", false, true},
		{"pingS", true, true},
		{"pongS", true, true},
	} {
		for _, on := range []bool{true, false} {
			optEscFixpoint = on
			p := rvProgram(pkg)
			want := c.old
			if on {
				want = c.fixpoint
			}
			if got := p.paramEscapes(fn(c.fn), 0); got != want {
				t.Errorf("fixpoint=%v: %s's parameter escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}
