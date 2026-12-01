package codegen

// region_verify_test.go: ties verify/lean/Region.lean (confined, init_inv) to region.go. For
// every function regionCloneable accepts, and every call site confinedTo accepts, the test
// rebuilds the model's view on its own: the instruction kinds (ralloc, alloc, derive, load,
// store, pure, ncall, sink), the sets C (may hold a region pointer: region allocations, closed
// under derive and under loads) and M (surely points into a region object: region allocations
// and addresses derived from them, never a loaded value), and checks the rule of the theorem:
// a name of C is stored only into a cell addressed by a name of M, never sunk, and passed only
// to calls whose parameter does not escape (the ncall contract, trusted: it is the escape
// summary the pass reads) and whose result holds no pointers unless that call is itself a
// region allocation. At a call site it also checks the last-use assumption the theorem leaves
// to the pass: every use of a name of C is in the call's block, at or before the instruction
// after which the region is freed. It shares no code with the pass beyond the two decisions.
// Mutants: a function that stores a region pointer into a global, the counterexample of
// verify/testdata/progs/regionstore.go, and a free before the last use, are each rejected.
//
// The last-use check covers the uses of names of C. A value computed from a region pointer
// that is not in C (a uintptr or unsafe.Pointer conversion, a Phi, an interface) is a use of
// kind sink here, so it is rejected; the theorem's last-use assumption depends on that.
//
// The Program: the decisions read p.opts.Sizes, p.opts.Separate (false here, a whole-program
// build: sameUnit is then true for every callee), and their own caches (escMu, regions, deep);
// p.owner only with Separate. The test builds that Program with marmot's sizes for amd64.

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

	"github.com/Gaurav-Gosain/marmot/internal/target"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const regionVerifySrc = `package p

type T struct {
	l, r *T
	v    int
}

var g *T

func mk(v int) *T { return &T{v: v} }

func tree(d int) *T {
	if d == 0 {
		return nil
	}
	t := &T{v: d}
	t.l = tree(d - 1)
	t.r = tree(d - 1)
	return t
}

func pair(a, b int) *T {
	t := &T{v: a}
	t.l = mk(b)
	return t
}

func sum(t *T) int {
	if t == nil {
		return 0
	}
	return t.v + sum(t.l) + sum(t.r)
}

func use1() int  { t := tree(3); return sum(t) }
func use2() bool { p := pair(1, 2); return p.l != nil }
func use3() int  { p := pair(3, 4); q := p.l; return q.v + p.v }
func use4() bool { p := pair(5, 6); return p.l.l == nil }

func leak() *T { t := &T{}; g = t; return t }
func useLeak() int { return leak().v }
`

func rvPtr(p *Program, t types.Type) bool { return len(ptrWords(t, p.opts.Sizes)) > 0 }

// rvKinds counts the uses of names of C by model kind, over the toy and the corpus
var rvKinds = map[string]int{}

// rvSets: C and M of the model from the roots, by the model's own steps
func rvSets(p *Program, roots []ssa.Value) (c, m map[ssa.Value]bool) {
	c, m = map[ssa.Value]bool{}, map[ssa.Value]bool{}
	work := append([]ssa.Value(nil), roots...)
	for _, r := range roots {
		c[r], m[r] = true, true
	}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		for _, r := range *v.Referrers() {
			var d ssa.Value
			derive := false
			switch x := r.(type) {
			case *ssa.FieldAddr:
				d, derive = x, true
			case *ssa.IndexAddr:
				if _, ok := x.X.Type().Underlying().(*types.Pointer); ok {
					d, derive = x, true
				}
			case *ssa.UnOp:
				if x.Op == token.MUL && rvPtr(p, x.Type()) {
					d = x // load: in C, never in M
				}
			case *ssa.BinOp:
				if x.Op == token.ADD && isString(x.Type()) {
					d = x // may return an operand: in C
				}
			}
			if d == nil {
				continue
			}
			if derive && m[v] && !m[d] {
				m[d] = true
				work = append(work, d) // M grew: its derived addresses are rechecked
			}
			if !c[d] {
				c[d] = true
				work = append(work, d)
			}
		}
	}
	return c, m
}

