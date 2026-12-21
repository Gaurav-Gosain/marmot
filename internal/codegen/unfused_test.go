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

// TestUnfusedKernels: on arm64 kernel arithmetic stays unfused, so the CPU
// device gives the bits of every GPU device (none fuses a multiply and an
// add). The kernel func, the functions of its package it calls (directly,
// through another function or a closure) and the functions of package gpu
// never fuse; other functions keep gc's fusion. Before the fix the CPU
// device fused a*b+c in a kernel on arm64, and Metal on Apple Silicon gave
// other bits (backend/test/loops/gpu-kernel-run.mlir, muladd differ).
func TestUnfusedKernels(t *testing.T) {
	srcs := []struct{ path, text string }{
		{"runtime", "package runtime\n"},
		{gpuPkgPath, `package gpu

type Thread struct{ X uint32 }
type Info struct{ Name string }
type Kernel struct{}

func NewKernel1[A any](f func(Thread, A), i *Info) *Kernel { return nil }
func Sin(x float32) float32 { return x*x + x }
`},
		{"example.com/m", `package main

import _mgoG "` + gpuPkgPath + `"

func mad(a, b, c float32) float32 { return a*b + c }
func twice(a float32) float32   { return mad(a, a, a) }

func muladd(t _mgoG.Thread, v []float32) {
	v[0] = twice(v[1])
	f := func() float32 { return v[2]*v[3] + v[4] }
	v[5] = f() + _mgoG.Sin(v[6])
}

func plain(a, b, c float32) float32 { return a*b + c }

var _mgoK_muladd = _mgoG.NewKernel1(muladd, &_mgoG.Info{Name: "muladd"})

func main() { println(plain(1, 2, 3)) }
`},
	}
	build := func(goarch string) (*Program, []*ssa.Package) {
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
		p, err := NewProgram(prog, pkgs, files, Options{GOOS: "linux", GOARCH: goarch})
		if err != nil {
			t.Fatal(err)
		}
		return p, pkgs
	}
	p, pkgs := build("arm64")
	g, m := pkgs[1], pkgs[2]
	k := m.Func("muladd")
	if len(k.AnonFuncs) != 1 {
		t.Fatalf("muladd has %d closures, want 1", len(k.AnonFuncs))
	}
	for _, fn := range []*ssa.Function{k, m.Func("twice"), m.Func("mad"), k.AnonFuncs[0], g.Func("Sin")} {
		if !p.unfused(fn) {
			t.Errorf("arm64: %s may fuse, but a kernel reaches it: the CPU device would differ from the GPU", fn)
		}
	}
	for _, fn := range []*ssa.Function{m.Func("plain"), m.Func("main")} {
		if p.unfused(fn) {
			t.Errorf("arm64: %s is unfused, but no kernel reaches it: it must keep gc's fusion", fn)
		}
	}
	// amd64 fuses nothing: no function is marked.
	if p, _ := build("amd64"); len(p.noFuse) != 0 {
		t.Errorf("amd64: %d functions marked unfused, want none", len(p.noFuse))
	}
}
