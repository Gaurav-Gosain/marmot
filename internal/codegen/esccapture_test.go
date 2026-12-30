package codegen

import (
	"go/token"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
)

const escCaptureSrc = `package p

var fsink func() int
var gsink func() int
var psink *func() int

// encoding/json's shape: the callee captures f in a local closure that it
// only calls.
func viaLocal(f func() int) int {
	g := func() int {
		if f != nil {
			return f()
		}
		return 0
	}
	return g() + g()
}

// A closure in a closure reads f.
func nested(f func() int) int {
	g := func() int {
		h := func() int { return f() }
		return h()
	}
	return g()
}

// The closure is deferred: it runs while the frame is live.
func deferred(f func() int) (n int) {
	defer func() { n += f() }()
	return 1
}

// The closure stores into the variable: that is not a leak of f.
func rewrites(f func() int) int {
	g := func() int {
		r := f()
		f = nil
		return r
	}
	return g()
}

// The closure is returned.
func returned(f func() int) func() int {
	return func() int { return f() }
}

// The closure is kept.
func kept(f func() int) {
	gsink = func() int { return f() }
}

// The closure runs on another goroutine.
func goes(f func() int) {
	go func() { f() }()
}

// The closure keeps the value it loads.
func keepsValue(f func() int) int {
	g := func() int {
		fsink = f
		return 1
	}
	return g()
}

// The closure keeps the variable's address.
func keepsAddr(f func() int) int {
	g := func() int {
		psink = &f
		return 1
	}
	return g()
}

// The function itself keeps a value loaded from the variable.
func keepsLocal(f func() int) int {
	g := func() int { return f() }
	n := g()
	fsink = f
	return n
}

func callViaLocal() int   { x := 1; return viaLocal(func() int { return x }) }
func callNested() int     { x := 1; return nested(func() int { return x }) }
func callDeferred() int   { x := 1; return deferred(func() int { return x }) }
func callRewrites() int   { x := 1; return rewrites(func() int { return x }) }
func callReturned() int   { x := 1; return returned(func() int { return x })() }
func callKept()           { x := 1; kept(func() int { return x }) }
func callGoes()           { x := 1; goes(func() int { return x }) }
func callKeepsValue() int { x := 1; return keepsValue(func() int { return x }) }
func callKeepsAddr() int  { x := 1; return keepsAddr(func() int { return x }) }
func callKeepsLocal() int { x := 1; return keepsLocal(func() int { return x }) }
`

// escCaptureCases: each callee of escCaptureSrc, and whether its parameter
// escapes with MARMOT_ESC_CAPTURE. Without the switch every one escapes.
var escCaptureCases = []struct {
	fn string
	on bool
}{
	{"viaLocal", false},
	{"nested", false},
	{"deferred", false},
	{"rewrites", false},
	{"returned", true},
	{"kept", true},
	{"goes", true},
	{"keepsValue", true},
	{"keepsAddr", true},
	{"keepsLocal", true},
}

// TestEscapeCapture checks MARMOT_ESC_CAPTURE: a value stored into a variable
// that closures capture escapes only if a load of the variable, a load
// through a capturing free variable, or a capturing closure escapes. A
// closure that is only called, deferred, or nested in another such closure
// keeps the parameter in the frame (encoding/json's
// marshalEmbeddedFallbackAll allocated its caller's closure and seenIdxs on
// every struct). A returned, kept or go closure, a kept value or address,
// and a kept load in the function itself still escape.
func TestEscapeCapture(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escCaptureSrc)
	if err != nil {
		t.Fatal(err)
	}
	save := optEscCapture
	defer func() { optEscCapture = save }()
	for _, c := range escCaptureCases {
		f := pkg.Func(c.fn)
		if f == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			optEscCapture = on
			p := rvProgram(pkg)
			want := true
			if on {
				want = c.on
			}
			if got := p.paramEscapes(f, 0); got != want {
				t.Errorf("capture=%v: %s's parameter escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}

// TestEscapeCaptureChecked checks that the escape checker has a root for
// every MARMOT_ESC_CAPTURE decision. With the switch, the caller's closure
// stays in the frame exactly when the callee's parameter does not escape,
// and the checker with Env.Capture accepts every decision. The mutant (the
// compiler rule on, the checker rule off) must be rejected on each closure
// the rule moved to the frame.
func TestEscapeCaptureChecked(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, nil, "p.go", escCaptureSrc)
	if err != nil {
		t.Fatal(err)
	}
	save := optEscCapture
	defer func() { optEscCapture = save }()
	optEscCapture = true
	p := rvProgram(pkg)
	for _, c := range escCaptureCases {
		caller := pkg.Func("call" + strings.ToUpper(c.fn[:1]) + c.fn[1:])
		if caller == nil {
			t.Fatalf("no caller of %s", c.fn)
		}
		var mc *ssa.MakeClosure
		for _, b := range caller.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.MakeClosure); ok {
					mc = x
				}
			}
		}
		if mc == nil {
			t.Fatalf("%s: no closure", caller)
		}
		stack := p.stackAllocs(caller)
		if stack[mc] == c.on {
			t.Errorf("%s: closure on the stack = %v, want %v", caller, stack[mc], !c.on)
		}
		for _, rule := range []bool{true, false} {
			env := &ssacheck.Env{Summaries: optEscSummary, XPkg: optXPkgEscape, Ext: optEscapeExt, Capture: rule, ByValue: p.byValueFreeVars, Sizes: p.opts.Sizes}
			_, bad := ssacheck.Escape(caller, stack, env)
			wantBad := !rule && !c.on
			if got := len(bad) > 0; got != wantBad {
				t.Errorf("%s: checker with Capture=%v rejects = %v, want %v: %v", caller, rule, got, wantBad, bad)
			}
		}
	}
}
