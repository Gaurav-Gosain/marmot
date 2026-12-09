package codegen

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const goForSupportSrc = `package mgo

type Integer interface{ ~int | ~int32 }

func ParallelFor(n int, body func(lo, hi int)) {}

func Bounds[T Integer](n T, lo, hi int) (T, T) { return T(lo), T(hi) }
`

// The bodies are what internal/mgo writes for go for statements, and
// forms the recognizer must leave to the goroutines of ParallelFor.
const goForSrc = `package p

import _mgoP "github.com/Gaurav-Gosain/marmot/mgo"

func intForm(a float32, x, y []float32) {
	{ _mgoN1 := len(y); _mgoP.ParallelFor(int(_mgoN1), func(_mgoLo, _mgoHi int) { _mgoA1, _mgoB1 := _mgoP.Bounds(_mgoN1, _mgoLo, _mgoHi); for i := _mgoA1; i < _mgoB1; i++ {
		y[i] = a*x[i] + y[i]
	} }) }
}

func int32Form(n int32, out []int32) {
	{ _mgoN1 := n; _mgoP.ParallelFor(int(_mgoN1), func(_mgoLo, _mgoHi int) { _mgoA1, _mgoB1 := _mgoP.Bounds(_mgoN1, _mgoLo, _mgoHi); for i := _mgoA1; i < _mgoB1; i++ {
		out[i] = i * i
	} }) }
}

func sliceForm(xs []int, out []int) {
	{ _mgoS1 := xs; _mgoP.ParallelFor(len(_mgoS1), func(_mgoLo, _mgoHi int) { for i := _mgoLo; i < _mgoHi; i++ { v := _mgoS1[i];
		out[i] = v * 2
	} }) }
}

func helper(v int) int { return v + 1 }

func calls(xs []int) {
	{ _mgoS1 := xs; _mgoP.ParallelFor(len(_mgoS1), func(_mgoLo, _mgoHi int) { for i := _mgoLo; i < _mgoHi; i++ {
		xs[i] = helper(xs[i])
	} }) }
}

func pointers(ps []*int, p *int) {
	{ _mgoS1 := ps; _mgoP.ParallelFor(len(_mgoS1), func(_mgoLo, _mgoHi int) { for i := _mgoLo; i < _mgoHi; i++ {
		ps[i] = p
	} }) }
}

func allocates(xs [][]int) {
	{ _mgoS1 := xs; _mgoP.ParallelFor(len(_mgoS1), func(_mgoLo, _mgoHi int) { for i := _mgoLo; i < _mgoHi; i++ {
		xs[i] = make([]int, 4)
	} }) }
}

func twice(xs []int) {
	f := func(lo, hi int) {
		for i := lo; i < hi; i++ {
			xs[i]++
		}
	}
	_mgoP.ParallelFor(len(xs), f)
	_mgoP.ParallelFor(len(xs), f)
}

func notLoop(xs []int) {
	_mgoP.ParallelFor(len(xs), func(lo, hi int) {
		xs[lo] = hi
	})
}

func nested(m [][4]int32, rows int) {
	{ _mgoN1 := rows; _mgoP.ParallelFor(int(_mgoN1), func(_mgoLo, _mgoHi int) { _mgoA1, _mgoB1 := _mgoP.Bounds(_mgoN1, _mgoLo, _mgoHi); for i := _mgoA1; i < _mgoB1; i++ {
		for j := 0; j < 4; j++ {
			if j == 2 {
				continue
			}
			m[i][j] = int32(i + j)
		}
	} }) }
}

func direct(xs []int) {
	_mgoP.ParallelFor(len(xs), func(lo, hi int) {
		for i := lo; i < hi; i++ {
			xs[i] = i
		}
	})
}
`

