package mgo

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strings"
	"unicode"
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
	if out, err = unmarkEnums(name, out, enumLayouts(name, m.text)); err != nil {
		return nil, err
	}
	out = bytes.ReplaceAll(out, []byte(tryMarker), []byte("?"))
	out = unmarkLabels(out)
	out = unmarkKernels(out, kernelNames(src, m.kernels))
	return unmarkMatches(out), nil
}

// labelMarks are the statements that mark.go writes as a labeled Go
// statement, and the .mgo word that goes back before each. gofmt puts a
// label on its own line, one indent to the left of the statement.
var labelMarks = []struct {
	re   *regexp.Regexp
	word string
}{
	{regexp.MustCompile("(?m)^[ \t]*" + regexp.QuoteMeta(goForMarker) + "\n([ \t]*)for\\b"), "${1}go for"},
	{regexp.MustCompile("(?m)^[ \t]*" + regexp.QuoteMeta(sharedMarker) + "\n([ \t]*)var\\b"), "${1}shared var"},
}

// unmarkLabels turns the go for and shared var markers back into .mgo.
func unmarkLabels(src []byte) []byte {
	for _, lm := range labelMarks {
		src = lm.re.ReplaceAll(src, []byte(lm.word))
	}
	return src
}

// kernelNames reads the name of each kernel func from the source, at the
// offsets of their func keywords.
func kernelNames(src []byte, offs []int) map[string]bool {
	names := map[string]bool{}
	for _, off := range offs {
		rest := bytes.TrimLeft(src[off+len("func"):], " \t")
		n := 0
		for n < len(rest) && (rest[n] == '_' || unicode.IsLetter(rune(rest[n])) || unicode.IsDigit(rune(rest[n])) || rest[n] >= 0x80) {
			n++
		}
		names[string(rest[:n])] = true
	}
	return names
}

// unmarkKernels puts kernel back before the top-level func of each kernel:
// mark.go removes the word, and gofmt starts a top-level func at the start
// of a line.
func unmarkKernels(src []byte, names map[string]bool) []byte {
	if len(names) == 0 {
		return src
	}
	lines := bytes.SplitAfter(src, []byte("\n"))
	for i, l := range lines {
		if !bytes.HasPrefix(l, []byte("func ")) {
			continue
		}
		rest := l[len("func "):]
		n := bytes.IndexAny(rest, "([ ")
		if n > 0 && names[string(rest[:n])] {
			lines[i] = append([]byte("kernel "), l...)
		}
	}
	return bytes.Join(lines, nil)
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

// enumLayout is how an enum was written: on one line, and for each variant
// whether it shares the line of the variant before it (a comma).
type enumLayout struct {
	oneLine bool
	joined  []bool
	short   []bool // the payload of the variant is on one line
}

// enumLayouts reads the layout of each enum, in order, from the marked
// text before formatting: gofmt may split variants that share a line.
func enumLayouts(name string, text []byte) []enumLayout {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, text, 0)
	if err != nil {
		return nil
	}
	tf := fset.File(f.Pos())
	var out []enumLayout
	for _, st := range enumStructs(f) {
		l := enumLayout{oneLine: tf.Line(st.Fields.Opening) == tf.Line(st.Fields.Closing)}
		vars := st.Fields.List[1:]
		for i, fl := range vars {
			j := false
			if i > 0 {
				between := text[tf.Offset(vars[i-1].End()):tf.Offset(fl.Pos())]
				j = !bytes.ContainsRune(between, '\n')
			}
			l.joined = append(l.joined, j)
			pst, _ := fl.Type.(*ast.StructType)
			l.short = append(l.short, pst != nil && tf.Line(pst.Fields.Opening) == tf.Line(pst.Fields.Closing))
		}
		out = append(out, l)
	}
	return out
}

// enumStructs returns the marked enum structs of f, in order.
func enumStructs(f *ast.File) []*ast.StructType {
	var out []*ast.StructType
	for _, d := range f.Decls {
		if st := enumStruct(d); st != nil {
			out = append(out, st)
		}
	}
	return out
}

func enumStruct(d ast.Decl) *ast.StructType {
	gd, ok := d.(*ast.GenDecl)
	if !ok || gd.Tok != token.TYPE || gd.Lparen.IsValid() || len(gd.Specs) != 1 {
		return nil
	}
	st, ok := gd.Specs[0].(*ast.TypeSpec).Type.(*ast.StructType)
	if !ok || len(st.Fields.List) == 0 || len(st.Fields.List[0].Names) != 1 || st.Fields.List[0].Names[0].Name != "mgoEnum_" {
		return nil
	}
	return st
}

// unmarkEnums rebuilds every marked enum declaration of the formatted
// text src, with the layouts of the original.
func unmarkEnums(name string, src []byte, layouts []enumLayout) ([]byte, error) {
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
	n := 0
	for _, d := range f.Decls {
		st := enumStruct(d)
		if st == nil {
			continue
		}
		gd := d.(*ast.GenDecl)
		ts := gd.Specs[0].(*ast.TypeSpec)
		var lay enumLayout
		if n < len(layouts) {
			lay = layouts[n]
		}
		n++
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
		oneLine := lay.oneLine
		joined := func(i int) bool { return i < len(lay.joined) && lay.joined[i] }
		short := func(i int) bool { return i < len(lay.short) && lay.short[i] }
		variant := func(i int) string {
			fl := vars[i]
			v := fl.Names[0].Name
			pst := fl.Type.(*ast.StructType)
			if len(pst.Fields.List) == 0 && pst.Fields.Closing-pst.Fields.Opening <= 1 {
				return v
			}
			inner := src[off(pst.Fields.Opening)+1 : off(pst.Fields.Closing)]
			if bytes.IndexByte(inner, '\n') < 0 {
				return v + "{" + strings.TrimSpace(string(inner)) + "}"
			}
			// gofmt puts a struct with more than one field on several
			// lines. A payload written on one line stays on one line,
			// its fields joined by semicolons, unless it has comments.
			if short(i) && !hasComment(f, pst) {
				fs := make([]string, len(pst.Fields.List))
				for k, fd := range pst.Fields.List {
					var names []string
					for _, n := range fd.Names {
						names = append(names, n.Name)
					}
					s := string(src[off(fd.Type.Pos()):off(fd.Type.End())])
					if len(names) > 0 {
						s = strings.Join(names, ", ") + " " + s
					}
					if fd.Tag != nil {
						s += " " + fd.Tag.Value
					}
					fs[k] = s
				}
				return v + "{" + strings.Join(fs, "; ") + "}"
			}
			return v + "{" + string(inner) + "}"
		}
		if oneLine {
			b.WriteString(" { ")
			for i := range vars {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(variant(i))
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
				b.WriteString("\t" + variant(i))
				// Variants that share a line keep it, joined by commas.
				j := i + 1
				for j < len(vars) && joined(j) {
					b.WriteString(", " + variant(j))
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

// hasComment reports whether a comment of f lies inside the struct type.
func hasComment(f *ast.File, st *ast.StructType) bool {
	for _, cg := range f.Comments {
		if cg.Pos() > st.Pos() && cg.End() < st.End() {
			return true
		}
	}
	return false
}

func ownedBy(cg *ast.CommentGroup, fields []*ast.Field) bool {
	for _, fl := range fields {
		if fl.Doc == cg || fl.Comment == cg {
			return true
		}
	}
	return false
}
