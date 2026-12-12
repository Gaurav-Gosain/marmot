package loader

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

func TestMergeGoFiles(t *testing.T) {
	a := "//go:build !purego\n\npackage p\n\nimport (\n\t\"unsafe\"\n\tu \"math/bits\"\n)\n\n// f doc\nfunc f(p unsafe.Pointer) uint { return u.Len(1) }\n"
	b := "package p\n\nimport \"unsafe\"\n\nvar x = unsafe.Sizeof(0)\n\nfunc g()\n"
	out, err := mergeGoFiles("p", []string{"/m/a.go", "/m/b.go"}, [][]byte{[]byte(a), []byte(b)})
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/carrier.go", out, parser.ParseComments)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(f.Imports) != 2 {
		t.Errorf("%d imports, want 2:\n%s", len(f.Imports), out)
	}
	pos := map[string]string{}
	for _, d := range f.Decls {
		p := fset.Position(d.Pos())
		w := strings.Fields(string(out[p.Offset:]))
		pos[w[0]+" "+w[1]] = p.Filename + ":" + strconv.Itoa(p.Line)
	}
	for decl, want := range map[string]string{"func f(p": "/m/a.go:11", "var x": "/m/b.go:5", "func g()": "/m/b.go:7"} {
		if pos[decl] != want {
			t.Errorf("%s at %s, want %s\n%s", decl, pos[decl], want, out)
		}
	}
	if _, err := mergeGoFiles("p", []string{"/m/a.go", "/m/c.go"}, [][]byte{[]byte(a), []byte("package p\n\nimport u \"unicode\"\n")}); err == nil {
		t.Error("an import name for two paths merged without error")
	}
}
