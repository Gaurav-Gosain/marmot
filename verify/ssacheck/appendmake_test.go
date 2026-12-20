package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const appendMakeSrc = `package p

func fused(s []int, n int) []int { return append(s, make([]int, n)...) }

func between(s []int, n int, a []int, i int) []int {
	t := make([]int, n)
	x := a[i]
	return append(s, t[:x]...)
}

func storeBetween(s []int, n int, p *int) []int {
	t := make([]int, n)
	*p = 1
	return append(s, t...)
}

func shared(s []int, n int) ([]int, []int) {
	t := make([]int, n)
	return append(s, t...), t
}

func capped(s []int, n int) []int { return append(s, make([]int, n, n+1)...) }

type nat []uint

func named(s nat, n int) nat { return append(s, make([]uint, n)...) }

func other(s []int, n int) []int {
	t := make([]int, n)
	return append(append(s, 1), t...)
}
`

// appendPair returns the first MakeSlice of fn and the first append call that takes it, or the
// last append call of fn when none takes it.
func appendPair(fn *ssa.Function) AppendMake {
	var a AppendMake
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.MakeSlice:
				if a.Make == nil {
					a.Make = x
				}
			case *ssa.Call:
				if bi, ok := x.Call.Value.(*ssa.Builtin); ok && bi.Name() == "append" {
					if a.Call == nil || a.Call.Call.Args[1] != ssa.Value(a.Make) {
						a.Call = x
					}
				}
			}
		}
	}
	return a
}

func TestAppendMakes(t *testing.T) {
	pkg := buildSSA(t, appendMakeSrc)
	for _, c := range []struct {
		fn   string
		want string // "" accepts, else a part of the reason
	}{
		{"fused", ""},
		{"named", ""},
		{"between", "not append(s, make(...)...)"},
		{"storeBetween", "runs between the make and the append"},
		{"shared", "also uses the make"},
		{"capped", "a capacity of its own"},
		{"other", "runs between the make and the append"},
	} {
		a := appendPair(pkg.Func(c.fn))
		if a.Make == nil || a.Call == nil {
			t.Fatalf("%s: no make or no append", c.fn)
		}
		if c.fn == "other" {
			// the outer append takes the make; an inner append runs in between
			for _, r := range *a.Make.Referrers() {
				if call, ok := r.(*ssa.Call); ok {
					a.Call = call
				}
			}
		}
		n, bad := AppendMakes([]AppendMake{a})
		if n != 1 {
			t.Errorf("%s: checked %d, want 1", c.fn, n)
		}
		switch {
		case c.want == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.want != "" && (len(bad) != 1 || !strings.Contains(bad[0], c.want)):
			t.Errorf("%s: got %v, want a reject with %q", c.fn, bad, c.want)
		}
	}
}
