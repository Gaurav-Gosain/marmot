package pkgdoc

import (
	"bytes"
	"go/ast"
	"go/doc"
	"go/doc/comment"
	"go/format"
	"go/printer"
	"go/token"
	"go/types"
	"html/template"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// declView is one documented declaration: a group of constants or
// variables, a function, a type or a method.
type declView struct {
	ID     string     // anchor
	IDs    []string   // more anchors, for the other names of a group
	UsedBy []usedView // the packages of the site that use it
	// sigs is the signature of each name of a constant or variable group,
	// for the index: one line per name, not the whole group.
	sigs       map[string]string
	Anchors    []string // anchors of interface methods and struct fields: Type.Name
	Kind       string   // const, var, func, type, method
	Name       string
	Recv       string        // the receiver type of a method, such as *Buffer
	Sig        string        // a one-line signature for the index
	SigHTML    template.HTML // Sig, highlighted
	Synopsis   string        // the first sentence of the doc comment
	Code       template.HTML
	Doc        template.HTML
	Src        string // URL of the source line
	SrcLabel   string // file:line
	Deprecated bool
	Examples   []*exampleView

	text string // the declaration as text
	doc  string // the doc comment

	// For types:
	Consts, Vars   []*declView
	Funcs, Methods []*declView
}

// exampleView is one example function.
type exampleView struct {
	ID        string
	Title     string
	For       string // what the example is for: a symbol, or "" for the package
	Doc       template.HTML
	Code      template.HTML
	Text      string // the code as text, for markdown
	Output    string
	HasOutput bool
	Unordered bool
	Runnable  bool          // a complete program can be built from it
	Mgo       template.HTML // the example in .mgo, when it is written in .mgo; Code is the Go it lowers to
	MgoText   string
	// TestPkg is the package of an example in an external test package,
	// such as fmt_test. The example runs as package main, so the names of
	// its types print with main. where its output comment has TestPkg.
	TestPkg string
	Run     string // URL of the example's WASI module, relative to the page
	NoRun   string // why the example cannot run, when examples are built
	Play    string // URL that opens the example in a playground, or ""
	Label   string // the example's name in a list: its symbol and suffix

	play *ast.File // the complete program, or nil
}

// pageGen renders the parts of one package's documentation.
type pageGen struct {
	p *Package
	l *linker
}

// html renders a doc comment as HTML.
func (g *pageGen) html(text string) template.HTML {
	if text == "" {
		return ""
	}
	pr := g.p.Doc.Printer()
	pr.DocLinkURL = g.docLink
	pr.HeadingLevel = 3
	return template.HTML(pr.HTML(g.p.Doc.Parser().Parse(text)))
}

// headings lists the headings of a doc comment with their anchors.
func (g *pageGen) headings(text string) []crumb {
	var out []crumb
	for _, b := range g.p.Doc.Parser().Parse(text).Content {
		if h, ok := b.(*comment.Heading); ok {
			out = append(out, crumb{Name: plainText(h.Text), URL: "#" + h.DefaultID()})
		}
	}
	return out
}

func plainText(ts []comment.Text) string {
	var b strings.Builder
	for _, t := range ts {
		switch t := t.(type) {
		case comment.Plain:
			b.WriteString(string(t))
		case comment.Italic:
			b.WriteString(string(t))
		case *comment.Link:
			b.WriteString(plainText(t.Text))
		case *comment.DocLink:
			b.WriteString(plainText(t.Text))
		}
	}
	return b.String()
}

// markdown renders a doc comment as markdown, with headings at level.
func (g *pageGen) markdown(text string, level int) string {
	if text == "" {
		return ""
	}
	pr := g.p.Doc.Printer()
	pr.DocLinkURL = g.docLink
	pr.HeadingLevel = level
	return string(pr.Markdown(g.p.Doc.Parser().Parse(text)))
}

func (g *pageGen) docLink(link *comment.DocLink) string {
	path := link.ImportPath
	if path == "" {
		path = g.p.Path
	}
	// A doc comment can name a symbol that its package does not declare
	// (a typo, or a name of another GOOS): link the package instead, or
	// nothing within the package itself.
	if q := g.l.site.byPath[path]; q != nil && link.Name != "" {
		id := link.Name
		if link.Recv != "" {
			id = link.Recv + "." + id
		}
		if !q.anchors()[id] {
			if q == g.p {
				return ""
			}
			return g.l.pkgURL(path)
		}
	}
	return g.l.symURL(path, link.Recv, link.Name)
}

// declText prints a declaration without its doc comment and body, and
// returns its identifiers in the order they are printed.
func (g *pageGen) declText(d ast.Decl) ([]byte, []*ast.Ident) {
	var n ast.Node
	switch d := d.(type) {
	case *ast.FuncDecl:
		c := *d
		c.Doc, c.Body = nil, nil
		n = &c
	case *ast.GenDecl:
		c := *d
		c.Doc = nil
		n = &c
	default:
		return nil, nil
	}
	var node any = n
	if f := g.p.fileOf(d.Pos()); f != nil {
		node = &printer.CommentedNode{Node: n, Comments: f.Comments}
	}
	var buf bytes.Buffer
	cfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 4}
	if err := cfg.Fprint(&buf, g.p.Fset, node); err != nil {
		return nil, nil
	}
	// Filtered specs leave blank lines before the closing parenthesis.
	text := blankBeforeParen.ReplaceAll(buf.Bytes(), []byte("\n)"))
	var ids []*ast.Ident
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			ids = append(ids, id)
		}
		return true
	})
	return text, ids
}

