package ssacheck

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

func buildSSA(t *testing.T, src string) *ssa.Package {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: importer.Default()}, fset,
		types.NewPackage("p", "p"), []*ast.File{f}, ssa.SanityCheckFunctions)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

// allocsOf marks every heap Alloc and MakeClosure of fn (and of its anonymous functions) as
// a stack decision: the checker must then accept exactly the ones that do not escape.
func allocsOf(fn *ssa.Function) map[ssa.Value]bool {
	m := map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Alloc:
				if x.Heap {
					m[x] = true
				}
			case *ssa.MakeClosure:
				m[x] = true
			}
		}
	}
	return m
}

const escSrc = `package p

type F func(F)

var keep F
var g *int

func ok() int {
	x := 3
	p := &x
	*p = 4
	return x + len([]int{x})
}

func stored() { x := 1; g = &x }

func returned() *int { x := 1; return &x }

func passed() { x := 1; use(&x) }

func use(p *int) {}

func passedKept() { x := 1; keepInt(&x) }

func keepInt(p *int) { g = p }

func selfArg(k int) {
	n := k
	h := F(func(x F) { keep = x; n++ })
	h(h)
}

func called(k int) int {
	n := k
	h := func() int { return n }
	return h()
}

func loopPhi(m int) int {
	var last *int
	s := 0
	for i := 0; i < m; i++ {
		v := i
		p := &v
		if i > 0 {
			s += *last
		}
		last = p
	}
	return s
}
`

func TestEscapeChecker(t *testing.T) {
	pkg := buildSSA(t, escSrc)
	for _, c := range []struct {
		fn     string
		reject bool
	}{
		{"ok", false},
		{"stored", true},
		{"returned", true},
		{"passed", true},
		// The closure is called with itself as the argument and the callee keeps it.
		{"selfArg", true},
		// Calling a closure does not leak it; but n is captured, which escapes by default.
		{"called", true},
		{"loopPhi", true},
	} {
		fn := pkg.Func(c.fn)
		if fn == nil {
			t.Fatalf("no function %s", c.fn)
		}
		stack := allocsOf(fn)
		if len(stack) == 0 {
			t.Fatalf("%s: no allocation to decide", c.fn)
		}
		n, bad := Escape(fn, stack, &Env{})
		if n != len(stack) {
			t.Errorf("%s: checked %d of %d decisions", c.fn, n, len(stack))
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
}

// Under the extended rules (callee summaries, main's defaults) a callee that does not keep
// its argument lets the argument stay; one that keeps it does not. The self-argument case is
// rejected under both.
func TestEscapeCheckerExtended(t *testing.T) {
	pkg := buildSSA(t, escSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn     string
		reject bool
	}{
		{"ok", false},
		{"stored", true},
		{"returned", true},
		{"passed", false}, // use does not keep p
		{"passedKept", true},
		{"selfArg", true},
		{"called", false}, // the closure only reads n
		{"loopPhi", true},
	} {
		fn := pkg.Func(c.fn)
		if fn == nil {
			t.Fatalf("no function %s", c.fn)
		}
		stack := allocsOf(fn)
		n, bad := Escape(fn, stack, env)
		if n != len(stack) {
			t.Errorf("%s: checked %d of %d decisions", c.fn, n, len(stack))
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
}

const boxSrc = `package p

var sink any

type S struct{ a, b int }

func (s S) Sum() int { return s.a + s.b }

type Summer interface{ Sum() int }

func boxKept(s S) { sink = s }

func boxCalled(s S) int { var x Summer = s; return x.Sum() }

func boxCompared(s S, y any) bool { return any(s) == y }

func boxAsserted(s S) int { var x any = s; return x.(S).a }
`

// MARMOT_STACKBOX: with the compiler's rule disabled every box is a stack decision; the
// checker accepts the boxes that do not escape and rejects the kept one.
func TestEscapeStackBox(t *testing.T) {
	pkg := buildSSA(t, boxSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true, StackBox: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn     string
		reject bool
	}{{"boxKept", true}, {"boxCalled", false}, {"boxCompared", false}, {"boxAsserted", false}} {
		fn := pkg.Func(c.fn)
		stack := map[ssa.Value]bool{}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.MakeInterface); ok {
					stack[x] = true
				}
			}
		}
		if len(stack) == 0 {
			t.Fatalf("%s: no box", c.fn)
		}
		n, bad := Escape(fn, stack, env)
		if n != len(stack) {
			t.Errorf("%s: checked %d of %d", c.fn, n, len(stack))
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
	// With the switch off, a box on the stack is a decision no rule allows.
	fn := pkg.Func("boxCalled")
	stack := map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if x, ok := in.(*ssa.MakeInterface); ok {
				stack[x] = true
			}
		}
	}
	if _, bad := Escape(fn, stack, &Env{}); len(bad) == 0 {
		t.Error("a box on the stack without MARMOT_STACKBOX was accepted")
	}
}

const ctorSrc = `package p

type T interface{ Do() }

type ft struct{ f func() }

func (x *ft) Do() { x.f() }

type base struct{}

func (base) Do() {}

// Extract's variables go into a heap object when its closure runs.
func Extract(name string, dest *string) func(T) T {
	return func(tr T) T {
		return &ft{f: func() { tr.Do(); *dest = name }}
	}
}

// Read's closure only reads its variables.
func Read(name string, n *int) func() int {
	return func() int { return len(name) + *n }
}

func leak() { var s string; Extract("x", &s)(base{}).Do() }

func reads() int { n := 1; return Read("x", &n)() }
`

// A closure constructor call on the stack: the capture slots it builds in the caller's frame
// are checked through the closure body, not only the closure.
func TestEscapeCtorCaptures(t *testing.T) {
	pkg := buildSSA(t, ctorSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn     string
		reject bool
	}{{"leak", true}, {"reads", false}} {
		fn := pkg.Func(c.fn)
		stack := map[ssa.Value]bool{}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.Call); ok && x.Call.StaticCallee() != nil && closureCtor(x.Call.StaticCallee()) {
					stack[x] = true
				}
			}
		}
		if len(stack) != 1 {
			t.Fatalf("%s: %d constructor calls, want 1", c.fn, len(stack))
		}
		_, bad := Escape(fn, stack, env)
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
		if c.reject && len(bad) > 0 && !strings.Contains(bad[0], "escapes in") {
			t.Errorf("%s: want the capture named: %v", c.fn, bad)
		}
	}
}