// rvUses checks every use of a name of C by the model's rule. inBlock and maxPos, when set,
// are the call site's block and the last allowed position (the free).
func rvUses(p *Program, fn *ssa.Function, c, m map[ssa.Value]bool, isRalloc func(*ssa.Call) bool,
	callee bool, inBlock *ssa.BasicBlock, maxPos int) []string {
	var bad []string
	pos := map[ssa.Instruction]int{}
	if inBlock != nil {
		for i, in := range inBlock.Instrs {
			pos[in] = i
		}
	}
	for v := range c {
		for _, r := range *v.Referrers() {
			if _, ok := r.(*ssa.DebugRef); ok {
				continue
			}
			where := fmt.Sprintf("%s: %s (%s)", fn, r, v.Name())
			if inBlock != nil {
				i, ok := pos[r]
				if !ok {
					bad = append(bad, where+": a use of the region outside the call's block")
					continue
				}
				if i > maxPos {
					bad = append(bad, fmt.Sprintf("%s: a use at %d after the free at %d", where, i, maxPos))
				}
			}
			switch x := r.(type) {
			case *ssa.FieldAddr:
				rvKinds["derive"]++
			case *ssa.IndexAddr:
				rvKinds["derive"]++
				if _, ok := x.X.Type().Underlying().(*types.Pointer); !ok {
					bad = append(bad, where+": sink (an element address of a slice of the region)")
				}
			case *ssa.UnOp:
				rvKinds["load"]++
				if x.Op != token.MUL {
					bad = append(bad, where+": sink")
				}
			case *ssa.BinOp: // compare (pure), or string + (derive)
				rvKinds["pure"]++
			case *ssa.Store:
				if x.Val == v {
					rvKinds["store into M"]++
				}
				if x.Val == v && !m[x.Addr] {
					bad = append(bad, where+": a region pointer stored into a cell outside the region objects")
				}
			case *ssa.Return:
				rvKinds["return"]++
				if !callee {
					bad = append(bad, where+": sink (returned from the caller)")
				}
			case *ssa.Call:
				if x.Call.IsInvoke() || x.Call.StaticCallee() == nil {
					bad = append(bad, where+": sink (a dynamic call)")
					continue
				}
				f := x.Call.StaticCallee()
				rvKinds["ncall"]++
				for k, a := range x.Call.Args {
					if a == v && p.deepParamEscapes(f, k) {
						bad = append(bad, where+": sink (an escaping parameter)")
					}
				}
				if rvPtr(p, x.Type()) && !isRalloc(x) {
					bad = append(bad, where+": sink (a call that returns a pointer may return the argument)")
				}
			default:
				bad = append(bad, where+": sink")
			}
		}
	}
	return bad
}

// rvCallee: the model for a function said to be region cloneable
func rvCallee(p *Program, fn *ssa.Function, cloneable func(*ssa.Function) bool) []string {
	isRalloc := func(c *ssa.Call) bool {
		f := c.Call.StaticCallee()
		return f != nil && !c.Call.IsInvoke() && rvPtr(p, c.Type()) && (f == fn || cloneable(f))
	}
	var roots []ssa.Value
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Alloc:
				if x.Heap {
					roots = append(roots, x)
					rvKinds["ralloc"]++
				}
			case *ssa.Call:
				if isRalloc(x) {
					roots = append(roots, x)
					rvKinds["ralloc (call)"]++
				}
			}
		}
	}
	c, m := rvSets(p, roots)
	return rvUses(p, fn, c, m, isRalloc, true, nil, 0)
}

// rvSite: the model at a call site whose region is freed after last
func rvSite(p *Program, call *ssa.Call, last ssa.Instruction) []string {
	b := call.Block()
	maxPos := -1
	for i, in := range b.Instrs {
		if in == last {
			maxPos = i
		}
	}
	if maxPos < 0 {
		return []string{fmt.Sprintf("%s: the free is not in the call's block", call.Parent())}
	}
	c, m := rvSets(p, []ssa.Value{call})
	return rvUses(p, call.Parent(), c, m, func(*ssa.Call) bool { return false }, false, b, maxPos)
}

type rvCount struct{ funcs, sites int }

func rvPackage(t *testing.T, p *Program, pkg *ssa.Package, n *rvCount, names map[string]bool) {
	for fn := range ssautil.AllFunctions(pkg.Prog) {
		origin := fn
		if o := fn.Origin(); o != nil {
			origin = o
		}
		if origin.Pkg != pkg || fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
			continue // other packages; generic bodies (only their instances are compiled)
		}
		if p.regionCloneable(fn) {
			n.funcs++
			names[fn.Name()] = true
			for _, b := range rvCallee(p, fn, p.regionCloneable) {
				t.Error(b)
			}
		}
		for _, b := range fn.Blocks {
			for idx, in := range b.Instrs {
				call, ok := in.(*ssa.Call)
				if !ok || call.Call.IsInvoke() {
					continue
				}
				callee := p.calleeFor(fn, &call.Call)
				if callee == nil || callee == fn || !p.regionCloneable(callee) {
					continue
				}
				if last, ok := confinedTo(p, call, b, idx); ok {
					n.sites++
					names["site:"+fn.Name()] = true
					for _, e := range rvSite(p, call, last) {
						t.Error(e)
					}
				}
			}
		}
	}
}

