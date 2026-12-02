package mgo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// CodeCImport is the code of a C import the lowering cannot take.
const CodeCImport = "M0410"

// cImport is one import of a C header: import zlib "c:zlib.h?pkg-config=zlib".
type cImport struct {
	name   string // the name the file uses for C names
	header string
	opts   []string // #cgo lines
}

// cImports lowers the C header imports of a file to cgo in the same file:
// the specs go, one import "C" with a preamble of every header and option
// follows the import declarations, and each name.X becomes C.X. The
// preamble adds lines, so a //line comment after it restores the
// numbering. A colon cannot appear in a Go import path, so no .go file has
// a spec of this form.
func (l *lowered) cImports(af *ast.File, tf *token.File) ([]edit, ErrorList) {
	m := l.m
	off := func(p token.Pos) int { return m.orig(tf.Offset(p)) }
	var imps []cImport
	var errs ErrorList
	var eds []edit
	names := map[string]bool{}
	lastImport := -1
	for _, d := range af.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}
		lastImport = off(gd.End())
		for _, s := range gd.Specs {
			is := s.(*ast.ImportSpec)
			path, err := strconv.Unquote(is.Path.Value)
			if err != nil || !strings.HasPrefix(path, "c:") {
				continue
			}
			ci, err := parseCImport(path)
			name := "C"
			if is.Name != nil {
				name = is.Name.Name
			}
			if name == "_" || name == "." {
				err = fmt.Errorf("a C import needs a name, not %s", name)
			}
			if err != nil {
				errs = append(errs, m.errAt(off(is.Path.Pos()), CodeCImport, err.Error()))
				continue
			}
			ci.name = name
			names[name] = true
			imps = append(imps, ci)
			start := off(is.Pos())
			if !gd.Lparen.IsValid() {
				start = off(gd.Pos()) // import zlib "c:zlib.h": the whole declaration goes
			}
			eds = append(eds, edit{start, off(is.End()), ""})
		}
	}
	if len(imps) == 0 || errs != nil {
		return nil, errs
	}
	l.cgo = true
	// The names resolve at file scope only when nothing in the file
	// declares them again: parse with object resolution.
	fset := token.NewFileSet()
	full, err := parser.ParseFile(fset, m.name, m.text, parser.ParseComments)
	if err != nil {
		return nil, nil // pass 2 reported the syntax errors
	}
	ftf := fset.File(full.Pos())
	ast.Inspect(full, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj != nil || !names[id.Name] || id.Name == "C" {
			return true
		}
		o := m.orig(ftf.Offset(id.Pos()))
		eds = append(eds, edit{o, o + len(id.Name), "C"})
		return true
	})
	// The preamble goes at the end of the line of the last import
	// declaration.
	nl := lastImport
	for nl < len(m.src) && m.src[nl] != '\n' {
		nl++
	}
	var pre strings.Builder
	pre.WriteString("\n/*\n")
	seen := map[string]bool{}
	var lines []string
	for _, ci := range imps {
		for _, o := range ci.opts {
			if !seen[o] {
				seen[o] = true
				lines = append(lines, o)
			}
		}
	}
	sort.Strings(lines)
	for _, o := range lines {
		pre.WriteString(o + "\n")
	}
	for _, ci := range imps {
		if !seen[ci.header] {
			seen[ci.header] = true
			fmt.Fprintf(&pre, "#include <%s>\n", ci.header)
		}
	}
	line, _ := m.pos(nl)
	fmt.Fprintf(&pre, "*/\nimport \"C\"\n//line %s:%d:1", base(m.name), line+1)
	if nl == len(m.src) {
		pre.WriteString("\n")
	}
	eds = append(eds, edit{nl, nl, pre.String()})
	return eds, nil
}

// parseCImport reads "c:HEADER?opt=v&opt=v".
func parseCImport(path string) (cImport, error) {
	h, q, _ := strings.Cut(strings.TrimPrefix(path, "c:"), "?")
	if h == "" || strings.ContainsAny(h, "<>\" \n") {
		return cImport{}, fmt.Errorf("bad C header name %q", h)
	}
	ci := cImport{header: h}
	vals, err := url.ParseQuery(q)
	if err != nil {
		return cImport{}, fmt.Errorf("bad C import options %q", q)
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var dir string
		switch k {
		case "pkg-config":
			dir = "pkg-config"
		case "cflags":
			dir = "CFLAGS"
		case "ldflags":
			dir = "LDFLAGS"
		default:
			return cImport{}, fmt.Errorf("unknown C import option %q (want pkg-config, cflags or ldflags)", k)
		}
		for _, v := range vals[k] {
			ci.opts = append(ci.opts, "#cgo "+dir+": "+v)
		}
	}
	return ci, nil
}