// The closure itself (not what it captures) may stay on the stack when it is only called.
func TestEscapeClosureCalled(t *testing.T) {
	pkg := buildSSA(t, escSrc)
	fn := pkg.Func("called")
	stack := map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if mc, ok := in.(*ssa.MakeClosure); ok {
				stack[mc] = true
			}
		}
	}
	if _, bad := Escape(fn, stack, &Env{}); len(bad) != 0 {
		t.Fatalf("want the called closure accepted, got %v", bad)
	}
	fn = pkg.Func("selfArg")
	stack = map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if mc, ok := in.(*ssa.MakeClosure); ok {
				stack[mc] = true
			}
		}
	}
	if _, bad := Escape(fn, stack, &Env{}); len(bad) != 1 || !strings.Contains(bad[0], "argument") {
		t.Fatalf("want the self-argument closure rejected as an argument, got %v", bad)
	}
}

func TestNoptr(t *testing.T) {
	str := types.Typ[types.String]
	i64 := types.Typ[types.Int64]
	for _, c := range []struct {
		t    types.Type
		want bool // holds a pointer
	}{
		{i64, false},
		{types.NewArray(i64, 4), false},
		{types.NewArray(str, 0), false},
		{types.NewArray(str, 2), true},
		{types.NewStruct([]*types.Var{types.NewField(0, nil, "a", i64, false), types.NewField(0, nil, "b", types.NewSlice(i64), false)}, nil), true},
		{types.Typ[types.UnsafePointer], true},
		{types.Typ[types.Uintptr], false},
	} {
		if got := Noptr(c.t) != ""; got != c.want {
			t.Errorf("%s: holds a pointer=%v, want %v", c.t, got, c.want)
		}
	}
}

const noEscSrc = `package p

import "unsafe"

// noEscape is internal/abi.NoEscape: the uintptr round trip hides p from escape analysis.
func noEscape(p unsafe.Pointer) unsafe.Pointer {
	x := uintptr(p)
	return unsafe.Pointer(x ^ 0)
}

func hidden() int {
	x := 1
	p := (*int)(noEscape(unsafe.Pointer(&x)))
	return *p
}
`

// MARMOT_NOESCAPEFN: with the trusted fact, the argument of noEscape does not escape; without
// it, the uintptr conversion in its body makes every argument escape.
func TestEscapeNoEscapeFunc(t *testing.T) {
	pkg := buildSSA(t, noEscSrc)
	fn := pkg.Func("hidden")
	stack := allocsOf(fn)
	if len(stack) == 0 {
		t.Fatal("no heap alloc in hidden")
	}
	env := func() *Env {
		return &Env{Summaries: true, XPkg: true, Ext: true, BodyLinks: func(*ssa.Function) bool { return true }}
	}
	trusted := env()
	trusted.NoEscapeFunc = func(f *ssa.Function) bool { return f.Name() == "noEscape" }
	if _, bad := Escape(fn, stack, trusted); len(bad) > 0 {
		t.Errorf("with NoEscapeFunc: rejected: %v", bad)
	}
	if _, bad := Escape(fn, stack, env()); len(bad) == 0 {
		t.Error("without NoEscapeFunc: accepted an argument of the uintptr round trip")
	}
}

