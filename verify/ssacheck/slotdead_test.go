package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const slotSrc = `package p

type It struct {
	p *int
	n int
}

func newIt(p *int) *It { return &It{p: p} }

func (it *It) next() int { it.n++; return *it.p + it.n }

func work() {}

type Sum struct{ a, b int }

func newSum() *Sum { return &Sum{} }

func straight(p *int) int {
	it := newIt(p)
	a := it.next()
	work()
	return a
}

func loop(p *int) int {
	s := 0
	for i := 0; i < 3; i++ {
		it := newIt(p)
		s += it.next()
	}
	return s
}

func carried(p *int) int {
	var prev *It
	s := 0
	for i := 0; i < 3; i++ {
		it := newIt(p)
		if prev != nil {
			s += prev.next()
		}
		prev = it
	}
	return s
}

func deferred(p *int) int {
	it := newIt(p)
	defer it.next()
	return 1
}

func recovered(p *int) (r int) {
	defer func() { recover() }()
	it := newIt(p)
	r = it.next()
	work()
	return r
}

type C interface{ val() int }
type named struct{ name string; p *int }
type pair struct{ a, b int }

func (n named) val() int { return *n.p }
func (n pair) val() int  { return n.a }

func newNamed(p *int) C { return named{"x", p} }
func newPair(a int) C   { return pair{a, 1} }

func boxed(p *int) int {
	a := newNamed(p).val()
	work()
	return a
}

func boxedPair(a int) int { return newPair(a).val() }

type Out struct {
	in *It
	n  int
}

func newOut(p *int) *Out { return &Out{in: &It{p: p}} }

func two(a, b int) int { return a + b }
func clock() int       { return 1 }

func chain(p *int) int {
	o := newOut(p)
	return two(o.in.n, clock())
}

func element(p *int) pair {
	o := newOut(p)
	return pair{o.n, clock()}
}

func elementDone(p *int) pair {
	o := newOut(p)
	r := pair{o.n, 1}
	work()
	return r
}

func sums() int {
	s := newSum()
	s.a = 1
	return s.a
}
`

// callTo returns the first call in fn whose static callee is named name.
func callTo(t *testing.T, fn *ssa.Function, name string) *ssa.Call {
	t.Helper()
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if c, ok := in.(*ssa.Call); ok && c.Call.StaticCallee() != nil && c.Call.StaticCallee().Name() == name {
				return c
			}
		}
	}
	t.Fatalf("%s: no call of %s", fn, name)
	return nil
}

// returnsOf returns the return instructions of fn outside its recovery block.
func returnsOf(fn *ssa.Function) []ssa.Instruction {
	var out []ssa.Instruction
	for _, b := range fn.Blocks {
		if b == fn.Recover {
			continue
		}
		if r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok {
			out = append(out, r)
		}
	}
	return out
}

