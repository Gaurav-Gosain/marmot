package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const ctorSlotSrc = `package p

type W interface{ Write([]byte) (int, error) }

type A struct{ n int; b [4]byte }

func (a *A) Write(b []byte) (int, error) { a.n += len(b); return len(b), nil }
func (a *A) reset()                      { a.n = 0 }

type S struct{ self *S }

type P struct{ n int; p *int }

var g *A

func newA() *A                 { return &A{} }
func newAI() W                 { return &A{} }
func newNested() W             { return newA() }
func newOrNil(c bool) *A       { if c { return nil }; return &A{} }
func newTwo(c bool) *A         { if c { return &A{n: 1} }; return &A{} }
func newReset() *A             { a := new(A); a.reset(); return a }
func panics() W                { panic("no boring crypto") }
func newBoring(c bool) W       { if c { return panics() }; return &A{} }
func newStored() *A            { a := &A{}; g = a; return a }
func newLoop(n int) *A         { var a *A; for i := 0; i < n; i++ { a = &A{n: i} }; return a }
func newRec(n int) *A          { if n == 0 { return &A{} }; return newRec(n - 1) }
func newSelf() *S              { s := &S{}; s.self = s; return s }
func newParam(a *A) *A         { return a }
func newBoth() *A              { a := &A{}; b := &A{}; if a.n == b.n { return a }; return b }
func newPtr() *P               { return &P{n: 1} }

func callerKeeps(data []byte) int { h := newAI(); h.Write(data); return 1 }
func callerLeaks() *A             { return newA() }
`

// ctorSlotOf: which functions are slot constructors, and the caller side.
func TestCtorSlot(t *testing.T) {
	saveC, saveD, saveP := optCtorSlot, optDevirt1, optCtorSlotPtr
	optCtorSlot, optDevirt1, optCtorSlotPtr = true, true, false
	defer func() { optCtorSlot, optDevirt1, optCtorSlotPtr = saveC, saveD, saveP }()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", ctorSlotSrc, 0)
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
	for name, want := range map[string]string{
		"newA": "p.A", "newAI": "p.A", "newNested": "p.A", "newOrNil": "p.A", "newTwo": "p.A",
		"newReset": "p.A", "newBoring": "p.A",
		"newStored": "", "newLoop": "", "newRec": "", "newSelf": "", "newParam": "", "newBoth": "",
		"newPtr": "", // pointers: a stale slot would keep their targets alive
	} {
		got := ""
		if cs := p.ctorSlotOf(pkg.Func(name)); cs != nil {
			got = cs.elem.String()
		}
		if got != want {
			t.Errorf("%s: slot type %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]bool{"callerKeeps": true, "callerLeaks": false} {
		fn := pkg.Func(name)
		got := false
		for v := range p.stackAllocs(fn) {
			if c, ok := v.(*ssa.Call); ok && p.ctorSlotCall(fn, c) != nil {
				got = true
			}
		}
		if got != want {
			t.Errorf("%s: slot call on the stack %v, want %v", name, got, want)
		}
	}
}
