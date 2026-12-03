package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// TestWasmFieldKinds checks the //go:wasmimport and //go:wasmexport type
// table against gc's own test of it (test/wasmexport2.go in the Go tree,
// Go 1.24): each function is accepted or rejected as gc does, parameters
// and results apart.
func TestWasmFieldKinds(t *testing.T) {
	const src = `package p

import (
	"structs"
	"unsafe"
)

type MyInt32 int32
type S struct{ x, y int32 }
type H struct {
	_    structs.HostLayout
	x, y int32
}
type A = structs.HostLayout
type AH struct {
	_    A
	x, y int32
}
type P struct {
	_ structs.HostLayout
	p *int32
}

func good1(int32, uint32, int64, uint64, float32, float64, unsafe.Pointer) {}
func good2(MyInt32)                                                          {}
func good3() int32                                                           { return 0 }
func good4() unsafe.Pointer                                                  { return nil }
func good5(string, uintptr) bool                                             { return false }
func good6(*int32, *uint8, *bool)                                            {}
func good7(*H, *AH)                                                          {}
func good8(*struct{})                                                        {}
func good9(*[4]int32, *[2]H)                                                 {}
func bad1(any)                                                               {}
func bad2(func())                                                            {}
func bad3(uint8)                                                             {}
func bad4(int)                                                               {}
func bad5(S)                                                                 {}
func bad6(H)                                                                 {}
func bad7([4]int32)                                                          {}
func bad8(*S)                                                                {}
func bad9() *S                                                               { return nil }
func bad10() string                                                          { return "" }
func bad11(*P)                                                               {}
func bad12(*int)                                                             {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		sig := pkg.Scope().Lookup(fd.Name.Name).Type().(*types.Signature)
		ok = true
		for v := range sig.Params().Variables() {
			if wasmFieldKind(v.Type(), true) == "" {
				ok = false
			}
		}
		for v := range sig.Results().Variables() {
			if wasmFieldKind(v.Type(), false) == "" {
				ok = false
			}
		}
		if want := strings.HasPrefix(fd.Name.Name, "good"); ok != want {
			t.Errorf("%s: accepted %v, gc accepts %v", fd.Name.Name, ok, want)
		}
	}
	// A string is two i32 as a parameter and not allowed as a result.
	str := types.Typ[types.String]
	if wasmFieldKind(str, true) != "string" || wasmFieldKind(str, false) != "" {
		t.Errorf("string: %q as a parameter, %q as a result", wasmFieldKind(str, true), wasmFieldKind(str, false))
	}
}

// TestWasmExportSymbol checks that export wrappers have C-level names, which
// the whole-program pass of -release keeps (its isCName: no '.' or ':'):
// with a Go-style name the exports were gone from -release modules.
func TestWasmExportSymbol(t *testing.T) {
	for _, name := range []string{"add", "marmot_workers_request", "a.b", "x:y", "with space", ""} {
		s := wasmExportSymbol(name)
		if strings.ContainsAny(s, ".:") || !strings.HasPrefix(s, "__marmot_wasmexport_") {
			t.Errorf("%q: symbol %q", name, s)
		}
	}
	if wasmExportSymbol("a.b") == wasmExportSymbol("a:b") {
		t.Error("a.b and a:b share a symbol")
	}
}
