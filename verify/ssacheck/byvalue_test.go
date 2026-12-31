package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const byValueSrc = `package p

var sink func() int

type T struct{ p *int }

// settled: v does not change after the capture (once.Do's shape).
func settled(n int) int {
	v := n
	f := func() int { return v }
	return f()
}

// kept: the closure escapes, but it holds a copy of v, so v's variable may stay in the frame.
func kept(n int) {
	v := n
	sink = func() int { return v }
}

// keptRef: the same closure, v changed after it: v must be captured by reference.
func keptRef(n int) {
	v := n
	sink = func() int { return v }
	v++
}

// late: written after the closure is made.
func late(n int) int {
	v := n
	f := func() int { return v }
	v = 2
	return f()
}

// loop: one variable for all iterations, written after the first closure.
func loop(n int) int {
	v := 0
	s := 0
	for i := 0; i < n; i++ {
		f := func() int { return v }
		s += f()
		v = i
	}
	return s
}

// fresh: a new variable per iteration, written before its closure.
func fresh(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		v := i
		f := func() int { return v }
		s += f()
	}
	return s
}

// branches: several stores, all before the closure.
func branches(n int) int {
	var v int
	if n > 1 {
		v = n
	} else {
		v = -n
	}
	for v > 10 {
		v--
	}
	f := func() int { return v }
	return f()
}

// readers: two closures, both only read it.
func readers(n int) int {
	v := n
	v++
	f := func() int { return v }
	g := func() int { return v + 1 }
	return f() + g()
}

// writer: the closure made last writes it.
func writer(n int) int {
	v := n
	f := func() int { return v }
	g := func() { v++ }
	g()
	return f()
}

// writes: the body writes the variable.
func writes(n int) int {
	v := n
	f := func() int { v++; return v }
	return f() + v
}

// nested: the body captures it again, by reference.
func nested(n int) int {
	v := n
	f := func() int { g := func() int { return v }; return g() }
	return f()
}

func take(*int) {}

// addr: its address leaves.
func addr(n int) int {
	v := n
	f := func() int { return v }
	take(&v)
	return f()
}
`

// The compiler's rule disabled: every free variable is a capture by value. The checker
// accepts the settled ones and rejects the rest.
func TestByValueCaptures(t *testing.T) {
	pkg := buildSSA(t, byValueSrc)
	all := func(fn *ssa.Function) map[int]bool {
		m := map[int]bool{}
		for i := range fn.FreeVars {
			m[i] = true
		}
		return m
	}
	env := &Env{ByValue: all}
	for _, c := range []struct {
		fn, why string // why: "" accepts
	}{
		{"settled", ""},
		{"kept", ""},
		{"fresh", ""},
		{"branches", ""},
		{"readers", ""},
		{"writer", "another closure captures it"},
		{"keptRef", "runs after the closure is made"},
		{"late", "runs after the closure is made"},
		{"loop", "runs after the closure is made"},
		{"writes", "the body uses its address"},
		{"nested", "the body uses its address"},
		{"addr", "its address"},
	} {
		n, bad := ByValueCaptures(pkg.Func(c.fn), env)
		if n == 0 {
			t.Fatalf("%s: no capture checked", c.fn)
		}
		switch {
		case c.why == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.why != "" && (len(bad) == 0 || !strings.Contains(bad[0], c.why)):
			t.Errorf("%s: want a reject with %q, got %v", c.fn, c.why, bad)
		}
	}
	if n, _ := ByValueCaptures(pkg.Func("late"), &Env{}); n != 0 {
		t.Errorf("without MARMOT_BYVALUE: %d captures checked", n)
	}
}

// With a capture by value, the variable a closure copies may stay in the frame even when
// the closure escapes; by reference it may not.
func TestEscapeByValue(t *testing.T) {
	pkg := buildSSA(t, byValueSrc)
	fn := pkg.Func("kept")
	stack := map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if a, ok := in.(*ssa.Alloc); ok && a.Heap {
				stack[a] = true
			}
		}
	}
	if len(stack) != 1 {
		t.Fatalf("kept: %d heap variables", len(stack))
	}
	env := func(byv bool) *Env {
		e := &Env{Summaries: true, XPkg: true, Ext: true, BodyLinks: func(*ssa.Function) bool { return true }}
		if byv {
			e.ByValue = func(fn *ssa.Function) map[int]bool { return map[int]bool{0: true} }
		}
		return e
	}
	if _, bad := Escape(fn, stack, env(true)); len(bad) > 0 {
		t.Errorf("by value: rejected: %v", bad)
	}
	if _, bad := Escape(fn, stack, env(false)); len(bad) == 0 {
		t.Error("by reference: the variable of an escaping closure was accepted on the stack")
	}
}
