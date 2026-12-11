package driver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestCImportsEscape checks every C import in lib/src: a function without a
// body whose //go:linkname target is a C symbol (no package path). When it
// takes a pointer (a pointer, unsafe.Pointer, slice, string, map, chan, func
// or interface), escape analysis assumes that the C side keeps it, and the
// object it points to goes to the heap at every call. So each such import
// says what the C side does: //go:noescape when it keeps nothing after it
// returns, or a doc line "// keeps: PARAM ..." that names what it keeps.
// rt_wasm_callers had neither, and each runtime.Callers on wasm allocated
// its 1 KB walk array.
func TestCImportsEscape(t *testing.T) {
	root, err := filepath.Abs("../../lib/src")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	n := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body != nil || fd.Recv != nil || fd.Doc == nil {
				continue
			}
			target, noescape, keeps := "", false, false
			for _, c := range fd.Doc.List {
				if fs := strings.Fields(c.Text); len(fs) == 3 && fs[0] == "//go:linkname" {
					target = fs[2]
				}
				noescape = noescape || c.Text == "//go:noescape"
				keeps = keeps || strings.HasPrefix(c.Text, "// keeps: ")
			}
			if target == "" || strings.ContainsAny(target, "./") || !takesPointer(fd.Type) {
				continue
			}
			n++
			if !noescape && !keeps {
				rel, _ := filepath.Rel(root, p)
				t.Errorf("%s:%d: the C import %s takes a pointer. Add //go:noescape if %s keeps no pointer after it returns. Else add a doc line \"// keeps: PARAM ...\" that says what it keeps.",
					rel, fset.Position(fd.Pos()).Line, fd.Name.Name, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 50 {
		t.Fatalf("found %d C imports that take a pointer in %s; expected at least 50 (is the walk wrong?)", n, root)
	}
}

// takesPointer reports whether a parameter of ft holds a pointer.
func takesPointer(ft *ast.FuncType) bool {
	for _, fl := range ft.Params.List {
		switch x := fl.Type.(type) {
		case *ast.StarExpr, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.InterfaceType, *ast.Ellipsis:
			return true
		case *ast.ArrayType:
			if x.Len == nil {
				return true
			}
		case *ast.SelectorExpr:
			if x.Sel.Name == "Pointer" {
				return true
			}
		case *ast.Ident:
			if x.Name == "string" || x.Name == "any" {
				return true
			}
		}
	}
	return false
}
