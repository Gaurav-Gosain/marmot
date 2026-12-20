package driver

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

// keepGenericInfo cuts the type checker's records of p, a package that
// declares a generic function or type, down to the records of nodes inside
// its generic declarations. dropPkgTypesInfo clears the records of other
// packages once their SSA is built; a package with generics keeps them,
// because the SSA builder builds instances of its generic functions and
// methods from them later, some during code generation (the methods of an
// instance type that only an itab or reflection reaches, through
// MethodValue). Those builds read only the records of the generic body, and
// localTypeArgs reads only the definitions of local types in generic
// bodies. The rest (non-generic bodies, package-level declarations) was
// about 10% of the largest live heap of a cold build (arch-em5). Call it
// once all SSA is built and before code generation starts: nothing else
// reads the records then.
func keepGenericInfo(p *packages.Package) {
	info := p.TypesInfo
	if info == nil || p.Types == nil || !declaresGeneric(p.Types) {
		return
	}
	var spans [][2]token.Pos
	for _, f := range p.Syntax {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Type.TypeParams != nil || genericRecv(d.Recv) {
					spans = append(spans, [2]token.Pos{d.Pos(), d.End()})
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if ts, ok := s.(*ast.TypeSpec); ok && ts.TypeParams != nil {
						spans = append(spans, [2]token.Pos{ts.Pos(), ts.End()})
					}
				}
			}
		}
	}
	slices.SortFunc(spans, func(a, b [2]token.Pos) int { return int(a[0] - b[0]) })
	in := func(n ast.Node) bool {
		pos := n.Pos()
		i, _ := slices.BinarySearchFunc(spans, pos, func(s [2]token.Pos, p token.Pos) int { return int(s[0] - p) })
		// spans[i-1] is the last span that starts at or before pos (or
		// spans[i], when it starts at pos).
		if i < len(spans) && spans[i][0] == pos {
			return true
		}
		return i > 0 && pos < spans[i-1][1]
	}
	*info = types.Info{
		Types:        keep(info.Types, in),
		Instances:    keep(info.Instances, in),
		Defs:         keep(info.Defs, in),
		Uses:         keep(info.Uses, in),
		Implicits:    keep(info.Implicits, in),
		Selections:   keep(info.Selections, in),
		Scopes:       keep(info.Scopes, in),
		FileVersions: info.FileVersions,
	}
}

// keep copies the entries of m whose key is in a generic declaration into a
// new map: a map does not shrink when entries are deleted.
func keep[K interface {
	comparable
	ast.Node
}, V any](m map[K]V, in func(ast.Node) bool) map[K]V {
	if m == nil {
		return nil
	}
	out := map[K]V{}
	for k, v := range m {
		if in(k) {
			out[k] = v
		}
	}
	return out
}

// genericRecv reports whether a method's receiver names a generic type
// (T[P] or *T[P]).
func genericRecv(recv *ast.FieldList) bool {
	if recv == nil || len(recv.List) == 0 {
		return false
	}
	t := recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.ParenExpr:
			t = x.X
			continue
		case *ast.StarExpr:
			t = x.X
			continue
		case *ast.IndexExpr, *ast.IndexListExpr:
			return true
		}
		return false
	}
}
