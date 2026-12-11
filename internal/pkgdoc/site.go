package pkgdoc

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"go/token"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

//go:embed assets
var assets embed.FS

var tmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"join":     strings.Join,
	"names":    indexNames,
	"relpath":  relPath,
	"slashwbr": slashWbr,
}).ParseFS(assets, "assets/*.tmpl"))

// Options control the generated site.
type Options struct {
	Out   string // output directory
	Title string // site title; default "Go packages"
	// GoVersion names the Go release of the standard library, such as go1.27.4.
	GoVersion string

	// Build, when set, compiles the examples that are complete programs to
	// WebAssembly, so the page can run them. Run holds the files that run
	// them in the browser (run-worker.js and wasi.js).
	Build    Builder
	Run      fs.FS
	BuildID  string // names the builder in the cache key, such as its version
	CacheDir string // keeps built examples between runs; "" for none
	Jobs     int    // examples built at a time; 0 means 4
	// ExamplesFor, when set, selects the packages whose examples Build
	// compiles. nil selects every package.
	ExamplesFor func(*Package) bool

	// PlayURL, when set, names a playground page that opens a Go program
	// from its fragment: #src= holds the program, compressed with raw
	// DEFLATE and encoded as unpadded base64url. An example that is a
	// complete program links to it when PlayFor accepts each package
	// outside the standard library that it imports. A nil PlayFor accepts
	// none.
	PlayURL string
	PlayFor func(*Package) bool
}

type site struct {
	pkgs   []*Package
	byPath map[string]*Package
	opt    Options
	used   usedBy
}

// Generate writes the documentation site for pkgs to opt.Out.
func Generate(pkgs []*Package, opt Options) error {
	if opt.Title == "" {
		opt.Title = "Go packages"
	}
	s := &site{pkgs: pkgs, byPath: map[string]*Package{}, opt: opt}
	for _, p := range pkgs {
		s.byPath[p.Path] = p
	}
	s.used = uses(pkgs)
	if err := s.static(); err != nil {
		return err
	}
	var idx []jsonPackage
	var full strings.Builder
	for _, p := range pkgs {
		jp, md, err := s.pkg(p)
		if err != nil {
			return fmt.Errorf("%s: %v", p.Path, err)
		}
		idx = append(idx, jp)
		full.WriteString(md)
		full.WriteString("\n")
	}
	if err := s.home(); err != nil {
		return err
	}
	if err := s.write("llms.txt", []byte(s.llms())); err != nil {
		return err
	}
	for _, m := range s.modules() {
		if m.Path == "std" {
			continue
		}
		if err := s.write(m.Path+"/llms.txt", []byte(s.moduleLLMs(m))); err != nil {
			return err
		}
	}
	if err := s.write("llms-full.txt", []byte(full.String())); err != nil {
		return err
	}
	// Compact: the index of a large site must stay small enough for static
	// hosts with a size limit per file.
	j, err := json.Marshal(jsonIndex{Generator: "marmot doc", Go: opt.GoVersion, Packages: idx})
	if err != nil {
		return err
	}
	if err := s.write("index.json", append(j, '\n')); err != nil {
		return err
	}
	return s.write("_static/search-index.js", searchIndex(idx))
}

