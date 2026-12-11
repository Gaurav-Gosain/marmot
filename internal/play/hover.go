package play

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

// Hovers are the identifiers of one file with what an editor shows when the pointer rests on
// them: the object's declaration (types.ObjectString) and, for an object of the package with a
// doc comment, the comment's first paragraph. Each span is [line, col, endCol, text]: 1-based
// byte columns, endCol exclusive, text an index into Texts (a text is stored once).
type Hovers struct {
	Texts []string `json:"texts"`
	Spans [][4]int `json:"spans"`
}

// maxHover bounds one hover text (a struct type's declaration can be long).
const maxHover = 600

// hoverInfo collects the hovers of file, which info describes.
func hoverInfo(fset *token.FileSet, file *ast.File, info *types.Info, pkg *types.Package) *Hovers {
	h := &Hovers{Texts: []string{}, Spans: [][4]int{}}
	idx := map[string]int{}
	docs := docComments(file, info)
	qual := func(q *types.Package) string {
		if q == pkg {
			return ""
		}
		return q.Name()
	}
	ast.Inspect(file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || id.Name == "_" {
			return true
		}
		obj := info.Defs[id]
		if obj == nil {
			obj = info.Uses[id]
		}
		if obj == nil {
			return true
		}
		text := describe(obj, qual)
		if d := docs[obj]; d != "" {
			text += "\n\n" + d
		}
		i, ok := idx[text]
		if !ok {
			i = len(h.Texts)
			idx[text] = i
			h.Texts = append(h.Texts, text)
		}
		p := fset.Position(id.Pos())
		h.Spans = append(h.Spans, [4]int{p.Line, p.Column, p.Column + len(id.Name), i})
		return true
	})
	return h
}

// describe is the declaration of obj as hover text.
func describe(obj types.Object, qual types.Qualifier) string {
	var s string
	switch o := obj.(type) {
	case *types.PkgName:
		s = "package " + o.Imported().Name() + " (\"" + o.Imported().Path() + "\")"
	case *types.Builtin:
		s = "builtin " + o.Name()
	case *types.Nil:
		s = "nil: the zero value of pointers, slices, maps, channels, functions and interfaces"
	default:
		s = types.ObjectString(obj, qual)
		if v, ok := obj.(*types.Var); ok && !v.IsField() && v.Parent() != nil && v.Parent() != v.Pkg().Scope() {
			s = strings.Replace(s, "var ", "var (local) ", 1)
		}
	}
	if len(s) > maxHover {
		s = s[:maxHover] + "…"
	}
	return s
}

// docComments maps the objects file declares to the first paragraph of their doc comments.
func docComments(file *ast.File, info *types.Info) map[types.Object]string {
	out := map[types.Object]string{}
	put := func(id *ast.Ident, g ...*ast.CommentGroup) {
		for _, c := range g {
			if c == nil {
				continue
			}
			if obj := info.Defs[id]; obj != nil {
				text := strings.TrimSpace(c.Text())
				if i := strings.Index(text, "\n\n"); i >= 0 {
					text = text[:i]
				}
				out[obj] = strings.ReplaceAll(text, "\n", " ")
			}
			return
		}
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			put(d.Name, d.Doc)
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					put(sp.Name, sp.Doc, d.Doc)
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						put(n, sp.Doc, sp.Comment, d.Doc)
					}
				}
			}
		}
	}
	return out
}

// Completion is one candidate for the word at the cursor.
type Completion struct {
	Label  string `json:"label"`
	Kind   string `json:"kind"` // func, method, var, field, const, type, package, keyword
	Detail string `json:"detail,omitempty"`
}

// maxCompletions bounds an answer.
const maxCompletions = 300

var keywords = []string{"break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough",
	"for", "func", "go", "goto", "if", "import", "interface", "map", "package", "range", "return", "select",
	"struct", "switch", "type", "var"}

var reWordEnd = regexp.MustCompile(`[\pL_][\pL\pN_]*$`)

