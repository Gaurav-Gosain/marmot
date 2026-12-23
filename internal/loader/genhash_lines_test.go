package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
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

// None of these directives applies to the start of an AST node. SSA uses
// the call parenthesis, operator and closing brace as instruction positions.
func TestGenHashTokenPositions(t *testing.T) {
	hash := func(body string) string {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "p.go", "package p\nfunc F[T any]() { "+body, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		return genHash(fset, []*ast.File{f})
	}
	for _, body := range []string{
		"fail /*line a.go:100*/ () }",
		"fail /*line a.go:100*/ (/*line p.go:2*/) }",
		"_ = 1 /*line a.go:100*/ + /*line p.go:2*/ 2 }",
		"/*line a.go:100*/ }",
	} {
		if hash(body) == hash(strings.Replace(body, "a.go", "b.go", 1)) {
			t.Errorf("adjusted filename missing from key for %s", body)
		}
	}
}
