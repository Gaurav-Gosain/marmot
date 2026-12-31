package ssacheck

import (
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const loopBigSrc = `package p

type T struct{ a [40]int; s [40]int }

func mk(i int) (t T, ok bool) { return }
func one(i int) (t T) { return }
func use(t T) int
func field(a [40]int)

// once: one run, so its result may be used anywhere in the function.
func once(c bool) (n int) {
	t := one(1)
	for i := 0; i < 3; i++ {
		n += use(t)
	}
	defer use(t)
	return n
}

// inside: used in the iteration that makes it.
func inside() (n int) {
	for i := 0; i < 3; i++ {
		if t, ok := mk(i); ok {
			n += use(t)
		}
	}
	return n
}

// carried: the next iteration uses the result of this one.
func carried() (n int) {
	old := one(0)
	for i := 0; i < 3; i++ {
		t := one(i)
		n += use(old)
		old = t
	}
	return n
}

// loads: each copy is used in its iteration.
func loads(ts []T) (n int) {
	for i := range ts {
		n += use(ts[i])
	}
	return n
}

// before: the copy of one iteration is used in the next one.
func before(ts []T) (n int) {
	var old T
	for i := range ts {
		n += use(old)
		old = ts[i]
	}
	return n
}

// deferred: the call reads the result after the loop.
func deferred() {
	for i := 0; i < 3; i++ {
		t, _ := mk(i)
		defer use(t)
	}
}

// part: a big field of the result is in the slot too.
func part() {
	for i := 0; i < 3; i++ {
		go field(one(i).a)
	}
}
`

// The compiler's rule disabled: every big copy and result is in the frame. The checker
// accepts those that die in their iteration and rejects the rest.
func TestLoopBig(t *testing.T) {
	pkg := buildSSA(t, loopBigSrc)
	sizes := types.SizesFor("gc", "amd64")
	isBig := func(t types.Type) bool {
		switch t.Underlying().(type) {
		case *types.Struct, *types.Array:
			return sizes.Sizeof(t) > 256
		}
		return false
	}
	for _, c := range []struct{ fn, why string }{
		{"once", ""},
		{"inside", ""},
		{"loads", ""},
		{"carried", "phi"},
		{"before", "phi"},
		{"deferred", "defer"},
		{"part", "go field"},
	} {
		var vals []ssa.Value
		for _, b := range pkg.Func(c.fn).Blocks {
			for _, in := range b.Instrs {
				switch in := in.(type) {
				case *ssa.Call:
					if n := in.Call.Value.Name(); n == "mk" || n == "one" {
						vals = append(vals, in)
					}
				case *ssa.UnOp:
					if in.Op == token.MUL && isBig(in.Type()) {
						vals = append(vals, in)
					}
				}
			}
		}
		if len(vals) == 0 {
			t.Fatalf("%s: nothing to check", c.fn)
		}
		bad := LoopBig(vals, isBig)
		switch {
		case c.why == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.why != "" && (len(bad) == 0 || !strings.Contains(bad[0], c.why)):
			t.Errorf("%s: want a reject with %q, got %v", c.fn, c.why, bad)
		}
	}
}
