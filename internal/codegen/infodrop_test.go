package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"testing"

	"golang.org/x/tools/go/ssa"
)

// infoDropSrcs: a package with the two syntax-level facts that code
// generation reads from the type checker's records: a float product under
// an explicit conversion (not fused on arm64) next to one that is fused.
var infoDropSrcs = []testSrc{
	{"runtime", "package runtime\n"},
	{"a", `package a

func Fused(a, x, y float64) float64 { return a + x*y }

func Rounded(a, x, y float64) float64 { return a + float64(x*y) }
`},
}

type testSrc struct{ path, src string }

func buildInfoDropProg(t *testing.T) (*ssa.Program, []*ssa.Package, map[*types.Package][]*ast.File, map[*types.Package]*types.Info) {
	t.Helper()
	return buildTestProg(t, infoDropSrcs)
}

// buildTestProg type checks and builds packages of one file each, in order.
func buildTestProg(t *testing.T, srcs []testSrc) (*ssa.Program, []*ssa.Package, map[*types.Package][]*ast.File, map[*types.Package]*types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, loaderMode)
	done := map[string]*types.Package{}
	files := map[*types.Package][]*ast.File{}
	infos := map[*types.Package]*types.Info{}
	var pkgs []*ssa.Package
	for _, s := range srcs {
		f, err := parser.ParseFile(fset, s.path+".go", s.src, parser.ParseComments)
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
		infos[tp] = info
		pkgs = append(pkgs, prog.CreatePackage(tp, []*ast.File{f}, info, true))
	}
	prog.Build()
	return prog, pkgs, files, infos
}

// TestTypesInfoDroppedBeforeSetup: the driver computes the FMA blocks, then
// clears the type checker's records, then calls NewProgram (its setup is
// the driver's peak of live memory). The program must generate the same
// module as one set up with the records, on arm64 (where the blocks count)
// and amd64.
func TestTypesInfoDroppedBeforeSetup(t *testing.T) {
	for _, goarch := range []string{"arm64", "amd64"} {
		prog, pkgs, files, infos := buildInfoDropProg(t)
		full, err := NewProgram(prog, pkgs, files, Options{GOOS: "linux", GOARCH: goarch, Separate: true, TypesInfo: infos})
		if err != nil {
			t.Fatal(err)
		}
		want, err := full.Generate(pkgs[1])
		if err != nil {
			t.Fatal(err)
		}

		prog2, pkgs2, files2, infos2 := buildInfoDropProg(t)
		blocked := FMABlocked(goarch, files2, infos2)
		if goarch == "arm64" && len(blocked) != 1 {
			t.Fatalf("arm64: %d blocked products, want 1 (float64(x*y) in Rounded)", len(blocked))
		}
		for _, info := range infos2 {
			*info = types.Info{}
		}
		dropped, err := NewProgram(prog2, pkgs2, files2, Options{GOOS: "linux", GOARCH: goarch, Separate: true, TypesInfo: infos2, FMABlocked: blocked})
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(dropped.fmaBlocked, full.fmaBlocked) {
			t.Errorf("%s: blocked products %v with the records cleared, %v with them", goarch, dropped.fmaBlocked, full.fmaBlocked)
		}
		got, err := dropped.Generate(pkgs2[1])
		if err != nil {
			t.Fatal(err)
		}
		if got.Text.String() != want.Text.String() {
			t.Errorf("%s: the module differs when the records are cleared before NewProgram", goarch)
		}
	}
}
