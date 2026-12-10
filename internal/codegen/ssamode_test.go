package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

// loaderMode is the SSA builder mode of real builds (internal/loader:
// InstantiateGenerics, and debug mode, which adds DebugRef referrers), plus
// the sanity checks. Tests that build SSA use it, so that a check that a
// DebugRef or a generic instance fools fails in the test too: the go for
// detection once counted a DebugRef as a use and rejected every real go for
// loop while its test, built without debug mode, passed.
const loaderMode = ssa.SanityCheckFunctions | ssa.InstantiateGenerics | ssa.GlobalDebug

// Every SSA build in this package's tests uses loaderMode. The exceptions
// pass a mode through (buildPackageNoPanic) or run loaderMode among others
// (goForBodies).
func TestSSABuildsLoaderMode(t *testing.T) {
	passThrough := map[string]bool{"allocreport_test.go:buildPackageNoPanic": true, "gofor_test.go:goForBodies": true}
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	n := 0
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(x ast.Node) bool {
				c, ok := x.(*ast.CallExpr)
				if !ok || len(c.Args) == 0 {
					return true
				}
				var callee string
				switch fn := c.Fun.(type) {
				case *ast.SelectorExpr:
					if p, ok := fn.X.(*ast.Ident); ok {
						callee = p.Name + "." + fn.Sel.Name
					}
				case *ast.Ident:
					callee = fn.Name
				}
				if callee != "ssautil.BuildPackage" && callee != "ssa.NewProgram" && callee != "buildPackageNoPanic" {
					return true
				}
				n++
				last := c.Args[len(c.Args)-1]
				if id, ok := last.(*ast.Ident); ok && (id.Name == "loaderMode" || id.Name == "mode" && passThrough[name+":"+fd.Name.Name]) {
					return true
				}
				t.Errorf("%s: %s builds SSA with %s: use loaderMode", fset.Position(c.Pos()), callee, strings.TrimSpace(string(src[fset.Position(last.Pos()).Offset:fset.Position(last.End()).Offset])))
				return true
			})
		}
	}
	if n < 20 {
		t.Errorf("found %d SSA builds in the tests, want at least 20: the scan is broken", n)
	}
}
