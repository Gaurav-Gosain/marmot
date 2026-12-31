package ssacheck

import (
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const resultsSrc = `package p

var sink []int
var psink *int

// next gives buf back as its second result only.
func next(buf []int, n int) (*int, []int, bool) {
	if n == 0 {
		return new(int), buf, true
	}
	return &n, append(buf, n), false
}

// deep: through a call of next.
func deep(buf []int, n int) (p *int, out []int) {
	p, out, _ = next(buf, n)
	return p, out
}

// round: recursion, the results change places.
func round(a, b []int, n int) ([]int, []int) {
	if n == 0 {
		return a, b
	}
	return round(b, a, n-1)
}

func otherKept() { var a [4]int; p, _, _ := next(a[:0], 1); psink = p }

func resultKept() { var a [4]int; _, s, _ := next(a[:0], 1); sink = s }

func deepOther() { var a [4]int; p, _ := deep(a[:0], 1); psink = p }

func deepKept() { var a [4]int; _, s := deep(a[:0], 1); sink = s }

func roundKept() { var a [4]int; _, s := round(a[:0], nil, 1); sink = s }

type seq func(yield func(int) bool)

func upTo(n, step int) seq {
	return func(yield func(int) bool) {
		for i := 0; i < n; i += step {
			if !yield(i) {
				return
			}
		}
	}
}

func upToOne(n int) seq { return upTo(n, 1) }

func forwarded(n int) int {
	var a [4]int
	upToOne(n)(func(i int) bool { a[i] = i; return true })
	return a[1]
}

func keeper(p *[4]int) func(yield func(int) bool) {
	return func(yield func(int) bool) { sink = p[:]; keptYield = yield }
}

var keptYield func(int) bool

func keeperOf(p *[4]int) func(yield func(int) bool) { return keeper(p) }

func forwardedKept() {
	var a [4]int
	keeperOf(nil)(func(i int) bool { a[i] = i; return true })
}

func readsArg(k int) int {
	var a [4]int
	sum := func(s []int) int { return s[0] + k }
	return sum(a[:])
}

func keepsArg(k int) {
	var a [4]int
	keep := func(s []int) { sink = s[k:] }
	keep(a[:])
}
`

// TestEscapeResults: a value that leaves a callee through one of its results
// escapes with that result only, and an argument of a closure made in the
// same function escapes as its body says.
func TestEscapeResults(t *testing.T) {
	pkg := buildSSA(t, resultsSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn string
		ok bool
	}{
		{"otherKept", true}, {"resultKept", false}, {"deepOther", true}, {"deepKept", false},
		{"roundKept", false}, {"readsArg", true}, {"keepsArg", false},
		{"forwarded", true}, {"forwardedKept", false},
	} {
		stack := map[ssa.Value]bool{}
		for _, b := range pkg.Func(c.fn).Blocks {
			for _, in := range b.Instrs {
				a, ok := in.(*ssa.Alloc)
				if !ok || !a.Heap {
					continue
				}
				if _, array := a.Type().(*types.Pointer).Elem().(*types.Array); array {
					stack[a] = true
				}
			}
		}
		if len(stack) != 1 {
			t.Fatalf("%s: %d heap arrays, want 1", c.fn, len(stack))
		}
		if _, bad := Escape(pkg.Func(c.fn), stack, env); (len(bad) == 0) != c.ok {
			t.Errorf("%s: accepted %v, want %v: %v", c.fn, len(bad) == 0, c.ok, bad)
		}
	}
}
