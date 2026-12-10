package wasmcast

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/target"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const src = `package p

import (
	"sync/atomic"
	"unsafe"
)

type node struct{ next *node }

type eface struct{ typ, data unsafe.Pointer }

var slots [4]unsafe.Pointer

func storeSlot(i int, v uintptr) {
	atomic.StoreUintptr((*uintptr)(unsafe.Pointer(&slots[i])), v) // want *uintptr
}

func words(x any) uintptr {
	return (*[2]uintptr)(unsafe.Pointer(&x))[1] // want *[2]uintptr
}

func viaPhi(c bool, a, b *unsafe.Pointer) *uintptr {
	p := unsafe.Pointer(a)
	if c {
		p = unsafe.Pointer(b)
	}
	return (*uintptr)(p) // want *uintptr
}

// Agrees on both layouts.
func ok1(n *node) **node     { return (**node)(unsafe.Pointer(&n.next)) }
func ok2(x *eface) *[2]unsafe.Pointer { return (*[2]unsafe.Pointer)(unsafe.Pointer(x)) }
func ok3(x *uint64) *int64   { return (*int64)(unsafe.Pointer(x)) }
func ok4(x *[8]byte) *uint64 { return (*uint64)(unsafe.Pointer(x)) }

// A generic body is skipped; its instance is checked.
func g[T any](p *T) *uintptr { return (*uintptr)(unsafe.Pointer(p)) } // want *uintptr

func useG() *uintptr { return g[unsafe.Pointer](nil) }

// Not followed: the pointer is made from an integer.
func ok5(p uintptr) *uintptr { return (*uintptr)(unsafe.Pointer(p)) }
`

// TestCheck builds the source above for the wasm layout and compares the
// findings with its "want" comments.
func TestCheck(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	wasm := target.Sizes("wasm")
	conf := &types.Config{Importer: importer.Default(), Sizes: wasm}
	pkg, _, err := ssautil.BuildPackage(conf, fset, types.NewPackage("p", "p"), []*ast.File{f}, ssa.SanityCheckFunctions|ssa.InstantiateGenerics)
	if err != nil {
		t.Fatal(err)
	}
	gc := types.SizesFor("gc", "amd64")
	got := map[int]string{}
	for fn := range ssautil.AllFunctions(pkg.Prog) {
		if fn.Pkg != pkg && (fn.Origin() == nil || fn.Origin().Pkg != pkg) {
			continue
		}
		for _, x := range Check(fn, wasm, gc) {
			got[fset.Position(x.Pos).Line] = x.String()
		}
	}
	want := map[int]string{}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if s, ok := strings.CutPrefix(c.Text, "// want "); ok {
				want[fset.Position(c.Pos()).Line] = s
			}
		}
	}
	for line, w := range want {
		g, ok := got[line]
		if !ok {
			t.Errorf("line %d: no finding, want a conversion to %s", line, w)
		} else if !strings.Contains(g, "to "+w+":") {
			t.Errorf("line %d: %s, want a conversion to %s", line, g, w)
		}
	}
	for line, g := range got {
		if _, ok := want[line]; !ok {
			t.Errorf("line %d: unexpected finding: %s", line, g)
		}
	}
}
