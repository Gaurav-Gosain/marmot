package codegen

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/token"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/go/ssa"
)

// RelativeFilePrefix marks function IDs in ELF PC fragments. Escape a
// literal path in this namespace once, even if it already looks escaped.
// Part zero supplies the real file and line for each function ID.
const RelativeFilePrefix = "/__marmot-rel__/"
const LiteralFilePrefix = RelativeFilePrefix + "file"
const LineBasesHeader = "// marmot line bases "

type LineBase struct {
	File string
	Line int
}

type relativeLoc struct {
	id         string
	start, end token.Pos
	line       int
}

// Line directives may change files or reset the line inside a function.
// Generated code and test helpers can carry their own position constants.
func relativeFile(file *ast.File) bool {
	if ast.IsGenerated(file) {
		return false
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.HasPrefix(comment.Text, "//line ") || strings.HasPrefix(comment.Text, "/*line ") {
				return false
			}
		}
	}
	return true
}

func (p *Program) relativeFiles(pkg *ssa.Package) map[*token.File]bool {
	if !p.opts.RelativeLines || locsOff {
		return nil
	}
	files := make(map[*token.File]bool)
	for _, file := range p.files[pkg.Pkg] {
		tf := p.fset.File(file.Pos())
		if tf != nil && utf8.ValidString(tf.Name()) && !strings.HasSuffix(tf.Name(), "_test.go") && relativeFile(file) {
			files[tf] = true
		}
	}
	return files
}

func (m *moduleGen) userFunction(fn *ssa.Function, files map[*token.File]bool, h *helperSet) {
	syntax := fn.Syntax()
	if syntax != nil && files[m.p.fset.File(syntax.Pos())] {
		// A local type's canonical name includes its line and column.
		localType := false
		ast.Inspect(syntax, func(n ast.Node) bool {
			if _, ok := n.(*ast.TypeSpec); ok {
				localType = true
			}
			return !localType
		})
		if !localType {
			start := m.p.fset.Position(syntax.Pos())
			id := fmt.Sprintf("%s%x.go", RelativeFilePrefix, sha256.Sum256([]byte(m.pkg.Pkg.Path()+"\x00"+m.p.symbol(fn))))
			if h.bases == nil {
				h.bases = make(map[string]LineBase)
			}
			h.bases[id] = LineBase{m.p.locFile(start.Filename), start.Line}
			// A literal and its parent can share a position. A cached
			// suffix belongs to the base under which it was emitted.
			m.setRelative(&relativeLoc{id, syntax.Pos(), syntax.End(), start.Line})
			defer m.setRelative(nil)
		}
	}
	m.function(fn, false)
}

func (m *moduleGen) setRelative(r *relativeLoc) {
	m.relative = r
	m.locLast = token.NoPos
	clear(m.locPos)
}
