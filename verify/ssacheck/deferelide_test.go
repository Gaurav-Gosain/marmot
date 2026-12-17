package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const deferElideSrc = `package p

var n int

func mark() { n++ }

func boom() { panic("boom") }

func deref(p *int) int { return *p }

type pair struct{ a, b any }

type num struct{ a, b int }

func safe(a, b uint, x float64, s []int, e any) (int, float64, bool, bool) {
	defer mark()
	v := new(int)
	*v = int(a >> b)
	arr := new([4]int)
	arr[2] = deref(v) + len(s) + 7/3
	return arr[2], x / 0, e == nil, num{1, 2} == num{3, 4}
}

func loadParam(p *int) int { defer mark(); return *p }

func viaCallee(p *int) int { defer mark(); return deref(p) }

func viaAlloc() int { defer mark(); return deref(new(int)) }

func appendDirect(s, t []int) []int { defer mark(); return append(s, t...) }

func div(a, b int) int { defer mark(); return a / b }

func shift(a, c int) int { defer mark(); return a << c }

func cmp(x, y pair) bool { defer mark(); return x == y }

func index(s []int, i int) int { defer mark(); return s[i] }

func iface(e interface{ M() }) { defer mark(); e.M() }

func deferClose(c chan int) { defer mark(); defer close(c) }

func closurePanics() { defer mark(); defer func() { boom() }() }

func closureDefers() { defer mark(); defer func() { defer boom() }() }

func deferringCallee() { defer boom() }

func viaDeferring() { defer mark(); deferringCallee() }

func ra(k int) int {
	if k > 0 {
		return rb(k - 1)
	}
	return 0
}

func rb(k int) int { return ra(k) }

func viaRecursion() int { defer mark(); return ra(1) }
`

func TestDeferElide(t *testing.T) {
	pkg := buildSSA(t, deferElideSrc)
	for _, c := range []struct {
		fn, why string // why: a word of the reason; "" accepts
	}{
		{"safe", ""},
		{"viaAlloc", ""},
		{"loadParam", "load"},
		{"viaCallee", "load"},
		{"appendDirect", "append"},
		{"div", "division"},
		{"shift", "shift"},
		{"cmp", "interface"},
		{"index", "slice"},
		{"iface", "interface method"},
		{"deferClose", "builtin close"},
		{"closurePanics", "boom"},
		{"closureDefers", "defers calls"},
		{"viaDeferring", "defers calls"},
		{"viaRecursion", "recursive"},
	} {
		fn := pkg.Func(c.fn)
		var ds []*ssa.Defer
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if d, ok := in.(*ssa.Defer); ok {
					ds = append(ds, d)
				}
			}
		}
		n, bad := DeferElide(fn, ds)
		if n != 1 {
			t.Fatalf("%s: %d frames checked, want 1", c.fn, n)
		}
		got := strings.Join(bad, "; ")
		switch {
		case c.why == "" && got != "":
			t.Errorf("%s: rejected: %s", c.fn, got)
		case c.why != "" && !strings.Contains(got, c.why):
			t.Errorf("%s: want a reject naming %q, got %q", c.fn, c.why, got)
		}
	}
}
