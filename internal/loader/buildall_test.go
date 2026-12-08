package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"sync"
	"testing"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// TestBuildAllCallsBuilt: buildAll calls the BuiltSSA hook once for each
// package, after the package's functions (closures too) have their bodies,
// so the driver may clear the package's type checker records there. A
// package clears its records in the hook while the others still build.
func TestBuildAllCallsBuilt(t *testing.T) {
	srcs := []struct{ path, src string }{
		{"a", "package a\n\nfunc A(k int) func() int { return func() int { return k + 1 } }\n"},
		{"b", "package b\n\nimport \"a\"\n\nfunc B() int { return a.A(2)() }\n"},
		{"c", "package c\n\nimport \"b\"\n\nfunc C() int { return b.B() * 3 }\n"},
	}
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
	done := map[string]*types.Package{}
	byType := map[*types.Package]*packages.Package{}
	for _, s := range srcs {
		f, err := parser.ParseFile(fset, s.path+".go", s.src, 0)
		if err != nil {
			t.Fatal(err)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
			Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Scopes: map[ast.Node]*types.Scope{},
			Instances: map[*ast.Ident]types.Instance{}, FileVersions: map[*ast.File]string{}}
		imp := importerFunc(func(path string) (*types.Package, error) { return done[path], nil })
		tp, err := (&types.Config{Importer: imp}).Check(s.path, fset, []*ast.File{f}, info)
		if err != nil {
			t.Fatal(err)
		}
		done[s.path] = tp
		prog.CreatePackage(tp, []*ast.File{f}, info, false)
		byType[tp] = &packages.Package{PkgPath: s.path, Types: tp, TypesInfo: info, Syntax: []*ast.File{f}}
	}
	var mu sync.Mutex
	calls := map[string]int{}
	buildAll(prog, byType, func(p *packages.Package) {
		sp := prog.Package(p.Types)
		for _, m := range sp.Members {
			if fn, ok := m.(*ssa.Function); ok && len(fn.Blocks) == 0 {
				t.Errorf("%s: built ran before %s has a body", p.PkgPath, fn)
			}
			if fn, ok := m.(*ssa.Function); ok {
				for _, an := range fn.AnonFuncs {
					if len(an.Blocks) == 0 {
						t.Errorf("%s: built ran before the closure %s has a body", p.PkgPath, an)
					}
				}
			}
		}
		*p.TypesInfo = types.Info{}
		mu.Lock()
		calls[p.PkgPath]++
		mu.Unlock()
	})
	for _, s := range srcs {
		if calls[s.path] != 1 {
			t.Errorf("%s: built ran %d times, want 1", s.path, calls[s.path])
		}
	}
}
