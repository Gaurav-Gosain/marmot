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

// TestDroppedPushOutsideAnalyses checks that a compatibility push nothing
// pulls (here under reflect.typedmemclr, a compatPushes symbol) is dropped
// before the whole-program analyses run, so the pun set
// (and the method and global-read sets computed with it) are those of the
// emitted code. goccy's reflect compat functions, unpulled, did unsafe
// pointer work that widened the pun set every function is compiled with,
// and changed errors.init, fmt and 100+ other functions in -release. The
// soundness side: a type an emitted function puns stays in the set.
func TestDroppedPushOutsideAnalyses(t *testing.T) {
	const runtimeSrc = "package runtime\n"
	const libSrc = `package lib

import "unsafe"

type A struct{ x int64 } // punned only by the unpulled push
type B struct{ y int64 } // punned by an emitted function

//go:linkname shim reflect.typedmemclr
func shim(p unsafe.Pointer, off int32) unsafe.Pointer {
	_ = (*A)(p).x
	return unsafe.Add(p, off)
}

func Emitted(p unsafe.Pointer) int64 { return (*B)(p).y }

var Keep = Emitted
`
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
	files := map[*types.Package][]*ast.File{}
	var pkgs []*ssa.Package
	created := map[*types.Package]bool{}
	imp := importer.Default()
	for _, src := range []struct{ path, text string }{{"runtime", runtimeSrc}, {"example.com/lib", libSrc}} {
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
	lib := pkgs[1]
	for _, fn := range p.byPkg[lib] {
		if fn.Name() == "shim" {
			t.Errorf("the unpulled push %s was not dropped", fn)
		}
	}
	tA := lib.Pkg.Scope().Lookup("A").Type()
	tB := lib.Pkg.Scope().Lookup("B").Type()
	if p.isPunned(tA) {
		t.Errorf("A is punned: the dropped push widened the pun set")
	}
	if !p.isPunned(tB) {
		t.Errorf("B is not punned: an emitted function's unsafe conversion is missing from the set")
	}
}
