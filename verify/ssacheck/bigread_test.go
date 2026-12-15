package ssacheck

import (
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const brSrc = `package p

var g, h [1024]int

type pair struct{ a, b [512]int }

var gs pair

var rows [8][256]int

func side()           { h[0]++ }
func sum(a [1024]int) int { return a[0] }

func idxOnly() int        { n := 0; for i := range g { n += i }; return n }
func valRange() int       { n := 0; for _, x := range g { n += x }; return n }
func valWrite() int       { n := 0; for i, x := range g { g[(i+1)%1024] = x; n += x }; return n }
func valOtherWrite() int  { n := 0; for i, x := range g { h[i] = x; n += x }; return n }
func valCall() int        { n := 0; for _, x := range g { n += x; side() }; return n }
func fieldRange() int     { n := 0; for _, x := range gs.a { n += x }; return n }
func fieldStore() int     { s := gs; return s.a[3] + s.b[4] }
func nested() int         { n := 0; for _, r := range rows { for _, x := range r { n += x } }; return n }
func nestedCall() int     { n := 0; for _, r := range rows { n += sum2(r) }; return n }
func sum2(r [256]int) int { return r[0] }
func passed() int         { return sum(g) }
func writeBefore() int    { g[0] = 1; n := 0; for _, x := range g { n += x }; return n }
func recv(c chan int) int { n := 0; for _, x := range g { n += x + <-c }; return n }
func builtin() int        { n := 0; for _, x := range g { n += max(x, 0) + len(h) }; return n }
`

// brBig: arrays of 64 bytes or more and the struct pair are kept in memory here.
func brBig(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Array:
		return u.Len() >= 8
	case *types.Struct:
		return true
	}
	return false
}

// The compiler's rule disabled: every big load is said to be read in place.
func TestBigRead(t *testing.T) {
	pkg := buildSSA(t, brSrc)
	for _, c := range []struct {
		fn     string
		reject bool
	}{
		{"idxOnly", false}, {"valRange", false}, {"valWrite", true}, {"valOtherWrite", true},
		{"valCall", true}, {"fieldRange", false}, {"fieldStore", true}, {"passed", true},
		{"writeBefore", false}, {"recv", true}, {"builtin", false}, {"nested", false}, {"nestedCall", true},
	} {
		fn := pkg.Func(c.fn)
		var loads []*ssa.UnOp
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.UnOp); ok && x.Op == token.MUL {
					if _, ok := x.Type().Underlying().(*types.Array); ok && brBig(x.Type()) {
						loads = append(loads, x)
					}
					if _, ok := x.Type().Underlying().(*types.Struct); ok {
						loads = append(loads, x)
					}
				}
			}
		}
		if len(loads) != 1 {
			t.Fatalf("%s: %d big loads, want 1", c.fn, len(loads))
		}
		n, bad := BigRead(fn, loads, brBig)
		if n != 1 {
			t.Errorf("%s: %d checked, want 1", c.fn, n)
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
}
