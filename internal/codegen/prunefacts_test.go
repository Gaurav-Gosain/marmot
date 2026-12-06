package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

// pruneSrcs: a program whose method use crosses packages. main calls
// a.Shape.Area through an interface and reaches reflect's method lookup only
// through the interface reflect.Type; Perimeter is never called through an
// interface.
var pruneSrcs = []struct{ path, src string }{
	{"runtime", "package runtime\n"},
	{"reflect", `package reflect

type Type interface{ Method(int) int }

type rtype struct{}

func (*rtype) Method(i int) int { return i }

func TypeOf(any) Type { return &rtype{} }
`},
	{"a", `package a

type Shape interface{ Area() float64 }

type Sq struct{ S float64 }

func (q Sq) Area() float64      { return q.S * q.S }
func (q Sq) Perimeter() float64 { return 4 * q.S }
func (q Sq) Name() string       { return "sq" }

func Total(xs []Shape) float64 {
	t := 0.0
	for _, x := range xs {
		t += x.Area()
	}
	return t
}
`},
	{"main", `package main

import (
	"a"
	"reflect"
)

func main() {
	println(a.Total([]a.Shape{a.Sq{S: 2}}))
	println(reflect.TypeOf(a.Sq{}).Method(0))
}
`},
}

func buildPruneProg(t *testing.T) (*ssa.Program, []*ssa.Package, map[*types.Package][]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
	done := map[string]*types.Package{}
	files := map[*types.Package][]*ast.File{}
	var pkgs []*ssa.Package
	for _, s := range pruneSrcs {
		f, err := parser.ParseFile(fset, s.path+".go", s.src, 0)
		if err != nil {
			t.Fatal(err)
		}
		info := &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
			Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{}, Scopes: map[ast.Node]*types.Scope{},
			Instances: map[*ast.Ident]types.Instance{}, FileVersions: map[*ast.File]string{},
		}
		imp := importerFunc(func(path string) (*types.Package, error) { return done[path], nil })
		tp, err := (&types.Config{Importer: imp}).Check(s.path, fset, []*ast.File{f}, info)
		if err != nil {
			t.Fatal(err)
		}
		done[s.path] = tp
		files[tp] = []*ast.File{f}
		pkgs = append(pkgs, prog.CreatePackage(tp, []*ast.File{f}, info, true))
	}
	prog.Build()
	return prog, pkgs, files
}

// TestPruneFactsCover: the method pruning facts that the modules of a
// separate build record (MARMOT_PRUNE_METHODS=1) cover what the whole
// program analysis keeps: every used method key, and keepExported when a
// reflect method lookup is reachable. A fact missing here would let the
// link cut a method that an interface call reaches.
func TestPruneFactsCover(t *testing.T) {
	prog, pkgs, files := buildPruneProg(t)
	whole, err := NewProgram(prog, pkgs, files, Options{GOOS: "wasip1", GOARCH: "wasm"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARMOT_PRUNE_METHODS", "1")
	sep, err := NewProgram(prog, pkgs, files, Options{GOOS: "wasip1", GOARCH: "wasm", Separate: true})
	if err != nil {
		t.Fatal(err)
	}
	if !sep.pruneFacts {
		t.Fatal("pruneFacts is off in a separate build with MARMOT_PRUNE_METHODS=1")
	}
	keys := map[string]bool{}
	ke := false
	for _, pkg := range pkgs {
		m := &moduleGen{p: sep, pkg: pkg}
		for _, fn := range sep.byPkg[pkg] {
			m.scanPruneFacts(fn)
		}
		text := m.pruneFactsText()
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if lines[0] != pruneFactsHeader {
			t.Fatalf("%s: facts start with %q, want %q", pkg.Pkg.Path(), lines[0], pruneFactsHeader)
		}
		for _, l := range lines[1:] {
			switch l {
			case "ke":
				ke = true
			case "rc":
			default:
				name, sym, ok := strings.Cut(l, "\t")
				if !ok || !strings.HasPrefix(sym, "type:") {
					t.Fatalf("%s: bad fact line %q", pkg.Pkg.Path(), l)
				}
				keys[name+strings.TrimPrefix(sym, "type:")] = true
			}
		}
	}
	if len(whole.usedMethods) == 0 {
		t.Fatal("the whole program analysis found no used methods")
	}
	for k := range whole.usedMethods {
		if !keys[k] {
			t.Errorf("used method %q has no fact", k)
		}
	}
	if whole.keepExported && !ke {
		t.Errorf("keepExported in the whole program, no ke fact")
	}
	if !ke {
		t.Errorf("no ke fact: reflect.Type.Method is called through an interface")
	}
	for k := range keys {
		if strings.HasPrefix(k, "Perimeter") || strings.HasPrefix(k, "Name") {
			t.Errorf("fact %q: no interface call of it", k)
		}
	}
}
