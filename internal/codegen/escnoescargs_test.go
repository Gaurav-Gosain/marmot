package codegen

import (
	"go/token"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const escNoescArgsSrc = `package p

type frame struct {
	d *int
	b []byte
	r int
}

//go:noescape
func tramp(f *frame)

func plain(f *frame)

var sink *frame

// The goasm adapter: the arguments go into a frame struct whose address
// goes only to the noescape trampoline.
func adapter(d *int) int {
	var f frame
	f.d = d
	tramp(&f)
	return f.r
}

func adapterSlice(b []byte) int {
	var f frame
	f.b = b
	tramp(&f)
	return f.r
}

// The frame's address is kept.
func adapterKeep(d *int) {
	var f frame
	f.d = d
	tramp(&f)
	sink = &f
}

// The callee has no //go:noescape.
func plainCall(d *int) int {
	var f frame
	f.d = d
	plain(&f)
	return f.r
}

// The pointer is loaded back and returned.
func loadBack(d *int) *int {
	var f frame
	f.d = d
	tramp(&f)
	return f.d
}

// A frame variable in a loop.
func inLoop(d *int, n int) int {
	s := 0
	for i := 0; i < n; i++ {
		var f frame
		f.d = d
		tramp(&f)
		s += f.r
	}
	return s
}
`

// TestEscapeNoescArgs checks MARMOT_ESC_NOESCAPEARGS: a pointer stored into a
// frame variable whose address goes only to a body-less //go:noescape
// function escapes only if a load from the variable does (gc semantics: the
// goasm adapter, xxhash's TestAllocs). The address kept (adapterKeep), a
// callee without the pragma (plainCall), a load that leaves (loadBack) and a
// variable in a loop (inLoop) keep the old answer. Without the switch every
// such store escapes, as before.
func TestEscapeNoescArgs(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escNoescArgsSrc)
	if err != nil {
		t.Fatal(err)
	}
	saveA, saveL := optEscNoescArgs, optLocalStore
	defer func() { optEscNoescArgs, optLocalStore = saveA, saveL }()
	optLocalStore = false
	for _, c := range []struct {
		fn      string
		on, off bool // the parameter escapes with and without the switch
	}{
		{"adapter", false, true},
		{"adapterSlice", false, true},
		{"adapterKeep", true, true},
		{"plainCall", true, true},
		{"loadBack", true, true},
		{"inLoop", true, true},
	} {
		f := pkg.Func(c.fn)
		if f == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			optEscNoescArgs = on
			p := rvProgram(pkg)
			p.pragmas = map[*ssa.Function]pragma{pkg.Func("tramp"): pragmaNoescape}
			want := c.off
			if on {
				want = c.on
			}
			if got := p.paramEscapes(f, 0); got != want {
				t.Errorf("noescargs=%v: %s's parameter escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}
