package mgo

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
)

// Format formats a .mgo file as gofmt formats Go. It marks the file
// (mark.go), formats the marked text with goFmt (gofmt or goimports on a
// Go file), and turns the markers back into .mgo syntax: .mgoTry_() into
// ?, switch mgoMatch_(x) into match x, and each marked struct into its
// enum declaration, rebuilt from the formatted fields. A file without .mgo
// constructs formats exactly as goFmt formats it.
func Format(name string, src []byte, goFmt func([]byte) ([]byte, error)) ([]byte, error) {
	m, errs := mark(name, src)
	if errs != nil {
		return nil, errs
	}
	out, err := goFmt(m.text)
	if err != nil {
		return nil, err
	}
	if len(m.segs) == 0 {
		return out, nil
	}
	if out, err = unmarkEnums(name, out); err != nil {
		return nil, err
	}
	out = bytes.ReplaceAll(out, []byte(tryMarker), []byte("?"))
	return unmarkMatches(out), nil
}

// unmarkMatches turns switch mgoMatch_(X) { back into match X {.
func unmarkMatches(src []byte) []byte {
	const mk = "switch mgoMatch_("
	var out []byte
	for {
		i := bytes.Index(src, []byte(mk))
		if i < 0 {
			return append(out, src...)
		}
		// The closing parenthesis of the marker: the last ) before the {
		// that ends the line's header.
		j := i + len(mk)
		depth := 1
		for ; j < len(src) && depth > 0; j++ {
			switch src[j] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			}
		}
		out = append(out, src[:i]...)
		out = append(out, "match "...)
		out = append(out, src[i+len(mk):j-1]...)
		src = src[j:]
	}
}

// unmarkEnums rebuilds every marked enum declaration of the formatted
// text src.
func unmarkEnums(name string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	tf := fset.File(f.Pos())
	off := func(p token.Pos) int { return tf.Offset(p) }
	type repl struct {
		start, end int
		text       string
	}
	var rs []repl
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE || gd.Lparen.IsValid() || len(gd.Specs) != 1 {
			continue
		}
		ts := gd.Specs[0].(*ast.TypeSpec)
		st, ok := ts.Type.(*ast.StructType)
		if !ok || len(st.Fields.List) == 0 || len(st.Fields.List[0].Names) != 1 || st.Fields.List[0].Names[0].Name != "mgoEnum_" {
			continue
		}
		// Comments inside the declaration that belong to no variant would
		// be lost: refuse.
		for _, cg := range f.Comments {
			if cg.Pos() > gd.Pos() && cg.End() < gd.End() && !ownedBy(cg, st.Fields.List[1:]) {
				return nil, fmt.Errorf("%s:%d: marmot fmt cannot place a comment inside enum %s yet; put it before the enum or on a variant", name, fset.Position(cg.Pos()).Line, ts.Name.Name)
			}
		}
		var b strings.Builder
		b.WriteString("enum ")
		b.WriteString(ts.Name.Name)
		if ts.TypeParams != nil {
			b.Write(src[off(ts.TypeParams.Opening) : off(ts.TypeParams.Closing)+1])
		}
		vars := st.Fields.List[1:]
		line := func(p token.Pos) int { return fset.Position(p).Line }
		oneLine := line(st.Fields.Opening) == line(st.Fields.Closing)
		variant := func(fl *ast.Field) string {
			v := fl.Names[0].Name
			pst := fl.Type.(*ast.StructType)
			if len(pst.Fields.List) == 0 && pst.Fields.Closing-pst.Fields.Opening <= 1 {
				return v
			}
			inner := src[off(pst.Fields.Opening)+1 : off(pst.Fields.Closing)]
			if bytes.IndexByte(inner, '\n') < 0 {
				return v + "{" + strings.TrimSpace(string(inner)) + "}"
			}
			return v + "{" + string(inner) + "}"
		}
		if oneLine {
			b.WriteString(" { ")
			for i, fl := range vars {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(variant(fl))
			}
			b.WriteString(" }")
		} else {
			b.WriteString(" {\n")
			for i := 0; i < len(vars); {
				fl := vars[i]
				if fl.Doc != nil {
					for _, c := range fl.Doc.List {
						b.WriteString("\t" + c.Text + "\n")
					}
				}
				b.WriteString("\t" + variant(fl))
				// Variants that share a line keep it, joined by commas.
				j := i + 1
				for j < len(vars) && line(vars[j].Pos()) == line(fl.Pos()) {
					b.WriteString(", " + variant(vars[j]))
					j++
				}
				if c := vars[j-1].Comment; c != nil {
					b.WriteString(" " + strings.TrimSuffix(string(src[off(c.Pos()):off(c.End())]), "\n"))
				}
				b.WriteString("\n")
				i = j
			}
			b.WriteString("}")
		}
		rs = append(rs, repl{off(gd.Pos()), off(gd.End()), b.String()})
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].start < rs[j].start })
	var out []byte
	last := 0
	for _, r := range rs {
		out = append(out, src[last:r.start]...)
		out = append(out, r.text...)
		last = r.end
	}
	return append(out, src[last:]...), nil
}

func ownedBy(cg *ast.CommentGroup, fields []*ast.Field) bool {
	for _, fl := range fields {
		if fl.Doc == cg || fl.Comment == cg {
			return true
		}
	}
	return false
}
