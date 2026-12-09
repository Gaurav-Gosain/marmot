package codegen

import (
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// The marmot unroll directive sits on the line before a for statement:
//
//	//marmot:unroll 4
//	for p := range kc {
//
// and asks LLVM to unroll that loop by the count (llvm.loop.unroll.count on
// the branch back to the loop header). gc ignores the line. Code without
// the directive compiles as before: only files with one are scanned.
//
// SSA has no loop statements, so the back edges are matched to the source:
// each back edge b -> h (h dominates b) has a natural loop, and the
// directive applies when the innermost for statement that contains the
// positions of all instructions of that loop carries it. Phis do not count:
// a lifted variable's phi has the position of its declaration, which can be
// outside the loop.

// maxUnroll is the largest count the directive accepts.
const maxUnroll = 64

// loopStmt is a for or range statement of a file with an unroll directive.
type loopStmt struct {
	pos, end token.Pos
	unroll   int // the directive's count, or 0
}

// scanUnroll records the loop statements of the files of pkg that have a
// //marmot:unroll line, and reports a directive that is malformed or not
// on the line before a for statement as an error of its function.
func (p *Program) scanUnroll(pkg *ssa.Package) {
	for _, f := range p.files[pkg.Pkg] {
		type dir struct {
			pos  token.Pos
			n    int
			err  string
			used bool
		}
		var dirs map[int]*dir // by line
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if c.Text != "//marmot:unroll" && !strings.HasPrefix(c.Text, "//marmot:unroll ") {
					continue
				}
				d := &dir{pos: c.Pos()}
				fs := strings.Fields(c.Text)
				n, err := 0, error(nil)
				if len(fs) == 2 {
					n, err = strconv.Atoi(fs[1])
				}
				if len(fs) != 2 || err != nil || n < 1 || n > maxUnroll {
					d.err = fmt.Sprintf("usage: //marmot:unroll N, with N from 1 to %d", maxUnroll)
				}
				d.n = n
				if dirs == nil {
					dirs = map[int]*dir{}
				}
				dirs[p.fset.Position(c.Pos()).Line] = d
			}
		}
		if dirs == nil {
			continue
		}
		var loops []loopStmt
		ast.Inspect(f, func(n ast.Node) bool {
			var pos token.Pos
			switch s := n.(type) {
			case *ast.ForStmt:
				pos = s.For
			case *ast.RangeStmt:
				pos = s.For
			default:
				return true
			}
			l := loopStmt{pos: n.Pos(), end: n.End()}
			if d := dirs[p.fset.Position(pos).Line-1]; d != nil && d.err == "" {
				l.unroll, d.used = d.n, true
			}
			loops = append(loops, l)
			return true
		})
		if p.loops == nil {
			p.loops = map[*token.File][]loopStmt{}
		}
		p.loops[p.fset.File(f.Pos())] = loops
		for _, d := range dirs {
			if d.err == "" && !d.used {
				d.err = "//marmot:unroll must be on the line before a for statement"
			}
			if d.err != "" {
				p.unrollError(pkg, d.pos, d.err)
			}
		}
	}
}

// unrollError records msg as the directive error of the function declared
// around pos, reported when the function is emitted.
func (p *Program) unrollError(pkg *ssa.Package, pos token.Pos, msg string) {
	for _, fn := range p.byPkg[pkg] {
		decl, ok := fn.Syntax().(*ast.FuncDecl)
		if !ok || pos < decl.Pos() || pos >= decl.End() {
			continue
		}
		d := p.marmotDirs[fn]
		if d == nil {
			d = &marmotDirective{}
			p.marmotDirs[fn] = d
		}
		if d.err == "" {
			d.err = msg
		}
		return
	}
}

// unrollCounts returns, for each block of fn that ends in a back edge of a
// loop with an unroll directive, the directive's count.
func (p *Program) unrollCounts(fn *ssa.Function) map[*ssa.BasicBlock]int {
	if len(p.loops) == 0 || len(fn.Blocks) == 0 || fn.Syntax() == nil {
		return nil
	}
	tf := p.fset.File(fn.Syntax().Pos())
	loops := p.loops[tf]
	if loops == nil {
		return nil
	}
	var counts map[*ssa.BasicBlock]int
	for _, b := range fn.Blocks {
		for _, h := range b.Succs {
			if !h.Dominates(b) {
				continue
			}
			lo, hi := token.NoPos, token.NoPos
			for blk := range naturalLoop(h, b) {
				for _, in := range blk.Instrs {
					if _, ok := in.(*ssa.Phi); ok {
						continue // the position of the variable's declaration
					}
					pos := in.Pos()
					if !pos.IsValid() || p.fset.File(pos) != tf {
						continue
					}
					if !lo.IsValid() || pos < lo {
						lo = pos
					}
					if pos > hi {
						hi = pos
					}
				}
			}
			if !lo.IsValid() {
				continue
			}
			var inner *loopStmt
			for i := range loops {
				l := &loops[i]
				if l.pos <= lo && hi < l.end && (inner == nil || l.pos > inner.pos) {
					inner = l
				}
			}
			if inner != nil && inner.unroll > 0 {
				if counts == nil {
					counts = map[*ssa.BasicBlock]int{}
				}
				counts[b] = inner.unroll
			}
		}
	}
	return counts
}

// naturalLoop returns the blocks of the loop of the back edge b -> h: h and
// the blocks that reach b without passing through h.
func naturalLoop(h, b *ssa.BasicBlock) map[*ssa.BasicBlock]bool {
	in := map[*ssa.BasicBlock]bool{h: true}
	work := []*ssa.BasicBlock{b}
	for len(work) > 0 {
		x := work[len(work)-1]
		work = work[:len(work)-1]
		if in[x] {
			continue
		}
		in[x] = true
		work = append(work, x.Preds...)
	}
	return in
}

// loopAttr is the attribute dictionary of the branch that ends b, with a
// leading space, or "".
func (f *funcGen) loopAttr(b *ssa.BasicBlock) string {
	var parts []string
	if n := f.unroll[b]; n != 0 {
		parts = append(parts, fmt.Sprintf("unroll = #llvm.loop_unroll<count = %d : i32>", n))
	}
	if !f.goForSeen {
		f.goForSeen = true
		if f.m.p.isGoForBody(f.fn) {
			f.goForLatch = goForLatch(f.fn)
		}
	}
	if b == f.goForLatch {
		parts = append(parts, goForAccesses(f.fn))
	}
	if len(parts) == 0 {
		return ""
	}
	return " {loop_annotation = #llvm.loop_annotation<" + strings.Join(parts, ", ") + ">}"
}