const escFixpointSrc = `package p

var sink *int

// rec only reads through p; recStore stores p at the bottom of its recursion; ping and pong
// store it across a mutual recursion.
func rec(p *int, n int) int {
	if n == 0 {
		return *p
	}
	return rec(p, n-1)
}

func recStore(p *int, n int) {
	if n == 0 {
		sink = p
		return
	}
	recStore(p, n-1)
}

func ping(p *int, n int) {
	if n > 0 {
		pong(p, n-1)
	}
}

func pong(p *int, n int) {
	if n == 3 {
		sink = p
	}
	ping(p, n)
}

func useRec() int {
	x := 1
	return rec(&x, 3)
}

func useRecStore() {
	x := 1
	recStore(&x, 3)
}

func usePing() {
	x := 1
	ping(&x, 3)
}
`

// TestEscapeCheckerFixpoint checks the checker's least fixpoint over recursion for plain
// summaries (Env.Fixpoint, MARMOT_ESC_FIXPOINT): a value passed to a recursive callee that
// only reads it may stay in the frame; one that a callee in the cycle stores may not, with a
// direct or a mutual recursion. Without the switch every recursive callee keeps its argument.
func TestEscapeCheckerFixpoint(t *testing.T) {
	pkg := buildSSA(t, escFixpointSrc)
	for _, c := range []struct {
		fn              string
		fixpoint, plain bool // rejected with and without Env.Fixpoint
	}{
		{"useRec", false, true},
		{"useRecStore", true, true},
		{"usePing", true, true},
	} {
		for _, on := range []bool{true, false} {
			fn := pkg.Func(c.fn)
			if fn == nil {
				t.Fatalf("no function %s", c.fn)
			}
			stack := allocsOf(fn)
			if len(stack) == 0 {
				t.Fatalf("%s: no allocation to decide", c.fn)
			}
			_, bad := Escape(fn, stack, &Env{Summaries: true, XPkg: true, Ext: true, Fixpoint: on})
			want := c.plain
			if on {
				want = c.fixpoint
			}
			if got := len(bad) > 0; got != want {
				t.Errorf("fixpoint=%v: %s: rejected=%v, want %v: %v", on, c.fn, got, want, bad)
			}
		}
	}
}

const escFixpointSharedSrc = `package p

var sink *int

func a(p *int) {
	b(p)
	sink = p
}

func b(p *int) { a(p) }

func useA() {
	x := 1
	a(&x)
}

func useB() {
	y := 1
	b(&y)
}
`

// TestEscapeCheckerFixpointCache decides two functions on one Env, so the second reads the
// summary cache the first filled (dx's review): while useA runs, b's summary is computed
// under the assumption that a does not escape, which a's own store refutes. A checker that
// cached b's result from that pass would accept useB; both must be rejected.
func TestEscapeCheckerFixpointCache(t *testing.T) {
	pkg := buildSSA(t, escFixpointSharedSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Fixpoint: true}
	for _, name := range []string{"useA", "useB"} {
		fn := pkg.Func(name)
		if fn == nil {
			t.Fatalf("no function %s", name)
		}
		stack := allocsOf(fn)
		if len(stack) == 0 {
			t.Fatalf("%s: no allocation to decide", name)
		}
		if _, bad := Escape(fn, stack, env); len(bad) == 0 {
			t.Errorf("%s: accepted; a's parameter is stored, so the value escapes through b too", name)
		}
	}
}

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

func viaLocal() int {
	x := 1
	return call(pair{func() int { return x }, 1})
}

func viaLocalKeep() {
	x := 1
	keep(pair{func() int { return x }, 1})
}

func addrTaken() {
	x := 1
	p := pair{func() int { return x }, 1}
	psink = &p
}

func arrayLocal() int {
	x := 1
	var a [2]func() int
	a[0] = func() int { return x }
	return a[0]()
}

func arrayKeep() {
	x := 1
	var a [2]func() int
	a[0] = func() int { return x }
	fsink = a[1]
}

func byAddr() int {
	x := 1
	p := pair{func() int { return x }, 1}
	return callPtr(&p)
}

func callPtr(p *pair) int { return p.f() }

func sliceOf() int {
	x := 1
	var a [2]func() int
	a[0] = func() int { return x }
	return callSlice(a[:])
}

