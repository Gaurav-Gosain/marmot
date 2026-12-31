package ssacheck

import (
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const resultSlotSrc = `package p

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

// The compiler's rule disabled: every call has its big results in the frame. The checker
// accepts those that die in their iteration and rejects the rest.
func TestResultSlots(t *testing.T) {
	pkg := buildSSA(t, resultSlotSrc)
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
		{"carried", "phi"},
		{"deferred", "defer"},
		{"part", "go field"},
	} {
		var calls []*ssa.Call
		for _, b := range pkg.Func(c.fn).Blocks {
			for _, in := range b.Instrs {
				if call, ok := in.(*ssa.Call); ok && (call.Call.Value.Name() == "mk" || call.Call.Value.Name() == "one") {
					calls = append(calls, call)
				}
			}
		}
		if len(calls) == 0 {
			t.Fatalf("%s: no call", c.fn)
		}
		bad := ResultSlots(calls, isBig)
		switch {
		case c.why == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.why != "" && (len(bad) == 0 || !strings.Contains(bad[0], c.why)):
			t.Errorf("%s: want a reject with %q, got %v", c.fn, c.why, bad)
		}
	}
}
