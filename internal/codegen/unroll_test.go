package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const unrollSrc = `package p

func one(n int) (s int) {
	//marmot:unroll 4
	for i := range n {
		s += i
	}
	return
}

func inner(a [][]int) (s int) {
	for _, r := range a {
		//marmot:unroll 2
		for j := 0; j < len(r); j++ {
			s += r[j]
		}
	}
	return
}

func outer(a [][]int) (s int) {
	//marmot:unroll 3
	for _, r := range a {
		for j := 0; j < len(r); j++ {
			s += r[j]
		}
	}
	return
}

func cond(a []int) (s int) {
	//marmot:unroll 8
	for len(a) > 0 {
		s += a[0]
		a = a[1:]
	}
	return
}

func lit(n int) func() int {
	return func() (s int) {
		//marmot:unroll 5
		for i := range n {
			s += i * i
		}
		return
	}
}

func none(n int) (s int) {
	for i := range n {
		s += i
	}
	return
}

func zero(n int) (s int) {
	//marmot:unroll 0
	for i := range n {
		s += i
	}
	return
}

func notLoop(n int) int {
	//marmot:unroll 4
	n++
	return n
}
`

// TestUnrollCounts checks which back edges get a //marmot:unroll count: the
// loop under the directive, not a loop around it or inside it.
func TestUnrollCounts(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", unrollSrc, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: importer.Default()}, fset,
		types.NewPackage("p", ""), []*ast.File{f}, ssa.SanityCheckFunctions)
	if err != nil {
		t.Fatal(err)
	}
	p := &Program{
		fset:       fset,
		files:      map[*types.Package][]*ast.File{pkg.Pkg: {f}},
		byPkg:      map[*ssa.Package][]*ssa.Function{},
		marmotDirs: map[*ssa.Function]*marmotDirective{},
	}
	fns := map[string]*ssa.Function{}
	for _, m := range pkg.Members {
		if fn, ok := m.(*ssa.Function); ok && fn.Name() != "init" {
			p.byPkg[pkg] = append(p.byPkg[pkg], fn)
			fns[fn.Name()] = fn
			for _, a := range fn.AnonFuncs {
				fns[fn.Name()+".lit"] = a
			}
		}
	}
	p.scanUnroll(pkg)
	// The count and the comment of the loop header of each annotated back
	// edge. A range over an int enters its body from the entry block and
	// from the increment block, so the body block is the header.
	want := map[string][]string{
		"one":     {"4 rangeint.body"},
		"inner":   {"2 for.loop"},
		"outer":   {"3 rangeindex.loop"},
		"cond":    {"8 for.loop"},
		"lit.lit": {"5 rangeint.body"},
		"none":    nil,
		"zero":    nil,
		"notLoop": nil,
	}
	for name, w := range want {
		fn := fns[name]
		if fn == nil {
			t.Fatalf("%s: no function", name)
		}
		var got []string
		for b, n := range p.unrollCounts(fn) {
			for _, h := range b.Succs {
				if h.Dominates(b) {
					got = append(got, strconv.Itoa(n)+" "+h.Comment)
				}
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, w) {
			t.Errorf("%s: back edges %q, want %q", name, got, w)
		}
	}
	for name, msg := range map[string]string{
		"zero":    "usage: //marmot:unroll N, with N from 1 to 64",
		"notLoop": "//marmot:unroll must be on the line before a for statement",
	} {
		d := p.marmotDirs[fns[name]]
		if d == nil || d.err != msg {
			t.Errorf("%s: error %v, want %q", name, d, msg)
		}
	}
	if d := p.marmotDirs[fns["one"]]; d != nil {
		t.Errorf("one: directive error %q", d.err)
	}
}
