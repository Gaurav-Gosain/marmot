package codegen

// opendefer_verify_test.go: ties verify/lean/Defer.lean (path_increasing) to openDefersFor.
// path_increasing needs a numbering under which a defer that runs later has a higher index.
// This test checks the numbering with its own reachability, sharing no code with the pass
// beyond the numbering it checks. (runner_order and runner_once are tied by
// verify/check -opendefers, which checks the runner and the exit sequences in the emitted
// MLIR.) Codegen calls openDefersFor on the CFG the loader builds: no pass in internal/
// changes Blocks, Succs or Preds, so the CFG checked here is the one compiled.
//   - for every function whose defers are open coded, in a toy package and in every program
//     of tests/run that uses defer: if defer j can run after defer i (same block and later,
//     or j's block reachable from i's), then index(i) < index(j); and no open-coded defer is
//     on a CFG cycle;
//   - mutants are rejected: the reversed numbering, and the numbering by instruction index
//     alone (ignoring the block).

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const openDeferVerifySrc = `package p

var sink int

func a()        { sink++ }
func b(x int)   { sink += x }
func c(s string) { sink += len(s) }

func two()                   { defer a(); defer b(1) }
func diamond(x bool)         { defer a(); if x { defer b(2) } else { defer c("x") }; defer b(3) }
func chain(x, y bool) int    { defer a(); if x { defer b(1); if y { defer b(2) } }; defer c("z"); return 1 }
func early(x bool) int       { defer a(); if x { return 0 }; defer b(4); return 1 }
func closure(n int)          { defer func() { sink += n }(); defer a() }
func eight(x bool)           { defer a(); defer a(); if x { defer a() }; defer a(); defer a(); defer a(); defer a(); defer a() }
func g[T any](x bool, v T)  { defer a(); if x { defer b(1) }; defer c("g") }
func useG()                  { g(true, 1) }
`

// deferPos is a defer's place: its block and instruction index
func deferPos(d *ssa.Defer) (*ssa.BasicBlock, int) {
	for i, in := range d.Block().Instrs {
		if in == ssa.Instruction(d) {
			return d.Block(), i
		}
	}
	panic("defer not in its block")
}

// odvReaches: a path of one or more edges from block x to block y
func odvReaches(x, y *ssa.BasicBlock) bool {
	seen := map[*ssa.BasicBlock]bool{}
	work := append([]*ssa.BasicBlock(nil), x.Succs...)
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if b == y {
			return true
		}
		if seen[b] {
			continue
		}
		seen[b] = true
		work = append(work, b.Succs...)
	}
	return false
}

// rank numbers the defers 0, 1, ... by an integer key (a mutant numbering)
func rank(ds []*ssa.Defer, key func(*ssa.Defer) int) func(*ssa.Defer) int {
	r := map[*ssa.Defer]int{}
	for _, x := range ds {
		for _, y := range ds {
			if key(y) < key(x) {
				r[x]++
			}
		}
	}
	return func(d *ssa.Defer) int { return r[d] }
}

// checkDeferOrder: the hypothesis of Defer.path_increasing for one numbering
func checkDeferOrder(fn *ssa.Function, ds []*ssa.Defer, index func(*ssa.Defer) int) []string {
	var bad []string
	for _, x := range ds {
		bx, ix := deferPos(x)
		if odvReaches(bx, bx) {
			bad = append(bad, fmt.Sprintf("%s: an open-coded defer is on a cycle (%s)", fn, bx))
		}
		for _, y := range ds {
			if x == y {
				continue
			}
			by, iy := deferPos(y)
			after := (bx == by && ix < iy) || (bx != by && odvReaches(bx, by))
			if after && index(x) >= index(y) {
				bad = append(bad, fmt.Sprintf("%s: defer at %s:%d can run before the one at %s:%d but has index %d >= %d",
					fn, bx, ix, by, iy, index(x), index(y)))
			}
		}
	}
	return bad
}

type deferChecked struct {
	funcs, defers int
	names         map[string]bool // open-coded functions; an instance under its origin's name
}

