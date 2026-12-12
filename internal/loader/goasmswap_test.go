package loader

import (
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"
)

func TestGoasmFallbackTags(t *testing.T) {
	for _, c := range []struct{ env, today, asm string }{
		{"GOFLAGS=-buildvcs=false -tags=marmot,purego,noasm,x -mod=mod", "-buildvcs=false -tags=marmot,purego,noasm,x -mod=mod", "-buildvcs=false -tags=marmot,x -mod=mod"},
		{"GOFLAGS=-tags=math_big_pure_go", "-tags=math_big_pure_go", "-tags="},
		{"GOFLAGS=-tags=marmot", "-tags=marmot", "-tags=marmot"},
	} {
		today, asm := asmFlags([]string{"HOME=/h", c.env})
		if today != c.today || asm != c.asm {
			t.Errorf("asmFlags(%q) = %q, %q; want %q, %q", c.env, today, asm, c.today, c.asm)
		}
	}
}

// TestGoasmGoVars: the pre-pass (declaredVars, syntax) and the plan
// (goasmGoVar, types) accept the same names, so a package the pre-pass
// swaps is never refused after its swap.
func TestGoasmGoVars(t *testing.T) {
	src := "package x\n\nvar primes = [...]uint64{1, 2}\n\nvar (\n\ta, _ int\n)\n\nconst c = 1\n\nfunc f() {}\n\ntype T int\n"
	file := filepath.Join(t.TempDir(), "x.go")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	vars := map[string]bool{}
	declaredVars(file, "ex/x", vars)
	tpkg := types.NewPackage("ex/x", "x")
	for _, v := range []string{"primes", "a"} {
		tpkg.Scope().Insert(types.NewVar(token.NoPos, tpkg, v, types.Typ[types.Int]))
	}
	tpkg.Scope().Insert(types.NewConst(token.NoPos, tpkg, "c", types.Typ[types.Int], nil))
	tpkg.Scope().Insert(types.NewFunc(token.NoPos, tpkg, "f", types.NewSignatureType(nil, nil, nil, nil, nil, false)))
	goVar := goasmGoVar(tpkg)
	for name, want := range map[string]bool{"ex/x.primes": true, "ex/x.a": true, "ex/x._": false, "ex/x.c": false, "ex/x.f": false,
		"ex/x.T": false, "ex/y.primes": false, "ex/x.primes.x": false} {
		if vars[name] != want || goVar(name) != want {
			t.Errorf("%s: declaredVars %v, goasmGoVar %v, want %v", name, vars[name], goVar(name), want)
		}
	}
}
