package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestGenHashSyntax(t *testing.T) {
	hash := func(src string) string {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "p.go", "package p\n"+src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		return genHash(fset, []*ast.File{f})
	}
	for _, c := range []struct{ name, before, after string }{
		{"pointer receiver", "func (b (*Box[T])) Value() int { return 1 }", "func (b (*Box[T])) Value() int { return 2 }"},
		{"nested receiver", "func (b ((*((Pair[T,U]))))) Value() int { return 1 }", "func (b ((*((Pair[T,U]))))) Value() int { return 2 }"},
		{"string", `func F[T any]() string { return "a  b" }`, `func F[T any]() string { return "a b" }`},
		{"raw string", "const s = `a  b`", "const s = `a b`"},
		{"aliases", `import (x "a"; y "b"); func F[T any]() int { return x.N-y.N }`,
			`import (y "a"; x "b"); func F[T any]() int { return x.N-y.N }`},
	} {
		if hash(c.before) == hash(c.after) {
			t.Errorf("%s: edit kept the generic key", c.name)
		}
	}
}
