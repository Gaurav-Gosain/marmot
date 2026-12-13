package codegen

import (
	"go/token"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const escByValueSrc = `package p

var gp *int

func byValue() func() int {
	x := 1
	return func() int { return x }
}

func addrStored() func() int {
	x := 1
	gp = &x
	return func() int { return x }
}
`

// TestEscapeByValue checks MARMOT_BYVALUE. In byValue the closure gets a
// copy of x: the closure escapes, but x's cell does not, so it stays in the
// frame. In addrStored x's address is stored in gp: a later write through
// gp must reach the closure, so x is captured by reference. Mutation
// testing found that neither answer had a test.
func TestEscapeByValue(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escByValueSrc)
	if err != nil {
		t.Fatal(err)
	}
	save := optByValue
	defer func() { optByValue = save }()
	optByValue = true
	fn := func(name string) *ssa.Function {
		f := pkg.Func(name)
		if f == nil || len(f.AnonFuncs) != 1 {
			t.Fatalf("no function %s with one closure", name)
		}
		return f
	}
	p := rvProgram(pkg)
	if got := p.byValueFreeVars(fn("byValue").AnonFuncs[0]); !got[0] {
		t.Errorf("byValue: x is not captured by value")
	}
	if got := p.byValueFreeVars(fn("addrStored").AnonFuncs[0]); got[0] {
		t.Errorf("addrStored: x is captured by value, but its address is stored in gp")
	}
	var cell ssa.Value
	for _, b := range fn("byValue").Blocks {
		for _, in := range b.Instrs {
			if a, ok := in.(*ssa.Alloc); ok && a.Heap {
				cell = a
			}
		}
	}
	if cell == nil {
		t.Fatal("byValue: no heap cell for x")
	}
	if !p.stackAllocs(fn("byValue"))[cell] {
		t.Errorf("byValue: x's cell is on the heap, but the closure has only a copy of x")
	}
}
