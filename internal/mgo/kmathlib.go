package mgo

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/kmath"
)

// The functions of package kmath as kernel IR. With MARMOT_GPU_EXACT=1 a
// kernel's gpu.Sin and gpu.Cos call kmath.Sin and kmath.Cos on the bits of
// their argument, so every device gives the bits of the CPU device. The
// checker builds each function of kmath.go once, from its source, with the
// rules of a kernel plus uint64 values and calls of the other functions of
// the file. The printers write the functions a kernel needs before it.

// libFunc is one function of package kmath as kernel IR.
type libFunc struct {
	name   string // the printed name: mgo_k_ and the Go name
	params []libParam
	ret    kScalar
	body   []kStmt // starts with a variable for each parameter
	help   map[string]bool
	calls  []string // the functions it calls, by Go name, sorted
}

// libParam is a parameter: its body copies it to a variable.
type libParam struct {
	name string
	t    kScalar
}

var kmathLib struct {
	once  sync.Once
	fset  *token.FileSet
	info  *types.Info
	decls map[string]*ast.FuncDecl
	err   error

	mu    sync.Mutex
	funcs map[string]*libFunc
}

// emptyImporter gives an empty package for each import: kmath.go imports
// only embed, for its Source.
type emptyImporter struct{}

func (emptyImporter) Import(path string) (*types.Package, error) {
	p := types.NewPackage(path, path)
	p.MarkComplete()
	return p, nil
}

func loadKmath() error {
	kmathLib.once.Do(func() {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "kmath.go", kmath.Source, parser.SkipObjectResolution)
		if err != nil {
			kmathLib.err = err
			return
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
		conf := types.Config{Importer: emptyImporter{}}
		if _, err := conf.Check("kmath", fset, []*ast.File{f}, info); err != nil {
			kmathLib.err = err
			return
		}
		kmathLib.fset, kmathLib.info = fset, info
		kmathLib.decls = map[string]*ast.FuncDecl{}
		kmathLib.funcs = map[string]*libFunc{}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				kmathLib.decls[fd.Name.Name] = fd
			}
		}
	})
	return kmathLib.err
}

// kmathFunc is the IR of the kmath function name.
func kmathFunc(name string) (*libFunc, error) {
	if err := loadKmath(); err != nil {
		return nil, fmt.Errorf("kmath: %v", err)
	}
	kmathLib.mu.Lock()
	defer kmathLib.mu.Unlock()
	if lf, ok := kmathLib.funcs[name]; ok {
		return lf, nil
	}
	d := kmathLib.decls[name]
	if d == nil {
		return nil, fmt.Errorf("kmath: no function %s", name)
	}
	g := &kernelGen{fset: kmathLib.fset, info: kmathLib.info, fn: d, params: map[types.Object]*kparam{},
		names: map[types.Object]string{}, help: map[string]bool{}, lib: true, calls: map[string]bool{}}
	lf := &libFunc{name: "mgo_k_" + name}
	var pre []kStmt
	for _, f := range d.Type.Params.List {
		for _, id := range f.Names {
			obj := g.info.Defs[id]
			t, ok := g.valueType(id, obj.Type())
			if !ok {
				break
			}
			pn := "a_" + id.Name
			lf.params = append(lf.params, libParam{pn, t.scalar})
			pre = append(pre, kVarDecl{g.varName(obj), t, kVar{pn}})
		}
	}
	if res := d.Type.Results; res == nil || len(res.List) != 1 || len(res.List[0].Names) > 1 {
		g.errorf(d, "a kernel calls kmath functions with one result only")
	} else if t, ok := g.valueType(res.List[0].Type, g.typeOf(res.List[0].Type)); ok {
		lf.ret = t.scalar
	}
	if len(g.errs) == 0 {
		lf.body = append(pre, g.block(d.Body.List)...)
	}
	if g.help["mgo_fail"] {
		g.errorf(d, "a kernel calls kmath functions without run time checks only")
	}
	if len(g.errs) > 0 {
		e := g.errs[0]
		return nil, fmt.Errorf("kmath.go:%d:%d: %s", e.Line, e.Col, e.Msg)
	}
	lf.help = g.help
	for c := range g.calls {
		lf.calls = append(lf.calls, c)
	}
	slices.Sort(lf.calls)
	kmathLib.funcs[name] = lf
	return lf, nil
}

// kmathOrder is the IR of the kmath functions calls names and of those
// they call, each callee before its callers.
func kmathOrder(calls map[string]bool) ([]*libFunc, error) {
	var order []*libFunc
	state := map[string]int{} // 1: on the path, 2: done
	var visit func(name string) error
	visit = func(name string) error {
		switch state[name] {
		case 1:
			return fmt.Errorf("kmath: %s calls itself", name)
		case 2:
			return nil
		}
		state[name] = 1
		lf, err := kmathFunc(name)
		if err != nil {
			return err
		}
		for _, c := range lf.calls {
			if err := visit(c); err != nil {
				return err
			}
		}
		state[name] = 2
		order = append(order, lf)
		return nil
	}
	names := make([]string, 0, len(calls))
	for n := range calls {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if err := visit(n); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// exactBuild reports whether pkg's build runs Sin and Cos of package gpu
// with package kmath's integer code: the package gpu it imports has Exact
// true (gpu/exact_on.go, MARMOT_GPU_EXACT=1), as metalBuild does for Metal.
func exactBuild(pkg *types.Package) bool {
	if pkg == nil {
		return false
	}
	for _, imp := range pkg.Imports() {
		if imp.Path() == GPUPath {
			c, ok := imp.Scope().Lookup("Exact").(*types.Const)
			return ok && c.Val().Kind() == constant.Bool && constant.BoolVal(c.Val())
		}
	}
	return false
}