// checkGoForLatch checks that the go for annotation goes on the back edge
// of the body's outermost loop: the header it jumps to dominates every
// other loop header of the body, and no other back edge gets it.
func checkGoForLatch(t *testing.T, name string, body *ssa.Function) {
	t.Helper()
	latch := goForLatch(body)
	if latch == nil {
		t.Errorf("%s: no go for latch", name)
		return
	}
	var h *ssa.BasicBlock
	for _, s := range latch.Succs {
		if s.Comment == "for.loop" && s.Dominates(latch) {
			h = s
		}
	}
	if h == nil {
		t.Errorf("%s: the latch %s does not close a loop", name, latch)
		return
	}
	for _, b := range body.Blocks {
		if b.Comment == "for.loop" && !h.Dominates(b) {
			t.Errorf("%s: the annotated loop %s is not the outermost: %s is outside it", name, h, b)
		}
		for _, s := range b.Succs {
			if b != latch && s.Dominates(b) && s == h {
				t.Errorf("%s: a second back edge %s -> %s", name, b, s)
			}
		}
	}
}

// TestGoForBody checks which ParallelFor calls marmot runs as one loop for
// the backend's parallelizer: plain loop code only, and a literal used by
// that call alone.
func TestGoForBody(t *testing.T) {
	fset := token.NewFileSet()
	parse := func(name, src string) *ast.File {
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	sf, pf := parse("mgo.go", goForSupportSrc), parse("p.go", goForSrc)
	support, err := (&types.Config{Importer: importer.Default()}).Check(goForSupport, fset, []*ast.File{sf}, nil)
	if err != nil {
		t.Fatal(err)
	}
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == goForSupport {
			return support, nil
		}
		return importer.Default().Import(path)
	})
	// The loader builds with InstantiateGenerics, so that Bounds is called
	// as its instance Bounds[int], and in debug mode, which adds DebugRefs
	// of the literal: neither may hide a go for.
	for _, mode := range []ssa.BuilderMode{ssa.SanityCheckFunctions, ssa.SanityCheckFunctions | ssa.InstantiateGenerics,
		ssa.SanityCheckFunctions | ssa.InstantiateGenerics | ssa.GlobalDebug} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) { goForBodies(t, fset, imp, pf, mode) })
	}
}

func goForBodies(t *testing.T, fset *token.FileSet, imp types.Importer, pf *ast.File, mode ssa.BuilderMode) {
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: imp}, fset,
		types.NewPackage("p", ""), []*ast.File{pf}, mode)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"intForm": true, "int32Form": true, "sliceForm": true, "direct": true, "nested": true,
		"calls": false, "pointers": false, "allocates": false, "twice": false, "notLoop": false,
	}
	groups := map[string]string{} // go for access group, body
	// race: the race detector, or a tier0 build (GoForGoroutines); both
	// keep ParallelFor's goroutines.
	for _, race := range []bool{false, true} {
		p := &Program{opts: Options{Race: race}}
		if race && mode&ssa.GlobalDebug != 0 {
			p.opts = Options{GoForGoroutines: true}
		}
		for name, ok := range want {
			fn, _ := pkg.Members[name].(*ssa.Function)
			if fn == nil {
				t.Fatalf("%s: no function", name)
			}
			var got []*ssa.Function
			for _, b := range fn.Blocks {
				for _, in := range b.Instrs {
					if c, isCall := in.(*ssa.Call); isCall {
						if body := p.goForBody(c); body != nil {
							got = append(got, body)
						}
					}
				}
			}
			if ok && !race {
				if len(got) != 1 || !p.isGoForBody(got[0]) {
					t.Errorf("%s: go for bodies %v, want the literal", name, got)
					continue
				}
				checkGoForLatch(t, name, got[0])
				// Captured slices are read only in these bodies: loaded once.
				for _, fv := range got[0].FreeVars {
					if _, isSlice := fv.Type().(*types.Pointer).Elem().Underlying().(*types.Slice); isSlice && !goForInvariant(fv) {
						t.Errorf("%s: the captured slice %s is loaded in every iteration", name, fv.Name())
					}
				}
				a := goForAccesses(got[0])
				if prev, dup := groups[a]; dup {
					t.Errorf("%s and %s share the access group %s", prev, name, a)
				}
				groups[a] = name
				continue
			}
			if len(got) != 0 {
				t.Errorf("%s (race %v): go for bodies %v, want none", name, race, got)
			}
			for _, a := range fn.AnonFuncs {
				if p.isGoForBody(a) {
					t.Errorf("%s (race %v): %s gets the go for attribute", name, race, a)
				}
			}
		}
	}
}
