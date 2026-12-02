package ssacheck

import (
	"testing"

	"golang.org/x/tools/go/ssa"
)

const deferSrc = `package p

func work() {}

func once() { defer work() }

func loop(n int) {
	for i := 0; i < n; i++ {
		defer work()
	}
}
`

// The compiler's rule disabled: every defer is handed to the checker as a frame record.
func TestDeferRecords(t *testing.T) {
	pkg := buildSSA(t, deferSrc)
	for _, c := range []struct {
		fn     string
		reject bool
	}{{"once", false}, {"loop", true}} {
		fn := pkg.Func(c.fn)
		var ds []*ssa.Defer
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if d, ok := in.(*ssa.Defer); ok {
					ds = append(ds, d)
				}
			}
		}
		n, bad := DeferRecords(fn, ds)
		if n != 1 {
			t.Fatalf("%s: %d defers checked, want 1", c.fn, n)
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
}
