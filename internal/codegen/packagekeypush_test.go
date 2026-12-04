package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

// TestPackageKeyDroppedPushes checks that the whole-program cache key of a
// package names the compatibility pushes dropUnusedPushes removed from it.
// Two programs with the same runtime source, one without a pull of
// runtime.add and one with it, must not share runtime's object: the first
// is built without runtime.add, and conform's run/core/linkname_add then
// failed to link in -release (undefined runtime.add, reflect.add) when it
// reused that object.
func TestPackageKeyDroppedPushes(t *testing.T) {
	const runtimeSrc = `package runtime

import "unsafe"

//go:linkname compat_add runtime.add
func compat_add(p unsafe.Pointer, x uintptr) unsafe.Pointer { return unsafe.Add(p, x) }
`
	const without = `package main

func main() {}
`
	const with = `package main

import "unsafe"

//go:linkname runtimeAdd runtime.add
func runtimeAdd(p unsafe.Pointer, x uintptr) unsafe.Pointer

func main() { _ = runtimeAdd(nil, 0) }
`
	key := func(mainSrc string) (string, bool) {
		fset := token.NewFileSet()
		prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
		files := map[*types.Package][]*ast.File{}
		var pkgs []*ssa.Package
		created := map[*types.Package]bool{}
		imp := importer.Default()
		for _, src := range []struct{ path, text string }{{"runtime", runtimeSrc}, {"main", mainSrc}} {
			f, err := parser.ParseFile(fset, src.path+".go", src.text, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
				Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Scopes: map[ast.Node]*types.Scope{},
				Instances: map[*ast.Ident]types.Instance{}}
			tp, err := (&types.Config{Importer: imp}).Check(src.path, fset, []*ast.File{f}, info)
			if err != nil {
				t.Fatal(err)
			}
			for _, ip := range tp.Imports() {
				if !created[ip] {
					created[ip] = true
					prog.CreatePackage(ip, nil, nil, true)
				}
			}
			pkgs = append(pkgs, prog.CreatePackage(tp, []*ast.File{f}, info, true))
			files[tp] = []*ast.File{f}
		}
		prog.Build()
		p, err := NewProgram(prog, pkgs, files, Options{GOOS: "linux", GOARCH: "amd64"})
		if err != nil {
			t.Fatal(err)
		}
		kept := false
		for _, fn := range p.byPkg[pkgs[0]] {
			if fn.Name() == "compat_add" {
				kept = true
			}
		}
		return p.PackageKey(pkgs[0]), kept
	}
	k0, kept0 := key(without)
	k1, kept1 := key(with)
	if kept0 || !kept1 {
		t.Fatalf("runtime.add kept without the pull: %v, with it: %v; want false, true", kept0, kept1)
	}
	if k0 == k1 {
		t.Errorf("runtime has one key (%q) with and without runtime.add: a program that pulls it can reuse an object that lacks it", k0)
	}
}
