package pkgdoc

import (
	"encoding/json"
	"fmt"
	"strings"
)

// markdown is the package page as plain markdown, for agents.
func (s *site) markdown(g *pageGen, d *pageData) string {
	p := g.p
	var b strings.Builder
	kind := "package"
	if d.IsCommand {
		kind = "command"
	}
	fmt.Fprintf(&b, "# %s %s\n\n", kind, p.Name)
	fmt.Fprintf(&b, "    import %q\n\n", p.Path)
	if p.Module != "std" || s.opt.GoVersion != "" {
		v := p.Version
		if p.Module == "std" {
			v = s.opt.GoVersion
		}
		if v != "" {
			v = " " + v
		}
		if p.Module == "std" {
			fmt.Fprintf(&b, "Standard library%s. HTML page: index.html.\n\n", v)
		} else {
			fmt.Fprintf(&b, "Module %s%s. HTML page: index.html.\n\n", p.Module, v)
		}
	}
	if d.Usage != nil {
		mdExamples(&b, []*exampleView{d.Usage}, "##")
	}
	if md := g.markdown(p.Doc.Doc, 2); md != "" {
		b.WriteString(md)
		b.WriteString("\n")
	}
	mdExamples(&b, d.PkgExamples, "###")
	section := func(title string, vs []*declView) {
		if len(vs) == 0 {
			return
		}
		fmt.Fprintf(&b, "## %s\n\n", title)
		for _, v := range vs {
			s.mdDecl(&b, g, v, "###")
		}
	}
	section("Constants", d.Consts)
	section("Variables", d.Vars)
	section("Functions", d.Funcs)
	if len(d.Types) > 0 {
		b.WriteString("## Types\n\n")
		for _, t := range d.Types {
			s.mdDecl(&b, g, t, "###")
			for _, vs := range [][]*declView{t.Consts, t.Vars, t.Funcs, t.Methods} {
				for _, v := range vs {
					s.mdDecl(&b, g, v, "####")
				}
			}
		}
	}
	return b.String()
}

func (s *site) mdDecl(b *strings.Builder, g *pageGen, v *declView, h string) {
	switch {
	case v.Kind == "type":
		fmt.Fprintf(b, "%s type %s\n\n", h, v.Name)
	case v.Recv != "":
		fmt.Fprintf(b, "%s func (%s) %s\n\n", h, v.Recv, v.Name)
	case v.Kind == "func":
		fmt.Fprintf(b, "%s func %s\n\n", h, v.Name)
	}
	fmt.Fprintf(b, "\x60\x60\x60go\n%s\n\x60\x60\x60\n\n", strings.TrimRight(v.text, "\n"))
	if md := g.markdown(v.doc, 5); md != "" {
		b.WriteString(md)
		b.WriteString("\n")
	}
	if len(v.UsedBy) > 0 {
		var names []string
		for _, u := range v.UsedBy {
			names = append(names, u.Name)
		}
		fmt.Fprintf(b, "Used by %s.\n\n", strings.Join(names, ", "))
	}
	mdExamples(b, v.Examples, h+"#")
}

func mdExamples(b *strings.Builder, exs []*exampleView, h string) {
	for _, ex := range exs {
		fmt.Fprintf(b, "%s %s\n\n", h, ex.Title)
		if ex.MgoText != "" {
			fmt.Fprintf(b, "In .mgo, the marmot superset of Go:\n\n\x60\x60\x60mgo\n%s\x60\x60\x60\n\nThe Go it lowers to:\n\n", ex.MgoText)
		}
		fmt.Fprintf(b, "\x60\x60\x60go\n%s\x60\x60\x60\n\n", ex.Text)
		if ex.HasOutput {
			label := "Output"
			if ex.Unordered {
				label = "Output, in any order"
			}
			fmt.Fprintf(b, "%s:\n\n\x60\x60\x60\n%s\x60\x60\x60\n\n", label, ex.Output)
		}
	}
}

