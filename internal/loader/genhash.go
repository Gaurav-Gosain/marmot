package loader

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/printer"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// genHash is pkgMeta.GenHash: what code that other packages compile from
// this package's generic code can depend on. A dependent's module holds
// the instances it uses of the package's generic functions and methods;
// their code reads the generic bodies, and through them the declarations
// of the names they use. In separate compilation an instance may not look
// into the body of a non-generic function (codegen sameUnit: a function
// with an owner is opaque to shared code), so those bodies are left out,
// and a body edit there no longer rebuilds every dependent.
//
// The hash covers, position and comment free:
//   - the bodies of generic functions and of methods of generic types;
//   - every package-level declaration otherwise, exported or not: types,
//     constants, variables with their values, and function signatures;
//   - every compiler directive (//go:noinline, //go:linkname, //go:embed,
//     ...) with the declaration it is attached to, and the cgo preamble:
//     they change what a caller compiles;
//   - for generic functions, the adjusted file and line of each token
//     (lines): instances carry the lines of the generic body.
//
// Files are taken in name order so that the hash does not depend on how
// the package was listed.
func genHash(fset *token.FileSet, files []*ast.File) string {
	type named struct {
		name string
		f    *ast.File
	}
	fs := make([]named, 0, len(files))
	for _, f := range files {
		fs = append(fs, named{fset.Position(f.Package).Filename, f})
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].name < fs[j].name })
	h := sha256.New()
	h.Write([]byte("gen v1\n"))
	for _, nf := range fs {
		f := nf.f
		h.Write([]byte("file\n"))
		// Directives that stand alone (//go:linkname may be anywhere,
		// //go:build), in file order.
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if isDirective(c.Text) {
					h.Write([]byte("dir " + c.Text + "\n"))
				}
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok == token.IMPORT {
					for _, s := range d.Specs {
						is := s.(*ast.ImportSpec)
						// A file can rebind a name without changing its dependencies.
						name := ""
						if is.Name != nil {
							name = is.Name.Name
						}
						h.Write([]byte("import " + name + " " + is.Path.Value + "\n"))
						if p, _ := strconv.Unquote(is.Path.Value); p == "C" && d.Doc != nil {
							h.Write([]byte("cgo " + d.Doc.Text() + "\n"))
						}
					}
					continue
				}
				c := *d // a copy: the syntax is shared with the rest of the build
				c.Doc = nil
				h.Write([]byte(directives(d.Doc) + nodeText(fset, &c) + "\n"))
			case *ast.FuncDecl:
				c := *d
				c.Doc = nil
				if !isGenericFunc(d) {
					c.Body = nil
				} else {
					h.Write([]byte(lines(fset, d)))
				}
				h.Write([]byte(directives(d.Doc) + nodeText(fset, &c) + "\n"))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// lines records where a generic function's code sits: the adjusted file
// and the line of every token of the declaration. Instances carry these
// lines (pcln, runtime.Caller, panics), so a line added above the
// function, a line break inside it or a move to another file must change
// the hash, though the code does not change.
func lines(fset *token.FileSet, d *ast.FuncDecl) string {
	var b strings.Builder
	// Keep ordinary file names independent of the checkout directory.
	// A line directive can switch to a different path with the same base.
	physical := fset.PositionFor(d.Pos(), false).Filename
	b.WriteString("at " + strconv.Quote(filepath.Base(physical)))
	last := physical
	write := func(pos token.Pos) {
		if !pos.IsValid() {
			return
		}
		p := fset.Position(pos)
		if p.Filename != last {
			b.WriteString(" file " + strconv.Quote(p.Filename))
			last = p.Filename
		}
		b.WriteString(" " + strconv.Itoa(p.Line))
	}
	// SSA also uses positions inside nodes, such as CallExpr.Lparen.
	// Inspect visits child nodes. Visit each node's own token.Pos fields
	// regardless of their names, plus its computed end position.
	posType := reflect.TypeFor[token.Pos]()
	ast.Inspect(d, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		v := reflect.ValueOf(n).Elem()
		for i := range v.NumField() {
			if field := v.Field(i); field.Type() == posType {
				write(token.Pos(field.Int()))
			}
		}
		write(n.End())
		return true
	})
	b.WriteString("\n")
	return b.String()
}

func isDirective(text string) bool {
	return strings.HasPrefix(text, "//go:") || strings.HasPrefix(text, "//export ") || strings.HasPrefix(text, "//line ")
}

// directives are the directive lines of a declaration's doc comment.
func directives(doc *ast.CommentGroup) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range doc.List {
		if isDirective(c.Text) {
			b.WriteString(c.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// Keep the printer's spacing. Collapsing whitespace after printing would
// also collapse spaces and newlines inside string literals.
func nodeText(fset *token.FileSet, n ast.Node) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, n); err != nil {
		return "unprintable"
	}
	return b.String()
}

// isGenericFunc reports whether d is a generic function or a method of a
// generic type.
func isGenericFunc(d *ast.FuncDecl) bool {
	if d.Type.TypeParams != nil && len(d.Type.TypeParams.List) > 0 {
		return true
	}
	if d.Recv == nil || len(d.Recv.List) != 1 {
		return false
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if p, ok := t.(*ast.ParenExpr); ok {
		t = p.X
	}
	switch t.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return true
	}
	return false
}
