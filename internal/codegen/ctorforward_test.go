package codegen

import (
	"go/token"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const ctorForwardSrc = `package p

type seq func(yield func(string) bool)

func made(s, sep string, save int) seq {
	return func(yield func(string) bool) {
		for len(s) > len(sep)+save {
			if !yield(s) {
				return
			}
			s = s[1:]
		}
	}
}

func forward(s, sep string) seq { return made(s, sep, 0) }

func swapped(s, sep string) seq { return forward(sep, s) }

func other(s, sep string) seq { print(s); return made(s, sep, 0) }

func loop(s string) seq { return loop(s) }

func one(s string) (n int)   { for range forward(s, "x") { n++ }; return n }
func two(s string) (n int)   { for range swapped(s, "x") { n++ }; return n }
func three(s string) (n int) { for range other(s, "x") { n++ }; return n }
func four(s string) (n int)  { for range loop(s) { n++ }; return n }
`

// TestForwardedCtor: a caller builds the closure of an iterator in its frame
// also when it calls a function that only forwards to the one that makes the
// closure, with the arguments in the place where the maker wants them.
func TestForwardedCtor(t *testing.T) {
	pkg, err := rvBuild(token.NewFileSet(), nil, "p.go", ctorForwardSrc)
	if err != nil {
		t.Fatal(err)
	}
	p := rvProgram(pkg)
	for _, c := range []struct {
		fn   string
		args []string // empty: no constructor
	}{
		{"one", []string{"s", `"x":string`, "0:int"}},
		{"two", []string{`"x":string`, "s", "0:int"}},
		{"three", nil},
		{"four", nil},
	} {
		var call *ssa.Call
		fn := pkg.Func(c.fn)
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.Call); ok && x.Call.StaticCallee() != nil {
					call = x
				}
			}
		}
		if call == nil {
			t.Fatalf("%s: no call", c.fn)
		}
		ctor := p.ctorCall(call)
		if (ctor != nil) != (c.args != nil) {
			t.Errorf("%s: constructor %v, want %v", c.fn, ctor != nil, c.args != nil)
			continue
		}
		if ctor == nil {
			continue
		}
		if !p.stackAllocs(fn)[call] {
			t.Errorf("%s: the closure is on the heap", c.fn)
		}
		for i, a := range ctor.args {
			if a.Name() != c.args[i] {
				t.Errorf("%s: argument %d is %s, want %s", c.fn, i, a.Name(), c.args[i])
			}
		}
	}
}