// completeAt answers a completion at byte offset off of src (file's source): after a dot,
// the fields and methods of the expression before it or the exported names of a package;
// else the names in scope at the cursor and the keywords. Only names that start with the
// word before the cursor are kept.
func completeAt(fset *token.FileSet, file *ast.File, info *types.Info, pkg *types.Package, src []byte, off int) []Completion {
	if off < 0 || off > len(src) {
		return nil
	}
	before := src[:off]
	word := string(reWordEnd.Find(before))
	start := off - len(word)
	tf := fset.File(file.Pos())
	if tf == nil {
		return nil
	}
	qual := func(q *types.Package) string {
		if q == pkg {
			return ""
		}
		return q.Name()
	}
	var out []Completion
	seen := map[string]bool{}
	add := func(c Completion) {
		if seen[c.Label] || !strings.HasPrefix(c.Label, word) || c.Label == "_" {
			return
		}
		seen[c.Label] = true
		out = append(out, c)
	}
	if start > 0 && src[start-1] == '.' {
		dot := tf.Pos(start - 1)
		var sel *ast.SelectorExpr
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.X.End() == dot {
				sel = s
				return false
			}
			return sel == nil
		})
		if sel == nil {
			return nil
		}
		if id, ok := sel.X.(*ast.Ident); ok {
			if pn, ok := info.Uses[id].(*types.PkgName); ok {
				sc := pn.Imported().Scope()
				for _, n := range sc.Names() {
					if o := sc.Lookup(n); o.Exported() {
						add(Completion{Label: n, Kind: kindOf(o), Detail: detailOf(o, qual)})
					}
				}
				return sorted(out)
			}
		}
		tv, ok := info.Types[sel.X]
		if !ok || tv.Type == nil {
			return nil
		}
		for _, m := range typeutil.IntuitiveMethodSet(tv.Type, nil) {
			o := m.Obj()
			if o.Exported() || o.Pkg() == pkg {
				add(Completion{Label: o.Name(), Kind: "method", Detail: detailOf(o, qual)})
			}
		}
		fieldsOf(tv.Type, pkg, 0, func(f *types.Var) {
			add(Completion{Label: f.Name(), Kind: "field", Detail: types.TypeString(f.Type(), qual)})
		})
		return sorted(out)
	}
	pos := tf.Pos(off)
	for s := pkg.Scope().Innermost(pos); s != nil; s = s.Parent() {
		local := s != pkg.Scope() && s != types.Universe && s.Parent() != types.Universe
		for _, n := range s.Names() {
			o := s.Lookup(n)
			if local && o.Pos() >= pos {
				continue // declared at or after the cursor
			}
			add(Completion{Label: n, Kind: kindOf(o), Detail: detailOf(o, qual)})
		}
	}
	for _, k := range keywords {
		add(Completion{Label: k, Kind: "keyword"})
	}
	return sorted(out)
}

