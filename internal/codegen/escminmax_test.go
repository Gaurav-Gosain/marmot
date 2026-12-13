package codegen

import (
	"go/token"
	"testing"
)

const escMinMaxSrc = `package p

var gs string

func minKeep(s string)    { gs = min(s, "z") }
func maxKeep(s string)    { gs = max("a", s, "b") }
func minUse(s string) int { return len(min(s, "z")) }
`

// TestEscapeMinMax: min and max return one of their arguments, so a string
// passed to them escapes when the result does. They counted as calls that
// keep nothing: under MARMOT_STACKCONV, gs = min(string(b), "z") put the
// conversion in a frame buffer and kept a pointer into a dead frame.
func TestEscapeMinMax(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escMinMaxSrc)
	if err != nil {
		t.Fatal(err)
	}
	p := rvProgram(pkg)
	for _, c := range []struct {
		fn   string
		want bool
	}{
		{"minKeep", true}, {"maxKeep", true}, {"minUse", false},
	} {
		f := pkg.Func(c.fn)
		if f == nil {
			t.Fatalf("no function %s", c.fn)
		}
		if got := p.paramEscapes(f, 0); got != c.want {
			t.Errorf("%s's parameter escapes = %v, want %v", c.fn, got, c.want)
		}
	}
}