// llms is the site's llms.txt: every package with its synopsis and the
// link to its markdown page.
func (s *site) llms() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.opt.Title)
	fmt.Fprintf(&b, "> API documentation for %d Go packages, generated from source by marmot doc. ", len(s.pkgs))
	b.WriteString("Each package has a markdown page (pkg.md) and an HTML page (index.html). ")
	b.WriteString("llms-full.txt holds every markdown page, and index.json lists every symbol.\n\n")
	for _, m := range s.modules() {
		v := m.Version
		if m.Path == "std" {
			v = s.opt.GoVersion
		}
		fmt.Fprintf(&b, "## %s", m.Path)
		if v != "" {
			fmt.Fprintf(&b, " %s", v)
		}
		b.WriteString("\n\n")
		for _, p := range m.Pkgs {
			fmt.Fprintf(&b, "- [%s](%s/pkg.md)", p.Path, p.Path)
			if p.Synopsis != "" {
				fmt.Fprintf(&b, ": %s", p.Synopsis)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// moduleLLMs is the llms.txt of one module. Its links are relative to the
// module's directory in the site.
func (s *site) moduleLLMs(m moduleView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", m.Path)
	v := ""
	if m.Version != "" {
		v = ", version " + m.Version
	}
	fmt.Fprintf(&b, "> API documentation for the %d packages of module %s%s, generated from source by marmot doc.\n\n", len(m.Pkgs), m.Path, v)
	b.WriteString("## Packages\n\n")
	for _, p := range m.Pkgs {
		rel := strings.TrimPrefix(strings.TrimPrefix(p.Path, m.Path), "/")
		link := "pkg.md"
		if rel != "" {
			link = rel + "/pkg.md"
		}
		fmt.Fprintf(&b, "- [%s](%s)", p.Path, link)
		if p.Synopsis != "" {
			fmt.Fprintf(&b, ": %s", p.Synopsis)
		}
		b.WriteString("\n")
	}
	return b.String()
}

type jsonIndex struct {
	Generator string        `json:"generator"`
	Go        string        `json:"go,omitempty"`
	Packages  []jsonPackage `json:"packages"`
}

type jsonPackage struct {
	Path       string       `json:"path"`
	Name       string       `json:"name"`
	Module     string       `json:"module"`
	Version    string       `json:"version,omitempty"`
	Synopsis   string       `json:"synopsis"`
	HTML       string       `json:"html"`
	Markdown   string       `json:"markdown"`
	Imports    []string     `json:"imports"`
	ImportedBy []string     `json:"importedBy,omitempty"`
	Symbols    []jsonSymbol `json:"symbols"`
}

type jsonSymbol struct {
	Name       string   `json:"name"` // Name, or Type.Method
	Kind       string   `json:"kind"` // const, var, func, type, method
	Signature  string   `json:"signature"`
	Synopsis   string   `json:"synopsis,omitempty"`
	HTML       string   `json:"html"`   // relative to the site root
	Source     string   `json:"source"` // file:line
	Deprecated bool     `json:"deprecated,omitempty"`
	UsedBy     []string `json:"usedBy,omitempty"` // packages of the site that use it, most uses first
}

func (s *site) jsonPkg(p *Package, d *pageData) jsonPackage {
	jp := jsonPackage{
		Path: p.Path, Name: p.Name, Module: p.Module, Version: p.Version,
		Synopsis: p.Synopsis, HTML: p.Path + "/index.html", Markdown: p.Path + "/pkg.md",
		Imports: p.Imports, ImportedBy: p.ImportedBy,
	}
	if jp.Imports == nil {
		jp.Imports = []string{}
	}
	add := func(v *declView) {
		names := append([]string{v.ID}, v.IDs...)
		for _, n := range names {
			var users []string
			for _, u := range s.used.list(&linker{site: s}, p.Path, n) {
				users = append(users, u.Name)
			}
			sig := v.Sig
			if s, ok := v.sigs[n]; ok {
				sig = s
			}
			jp.Symbols = append(jp.Symbols, jsonSymbol{
				Name: n, Kind: v.Kind, Signature: sig, Synopsis: p.Doc.Synopsis(v.doc),
				HTML: p.Path + "/index.html#" + n, Source: v.SrcLabel, Deprecated: v.Deprecated,
				UsedBy: users,
			})
		}
	}
	for _, vs := range [][]*declView{d.Consts, d.Vars, d.Funcs} {
		for _, v := range vs {
			add(v)
		}
	}
	for _, t := range d.Types {
		add(t)
		for _, vs := range [][]*declView{t.Consts, t.Vars, t.Funcs, t.Methods} {
			for _, v := range vs {
				add(v)
			}
		}
	}
	if jp.Symbols == nil {
		jp.Symbols = []jsonSymbol{}
	}
	return jp
}

// searchIndex is the data of the search box, as a script so pages opened
// from the file system can load it.
func searchIndex(idx []jsonPackage) []byte {
	type entry [5]string // name, kind, package, URL, signature
	var es []entry
	for _, p := range idx {
		es = append(es, entry{p.Path, "package", p.Path, p.HTML, p.Synopsis})
		for _, s := range p.Symbols {
			es = append(es, entry{s.Name, s.Kind, p.Path, s.HTML, s.Signature})
		}
	}
	j, _ := json.Marshal(es)
	return append(append([]byte("window.MARMOT_DOC_INDEX="), j...), ";\n"...)
}