var blankBeforeParen = regexp.MustCompile(`\n[ \t]*\n\)`)

// decl renders a declaration as linked, highlighted HTML.
func (g *pageGen) decl(d ast.Decl) template.HTML {
	src, ids := g.declText(d)
	bad := false
	return template.HTML(highlight(src, func(i, _ int, name string) (string, string) {
		if bad || i >= len(ids) || ids[i].Name != name {
			bad = true // the printer and the tree disagree: stop linking
			return "", ""
		}
		pos := ids[i].Pos()
		obj := g.p.objs[pos]
		if g.p.defs[pos] {
			if declared(obj) {
				return "", "d"
			}
			return "", ""
		}
		return g.l.objURL(obj, false), ""
	}, false))
}

// oneLine is a declaration's text on one line, for the index.
func oneLine(src []byte) string {
	s := strings.Join(strings.Fields(string(src)), " ")
	s = strings.ReplaceAll(s, "( ", "(")
	s = strings.ReplaceAll(s, ", )", ")")
	return s
}

func (g *pageGen) src(pos token.Pos) (string, string) {
	u := g.l.srcURL(g.p, pos)
	if u == "" {
		return "", ""
	}
	at := g.p.Fset.Position(pos)
	return u, filepath.Base(at.Filename) + ":" + strconv.Itoa(at.Line)
}

func deprecated(text string) bool {
	return strings.HasPrefix(text, "Deprecated: ") || strings.Contains(text, "\nDeprecated: ")
}

func (g *pageGen) values(vs []*doc.Value, kind string) []*declView {
	var out []*declView
	for _, v := range vs {
		if len(v.Names) == 0 {
			continue
		}
		dv := &declView{
			ID:         v.Names[0],
			IDs:        v.Names[1:],
			Kind:       kind,
			Name:       strings.Join(v.Names, ", "),
			Code:       g.decl(v.Decl),
			Doc:        g.html(v.Doc),
			Deprecated: deprecated(v.Doc),
			doc:        v.Doc,
		}
		txt, _ := g.declText(v.Decl)
		dv.text = string(txt)
		if len(v.Names) == 1 {
			dv.Sig = kind + " " + v.Names[0]
		} else {
			dv.Sig = kind + " (" + strings.Join(v.Names, ", ") + ")"
		}
		dv.sigs = map[string]string{}
		for _, s := range v.Decl.Specs {
			vs, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typ := ""
			if vs.Type != nil {
				typ = " " + types.ExprString(vs.Type)
			}
			for _, n := range vs.Names {
				dv.sigs[n.Name] = kind + " " + n.Name + typ
			}
		}
		dv.Src, dv.SrcLabel = g.src(v.Decl.Pos())
		out = append(out, dv)
	}
	return out
}

