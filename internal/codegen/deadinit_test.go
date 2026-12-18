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

// TestDeadInitLinknamePull checks the //go:linkname guard of dead
// initializer removal (MARMOT_DEADINIT, staticinit.go removeDeadInit). A
// package variable that no code of its own package reads, but that another
// package pulls by symbol name, is read through the pull: it is not dead and
// its initializer stays. A single-file conform test cannot express this (gc
// rejects a pull of a variable in the same package), so the two packages
// are built here. A pull of a main package variable names main.X, whatever
// the import path. The controls, variables nothing reads or pulls, are dead.
func TestDeadInitLinknamePull(t *testing.T) {
	srcs := []struct{ path, text string }{
		{"runtime", "package runtime\n"},
		{"example.com/a", `package a

import _ "unsafe"

var tab = map[string]int{"a": 7}   // pulled by main
var other = map[string]int{"b": 1} // read by nothing

//go:linkname mpull main.mtab
var mpull map[string]int
`},
		{"example.com/m", `package main

import (
	_ "example.com/a"
	_ "unsafe"
)

//go:linkname tab example.com/a.tab
var tab map[string]int

var mtab = map[string]int{"m": 9}   // pulled by a, by its symbol main.mtab
var mother = map[string]int{"n": 1} // read by nothing

func main() { println(tab["a"]) }
`},
	}
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, loaderMode)
	files := map[*types.Package][]*ast.File{}
	checked := map[string]*types.Package{}
	created := map[*types.Package]bool{}
	var pkgs []*ssa.Package
	def := importer.Default()
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p := checked[path]; p != nil {
			return p, nil
		}
		return def.Import(path)
	})
	for _, src := range srcs {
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
		checked[src.path] = tp
		for _, ip := range tp.Imports() {
			if checked[ip.Path()] == nil && !created[ip] {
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
	a := pkgs[1]
	tab, _ := a.Members["tab"].(*ssa.Global)
	other, _ := a.Members["other"].(*ssa.Global)
	if tab == nil || other == nil {
		t.Fatal("package a has no tab or other")
	}
	if p.globalDead(tab) {
		t.Errorf("a.tab is dead, but main pulls it with //go:linkname: its initializer would be dropped")
	}
	if !p.globalDead(other) {
		t.Errorf("a.other is not dead, but nothing reads or pulls it: the test no longer sees dead variables")
	}
	// The main package's symbols are main.X whatever its import path, and a
	// pull names the symbol.
	m := pkgs[2]
	mtab, _ := m.Members["mtab"].(*ssa.Global)
	mother, _ := m.Members["mother"].(*ssa.Global)
	if mtab == nil || mother == nil {
		t.Fatal("package main has no mtab or mother")
	}
	if p.globalDead(mtab) {
		t.Errorf("main.mtab is dead, but package a pulls it as main.mtab: its initializer would be dropped")
	}
	if !p.globalDead(mother) {
		t.Errorf("main.mother is not dead, but nothing reads or pulls it")
	}
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }
