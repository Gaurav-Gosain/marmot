package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const noEscapeFnSrc = `package abi

import "unsafe"

func NoEscape(p unsafe.Pointer) unsafe.Pointer {
	x := uintptr(p)
	return unsafe.Pointer(x ^ 0)
}

var hash func(unsafe.Pointer) uintptr

// sync.Map's Load: the key's address is hidden from escape analysis
// before it goes to a hash function value.
func load(key any) uintptr { return hash(NoEscape(unsafe.Pointer(&key))) }

// The same without NoEscape.
func loadPlain(key any) uintptr { return hash(unsafe.Pointer(&key)) }
`

const userNoEscapeSrc = `package user

import "unsafe"

//go:linkname NoEscape internal/abi.NoEscape
func NoEscape(p unsafe.Pointer) unsafe.Pointer
`

// TestNoEscapeFunc checks MARMOT_NOESCAPEFN: a variable whose address goes
// only through internal/abi.NoEscape stays in the frame, as for gc
// (sync.Map.Load's key cost one allocation per call: protobuf's
// extensionMap through reflect.NewAt's pointer type cache). Without
// NoEscape, or without the switch, it escapes.
func TestNoEscapeFunc(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "abi.go", noEscapeFnSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := buildPackageNoPanic(&types.Config{Importer: importer.Default(), Error: func(error) {}}, fset,
		types.NewPackage("internal/abi", "abi"), []*ast.File{f}, ssa.InstantiateGenerics|ssa.SanityCheckFunctions)
	if err != nil {
		t.Fatal(err)
	}
	if !isNoEscapeFunc(pkg.Func("NoEscape")) {
		t.Fatal("internal/abi.NoEscape is not recognized")
	}
	// A user package's pull of internal/abi.NoEscape by linkname declares a
	// function of its own package: the trust does not extend to it.
	user, err := rvBuild(fset, importer.Default(), "user.go", userNoEscapeSrc)
	if err != nil {
		t.Fatal(err)
	}
	if isNoEscapeFunc(user.Func("NoEscape")) {
		t.Error("a user package's NoEscape (a linkname pull) is trusted")
	}
	save := optNoEscapeFn
	defer func() { optNoEscapeFn = save }()
	keyAlloc := func(name string) ssa.Value {
		fn := pkg.Func(name)
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if a, ok := in.(*ssa.Alloc); ok && a.Heap {
					return a
				}
			}
		}
		t.Fatalf("%s: no heap Alloc for the key", name)
		return nil
	}
	for _, c := range []struct {
		fn      string
		on, off bool // the key escapes with and without the switch
	}{
		{"load", false, true},
		{"loadPlain", true, true},
	} {
		for _, on := range []bool{true, false} {
			optNoEscapeFn = on
			p := rvProgram(pkg)
			want := c.off
			if on {
				want = c.on
			}
			if got := p.escapes(keyAlloc(c.fn), map[ssa.Value]bool{}, false); got != want {
				t.Errorf("noescapefn=%v: %s's key escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}
