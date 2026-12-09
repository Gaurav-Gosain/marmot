// Package pkgdoc builds documentation sites for Go packages: an HTML page
// per package with linked signatures, examples and source, and the same
// content as markdown, llms.txt and a JSON index for agents.
package pkgdoc

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
	"golang.org/x/tools/go/packages"
)

// LoadConfig says which packages to document.
type LoadConfig struct {
	Dir      string   // working directory for patterns
	Patterns []string // package patterns, as for go list
	Tags     []string // build tags
	Env      []string // environment for the go command; nil means os.Environ
	// Internal keeps the internal and vendored packages of the standard
	// library, which other modules cannot import.
	Internal bool
	Log      func(format string, args ...any)
}

// Package is one documented package.
type Package struct {
	Path     string // import path
	Name     string
	Dir      string
	Module   string // module path; "std" for the standard library
	Version  string // module version, if known
	ModDir   string // module root directory, "" for the standard library
	GoMod    string // the module's go.mod file
	Synopsis string
	Files    []string // Go source files (absolute), sorted
	Imports  []string // import paths, sorted
	// ImportedBy lists the documented packages that import this one.
	ImportedBy []string

	Doc   *doc.Package
	Fset  *token.FileSet
	Types *types.Package

	syntax []*ast.File
	objs   map[token.Pos]types.Object // identifier position to object
	mgo    map[string]*mgoSource      // .mgo test files by the name of their lowered file
	// testPkg is the package name of each test file: NAME or NAME_test.
	testPkg map[string]string

	anchorsOnce sync.Once
	anchorSet   map[string]bool
	defs        map[token.Pos]bool // positions of defining identifiers
}

// Load type-checks the packages that match cfg.Patterns and reads their
// documentation and examples.
func Load(cfg LoadConfig) ([]*Package, error) {
	env := cfg.Env
	if env == nil {
		env = os.Environ()
	}
	var flags []string
	if len(cfg.Tags) > 0 {
		flags = append(flags, "-tags="+strings.Join(cfg.Tags, ","))
	}
	pc := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedModule,
		Dir:        cfg.Dir,
		Env:        env,
		BuildFlags: flags,
	}
	patterns := cfg.Patterns
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	lps, err := packages.Load(pc, patterns...)
	if err != nil {
		return nil, err
	}
	var out []*Package
	for _, lp := range lps {
		if !cfg.Internal && lp.Module == nil && stdHidden(lp.PkgPath) {
			continue
		}
		if lp.Types != nil && len(lp.Syntax) == 0 && len(lp.GoFiles) > 0 {
			// Package unsafe: go/packages gives its types (types.Unsafe)
			// but neither syntax nor type information. Its documentation
			// is in its source file.
			if err := parseOwn(lp); err != nil {
				return nil, fmt.Errorf("%s: %v", lp.PkgPath, err)
			}
		}
		if lp.Types == nil || lp.TypesInfo == nil || len(lp.Syntax) == 0 {
			if cfg.Log != nil {
				cfg.Log("skip %s: %v", lp.PkgPath, lp.Errors)
			}
			continue
		}
		if len(lp.Errors) > 0 && cfg.Log != nil {
			cfg.Log("%s: %v", lp.PkgPath, lp.Errors[0])
		}
		p, err := newPackage(lp, cfg)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", lp.PkgPath, err)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	byPath := map[string]*Package{}
	for _, p := range out {
		byPath[p.Path] = p
	}
	for _, p := range out {
		for _, imp := range p.Imports {
			if q := byPath[imp]; q != nil {
				q.ImportedBy = append(q.ImportedBy, p.Path)
			}
		}
	}
	return out, nil
}

func newPackage(lp *packages.Package, cfg LoadConfig) (*Package, error) {
	p := &Package{
		Path:   lp.PkgPath,
		Name:   lp.Name,
		Fset:   lp.Fset,
		Types:  lp.Types,
		syntax: lp.Syntax,
		objs:   map[token.Pos]types.Object{},
		defs:   map[token.Pos]bool{},
		Module: "std",
	}
	if lp.Module != nil {
		p.Module, p.Version = lp.Module.Path, lp.Module.Version
		p.ModDir, p.GoMod = lp.Module.Dir, lp.Module.GoMod
	}
	for _, f := range lp.GoFiles {
		p.Files = append(p.Files, f)
	}
	sort.Strings(p.Files)
	if len(p.Files) > 0 {
		p.Dir = filepath.Dir(p.Files[0])
	}
	for path := range lp.Imports {
		p.Imports = append(p.Imports, path)
	}
	sort.Strings(p.Imports)
	// Record the objects before go/doc filters the syntax trees.
	for id, obj := range lp.TypesInfo.Defs {
		if obj != nil {
			p.objs[id.Pos()] = obj
			p.defs[id.Pos()] = true
		}
	}
	for id, obj := range lp.TypesInfo.Uses {
		p.objs[id.Pos()] = obj
	}
	files, err := sourceFiles(lp)
	if err != nil {
		return nil, err
	}
	p.syntax = slices.Clone(files)
	tests, mgos, err := parseTests(lp.Fset, p.Dir, lp.Name, cfg)
	p.mgo = mgos
	if err != nil {
		return nil, err
	}
	p.testPkg = map[string]string{}
	for _, f := range tests {
		p.testPkg[lp.Fset.File(f.Pos()).Name()] = f.Name.Name
	}
	files = append(files, tests...)
	var mode doc.Mode
	if lp.PkgPath == "builtin" {
		mode = doc.AllDecls // its names are lower case, and they are its API
	}
	d, err := doc.NewFromFiles(lp.Fset, files, lp.PkgPath, mode)
	if err != nil {
		return nil, err
	}
	p.Doc = d
	p.Synopsis = d.Synopsis(d.Doc)
	return p, nil
}

