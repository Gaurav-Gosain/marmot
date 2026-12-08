package ssacheck

import (
	"testing"

	"golang.org/x/tools/go/ssa"
)

const escCaptureSrc = `package p

var gsink func() int
var fsink func() int

func viaLocal(f func() int) int {
	g := func() int {
		if f != nil {
			return f()
		}
		return 0
	}
	return g() + g()
}

func nested(f func() int) int {
	g := func() int {
		h := func() int { return f() }
		return h()
	}
	return g()
}

func returned(f func() int) func() int { return func() int { return f() } }

func kept(f func() int) { gsink = func() int { return f() } }

func keepsValue(f func() int) int {
	g := func() int {
		fsink = f
		return 1
	}
	return g()
}

func callViaLocal() int   { x := 1; return viaLocal(func() int { return x }) }
func callNested() int     { x := 1; return nested(func() int { return x }) }
func callReturned() int   { x := 1; return returned(func() int { return x })() }
func callKept()           { x := 1; kept(func() int { return x }) }
func callKeepsValue() int { x := 1; return keepsValue(func() int { return x }) }
`

// TestEscapeCheckerCapture checks Env.Capture (MARMOT_ESC_CAPTURE): a closure passed to a
// callee that stores it into a variable its own closures capture may stay in the caller's
// frame when those closures are only called (viaLocal, nested), and not when a capturing
// closure leaves (returned, kept) or a closure keeps the loaded value (keepsValue). Without
// the rule every such store is rejected.
func TestEscapeCheckerCapture(t *testing.T) {
	pkg := buildSSA(t, escCaptureSrc)
	for _, c := range []struct {
		fn      string
		on, off bool // rejected with and without Env.Capture
	}{
		{"callViaLocal", false, true},
		{"callNested", false, true},
		{"callReturned", true, true},
		{"callKept", true, true},
		{"callKeepsValue", true, true},
	} {
		fn := pkg.Func(c.fn)
		if fn == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			stack := map[ssa.Value]bool{}
			for _, b := range fn.Blocks {
				for _, in := range b.Instrs {
					if mc, ok := in.(*ssa.MakeClosure); ok {
						stack[mc] = true
					}
				}
			}
			if len(stack) != 1 {
				t.Fatalf("%s: %d closures, want 1", c.fn, len(stack))
			}
			_, bad := Escape(fn, stack, &Env{Summaries: true, XPkg: true, Ext: true, Capture: on})
			want := c.off
			if on {
				want = c.on
			}
			if got := len(bad) > 0; got != want {
				t.Errorf("capture=%v: %s: rejected=%v, want %v: %v", on, c.fn, got, want, bad)
			}
		}
	}
}
