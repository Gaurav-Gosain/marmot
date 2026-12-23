package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestGenHashAdjustedFilename(t *testing.T) {
	hash := func(name string) string {
		fset := token.NewFileSet()
		src := "package p\nimport \"runtime\"\nfunc F[T any]() { /*line " + name + ":100*/runtime.Caller(0) }"
		f, err := parser.ParseFile(fset, "p.go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		return genHash(fset, []*ast.File{f})
	}
	for _, name := range []string{"b.go", "sub/a.go"} {
		if hash("a.go") == hash(name) {
			t.Errorf("changing the adjusted filename from a.go to %s kept the generic key", name)
		}
	}
}
