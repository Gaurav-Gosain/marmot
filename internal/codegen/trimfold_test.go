package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// TestTrimHelpersMatchOverlay checks that the helpers trimFold calls by
// symbol still exist in marmot's strings and bytes overlays with the
// signatures it declares: (s T, x X) T, with T the package's string or
// []byte and X from trimHelpers. A changed overlay fails here, not at the
// link of a dev build.
func TestTrimHelpersMatchOverlay(t *testing.T) {
	for _, c := range []struct{ path, typ string }{
		{"../../lib/src/strings/strings_marmot.go", "string"},
		{"../../lib/src/bytes/bytes_marmot.go", "[]byte"},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, c.path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]bool{}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil {
				continue
			}
			second, ok := trimHelpers[fd.Name.Name]
			if !ok {
				continue
			}
			found[fd.Name.Name] = true
			var params []string
			for _, p := range fd.Type.Params.List {
				for range max(1, len(p.Names)) {
					params = append(params, types.ExprString(p.Type))
				}
			}
			var results []string
			if fd.Type.Results != nil {
				for _, r := range fd.Type.Results.List {
					results = append(results, types.ExprString(r.Type))
				}
			}
			if len(params) != 2 || params[0] != c.typ || params[1] != second || len(results) != 1 || results[0] != c.typ {
				t.Errorf("%s: %s has params %v and results %v; trimFold declares (%s, %s) %s", c.path, fd.Name.Name, params, results, c.typ, second, c.typ)
			}
		}
		for name := range trimHelpers {
			if !found[name] {
				t.Errorf("%s has no %s, which trimFold calls", c.path, name)
			}
		}
	}
}