// A slot of a type with pointers: the checker takes it only under MARMOT_CTORSLOT_PTR and
// with a zeroing plan that leaves no use after a zero point, no object at a return and no
// dead object at a call. Each wrong plan below is a bug the codegen plan could have.
func TestSlotDead(t *testing.T) {
	pkg := buildSSA(t, slotSrc)
	type plan func(fn *ssa.Function, slot *ssa.Call) []ssa.Instruction
	for _, c := range []struct {
		name, fn, ctor string
		off, noPlan    bool
		plan           plan
		want           string // "" when accepted, else a part of the reason
	}{
		{name: "straight", fn: "straight", ctor: "newIt", want: "",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return append([]ssa.Instruction{callTo(t, fn, "work")}, returnsOf(fn)...)
			}},
		{name: "zero before work only", fn: "straight", ctor: "newIt", want: "",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return []ssa.Instruction{callTo(t, fn, "work")}
			}},
		{name: "use after zero", fn: "straight", ctor: "newIt", want: "still used",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return append([]ssa.Instruction{callTo(t, fn, "next")}, returnsOf(fn)...)
			}},
		{name: "dead object at a call", fn: "straight", ctor: "newIt", want: "dead object",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction { return returnsOf(fn) }},
		{name: "switch off", fn: "straight", ctor: "newIt", off: true, want: "MARMOT_CTORSLOT_PTR is off"},
		{name: "no plan", fn: "straight", ctor: "newIt", noPlan: true, want: "without a zeroing plan"},
		{name: "loop", fn: "loop", ctor: "newIt", want: "",
			plan: func(_ *ssa.Function, slot *ssa.Call) []ssa.Instruction {
				b := slot.Block()
				return []ssa.Instruction{b.Instrs[len(b.Instrs)-1]}
			}},
		{name: "loop without zero", fn: "loop", ctor: "newIt", want: "at \"return",
			plan: func(*ssa.Function, *ssa.Call) []ssa.Instruction { return nil }},
		// The escape rules already refuse a phi of an object made in a loop; slotDead's own
		// check (live where the call runs again) stands behind them.
		{name: "carried over the back edge", fn: "carried", ctor: "newIt", want: "a phi, for an allocation in a loop",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction { return returnsOf(fn) }},
		{name: "deferred", fn: "deferred", ctor: "newIt", want: "deferred call",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction { return returnsOf(fn) }},
		{name: "recovery return not zeroed", fn: "recovered", ctor: "newIt", want: "may still hold the object",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return append([]ssa.Instruction{callTo(t, fn, "work")}, returnsOf(fn)...)
			}},
		{name: "recovery return zeroed", fn: "recovered", ctor: "newIt", want: "",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				rb := fn.Recover
				out := append([]ssa.Instruction{callTo(t, fn, "work")}, returnsOf(fn)...)
				return append(out, rb.Instrs[len(rb.Instrs)-1])
			}},
		// Evaluation order runs these loads after the call that stands behind them.
		{name: "chain of loads over a call", fn: "chain", ctor: "newOut", want: "can run after it",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return []ssa.Instruction{callTo(t, fn, "clock")}
			}},
		{name: "chain of loads, zero after the use", fn: "chain", ctor: "newOut", want: "dead object",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction { return []ssa.Instruction{callTo(t, fn, "two")} }},
		{name: "literal element over a call", fn: "element", ctor: "newOut", want: "can run after it",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return []ssa.Instruction{callTo(t, fn, "clock")}
			}},
		{name: "literal complete before the call", fn: "elementDone", ctor: "newOut", want: "",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction { return []ssa.Instruction{callTo(t, fn, "work")} }},
		{name: "box with pointers", fn: "boxed", ctor: "newNamed", want: "",
			plan: func(fn *ssa.Function, _ *ssa.Call) []ssa.Instruction {
				return []ssa.Instruction{callTo(t, fn, "work")}
			}},
		{name: "box with pointers, no plan", fn: "boxed", ctor: "newNamed", noPlan: true, want: "without a zeroing plan"},
		{name: "box without pointers", fn: "boxedPair", ctor: "newPair", noPlan: true, want: ""},
		{name: "box, switch off", fn: "boxedPair", ctor: "newPair", off: true, noPlan: true, want: "a boxed value"},
		{name: "no pointers, switch off", fn: "sums", ctor: "newSum", off: true, noPlan: true, want: ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fn := pkg.Func(c.fn)
			slot := callTo(t, fn, c.ctor)
			env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
				CtorSlotPtr: !c.off, BodyLinks: func(*ssa.Function) bool { return true }}
			env.SlotPlan = func(x *ssa.Call) ([]ssa.Instruction, bool) {
				if c.noPlan || x != slot || c.plan == nil {
					return nil, false
				}
				return c.plan(fn, slot), true
			}
			n, bad := Escape(fn, map[ssa.Value]bool{slot: true}, env)
			if n != 1 {
				t.Fatalf("checked %d decisions, want 1", n)
			}
			if c.want == "" {
				if len(bad) > 0 {
					t.Fatalf("rejected: %v", bad)
				}
				return
			}
			if len(bad) == 0 || !strings.Contains(bad[0], c.want) {
				t.Fatalf("got %v, want a rejection with %q", bad, c.want)
			}
		})
	}
}