func rvBuild(fset *token.FileSet, imp types.Importer, name, src string) (*ssa.Package, error) {
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: imp, Error: func(error) {}}, fset,
		types.NewPackage(f.Name.Name, ""), []*ast.File{f}, ssa.InstantiateGenerics|ssa.SanityCheckFunctions)
	return pkg, err
}

func rvProgram(pkg *ssa.Package) *Program {
	p := &Program{prog: pkg.Prog}
	p.opts.Sizes = target.Sizes("amd64")
	return p
}

func TestRegionConfined(t *testing.T) {
	save := optRegions
	defer func() { optRegions = save }()
	optRegions = true
	fset := token.NewFileSet()
	pkg, err := rvBuild(fset, importer.Default(), "p.go", regionVerifySrc)
	if err != nil {
		t.Fatal(err)
	}
	p := rvProgram(pkg)
	var toy rvCount
	names := map[string]bool{}
	rvPackage(t, p, pkg, &toy, names)
	for _, want := range []string{"mk", "tree", "pair", "site:use1", "site:use2", "site:use3"} {
		if !names[want] {
			t.Errorf("the toy has no %s: the check does not cover it (have %v)", want, names)
		}
	}
	if names["leak"] {
		t.Error("leak is region cloneable")
	}

	// Mutants. leak said cloneable; a free before the last use.
	if bad := rvCallee(p, pkg.Func("leak"), p.regionCloneable); len(bad) == 0 {
		t.Error("a region pointer stored into a global is not rejected")
	}
	use3 := pkg.Func("use3")
	for _, b := range use3.Blocks {
		for idx, in := range b.Instrs {
			if call, ok := in.(*ssa.Call); ok && call.Call.StaticCallee() == pkg.Func("pair") {
				last, ok := confinedTo(p, call, b, idx)
				if !ok {
					t.Fatal("use3: the pair call is not confined")
				}
				if last == b.Instrs[idx] {
					t.Error("use3: confinedTo frees the region right after the call, before the uses of q")
				}
				if bad := rvSite(p, call, b.Instrs[idx]); len(bad) == 0 {
					t.Error("a free right after the call, before the last use, is not rejected")
				}
			}
		}
	}

	// The counterexample program: build stores a pointer loaded out of the region graph's
	// heap neighbour into it; said cloneable, the model rejects it.
	root := filepath.Join("..", "..")
	imp := importer.ForCompiler(fset, "source", nil)
	if src, err := os.ReadFile(filepath.Join(root, "verify", "testdata", "progs", "regionstore.go")); err == nil {
		rp, err := rvBuild(fset, imp, "regionstore.go", string(src))
		if err != nil {
			t.Fatal(err)
		}
		pr := rvProgram(rp)
		if pr.regionCloneable(rp.Func("build")) {
			t.Error("regionstore.go: build is region cloneable")
		}
		if bad := rvCallee(pr, rp.Func("build"), func(*ssa.Function) bool { return false }); len(bad) == 0 {
			t.Error("regionstore.go: the store of a region pointer through a loaded pointer is not rejected")
		}
	} else {
		t.Fatal(err)
	}

	// Every program of tests/run and verify/testdata/progs, type-checked from source.
	var corpus rvCount
	files, built := 0, 0
	var skipped []string
	for _, dir := range []string{filepath.Join(root, "tests", "run"), filepath.Join(root, "verify", "testdata", "progs")} {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(b), "import \"C\"") || strings.Contains(string(b), "//go:build") {
				return nil
			}
			files++
			rp, err := rvBuild(fset, imp, path, string(b))
			if err != nil || rp == nil {
				skipped = append(skipped, path)
				return nil
			}
			built++
			rvPackage(t, rvProgram(rp), rp, &corpus, map[string]bool{})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(skipped) > 20 {
		skipped = append(skipped[:20], "...")
	}
	t.Logf("toy: %d cloneable functions, %d region call sites; corpus: %d of %d programs built, %d functions, %d sites; not built: %v",
		toy.funcs, toy.sites, built, files, corpus.funcs, corpus.sites, skipped)
	t.Logf("uses of names of C by kind: %v", rvKinds)
	for _, k := range []string{"ralloc", "ralloc (call)", "derive", "load", "store into M", "pure", "ncall", "return"} {
		if rvKinds[k] == 0 {
			t.Errorf("no use of kind %s: the check does not exercise it", k)
		}
	}
	if built*10 < files*8 || corpus.funcs == 0 {
		t.Errorf("only %d of %d programs built, %d cloneable functions: the corpus check covers too little", built, files, corpus.funcs)
	}
}