func (g *pageGen) funcs(fs []*doc.Func, kind string) []*declView {
	var out []*declView
	for _, f := range fs {
		dv := &declView{
			ID:         f.Name,
			Kind:       kind,
			Name:       f.Name,
			Code:       g.decl(f.Decl),
			Doc:        g.html(f.Doc),
			Deprecated: deprecated(f.Doc),
			doc:        f.Doc,
		}
		if f.Recv != "" {
			dv.Recv = f.Recv
			base := strings.TrimPrefix(f.Recv, "*")
			if i := strings.IndexByte(base, '['); i >= 0 {
				base = base[:i]
			}
			dv.ID = base + "." + f.Name
		}
		txt, _ := g.declText(f.Decl)
		dv.Sig = oneLine(txt)
		dv.text = string(txt)
		dv.Synopsis = g.p.Doc.Synopsis(f.Doc)
		named := false
		dv.SigHTML = template.HTML(highlight([]byte(dv.Sig), func(_, _ int, name string) (string, string) {
			if name == f.Name && !named {
				named = true
				return "", "d"
			}
			return "", ""
		}, false))
		dv.Src, dv.SrcLabel = g.src(f.Decl.Pos())
		dv.Examples = g.examples(f.Examples, dv.ID)
		out = append(out, dv)
	}
	return out
}

func (g *pageGen) types(ts []*doc.Type) []*declView {
	var out []*declView
	for _, t := range ts {
		dv := &declView{
			ID:         t.Name,
			Kind:       "type",
			Name:       t.Name,
			Sig:        "type " + t.Name,
			SigHTML:    template.HTML(`<span class="k">type</span> <span class="d">` + template.HTMLEscapeString(t.Name) + `</span>`),
			Code:       g.decl(t.Decl),
			Doc:        g.html(t.Doc),
			Deprecated: deprecated(t.Doc),
			Consts:     g.values(t.Consts, "const"),
			Vars:       g.values(t.Vars, "var"),
			Funcs:      g.funcs(t.Funcs, "func"),
			Methods:    g.funcs(t.Methods, "method"),
			doc:        t.Doc,
		}
		txt, _ := g.declText(t.Decl)
		dv.text = string(txt)
		dv.Src, dv.SrcLabel = g.src(t.Decl.Pos())
		dv.Examples = g.examples(t.Examples, t.Name)
		dv.Anchors = memberAnchors(g.p.Types.Scope().Lookup(t.Name))
		out = append(out, dv)
	}
	return out
}

// memberAnchors are the anchors of the exported methods of an interface
// type and the exported fields of a struct type, which doc links such as
// [io.Writer.Write] name.
func memberAnchors(obj types.Object) []string {
	tn, ok := obj.(*types.TypeName)
	if !ok {
		return nil
	}
	var out []string
	switch u := tn.Type().Underlying().(type) {
	case *types.Interface:
		for i := range u.NumMethods() {
			if m := u.Method(i); m.Exported() {
				out = append(out, tn.Name()+"."+m.Name())
			}
		}
	case *types.Struct:
		for i := range u.NumFields() {
			if f := u.Field(i); f.Exported() {
				out = append(out, tn.Name()+"."+f.Name())
			}
		}
	}
	return out
}