func (s *site) write(name string, data []byte) error {
	p := filepath.Join(s.opt.Out, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// static writes the style sheet, the script and the fonts.
func (s *site) static() error {
	if s.opt.Run != nil {
		if err := s.runFiles("run-worker.js", map[string]bool{}); err != nil {
			return err
		}
	}
	return fs.WalkDir(assets, "assets", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(name, ".tmpl") {
			return err
		}
		b, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		return s.write("_static/"+strings.TrimPrefix(name, "assets/"), b)
	})
}

// crumb is one step of the breadcrumb.
type crumb struct{ Name, URL string }

// pageData is what the page templates see.
type pageData struct {
	Root, Title, Description string
	SiteTitle                string
	GoVersion                string
	Runs                     bool // examples have Run buttons
	Crumbs                   []crumb
	MD                       string // the markdown form of the page

	Pkg                *Package
	IsCommand          bool
	Overview           template.HTML
	Headings           []crumb // headings of the overview
	PkgExamples        []*exampleView
	Usage              *exampleView // the first package example written in .mgo, shown first
	AllExamples        []*exampleView
	TopExamples        []*exampleView // AllExamples without Usage: the Examples section near the top
	Consts, Vars       []*declView
	Funcs, Types       []*declView
	Files              []crumb
	Imports, Importers []crumb

	// Source pages:
	File string
	Code template.HTML

	// The home page:
	Modules []moduleView
}

type moduleView struct {
	Path, Version string
	Pkgs          []*Package
	Rel           map[string]string
}

func (s *site) crumbs(root, pkgPath string) []crumb {
	var out []crumb
	parts := strings.Split(pkgPath, "/")
	for i, p := range parts {
		c := crumb{Name: p}
		if q := strings.Join(parts[:i+1], "/"); s.byPath[q] != nil {
			c.URL = root + q + "/index.html"
		}
		out = append(out, c)
	}
	return out
}

func (s *site) render(name string, d *pageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, d); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *site) pkg(p *Package) (jsonPackage, string, error) {
	root := relRoot(p.Path)
	g := &pageGen{p: p, l: &linker{site: s, pkg: p, root: root, here: true}}
	d := &pageData{
		Root:        root,
		Title:       p.Path + " - " + s.opt.Title,
		Description: p.Synopsis,
		SiteTitle:   s.opt.Title,
		GoVersion:   s.opt.GoVersion,
		Crumbs:      s.crumbs(root, p.Path),
		MD:          "pkg.md",
		Pkg:         p,
		IsCommand:   p.Name == "main",
		Overview:    g.html(p.Doc.Doc),
		Headings:    g.headings(p.Doc.Doc),
		PkgExamples: g.examples(p.Doc.Examples, ""),
		Consts:      g.values(p.Doc.Consts, "const"),
		Vars:        g.values(p.Doc.Vars, "var"),
		Funcs:       g.funcs(p.Doc.Funcs, "func"),
		Types:       g.types(p.Doc.Types),
	}
	runs := s.opt.Build != nil && (s.opt.ExamplesFor == nil || s.opt.ExamplesFor(p))
	d.Runs = runs
	attach := func(v *declView) {
		v.UsedBy = s.used.list(g.l, p.Path, append([]string{v.ID}, v.IDs...)...)
	}
	for _, vs := range [][]*declView{d.Consts, d.Vars, d.Funcs, d.Types} {
		for _, v := range vs {
			attach(v)
		}
	}
	for _, t := range d.Types {
		for _, vs := range [][]*declView{t.Consts, t.Vars, t.Funcs, t.Methods} {
			for _, v := range vs {
				attach(v)
			}
		}
	}
	for i, ex := range d.PkgExamples {
		if ex.Mgo != "" {
			d.Usage = ex
			d.PkgExamples = slices.Delete(slices.Clone(d.PkgExamples), i, i+1)
			break
		}
	}
	if d.Usage != nil {
		d.AllExamples = append(d.AllExamples, d.Usage)
	}
	d.AllExamples = append(d.AllExamples, d.PkgExamples...)
	for _, f := range d.Funcs {
		d.AllExamples = append(d.AllExamples, f.Examples...)
	}
	for _, t := range d.Types {
		d.AllExamples = append(d.AllExamples, t.Examples...)
		for _, f := range append(append([]*declView{}, t.Funcs...), t.Methods...) {
			d.AllExamples = append(d.AllExamples, f.Examples...)
		}
	}
	if runs {
		if err := s.buildExamples(p, d.AllExamples); err != nil {
			return jsonPackage{}, "", err
		}
	}
	for _, ex := range d.AllExamples {
		ex.Play = s.playLink(p, ex)
		if ex != d.Usage {
			d.TopExamples = append(d.TopExamples, ex)
		}
	}
	for _, f := range p.Files {
		b := filepath.Base(f)
		d.Files = append(d.Files, crumb{Name: b, URL: "src/" + b + ".html"})
	}
	for _, imp := range p.Imports {
		d.Imports = append(d.Imports, crumb{Name: imp, URL: g.l.pkgURL(imp)})
	}
	for _, imp := range p.ImportedBy {
		d.Importers = append(d.Importers, crumb{Name: imp, URL: g.l.pkgURL(imp)})
	}
	page, err := s.render("page", d)
	if err != nil {
		return jsonPackage{}, "", err
	}
	if err := s.write(p.Path+"/index.html", page); err != nil {
		return jsonPackage{}, "", err
	}
	for _, f := range p.Files {
		if err := s.source(p, f); err != nil {
			return jsonPackage{}, "", err
		}
	}
	mg := &pageGen{p: p, l: &linker{site: s, pkg: p, root: root, md: true, here: true}}
	md := s.markdown(mg, d)
	if err := s.write(p.Path+"/pkg.md", []byte(md)); err != nil {
		return jsonPackage{}, "", err
	}
	return s.jsonPkg(p, d), md, nil
}

