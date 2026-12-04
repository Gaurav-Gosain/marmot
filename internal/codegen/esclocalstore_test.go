package codegen

import (
	"go/token"
	"testing"
)

const escLocalStoreSrc = `package p

type pair struct {
	f func() int
	n int
}

var sink pair
var psink *pair
var fsink func() int

func call(p pair) int { return p.f() }
func keep(p pair)     { sink = p }

// sort.Slice's shape: the function value goes into a local struct that is
// passed on by value to a callee that only calls it.
func viaLocal(f func() int) int { return call(pair{f, 1}) }

// The callee keeps the struct.
func viaLocalKeep(f func() int) { keep(pair{f, 1}) }

// The local's address leaves the function.
func addrTaken(f func() int) {
	p := pair{f, 1}
	psink = &p
}

// A field is loaded back and only called.
func fieldLoad(f func() int) int {
	var p pair
	p.f = f
	g := p.f
	return g()
}

// An array element, loaded back and called; and one loaded back and kept.
func arrayLocal(f func() int) int {
	var a [2]func() int
	a[0] = f
	a[1] = f
	return a[1]() + a[0]()
}

func arrayKeep(f func() int) {
	var a [2]func() int
	a[0] = f
	fsink = a[1]
}

// The local is passed by address to a callee.
func byAddr(f func() int) int {
	p := pair{f, 1}
	return callPtr(&p)
}

func callPtr(p *pair) int { return p.f() }

// A slice of the frame array is passed to a call.
func sliceOf(f func() int) int {
	var a [2]func() int
	a[0] = f
	return callSlice(a[:])
}

func callSlice(s []func() int) int { return s[0]() }
`

// TestEscapeLocalStore checks MARMOT_ESC_LOCALSTORE: a value stored into a
// frame-local variable whose memory is only addressed, stored into and
// loaded escapes only if a loaded value does (sort.Slice's lessSwap{less,
// swap}: protobuf's FieldRanges.lazyInit allocated its receiver's closure
// cell on every call). A load of any element counts, whichever store it
// reads (arrayKeep). A variable whose address leaves the function or is
// passed to a call is not such a variable. Without the switch every store
// of the value escapes, as before.
func TestEscapeLocalStore(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escLocalStoreSrc)
	if err != nil {
		t.Fatal(err)
	}
	save := optLocalStore
	defer func() { optLocalStore = save }()
	for _, c := range []struct {
		fn      string
		on, off bool // f escapes with and without the switch
	}{
		{"viaLocal", false, true},
		{"viaLocalKeep", true, true},
		{"addrTaken", true, true},
		{"fieldLoad", false, true},
		{"arrayLocal", false, true},
		{"arrayKeep", true, true},
		{"byAddr", true, true},
		{"sliceOf", true, true},
	} {
		f := pkg.Func(c.fn)
		if f == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			optLocalStore = on
			p := rvProgram(pkg)
			want := c.off
			if on {
				want = c.on
			}
			if got := p.paramEscapes(f, 0); got != want {
				t.Errorf("localstore=%v: %s's parameter escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}
