package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// TestGPUKernelSyntax: the kernel finder reads what marmot gen writes. The
// output imports package gpu twice (_mgoG and the program's gpu), and the
// Info literal's Name and Pos give the check table.
func TestGPUKernelSyntax(t *testing.T) {
	src := `package main; import _mgoG "github.com/Gaurav-Gosain/marmot/gpu"

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/gpu"
)

func saxpy(t gpu.Thread, a float32, x, y []float32) {}

var _mgoK_saxpy = _mgoG.NewKernel3(saxpy, &_mgoG.Info{Name: "saxpy", WGSL: "x", Params: []_mgoG.Param{{Binding: -1}}, Uniform: 2, Err: 3, Pos: []string{"main.mgo:12:12", "main.mgo:12:19"}})

var _ = fmt.Println
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.mgo.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := gpuImportNames(f)
	if !names["_mgoG"] || !names["gpu"] || len(names) != 2 {
		t.Fatalf("gpuImportNames = %v, want _mgoG and gpu", names)
	}
	var call *ast.CallExpr
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && len(c.Args) == 2 {
			call = c
		}
		return true
	})
	k := &gpuKernel{}
	if call == nil || !kernelInfo(call.Args[1], k) {
		t.Fatal("kernelInfo did not read the Info literal")
	}
	if k.name != "saxpy" || !slices.Equal(k.table, []string{"main.mgo:12:12", "main.mgo:12:19"}) {
		t.Fatalf("kernelInfo: name %q, table %q", k.name, k.table)
	}
}