// fieldsOf calls f for the fields of t's struct (through a pointer), and of its embedded
// structs, to depth 3.
func fieldsOf(t types.Type, pkg *types.Package, depth int, f func(*types.Var)) {
	if depth > 3 {
		return
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i := range st.NumFields() {
		v := st.Field(i)
		if v.Exported() || v.Pkg() == pkg {
			f(v)
		}
		if v.Embedded() {
			fieldsOf(v.Type(), pkg, depth+1, f)
		}
	}
}

func kindOf(o types.Object) string {
	switch o := o.(type) {
	case *types.Func:
		if o.Type().(*types.Signature).Recv() != nil {
			return "method"
		}
		return "func"
	case *types.Var:
		if o.IsField() {
			return "field"
		}
		return "var"
	case *types.Const:
		return "const"
	case *types.TypeName:
		return "type"
	case *types.PkgName:
		return "package"
	case *types.Builtin:
		return "func"
	}
	return "var"
}

func detailOf(o types.Object, qual types.Qualifier) string {
	switch o := o.(type) {
	case *types.PkgName:
		return o.Imported().Path()
	case *types.Builtin, *types.Nil:
		return ""
	case *types.TypeName:
		return types.TypeString(o.Type().Underlying(), qual)
	}
	return types.TypeString(o.Type(), qual)
}

func sorted(c []Completion) []Completion {
	sort.SliceStable(c, func(i, j int) bool { return c[i].Label < c[j].Label })
	if len(c) > maxCompletions {
		c = c[:maxCompletions]
	}
	return c
}

// Complete answers a completion request for src at line:col (1-based; col counts bytes) as
// main.go of package main. The code at the cursor is usually unfinished, so main.go is not
// loaded as it is: the imports are loaded as the compile service loads them (frontEnd: from
// export data), through a stub main.go that only imports them, and main.go is then type
// checked here, as far as it goes, against them.
func Complete(root, src string, line, col int, frontEnd bool) ([]Completion, error) {
	off, ok := offsetOf(src, line, col)
	if !ok {
		return nil, fmt.Errorf("position %d:%d is outside the file", line, col)
	}
	fset := token.NewFileSet()
	file, _ := parser.ParseFile(fset, "main.go", src, parser.AllErrors|parser.ParseComments)
	if file == nil {
		return nil, fmt.Errorf("main.go does not parse")
	}
	var paths []string
	for _, im := range file.Imports {
		if p, err := strconv.Unquote(im.Path.Value); err == nil && p != "C" && p != "unsafe" {
			paths = append(paths, p)
		}
	}
	imported, err := loadImports(root, paths, frontEnd, false, "")
	if err != nil && len(paths) > 0 {
		// an import that does not load (one being typed): complete without the imports
		imported, err = map[string]*types.Package{}, nil
	}
	if err != nil {
		return nil, err
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Scopes: map[ast.Node]*types.Scope{}}
	conf := types.Config{
		Importer: importerFunc(func(path string) (*types.Package, error) {
			if path == "unsafe" {
				return types.Unsafe, nil
			}
			if p := imported[path]; p != nil {
				return p, nil
			}
			return nil, fmt.Errorf("%s not loaded", path)
		}),
		Error: func(error) {}, // unfinished code: check as far as it goes
	}
	pkg, _ := conf.Check("play", fset, []*ast.File{file}, info)
	return completeAt(fset, file, info, pkg, []byte(src), off), nil
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// loadImports loads the packages of paths through a stub package main that imports each of
// them for its side effects only, and returns them by path.
func loadImports(root string, paths []string, frontEnd, web bool, userMod string) (map[string]*types.Package, error) {
	out, _, err := loadImportsChecked(root, paths, frontEnd, web, userMod)
	return out, err
}

// loadImportsChecked is loadImports, and the load errors of each import. go/packages gives
// an import that does not load a placeholder package with errors and no objects: a caller
// that needs the types (the .mgo type pass) must not take it for the package.
func loadImportsChecked(root string, paths []string, frontEnd, web bool, userMod string) (map[string]*types.Package, map[string]error, error) {
	var b strings.Builder
	b.WriteString("package main\n\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "import _ %q\n", p)
	}
	b.WriteString("\nfunc main() {}\n")
	files := map[string][]byte{"main.go": []byte(b.String())}
	// The go.mod is the one the compile writes (frontGoMod): the host packages (vec, web) map
	// to the root. Without it, the front end's workspace has the go.mod of the last compile,
	// or none, and a host package does not load. A program with modules of its own keeps
	// the go.mod its compile wrote when the caller does not have the user's go.mod.
	web = web || slices.ContainsFunc(paths, func(p string) bool { return p == hostWeb || strings.HasPrefix(p, hostWeb+"/") })
	host := slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, loader.MarmotModule+"/") })
	third := slices.ContainsFunc(paths, func(p string) bool {
		return strings.Contains(strings.Split(p, "/")[0], ".") && !strings.HasPrefix(p, loader.MarmotModule+"/")
	})
	var gomod []byte
	var err error
	if !third || userMod != "" {
		if gomod, err = frontGoMod(web || host, root, userMod); err != nil {
			return nil, nil, err
		}
	}
	var dir string
	if frontEnd {
		dir, err = frontWorkspace(files, gomod)
	} else {
		dir, err = workspace(files)
		defer func() { _ = os.RemoveAll(dir) }()
	}
	if err != nil {
		return nil, nil, err
	}
	cfg := loaderConfig(root, dir, frontEnd, web)
	cfg.TypesOnly = true
	lp, err := loader.Load(cfg)
	if err != nil {
		return nil, nil, err
	}
	out, bad := map[string]*types.Package{}, map[string]error{}
	for _, p := range lp.Packages {
		if p.Name != "main" {
			continue
		}
		for path, d := range p.Imports {
			if d.Types != nil {
				out[path] = d.Types
			}
			if len(d.Errors) > 0 {
				bad[path] = d.Errors[0]
			}
		}
		for _, e := range p.Errors {
			return out, bad, e
		}
	}
	return out, bad, nil
}

// fileNamed is the syntax of p's file with base name name, or nil. The loader does not ask
// for CompiledGoFiles, so the name comes from the file set.
func fileNamed(p *packages.Package, name string) *ast.File {
	for _, f := range p.Syntax {
		if tf := p.Fset.File(f.Pos()); tf != nil && filepath.Base(tf.Name()) == name {
			return f
		}
	}
	return nil
}

// offsetOf is the byte offset of line:col in src.
func offsetOf(src string, line, col int) (int, bool) {
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	off += col - 1
	return off, col >= 1 && off <= len(src)
}
