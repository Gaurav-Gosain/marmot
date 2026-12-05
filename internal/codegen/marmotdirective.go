package codegen

import (
	"go/ast"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// The marmot directives change how one function compiles. Code without them
// compiles as before.
//
//	//marmot:fastmath contract,reassoc
//
// lets LLVM relax the floating point rules in the function: contract fuses
// a multiplication and an addition into one FMA (the Go spec allows this),
// and reassoc reorders additions and multiplications (outside Go's rules:
// the last bits of a result may differ from gc's, and loops that sum floats
// vectorize). The flags apply to the float operations of the function and
// of its function literals, and in optimized builds also to the code
// inlined into it (the backend reads the "marmot-fastmath" attribute).
//
//	//marmot:target x86-64-v3 [x86-64-v4]
//
// compiles the function also for those x86-64 levels. The backend makes one
// copy of the function per level, and the function picks a copy at each
// call from the CPU level that the runtime reads at startup, else runs the
// baseline code: no path reaches an instruction the CPU lacks. A build
// for a CPU at or above a level (GOAMD64=v3) needs no copy for it. On other
// architectures the directive does nothing.
//
// Both directives sit in the doc comment of a function declaration with a
// body. gc ignores them, so the same source builds with go build.

// marmotDirective is what the //marmot: lines of one function ask for.
type marmotDirective struct {
	fastmath []string // flags in canonical order: contract, reassoc
	targets  []string // x86-64 levels, ascending
	err      string   // a usage error, reported when the function is emitted
}

var (
	fastmathFlags = []string{"contract", "reassoc"}
	targetLevels  = []string{"x86-64-v3", "x86-64-v4"}
)

// parseMarmotDirective records a //marmot:fastmath or //marmot:target line
// of fn. It reports whether the line was one of them.
func (p *Program) parseMarmotDirective(fn *ssa.Function, text string) bool {
	fs := strings.Fields(text)
	var known []string
	switch fs[0] {
	case "//marmot:fastmath":
		known = fastmathFlags
	case "//marmot:target":
		known = targetLevels
	default:
		return false
	}
	d := p.marmotDirs[fn]
	if d == nil {
		d = &marmotDirective{}
		p.marmotDirs[fn] = d
	}
	var got []string
	for _, f := range fs[1:] {
		for w := range strings.SplitSeq(f, ",") {
			if w == "" {
				continue
			}
			if !slices.Contains(known, w) {
				d.err = fs[0] + ": unknown " + map[bool]string{true: "flag", false: "level"}[fs[0] == "//marmot:fastmath"] +
					" " + w + " (known: " + strings.Join(known, ", ") + ")"
				return true
			}
			got = append(got, w)
		}
	}
	if len(got) == 0 {
		d.err = "usage: " + fs[0] + " " + strings.Join(known, ",")
		return true
	}
	// Canonical order, no repeats: the attribute text is part of the IR.
	var out []string
	for _, k := range known {
		if slices.Contains(got, k) {
			out = append(out, k)
		}
	}
	if fs[0] == "//marmot:fastmath" {
		d.fastmath = out
	} else {
		d.targets = out
	}
	return true
}

// checkMarmotDirectives reports a usage error of fn's //marmot: lines, and
// a directive on a function without a body.
func (m *moduleGen) checkMarmotDirectives(fn *ssa.Function) bool {
	d := m.p.marmotDirs[fn]
	if d == nil {
		return true
	}
	if d.err != "" {
		m.errorf(m.p.errorf(fn.Pos(), "%s", d.err))
		return false
	}
	if len(fn.Blocks) == 0 {
		pos := fn.Pos()
		if decl, ok := fn.Syntax().(*ast.FuncDecl); ok {
			pos = decl.Pos()
		}
		m.errorf(m.p.errorf(pos, "//marmot:fastmath and //marmot:target need a function body"))
		return false
	}
	return true
}

// marmotDirectiveOf returns the directive that applies to fn: its own, its
// generic origin's, or for a function literal the enclosing function's.
func (p *Program) marmotDirectiveOf(fn *ssa.Function) *marmotDirective {
	for fn != nil {
		if d := p.marmotDirs[fn]; d != nil {
			return d
		}
		if o := fn.Origin(); o != nil {
			if d := p.marmotDirs[o]; d != nil {
				return d
			}
		}
		fn = fn.Parent()
	}
	return nil
}

// fastmathAttr is the attribute dictionary that the float operations of the
// function get, with a leading space, or "".
func (f *funcGen) fastmathAttr() string {
	if f.fmDone {
		return f.fmText
	}
	f.fmDone = true
	if f.fn == nil || len(f.m.p.marmotDirs) == 0 {
		return ""
	}
	if d := f.m.p.marmotDirectiveOf(f.fn); d != nil && len(d.fastmath) > 0 {
		f.fmText = " {fastmathFlags = #llvm.fastmath<" + strings.Join(d.fastmath, ", ") + ">}"
	}
	return f.fmText
}

// marmotPassthrough returns the backend attributes of fn's directives.
func (p *Program) marmotPassthrough(fn *ssa.Function) []string {
	if len(p.marmotDirs) == 0 {
		return nil
	}
	d := p.marmotDirectiveOf(fn)
	if d == nil {
		return nil
	}
	var pass []string
	if len(d.fastmath) > 0 {
		pass = append(pass, `["marmot-fastmath", "`+strings.Join(d.fastmath, ",")+`"]`)
	}
	// Only the declared function gets copies: its literals run at the
	// level of their caller, or are inlined into a copy.
	if own := p.marmotDirs[fn]; own != nil && len(own.targets) > 0 && p.opts.GOARCH == "amd64" {
		pass = append(pass, `["marmot-target", "`+strings.Join(own.targets, ",")+`"]`)
	} else if o := fn.Origin(); o != nil && p.opts.GOARCH == "amd64" {
		if od := p.marmotDirs[o]; od != nil && len(od.targets) > 0 {
			pass = append(pass, `["marmot-target", "`+strings.Join(od.targets, ",")+`"]`)
		}
	}
	return pass
}