// parseOwn parses the Go files of a package that go/packages gave no
// syntax for, with empty type information.
func parseOwn(lp *packages.Package) error {
	if lp.Fset == nil {
		lp.Fset = token.NewFileSet()
	}
	for _, name := range lp.GoFiles {
		f, err := parser.ParseFile(lp.Fset, name, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		lp.Syntax = append(lp.Syntax, f)
	}
	if lp.TypesInfo == nil {
		lp.TypesInfo = &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	}
	return nil
}

// sourceFiles returns the syntax trees of the package's own files. The go
// command hands a cgo package's files over as cgo output in its cache,
// with names that do not end in .go: each such file is parsed again from
// the source file its //line comments name. Identifiers in those files are
// not linked, since the type information belongs to the cgo output.
func sourceFiles(lp *packages.Package) ([]*ast.File, error) {
	var out []*ast.File
	for _, f := range lp.Syntax {
		name := lp.Fset.File(f.Pos()).Name()
		if strings.HasSuffix(name, ".go") {
			out = append(out, f)
			continue
		}
		orig := lp.Fset.Position(f.Package).Filename
		if !strings.HasSuffix(orig, ".go") || !slices.Contains(lp.GoFiles, orig) {
			continue // generated by cgo, with no source file of its own
		}
		g, err := parser.ParseFile(lp.Fset, orig, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

// stdHidden reports whether a standard library package is internal or
// vendored.
func stdHidden(path string) bool {
	if strings.HasPrefix(path, "vendor/") {
		return true
	}
	for _, elem := range strings.Split(path, "/") {
		if elem == "internal" {
			return true
		}
	}
	return false
}

// parseTests parses the package's _test.go files for their examples.
func parseTests(fset *token.FileSet, dir, name string, cfg LoadConfig) ([]*ast.File, map[string]*mgoSource, error) {
	if dir == "" {
		return nil, nil, nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil
	}
	ctxt := build.Default
	ctxt.BuildTags = append(slices.Clone(ctxt.BuildTags), cfg.Tags...)
	var out []*ast.File
	var mfiles []mgo.File
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, "_test"+mgo.Ext) && !e.IsDir() {
			src, err := os.ReadFile(filepath.Join(dir, n))
			if err == nil {
				mfiles = append(mfiles, mgo.File{Name: filepath.Join(dir, n), Src: src})
			}
			continue
		}
		if !strings.HasSuffix(n, "_test.go") || e.IsDir() {
			continue
		}
		if mgo.IsOutput(n) {
			continue // marmot gen output: the .mgo file is lowered below
		}
		if ok, err := ctxt.MatchFile(dir, n); err != nil || !ok {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ParseComments)
		if err != nil {
			continue
		}
		if pn := f.Name.Name; pn != name && pn != name+"_test" {
			continue
		}
		out = append(out, f)
	}
	mfs, err := lowerMgo(fset, name, mfiles, cfg)
	if err != nil {
		return nil, nil, err
	}
	m := map[string]*mgoSource{}
	for _, mf := range mfs {
		out = append(out, mf.file)
		m[mf.out] = mf
	}
	return out, m, nil
}

// mgoSource is a test file written in .mgo, the marmot superset of Go,
// and the Go it lowers to.
type mgoSource struct {
	name string // the .mgo file
	src  []byte
	out  string // the lowered file's name, NAME.mgo_test.go
	file *ast.File
	sm   mgo.SourceMap
}

// lowerMgo lowers the .mgo test files of a package and parses the Go they
// lower to, so that go/doc finds their examples. A file that does not
// lower is left out, with a message to cfg.Log. Build constraints in the
// names of .mgo files are not checked.
func lowerMgo(fset *token.FileSet, name string, files []mgo.File, cfg LoadConfig) ([]*mgoSource, error) {
	if len(files) == 0 {
		return nil, nil
	}
	dir := filepath.Dir(files[0].Name)
	outs, err := mgo.Gen(files, mgo.PackagesArity(dir, cfg.Env, files))
	if err != nil {
		if _, ok := err.(mgo.ErrorList); !ok {
			return nil, err
		}
		if cfg.Log != nil {
			cfg.Log("%v", err)
		}
	}
	src := map[string][]byte{}
	for _, f := range files {
		src[f.Name] = f.Src
	}
	var ms []*mgoSource
	for _, o := range outs {
		f, err := parser.ParseFile(fset, o.Name, o.Src, parser.ParseComments)
		if err != nil {
			if cfg.Log != nil {
				cfg.Log("%s: lowered Go does not parse: %v", o.Mgo, err)
			}
			continue
		}
		if pn := f.Name.Name; pn != name && pn != name+"_test" {
			continue
		}
		ms = append(ms, &mgoSource{name: o.Mgo, src: src[o.Mgo], out: o.Name, file: f, sm: o.Map})
	}
	return ms, nil
}

// fileOf returns the syntax tree that holds pos.
func (p *Package) fileOf(pos token.Pos) *ast.File {
	for _, f := range p.syntax {
		if f.FileStart <= pos && pos <= f.FileEnd {
			return f
		}
	}
	return nil
}

// hasFile reports whether name is one of the package's source files.
func (p *Package) hasFile(name string) bool {
	_, ok := slices.BinarySearch(p.Files, name)
	return ok
}
