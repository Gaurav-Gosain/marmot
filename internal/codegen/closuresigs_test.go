package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

// sigSrcs: package a has a *Conn with a Read method that main calls through
// an interface on another type. *Conn is reachable from a converted type
// only through a func type: Config.Get func(*Hello), Hello.c *Conn.
var sigSrcs = []struct{ path, src string }{
	{"runtime", `package runtime

func SetFinalizer(obj any, finalizer any) {}
`},
	{"reflect", `package reflect

type Type interface{ In(int) Type }

type rtype struct{}

func (*rtype) In(i int) Type { return nil }

func TypeOf(any) Type { return &rtype{} }

type Value struct{}

func ValueOf(any) Value { return Value{} }

// FirstIn calls In on the concrete type, as reflect's Ins does.
func FirstIn(x any) Type { return (&rtype{}).In(0) }

func (Value) Call(in []Value) []Value { return nil }
`},
	{"a", `package a

type Reader interface{ Read() int }

type Conn struct{ n int }

func (c *Conn) Read() int { return c.n }

type Hello struct{ c *Conn }

type Config struct{ Get func(*Hello) }

type Other struct{}

func (Other) Read() int { return 1 }

func Sum(rs []Reader) int {
	t := 0
	for _, r := range rs {
		t += r.Read()
	}
	return t
}
`},
}

// sigMains: the main package of each case, and whether (*a.Conn).Read
// must keep its code with MARMOT_CLOSURE_SIGS=1. Without the switch it
// keeps it in every case.
var sigMains = []struct {
	name, src string
	live      bool
}{
	{"only through a func type", `package main

import "a"

var cfg any = &a.Config{}

func main() { println(a.Sum([]a.Reader{a.Other{}}), cfg != nil) }
`, false},
	{"reflect Type.In reachable", `package main

import ("a"; "reflect")

var cfg any = &a.Config{}

func main() { println(a.Sum([]a.Reader{a.Other{}}), cfg != nil, reflect.TypeOf(cfg).In(0) == nil) }
`, true},
	{"reflect (*rtype).In called directly inside reflect", `package main

import ("a"; "reflect")

var cfg any = &a.Config{}

func main() { println(a.Sum([]a.Reader{a.Other{}}), cfg != nil, reflect.FirstIn(cfg) == nil) }
`, true},
	{"reflect Value.Call reachable", `package main

import ("a"; "reflect")

var cfg any = &a.Config{}

func main() { println(a.Sum([]a.Reader{a.Other{}}), cfg != nil, len(reflect.ValueOf(cfg).Call(nil))) }
`, true},
	{"Type.In reachable only from a method found in a later round", `package main

import ("a"; "reflect")

var cfg any = &a.Config{}

type Late struct{}

func (Late) Read() int { return len(reflect.TypeOf(cfg).In(0).(interface{ String() string }).String()) }

func main() { println(a.Sum([]a.Reader{a.Other{}, Late{}}), cfg != nil) }
`, true},
	{"converted directly", `package main

import "a"

var cfg any = &a.Config{}

func main() { var r any = &a.Conn{}; println(a.Sum([]a.Reader{a.Other{}}), cfg != nil, r != nil) }
`, true},
	{"converted in a generic function", `package main

import "a"

var cfg any = &a.Config{}

func box[T any](x T) any { return x }

func main() { println(a.Sum([]a.Reader{a.Other{}}), cfg != nil, box(&a.Conn{}) != nil) }
`, true},
	{"SetFinalizer with an interface parameter", `package main

import ("a"; "runtime")

var cfg any = &a.Config{}

func main() {
	runtime.SetFinalizer(&a.Conn{}, func(r a.Reader) {})
	println(a.Sum([]a.Reader{a.Other{}}), cfg != nil)
}
`, true},
}

func buildSigProg(t *testing.T, mainSrc string) (*ssa.Program, []*ssa.Package, map[*types.Package][]*ast.File) {
	t.Helper()
	srcs := append(sigSrcs[:len(sigSrcs):len(sigSrcs)], struct{ path, src string }{"main", mainSrc})
	return buildSourceProgram(t, srcs)
}

func buildSourceProgram(t *testing.T, srcs []struct{ path, src string }) (*ssa.Program, []*ssa.Package, map[*types.Package][]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, loaderMode)
	done := map[string]*types.Package{}
	files := map[*types.Package][]*ast.File{}
	var pkgs []*ssa.Package
	for _, s := range srcs {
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

// TestClosureSigs: with MARMOT_CLOSURE_SIGS=1 the method closure leaves out
// the parameter and result types of func types while reflect cannot take a
// func type apart (Type.In, Type.Out, MakeFunc) or call through one
// (Value.Call). A value of such a type can still reach an interface by a
// conversion in the program's code, which roots its type on its own.
func TestClosureSigs(t *testing.T) {
	for _, c := range sigMains {
		for _, on := range []bool{false, true} {
			if on {
				t.Setenv("MARMOT_CLOSURE_SIGS", "1")
			} else {
				t.Setenv("MARMOT_CLOSURE_SIGS", "")
			}
			prog, pkgs, files := buildSigProg(t, c.src)
			p, err := NewProgram(prog, pkgs, files, Options{GOOS: "wasip1", GOARCH: "wasm"})
			if err != nil {
				t.Fatal(err)
			}
			var conn *types.Named
			for _, pkg := range pkgs {
				if pkg.Pkg.Path() == "a" {
					conn = pkg.Pkg.Scope().Lookup("Conn").Type().(*types.Named)
				}
			}
			read := conn.Method(0)
			want := c.live || !on
			if got := p.methodLive(read, types.NewPointer(conn)); got != want {
				t.Errorf("%s, MARMOT_CLOSURE_SIGS=%v: (*a.Conn).Read live %v, want %v", c.name, on, got, want)
			}
		}
	}
}
