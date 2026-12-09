package pkgdoc

import (
	"go/doc"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
)

// linker makes the URLs of one page. Every URL is relative, so the site
// works from a file system as well as from a server.
type linker struct {
	site *site
	pkg  *Package // the package the page documents
	root string   // the path from the page's directory to the site root
	md   bool     // link to pkg.md files instead of HTML pages
	here bool     // the page is the package's own page: link its symbols by anchor
}

// pkgURL is the URL of a package's page, or "" for an unknown package.
func (l *linker) pkgURL(path string) string {
	if l.site.byPath[path] != nil {
		if l.md {
			return l.root + path + "/pkg.md"
		}
		return l.root + path + "/index.html"
	}
	if path == "" {
		return ""
	}
	return "https://pkg.go.dev/" + path
}

// anchors returns the anchors of the symbols on the package's page: the
// names of its constants, variables, functions and types, Type.Method for
// methods, and Type.Field and Type.Method for the fields of struct types
// and the methods of interface types.
func (p *Package) anchors() map[string]bool {
	p.anchorsOnce.Do(func() {
		set := map[string]bool{}
		values := func(vs []*doc.Value) {
			for _, v := range vs {
				for _, n := range v.Names {
					set[n] = true
				}
			}
		}
		funcs := func(prefix string, fs []*doc.Func) {
			for _, f := range fs {
				set[prefix+f.Name] = true
			}
		}
		values(p.Doc.Consts)
		values(p.Doc.Vars)
		funcs("", p.Doc.Funcs)
		for _, t := range p.Doc.Types {
			set[t.Name] = true
			values(t.Consts)
			values(t.Vars)
			funcs("", t.Funcs)
			funcs(t.Name+".", t.Methods)
			if p.Types != nil {
				for _, a := range memberAnchors(p.Types.Scope().Lookup(t.Name)) {
					set[a] = true
				}
			}
		}
		p.anchorSet = set
	})
	return p.anchorSet
}

// symURL is the URL of a documented symbol: Name or Recv.Name.
func (l *linker) symURL(path, recv, name string) string {
	u := l.pkgURL(path)
	if u == "" || name == "" {
		return u
	}
	if recv != "" {
		name = recv + "." + name
	}
	if l.here && path == l.pkg.Path {
		return "#" + name
	}
	return u + "#" + name
}

// srcURL is the URL of the source line of pos in package p.
func (l *linker) srcURL(p *Package, pos token.Pos) string {
	if p == nil || l.md || !pos.IsValid() {
		return ""
	}
	at := p.Fset.Position(pos)
	if !p.hasFile(at.Filename) {
		return ""
	}
	return l.root + p.Path + "/src/" + filepath.Base(at.Filename) + ".html#L" + strconv.Itoa(at.Line)
}

// objURL is the URL that a use of obj links to. Exported objects link to
// their documentation. With src set, objects without documentation link to
// their definition in the source pages.
func (l *linker) objURL(obj types.Object, src bool) string {
	switch obj := obj.(type) {
	case nil:
		return ""
	case *types.PkgName:
		return l.pkgURL(obj.Imported().Path())
	case *types.Label:
		return ""
	}
	if obj.Pkg() == nil { // a builtin
		if _, ok := obj.(*types.Builtin); ok || obj.Parent() == types.Universe {
			return l.symURL("builtin", "", obj.Name())
		}
		return ""
	}
	path := obj.Pkg().Path()
	own := l.site.byPath[path]
	if obj.Parent() == obj.Pkg().Scope() && obj.Exported() {
		return l.symURL(path, "", obj.Name())
	}
	if fn, ok := obj.(*types.Func); ok && fn.Exported() {
		if recv := fn.Signature().Recv(); recv != nil {
			if n := recvName(recv.Type()); n != "" && token.IsExported(n) {
				return l.symURL(path, n, fn.Name())
			}
		}
	}
	if src && own != nil {
		return l.srcURL(own, obj.Pos())
	}
	return ""
}

// declared reports whether obj is a package-level object or a method,
// the names that a declaration documents.
func declared(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	if obj.Parent() == obj.Pkg().Scope() {
		return true
	}
	fn, ok := obj.(*types.Func)
	return ok && fn.Signature().Recv() != nil
}

// recvName is the name of the named type of a receiver type.
func recvName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	switch t := t.(type) {
	case *types.Named:
		return t.Obj().Name()
	case *types.Alias:
		return t.Obj().Name()
	}
	return ""
}

// relRoot is the relative path from a directory at depth below the root
// back to the root.
func relRoot(dir string) string {
	if dir == "" || dir == "." {
		return ""
	}
	return strings.Repeat("../", strings.Count(dir, "/")+1)
}