func callSlice(s []func() int) int { return s[0]() }
`

// TestEscapeCheckerLocalStore checks Env.LocalStore (MARMOT_ESC_LOCALSTORE): a closure stored
// into a frame variable that is only addressed, stored into and loaded may stay in the frame
// when every load from that variable stays (viaLocal, arrayLocal), and not when a load leaves
// (viaLocalKeep; arrayKeep, which loads an element the closure was not stored into) or when
// the variable's address goes elsewhere (addrTaken, byAddr). Without the switch every store of
// the closure is rejected.
func TestEscapeCheckerLocalStore(t *testing.T) {
	pkg := buildSSA(t, escLocalStoreSrc)
	for _, c := range []struct {
		fn      string
		on, off bool // rejected with and without Env.LocalStore
	}{
		{"viaLocal", false, true},
		{"viaLocalKeep", true, true},
		{"addrTaken", true, true},
		{"arrayLocal", false, true},
		{"arrayKeep", true, true},
		{"byAddr", true, true},
		{"sliceOf", true, true},
	} {
		fn := pkg.Func(c.fn)
		if fn == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			stack := map[ssa.Value]bool{}
			for _, b := range fn.Blocks {
				for _, in := range b.Instrs {
					if mc, ok := in.(*ssa.MakeClosure); ok {
						stack[mc] = true
					}
				}
			}
			if len(stack) != 1 {
				t.Fatalf("%s: %d closures, want 1", c.fn, len(stack))
			}
			_, bad := Escape(fn, stack, &Env{Summaries: true, XPkg: true, Ext: true, LocalStore: on})
			want := c.off
			if on {
				want = c.on
			}
			if got := len(bad) > 0; got != want {
				t.Errorf("localstore=%v: %s: rejected=%v, want %v: %v", on, c.fn, got, want, bad)
			}
		}
	}
}

// TestEscapeCheckerNoescArgs checks Env.NoescArgs (MARMOT_ESC_NOESCAPEARGS) against codegen's
// rule: x may stay in caller's frame when the callee stores &x only into a frame struct whose
// address goes to a body-less //go:noescape function (the goasm adapter), and not when the
// struct's address is kept, the callee has no pragma, the pointer is loaded back and returned,
// or the struct is in a loop.
func TestEscapeCheckerNoescArgs(t *testing.T) {
	src := escNoescArgsSrc + `
func callAdapter() int     { x := 1; return adapter(&x) }
func callAdapterKeep()     { x := 1; adapterKeep(&x) }
func callPlain() int       { x := 1; return plainCall(&x) }
func callLoadBack() *int   { x := 1; return loadBack(&x) }
func callInLoop(n int) int { x := 1; return inLoop(&x, n) }
`
	pkg := buildSSA(t, src)
	tramp := pkg.Func("tramp")
	for _, c := range []struct {
		fn      string
		on, off bool // rejected with and without Env.NoescArgs
	}{
		{"callAdapter", false, true},
		{"callAdapterKeep", true, true},
		{"callPlain", true, true},
		{"callLoadBack", true, true},
		{"callInLoop", true, true},
	} {
		fn := pkg.Func(c.fn)
		if fn == nil {
			t.Fatalf("no function %s", c.fn)
		}
		for _, on := range []bool{true, false} {
			stack := allocsOf(fn)
			if len(stack) != 1 {
				t.Fatalf("%s: %d allocations, want 1", c.fn, len(stack))
			}
			env := &Env{Summaries: true, XPkg: true, Ext: true, NoescArgs: on, Sizes: types.SizesFor("gc", "amd64"),
				NoEscapePragma: func(fn *ssa.Function) bool { return fn == tramp }}
			_, bad := Escape(fn, stack, env)
			want := c.off
			if on {
				want = c.on
			}
			if got := len(bad) > 0; got != want {
				t.Errorf("noescargs=%v: %s: rejected=%v, want %v: %v", on, c.fn, got, want, bad)
			}
		}
	}
}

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

// Put the closure, its captured variable and a pointer argument in the
// yield frame. Even a callee that keeps nothing runs after that frame dies.
func TestRangeFuncDeferEscape(t *testing.T) {
	pkg := buildSSA(t, `package p
func use(*int) {}
func outer(iter func(func() bool)) {
	defer use(new(int))
	for range iter {
		var x, y int
		defer func() { x++ }()
		defer use(&y)
	}
}`)
	env := &Env{Summaries: true, BodyLinks: func(*ssa.Function) bool { return true }}
	outer := pkg.Func("outer")
	own := map[ssa.Value]bool{}
	for _, in := range outer.Blocks[0].Instrs {
		if d, ok := in.(*ssa.Defer); ok {
			own[d.Call.Args[0]] = true
		}
	}
	if n, bad := Escape(outer, own, env); n != 1 || len(bad) != 0 {
		t.Fatalf("own stack: checked %d, rejected %v", n, bad)
	}
	body := outer.AnonFuncs[0]
	n, bad := Escape(body, allocsOf(body), env)
	if n != 3 || len(bad) != 3 {
		t.Fatalf("yield frame: checked %d, want 3 rejections, got %v", n, bad)
	}
	for _, why := range bad {
		if !strings.Contains(why, "deferred to another function's stack") {
			t.Errorf("unexpected rejection: %s", why)
		}
	}
}