// examples renders examples. owner is the anchor of what they belong to,
// or "" for the package.
func (g *pageGen) examples(exs []*doc.Example, owner string) []*exampleView {
	var out []*exampleView
	for _, ex := range exs {
		id := "example-" + ex.Name
		if ex.Name == "" || strings.HasPrefix(ex.Name, "_") {
			id = "example-package" + ex.Name
		}
		title := "Example"
		if ex.Suffix != "" {
			title += " (" + ex.Suffix + ")"
		}
		text := exampleText(g.p.Fset, ex)
		var mgoText string
		if ms := g.p.mgo[g.p.Fset.File(ex.Code.Pos()).Name()]; ms != nil {
			mgoText = ms.exampleText(g.p.Fset, ex)
		}
		ev := &exampleView{
			ID:        id,
			Title:     title,
			For:       owner,
			Doc:       g.html(ex.Doc),
			Code:      template.HTML(highlight([]byte(text), nil, false)),
			Text:      text,
			Output:    ex.Output,
			HasOutput: ex.Output != "" || ex.EmptyOutput,
			Unordered: ex.Unordered,
			Runnable:  ex.Play != nil,
			play:      ex.Play,
		}
		if pn := g.p.testPkg[g.p.Fset.File(ex.Code.Pos()).Name()]; strings.HasSuffix(pn, "_test") {
			ev.TestPkg = pn
		}
		ev.Label = owner
		if ev.Label == "" {
			ev.Label = "Package"
		}
		if ex.Suffix != "" {
			ev.Label += " (" + ex.Suffix + ")"
		}
		if mgoText != "" {
			ev.MgoText = mgoText
			ev.Mgo = template.HTML(highlightMgo([]byte(mgoText)))
		}
		out = append(out, ev)
	}
	return out
}

// exampleText is an example's body without braces, indentation or its
// output comment.
func exampleText(fset *token.FileSet, ex *doc.Example) string {
	var buf bytes.Buffer
	var comments []*ast.CommentGroup
	for _, c := range ex.Comments {
		if !lowering(c) {
			comments = append(comments, c)
		}
	}
	var node any = &printer.CommentedNode{Node: ex.Code, Comments: comments}
	if f, ok := ex.Code.(*ast.File); ok {
		// A whole-file example prints the comments of its file.
		nf := *f
		nf.Comments = nil
		for _, c := range f.Comments {
			if !lowering(c) {
				nf.Comments = append(nf.Comments, c)
			}
		}
		if nf.Doc != nil && lowering(nf.Doc) {
			nf.Doc = nil
		}
		node = &nf
	}
	if err := format.Node(&buf, fset, node); err != nil {
		return ""
	}
	s := buf.String()
	if _, ok := ex.Code.(*ast.BlockStmt); !ok {
		return s
	}
	s = strings.TrimSpace(s)
	return exampleBody(strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}"))
}

// lowering reports whether c is a comment that the .mgo lowering adds: a
// line directive or the generated-code header.
func lowering(c *ast.CommentGroup) bool {
	for _, x := range c.List {
		t := x.Text
		if strings.HasPrefix(t, "//line ") || strings.HasPrefix(t, "/*line ") || strings.HasPrefix(t, "// Code generated by marmot gen") {
			return true
		}
	}
	return false
}

// exampleText is the example as written in the .mgo file: the body of the
// example function, or the whole file for a whole-file example.
func (m *mgoSource) exampleText(fset *token.FileSet, ex *doc.Example) string {
	switch c := ex.Code.(type) {
	case *ast.File:
		return string(m.src)
	case *ast.BlockStmt:
		tf := fset.File(c.Pos())
		lo, hi := m.sm.ToMgo(tf.Offset(c.Lbrace)+1), m.sm.ToMgo(tf.Offset(c.Rbrace))
		if lo < 0 || hi > len(m.src) || lo > hi {
			return ""
		}
		return exampleBody(string(m.src[lo:hi]))
	}
	return ""
}

// exampleBody is the body of an example function without its braces:
// one level of indentation less, and without the output comment.
func exampleBody(s string) string {
	var lines []string
	for _, line := range strings.Split(strings.Trim(s, "\n"), "\n") {
		line = strings.TrimPrefix(line, "\t")
		low := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(low, "// output:") || strings.HasPrefix(low, "// unordered output:") {
			if !strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, " ") {
				break
			}
		}
		lines = append(lines, line)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n \t") + "\n"
}