func checkPackageDefers(t *testing.T, pkg *ssa.Package, n *deferChecked) {
	for fn := range ssautil.AllFunctions(pkg.Prog) {
		origin := fn
		if o := fn.Origin(); o != nil {
			origin = o
		}
		if origin.Pkg != pkg || fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
			continue // other packages; generic bodies (only their instances are compiled)
		}
		od := openDefersFor(fn)
		if od == nil {
			continue
		}
		if n.names == nil {
			n.names = map[string]bool{}
		}
		n.names[origin.Name()] = true
		n.funcs++
		n.defers += len(od.defers)
		for _, b := range checkDeferOrder(fn, od.defers, func(d *ssa.Defer) int { return od.index[d] }) {
			t.Error(b)
		}
	}
}

func buildSrc(t *testing.T, fset *token.FileSet, imp types.Importer, name, src string) (*ssa.Package, error) {
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: imp, Error: func(error) {}}, fset,
		types.NewPackage(f.Name.Name, ""), []*ast.File{f}, ssa.InstantiateGenerics|ssa.SanityCheckFunctions)
	return pkg, err
}

func TestOpenDeferOrder(t *testing.T) {
	fset := token.NewFileSet()
	pkg, err := buildSrc(t, fset, importer.Default(), "p.go", openDeferVerifySrc)
	if err != nil {
		t.Fatal(err)
	}
	var toy deferChecked
	checkPackageDefers(t, pkg, &toy)
	for _, name := range []string{"two", "diamond", "chain", "early", "closure", "eight", "g"} {
		if !toy.names[name] {
			t.Errorf("toy function %s is not open coded: the check does not cover it", name)
		}
	}
	// Mutants. The reversed numbering, and the numbering by instruction index alone, must be
	// rejected on diamond and chain.
	for _, name := range []string{"diamond", "chain"} {
		fn := pkg.Func(name)
		od := openDefersFor(fn)
		if len(checkDeferOrder(fn, od.defers, func(d *ssa.Defer) int { return -od.index[d] })) == 0 {
			t.Errorf("%s: the reversed numbering is not rejected", name)
		}
		byInstr := rank(od.defers, func(d *ssa.Defer) int { _, i := deferPos(d); return i })
		if len(checkDeferOrder(fn, od.defers, byInstr)) == 0 {
			t.Errorf("%s: the numbering by instruction index alone is not rejected", name)
		}
	}
	// The numbering by fn.Blocks index in place of reverse postorder must be rejected too:
	// go/ssa does not order blocks by reachability (diamond, chain).
	byBlock := 0
	for _, name := range []string{"diamond", "chain"} {
		fn := pkg.Func(name)
		od := openDefersFor(fn)
		idx := rank(od.defers, func(d *ssa.Defer) int { b, i := deferPos(d); return b.Index*100000 + i })
		byBlock += len(checkDeferOrder(fn, od.defers, idx))
	}
	if byBlock == 0 {
		t.Error("the numbering by fn.Blocks index is not rejected")
	}

	// Every program of tests/run that uses defer, type-checked from source.
	root := filepath.Join("..", "..", "tests", "run")
	imp := importer.ForCompiler(fset, "source", nil)
	var corpus deferChecked
	files, built := 0, 0
	var skipped []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), "defer") || strings.Contains(string(b), "import \"C\"") ||
			strings.Contains(string(b), "//go:build") {
			return nil
		}
		files++
		p, err := buildSrc(t, fset, imp, path, string(b))
		if err != nil || p == nil {
			skipped = append(skipped, path)
			return nil
		}
		built++
		checkPackageDefers(t, p, &corpus)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range skipped {
		t.Logf("not built: %s", s)
	}
	t.Logf("toy: %d functions, %d defers; tests/run: %d of %d programs built, %d functions, %d defers",
		toy.funcs, toy.defers, built, files, corpus.funcs, corpus.defers)
	if built*10 < files*8 || corpus.funcs == 0 {
		t.Errorf("only %d of %d programs of tests/run built: the corpus check covers too little", built, files)
	}
}

