package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const slotPtrSrc = `package p

type It struct { p *int; n int; big [64]int }

func newIt(p *int) *It         { return &It{p: p} }
func newOrNil(p *int) *It      { if p == nil { return nil }; return &It{p: p} }
func newSelf() *It             { it := &It{}; sink = it; return it }
func (it *It) next() int       { it.n++; return *it.p + it.n }
func (it *It) more() bool      { it.n++; return it.n < 4 }
func work()                    {}
func two(int, int) int         { return 0 }
func clock() int               { return 1 }

type Out struct { in *It; n int }
type pair struct{ a, b int }

func newOut(p *int) *Out       { return &Out{in: &It{p: p}} }

type Color interface{ RGBA() (int, int) }
type rgb struct{ r, g int }
type named struct { name string; c *int }

func (c rgb) RGBA() (int, int)   { return c.r, c.g }
func (c named) RGBA() (int, int) { return len(c.name), *c.c }

var table [16]rgb

func lookup(i int) Color         { return table[i] }
func lookup2(i int) Color        { if i > 15 { return nil }; return lookup(i) }
func makeNamed(p *int) Color     { return named{"x", p} }
func either(i int, p *int) Color { if i > 0 { return table[i] }; return named{"x", p} }
func zeroColor() Color           { return rgb{} }

var sink *It

func straight(p *int) int      { it := newIt(p); a := it.next(); work(); return a }
func orNil(p *int) int         { it := newOrNil(p); if it == nil { return 0 }; return it.next() }
func loop(p *int) (s int)      { for i := 0; i < 3; i++ { it := newIt(p); s += it.next(); work() }; return s }
func iterate(p *int) (s int)   { for it := newIt(p); it.more(); { s += it.next() }; work(); return s }
func branch(p *int, c bool) int { it := newIt(p); if c { work(); return 1 }; return it.next() }
func carried(p *int) (s int)   { var prev *It; for i := 0; i < 3; i++ { it := newIt(p); if prev != nil { s += prev.next() }; prev = it }; return s }
func deferred(p *int) int      { it := newIt(p); defer it.next(); return 1 }
func recovered(p *int) (r int) { defer func() { recover() }(); it := newIt(p); r = it.next(); work(); return r }
func captured(p *int) int      { it := newIt(p); f := func() int { return it.next() }; return f() }
func leaked(p *int) *It        { return newIt(p) }
func readOver(p *int) int      { it := newIt(p); a := it.n; work(); return a }
func bigOver(p *int) int       { it := newIt(p); a := it.big; work(); return a[*p] }
func chain(p *int) int         { o := newOut(p); return two(o.in.n, clock()) }
func chainOwn(p *int) int      { o := newOut(p); return o.in.next() }
func element(p *int) pair      { o := newOut(p); return pair{o.n, clock()} }
func elementDone(p *int) pair  { o := newOut(p); r := pair{o.n, 1}; work(); return r }
func color(i int) int          { a, b := lookup(i).RGBA(); return a + b }
func color2(i int) int         { a, _ := lookup2(i).RGBA(); return a }
func colorNamed(p *int) int    { a, _ := makeNamed(p).RGBA(); work(); return a }
func colorAssert(i int) int    { c := lookup(i); if v, ok := c.(rgb); ok { return v.r }; return 0 }
func colorAssertOver(p *int) int { v := makeNamed(p).(named); work(); return len(v.name) }
func colorEither(i int, p *int) int { a, _ := either(i, p).RGBA(); return a }
func colorKept(i int) Color    { return lookup(i) }
func self() int                { return newSelf().n }
`

// The zeroing plans of slots with pointers: which calls get a slot, and that
// the checker of verify/ssacheck accepts each plan.
func TestCtorSlotPtr(t *testing.T) {
	saveC, saveD, saveP := optCtorSlot, optDevirt1, optCtorSlotPtr
	optCtorSlot, optDevirt1, optCtorSlotPtr = true, true, true
	defer func() { optCtorSlot, optDevirt1, optCtorSlotPtr = saveC, saveD, saveP }()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", slotPtrSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: importer.Default()}, fset,
		types.NewPackage("p", ""), []*ast.File{f}, loaderMode)
	if err != nil {
		t.Fatal(err)
	}
	p := &Program{prog: pkg.Prog}
	p.opts.Sizes = types.SizesFor("gc", "amd64")
	want := map[string]bool{
		"straight": true, "orNil": true, "loop": true, "iterate": true, "branch": true, "recovered": true,
		"bigOver": true, // copied into the variable before the slot is zeroed
		"carried": false, "deferred": false, "captured": false, "leaked": false, "self": false,
		"readOver": false,
		"chain":    false, "chainOwn": false, "element": false, "elementDone": true,
		"color": true, "color2": true, "colorNamed": true, "colorAssert": true,
		"colorAssertOver": true, "colorEither": false, "colorKept": false,
	}
	for name, slot := range want {
		fn := pkg.Func(name)
		got := p.stackAllocs(fn)
		found := false
		for v := range got {
			c, ok := v.(*ssa.Call)
			if !ok || p.ctorSlotCall(fn, c) == nil {
				continue
			}
			found = true
			plan, ok := p.slotPlanOf(c)
			if hasPtr := len(ptrWords(p.ctorSlotCall(fn, c).elem, p.opts.Sizes)) > 0; hasPtr && (!ok || len(plan) == 0) {
				t.Errorf("%s: a slot without a zero point", name)
			}
			for _, z := range plan {
				if z == ssa.Instruction(c) {
					t.Errorf("%s: the plan names the slot call itself", name)
				}
			}
			if len(plan) != len(slices.Compact(slices.Clone(plan))) {
				t.Errorf("%s: a zero point twice: %v", name, plan)
			}
		}
		if found != slot {
			t.Errorf("%s: slot on the stack %v, want %v", name, found, slot)
		}
		if _, bad := ssacheck.Escape(fn, got, p.verifyEnv()); len(bad) > 0 {
			t.Errorf("%s: the checker rejects: %v", name, bad)
		}
	}
}
