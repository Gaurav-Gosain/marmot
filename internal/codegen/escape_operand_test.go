package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// The same closure value in each operand position of a call, defer and go statement: a
// leak check must look at every operand, not stop at the first one it recognizes. The class
// of bug: callLeaksF returned "no leak" for the callee position before it looked at the
// arguments, so h(h) put h on the stack (tests/run/core/closure_selfarg.go).
const operandSrc = `package p

type F func(F)

var keep F

func use(f F) { keep = f }

func calleeOnly(n int)      { h := F(func(x F) { _ = n }); h(nil) }
func argOnly(n int)         { h := F(func(x F) { _ = n }); use(h) }
func calleeAndArg(n int)    { h := F(func(x F) { keep = x; _ = n }); h(h) }
func argTwice(n int)        { h := F(func(x F) { _ = n }); g := F(func(x F) {}); g(h) }
func deferCallee(n int)     { h := F(func(x F) { _ = n }); defer h(nil) }
func deferCalleeArg(n int)  { h := F(func(x F) { keep = x; _ = n }); defer h(h) }
func goCallee(n int)        { h := F(func(x F) { _ = n }); go h(nil) }
func builtinArg(n int)      { h := F(func(x F) { _ = n }); println(h == nil) }
`

func TestEscapeEachOperand(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", operandSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: importer.Default()}, fset,
		types.NewPackage("p", ""), []*ast.File{f}, ssa.SanityCheckFunctions)
	if err != nil {
		t.Fatal(err)
	}
	saveS, saveE := optEscSummary, optEscapeExt
	defer func() { optEscSummary, optEscapeExt = saveS, saveE }()
	for _, summaries := range []bool{false, true} {
		// The same answers with callee summaries and the extended rules off and on.
		optEscSummary, optEscapeExt = summaries, summaries
		checkOperands(t, pkg, summaries)
	}
}

func checkOperands(t *testing.T, pkg *ssa.Package, summaries bool) {
	p := &Program{prog: pkg.Prog}
	p.opts.Sizes = types.SizesFor("gc", "amd64")
	for name, stack := range map[string]bool{
		"calleeOnly":     true,
		"argOnly":        false,
		"calleeAndArg":   false,
		"argTwice":       false,
		"deferCallee":    true,
		"deferCalleeArg": false,
		"goCallee":       false,
		"builtinArg":     true,
	} {
		fn := pkg.Func(name)
		var mc *ssa.MakeClosure
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.MakeClosure); ok && mc == nil {
					mc = x
				}
			}
		}
		if mc == nil {
			t.Fatalf("%s: no closure", name)
		}
		if got := p.stackAllocs(fn)[mc]; got != stack {
			t.Errorf("%s (summaries %v): closure on the stack = %v, want %v", name, summaries, got, stack)
		}
	}
}