// source writes the page of one source file, with every identifier linked
// to its documentation or definition.
func (s *site) source(p *Package, name string) error {
	src, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	root := relRoot(p.Path + "/src")
	l := &linker{site: s, pkg: p, root: root}
	var base int = -1
	p.Fset.Iterate(func(f *token.File) bool {
		if f.Name() == name {
			base = f.Base()
			return false
		}
		return true
	})
	code := highlight(src, func(_, off int, _ string) (string, string) {
		if base < 0 {
			return "", ""
		}
		pos := token.Pos(base + off)
		obj := p.objs[pos]
		if obj == nil {
			return "", ""
		}
		if p.defs[pos] {
			if obj.Exported() && obj.Parent() == p.Types.Scope() {
				return l.objURL(obj, false), "d"
			}
			return "", "d"
		}
		return l.objURL(obj, true), ""
	}, true)
	b := filepath.Base(name)
	d := &pageData{
		Root:      root,
		Title:     b + " - " + p.Path + " - " + s.opt.Title,
		SiteTitle: s.opt.Title,
		Crumbs:    append(s.crumbs(root, p.Path), crumb{Name: b}),
		Pkg:       p,
		File:      b,
		Code:      template.HTML(code),
	}
	page, err := s.render("source", d)
	if err != nil {
		return err
	}
	return s.write(path.Join(p.Path, "src", b+".html"), page)
}

func (s *site) modules() []moduleView {
	var mods []moduleView
	at := map[string]int{}
	for _, p := range s.pkgs {
		i, ok := at[p.Module]
		if !ok {
			i = len(mods)
			at[p.Module] = i
			mods = append(mods, moduleView{Path: p.Module, Version: p.Version})
		}
		mods[i].Pkgs = append(mods[i].Pkgs, p)
	}
	sort.SliceStable(mods, func(i, j int) bool {
		// The standard library goes last.
		if (mods[i].Path == "std") != (mods[j].Path == "std") {
			return mods[j].Path == "std"
		}
		return mods[i].Path < mods[j].Path
	})
	return mods
}

// relPath is the path of package p under the heading of module mod on the
// home page: "web/fetch" for github.com/x/m/web/fetch in github.com/x/m,
// and the last element of the module path for the package at its root.
// Standard library paths stay whole.
func relPath(mod, p string) string {
	switch {
	case mod == "" || mod == "std":
		return p
	case p == mod:
		return path.Base(mod)
	case strings.HasPrefix(p, mod+"/"):
		return p[len(mod)+1:]
	}
	return p
}

// indexNames lists the names of constant or variable groups for the index
// of a package page: the first six, then how many more there are.
func indexNames(ds []*declView) string {
	var names []string
	for _, d := range ds {
		names = append(names, d.ID)
		names = append(names, d.IDs...)
	}
	const show = 6
	if len(names) <= show {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:show], ", "), len(names)-show)
}

// slashWbr escapes a package path for the home page. Each element, with
// the slash after it, is a span that does not wrap, and a <wbr> follows
// each slash. So a narrow window breaks the path only after a slash, also
// where an element has a hyphen.
func slashWbr(p string) template.HTML {
	var b strings.Builder
	parts := strings.Split(p, "/")
	for i, s := range parts {
		b.WriteString(`<span class="seg">`)
		b.WriteString(template.HTMLEscapeString(s))
		if i < len(parts)-1 {
			b.WriteString("/</span><wbr>")
		} else {
			b.WriteString("</span>")
		}
	}
	return template.HTML(b.String())
}

func (s *site) home() error {
	d := &pageData{
		Title:     s.opt.Title,
		SiteTitle: s.opt.Title,
		MD:        "llms.txt",
		Modules:   s.modules(),
	}
	page, err := s.render("home", d)
	if err != nil {
		return err
	}
	return s.write("index.html", page)
}
