package verify

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Neither an explicit nor an implicit RunDefers may forward 1 to the reload.
func TestDeferResultLoad(t *testing.T) {
	const src = `package p
func own() (r int) {
	defer func() { r++ }()
	return 1
}
func outer(iter func(func() bool)) (r int) {
	for range iter {
		defer func() { r++ }()
	}
	return 1
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{}, fset, types.NewPackage("p", "p"), []*ast.File{file}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"own", "outer"} {
		fn := pkg.Func(name)
		e := newEngine(fn, nil, 0)
		checked := false
		for _, b := range fn.Blocks {
			r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
			if !ok || b == fn.Recover {
				continue
			}
			load := r.Results[0].(*ssa.UnOp)
			e.transfer(b, newState(newCtx()), func(in ssa.Instruction, s *state) {
				if in == load {
					checked = true
					if v := s.mem[addrKey(load.X, 0)]; v != nil {
						t.Errorf("%s: result reload still sees %v", name, v)
					}
				}
			})
		}
		if !checked {
			t.Fatalf("%s: missing result reload", name)
		}
	}
}
