// Command interp runs one generated fuzz program (tests/fuzz -interp) with the go/ssa
// interpreter, on the SSA that marmot reads: the same builder mode (InstantiateGenerics).
// The standard packages come from the interpreter's own small standard library
// (golang.org/x/tools/go/ssa/interp/testdata/src): runtime and math are enough for the
// programs of -interp, which import only math.
//
//	go run ./tests/fuzz/interp -std DIR p.go
//
// It exits with the program's exit code. builtin print and println write to stderr, as in
// stock Go.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/interp"
)

var flStd = flag.String("std", "", "the interpreter's standard library (x/tools go/ssa/interp/testdata/src)")

type loader struct {
	fset  *token.FileSet
	prog  *ssa.Program
	pkgs  map[string]*types.Package
	sizes types.Sizes
}

func (l *loader) Import(path string) (*types.Package, error) {
	if p, ok := l.pkgs[path]; ok {
		return p, nil
	}
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	dir := filepath.Join(*flStd, filepath.FromSlash(path))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("package %s is not in the interpreter's standard library", path)
	}
	var files []string
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			files = append(files, filepath.Join(dir, n))
		}
	}
	return l.load(path, files)
}

func (l *loader) load(path string, names []string) (*types.Package, error) {
	var files []*ast.File
	for _, n := range names {
		f, err := parser.ParseFile(l.fset, n, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	info := &types.Info{
		Types:        map[ast.Expr]types.TypeAndValue{},
		Defs:         map[*ast.Ident]types.Object{},
		Uses:         map[*ast.Ident]types.Object{},
		Implicits:    map[ast.Node]types.Object{},
		Instances:    map[*ast.Ident]types.Instance{},
		Scopes:       map[ast.Node]*types.Scope{},
		Selections:   map[*ast.SelectorExpr]*types.Selection{},
		FileVersions: map[*ast.File]string{},
	}
	conf := types.Config{Importer: l, Sizes: l.sizes}
	pkg, err := conf.Check(path, l.fset, files, info)
	if err != nil {
		return nil, err
	}
	l.pkgs[path] = pkg
	l.prog.CreatePackage(pkg, files, info, true)
	return pkg, nil
}

func main() {
	flag.Parse()
	if *flStd == "" || flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: interp -std DIR p.go")
		os.Exit(2)
	}
	fset := token.NewFileSet()
	l := &loader{fset: fset, prog: ssa.NewProgram(fset, ssa.InstantiateGenerics), pkgs: map[string]*types.Package{},
		sizes: types.SizesFor("gc", "amd64")}
	// The interpreter needs the runtime package (runtime.errorString) even when the
	// program does not import it.
	if _, err := l.Import("runtime"); err != nil {
		fmt.Fprintln(os.Stderr, "interp:", err)
		os.Exit(2)
	}
	pkg, err := l.load("main", []string{flag.Arg(0)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "interp:", err)
		os.Exit(2)
	}
	l.prog.Build()
	os.Exit(interp.Interpret(l.prog.Package(pkg), 0, l.sizes, flag.Arg(0), nil))
}
