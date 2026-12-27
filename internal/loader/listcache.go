package loader

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// A cache of go list results. The package graph only changes when a file
// is added, removed or edited (imports and build constraints live in the
// files), when go.mod, go.sum or go.work change, or when the environment
// or patterns change. The cached graph is reused while all of those have
// the same size and modification time.

type listPkg struct {
	ID, Name, PkgPath string
	GoFiles           []string
	CompiledGoFiles   []string
	OtherFiles        []string `json:",omitempty"`
	IgnoredFiles      []string `json:",omitempty"`
	EmbedFiles        []string `json:",omitempty"`
	EmbedPatterns     []string `json:",omitempty"`
	Imports           map[string]string
	Module            *packages.Module `json:",omitempty"`
}

type listCache struct {
	Sig   string
	UsesC bool // a package outside std has a file importing "C"
	// Subdirs: for a ./... pattern, every directory it walks with the names
	// of its subdirectories. A new package below a directory without .go
	// files changes none of Dirs, so those are checked by name.
	Subdirs map[string]string `json:",omitempty"`

	Roots  []string
	Pkgs   []listPkg
	Dirs   map[string]string // directory -> size/mtime signature
	Files  map[string]string // file -> size/mtime signature
	Extras map[string]string // go.mod, go.sum, go.work
	Heads  map[string]string // file -> hash of its package clause, imports and build constraints
	Names  map[string]string // directory -> its .go file names
	// EmbedDirs includes pattern prefixes and empty subtrees that can
	// acquire their first matching file without changing a Go file.
	EmbedDirs map[string]string `json:",omitempty"`
}

// headHash hashes what go list reads from a Go file: build constraints,
// the package clause, the imports and the //go:embed lines, which stand at
// the variables, below the imports.
func headHash(path string) string {
	if !strings.HasSuffix(path, ".go") {
		return statSig(path)
	}
	fset := token.NewFileSet()
	src, err := os.ReadFile(path)
	if err != nil {
		return "error"
	}
	f, err := parser.ParseFile(fset, path, src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return "error"
	}
	h := sha256.New()
	if bytes.Contains(src, []byte("//go:embed")) {
		// The scanner tells a directive from the same text in a block
		// comment or a raw string, which an edit can turn into one.
		var s scanner.Scanner
		s.Init(token.NewFileSet().AddFile(path, -1, len(src)), src, func(token.Position, string) {}, scanner.ScanComments)
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok == token.COMMENT && strings.HasPrefix(lit, "//go:embed") {
				fmt.Fprintln(h, lit)
			}
		}
	}
	for _, cg := range f.Comments {
		if cg.Pos() > f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:build") || strings.HasPrefix(c.Text, "// +build") {
				fmt.Fprintln(h, c.Text)
			}
		}
	}
	fmt.Fprintln(h, f.Name.Name)
	for _, im := range f.Imports {
		fmt.Fprintln(h, im.Path.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// EntryNames records each entry's type and name. A recursive embed skips
// symlinks, so replacing one with a regular file changes the match set.
func EntryNames(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "/"
	}
	var names []byte
	for _, e := range ents {
		names = strconv.AppendUint(names, uint64(e.Type()), 16)
		names = append(names, ':')
		names = append(names, e.Name()...)
		names = append(names, '/')
	}
	return string(names)
}

// goNames lists the .go files of dir.
func goNames(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "missing"
	}
	var names []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".go") {
			names = append(names, e.Name())
		}
	}
	return strings.Join(names, "/")
}

func statSig(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	return fmt.Sprintf("%d %d", st.Size(), st.ModTime().UnixNano())
}

func listSig(pcfg *packages.Config, patterns []string) string {
	h := sha256.New()
	// v2: graphs with errors are no longer cached (older ones may be).
	// v6: the go command and the GOROOT VERSION file are in the key.
	// v7: watch every directory that can acquire an embed match.
	// v8: include entry types in embed directory signatures.
	fmt.Fprintf(h, "v9\n%s\n%q\n%v\n", pcfg.Dir, patterns, pcfg.Tests)
	// The go command that lists: a new toolchain at the same path lists
	// with other rules (and another std). GOROOT's path is in the env below.
	fmt.Fprintf(h, "go %s\n", goCommandSig())
	if g := envGOROOT(pcfg.Env); g != "" {
		fmt.Fprintf(h, "VERSION %s\n", statSig(filepath.Join(g, "VERSION")))
	}
	if noGoCommand() {
		fmt.Fprintln(h, "gobuild v1") // listed by buildList: its own graphs
	}
	if len(pcfg.BuildFlags) > 0 {
		fmt.Fprintf(h, "flags %q\n", pcfg.BuildFlags) // -modfile of host packages (hostmod.go)
	}
	env := append([]string(nil), pcfg.Env...)
	sort.Strings(env)
	for _, e := range env {
		if strings.HasPrefix(e, "GO") || strings.HasPrefix(e, "CGO") || strings.HasPrefix(e, "MARMOT") {
			fmt.Fprintln(h, e)
		}
	}
	var names []string
	for n := range pcfg.Overlay {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := sha256.Sum256(pcfg.Overlay[n])
		fmt.Fprintf(h, "%s %x\n", n, s[:8])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func listCachePath(cacheDir, sig string) string {
	return filepath.Join(cacheDir, "list-"+sig[:24]+".json")
}

// modFiles returns go.mod, go.sum and go.work of the module containing dir.
func modFiles(dir string) []string {
	var out []string
	for d := dir; ; d = filepath.Dir(d) {
		for _, n := range []string{"go.mod", "go.sum", "go.work", "go.work.sum"} {
			if _, err := os.Stat(filepath.Join(d, n)); err == nil {
				out = append(out, filepath.Join(d, n))
			}
		}
		if len(out) > 0 || filepath.Dir(d) == d {
			return out
		}
	}
}

// loadList returns the package graph for patterns, from the cache when it
// is still valid, else from go list (and then saves it).
// It also reports whether a package outside std has a file that imports
// "C" (computed when go list runs, kept in the cache).
func loadList(light *packages.Config, patterns []string, cacheDir string) ([]*packages.Package, bool, error) {
	sig := listSig(light, patterns)
	path := listCachePath(cacheDir, sig)
	if roots, usesC, ok := readListCache(path, sig, light.Dir); ok {
		return roots, usesC, nil
	}
	var roots []*packages.Package
	var err error
	if noGoCommand() {
		roots, err = buildList(light, patterns)
	} else {
		roots, err = packages.Load(light, patterns...)
	}
	if err != nil {
		return nil, false, err
	}
	var all []*packages.Package
	packages.Visit(roots, nil, func(p *packages.Package) { all = append(all, p) })
	usesC := usesCgo(all, light.Env)
	// A graph with errors is not cached: the cache keeps no errors, and the
	// next load must report them again.
	clean := true
	for _, p := range all {
		clean = clean && len(p.Errors) == 0
	}
	if clean {
		writeListCache(path, sig, roots, light.Dir, usesC, patterns)
	}
	return roots, usesC, nil
}

// envGOROOT is GOROOT in env.
func envGOROOT(env []string) string {
	g := ""
	for _, e := range env {
		if strings.HasPrefix(e, "GOROOT=") {
			g = strings.TrimPrefix(e, "GOROOT=")
		}
	}
	return g
}

func readListCache(path, sig, dir string) ([]*packages.Package, bool, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, false
	}
	var c listCache
	if json.Unmarshal(data, &c) != nil || c.Sig != sig {
		return nil, false, false
	}
	for f, s := range c.Extras {
		if statSig(f) != s {
			return nil, false, false
		}
	}
	if len(modFiles(dir)) != len(c.Extras) {
		return nil, false, false
	}
	for d, s := range c.Dirs {
		if statSig(d) != s && goNames(d) != c.Names[d] {
			return nil, false, false // a file was added or removed
		}
	}
	for f, s := range c.Files {
		if statSig(f) != s && headHash(f) != c.Heads[f] {
			return nil, false, false // imports or build constraints changed
		}
	}
	for d, s := range c.EmbedDirs {
		if EntryNames(d) != s {
			return nil, false, false // an embedded directory has a new or removed entry
		}
	}
	for d, s := range c.Subdirs {
		if subdirNames(d) != s {
			return nil, false, false // a directory was added or removed below a ... pattern
		}
	}
	byID := map[string]*packages.Package{}
	for i := range c.Pkgs {
		lp := &c.Pkgs[i]
		byID[lp.PkgPath+"\x00"+lp.ID] = &packages.Package{
			ID: lp.ID, Name: lp.Name, PkgPath: lp.PkgPath,
			GoFiles: lp.GoFiles, CompiledGoFiles: lp.CompiledGoFiles, OtherFiles: lp.OtherFiles, IgnoredFiles: lp.IgnoredFiles,
			EmbedFiles: lp.EmbedFiles, EmbedPatterns: lp.EmbedPatterns, Module: lp.Module,
		}
	}
	idOf := map[string]*packages.Package{}
	for _, p := range byID {
		idOf[p.ID] = p
	}
	for i := range c.Pkgs {
		lp := &c.Pkgs[i]
		p := idOf[lp.ID]
		p.Imports = map[string]*packages.Package{}
		for path, id := range lp.Imports {
			d := idOf[id]
			if d == nil {
				return nil, false, false
			}
			p.Imports[path] = d
		}
	}
	var roots []*packages.Package
	for _, id := range c.Roots {
		r := idOf[id]
		if r == nil {
			return nil, false, false
		}
		roots = append(roots, r)
	}
	return roots, c.UsesC, true
}

func writeListCache(path, sig string, roots []*packages.Package, dir string, usesC bool, patterns []string) {
	c := listCache{Sig: sig, UsesC: usesC, Dirs: map[string]string{}, Files: map[string]string{}, Extras: map[string]string{},
		Heads: map[string]string{}, Names: map[string]string{}, EmbedDirs: map[string]string{}}
	for _, f := range modFiles(dir) {
		c.Extras[f] = statSig(f)
	}
	packages.Visit(roots, nil, func(p *packages.Package) {
		lp := listPkg{ID: p.ID, Name: p.Name, PkgPath: p.PkgPath, GoFiles: p.GoFiles,
			CompiledGoFiles: p.CompiledGoFiles, OtherFiles: p.OtherFiles, IgnoredFiles: p.IgnoredFiles, EmbedFiles: p.EmbedFiles,
			EmbedPatterns: p.EmbedPatterns, Module: p.Module, Imports: map[string]string{}}
		for path, d := range p.Imports {
			lp.Imports[path] = d.ID
		}
		c.Pkgs = append(c.Pkgs, lp)
		files := append(append(append([]string(nil), p.GoFiles...), p.CompiledGoFiles...), p.OtherFiles...)
		files = append(files, p.EmbedFiles...)
		files = append(files, p.IgnoredFiles...)
		for d := range EmbedDirs(p) {
			c.EmbedDirs[d] = EntryNames(d)
		}
		for _, f := range files {
			c.Files[f] = statSig(f)
			c.Heads[f] = headHash(f)
			d := filepath.Dir(f)
			if _, ok := c.Dirs[d]; !ok {
				c.Dirs[d] = statSig(d)
				c.Names[d] = goNames(d)
			}
		}
	})
	for _, r := range roots {
		c.Roots = append(c.Roots, r.ID)
	}
	c.Subdirs = walkPatternDirs(dir, patterns)
	data, err := json.Marshal(&c)
	if err != nil {
		return
	}
	// A cache, written whole or not at all: a failed write is a miss on
	// the next run.
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	_ = writeAtomic(path, data)
}

// lightConfig is pcfg for the package graph only (no syntax or types).
func lightConfig(pcfg *packages.Config) *packages.Config {
	light := *pcfg
	light.Mode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
		packages.NeedDeps | packages.NeedEmbedFiles | packages.NeedEmbedPatterns | packages.NeedModule |
		packages.NeedTypesSizes
	return &light
}

// StampKey returns what the up-to-date stamp of a build takes from the
// loader: the merged GOROOT, the signature of the go list that a load runs
// (its environment, flags, patterns, overlays and go command, listSig),
// and the module files (go.mod, go.sum, go.work) of cfg.Dir. The files of
// the packages are not in it: the build records the files it compiled.
func StampKey(cfg Config) (goroot, sig string, mods []string, err error) {
	pcfg, patterns, goroot, _, _, err := setup(cfg)
	if err != nil {
		return "", "", nil, err
	}
	return goroot, listSig(lightConfig(pcfg), patterns), modFiles(pcfg.Dir), nil
}

// CachedInputFiles is InputFiles from the go list cache of incremental
// loads (cfg.CacheDir): it runs go list only when that cache is missing or
// out of date, and then fills it for the load that follows.
func CachedInputFiles(cfg Config) (files []string, goroot string, ok bool) {
	pcfg, patterns, goroot, _, _, err := setup(cfg)
	if err != nil {
		return nil, "", false
	}
	roots, _, err := loadList(lightConfig(pcfg), patterns, cfg.CacheDir)
	if err != nil {
		return nil, "", false
	}
	packages.Visit(roots, nil, func(p *packages.Package) {
		files = append(files, p.GoFiles...)
		files = append(files, p.EmbedFiles...)
		// cgo files and the C files beside them outside std (go list runs
		// without cgo; std never uses cgo here).
		if !isStdPkg(p, goroot) {
			files = append(files, p.IgnoredFiles...)
			files = append(files, p.OtherFiles...)
		}
	})
	return files, goroot, true
}

// goCommandSig identifies the go command that go list runs: the go that
// exec finds on this process's PATH (go/packages starts it so), by path,
// size and time.
func goCommandSig() string {
	p, err := exec.LookPath("go")
	if err != nil {
		return "none"
	}
	return p + " " + statSig(p)
}

// subdirNames lists the subdirectories of dir that a ... pattern walks
// into (go list skips names starting with "." or "_", and testdata).
func subdirNames(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "missing"
	}
	var names []string
	for _, e := range ents {
		if n := e.Name(); e.IsDir() && n[0] != '.' && n[0] != '_' && n != "testdata" {
			names = append(names, n)
		}
	}
	return strings.Join(names, "/")
}

// walkPatternDirs returns, for the file system patterns ending in "/..."
// (relative to dir, or absolute), every directory they walk with its
// subdirectory names. A nested module (a go.mod below the root) ends the
// walk there, as for go list. Import path patterns are not walked.
func walkPatternDirs(dir string, patterns []string) map[string]string {
	out := map[string]string{}
	for _, pat := range patterns {
		root, ok := strings.CutSuffix(pat, "/...")
		if !ok && pat != "..." {
			continue
		}
		if pat == "..." {
			root = "."
		}
		if !filepath.IsAbs(root) && !strings.HasPrefix(root, ".") {
			continue // an import path pattern
		}
		if !filepath.IsAbs(root) {
			root = filepath.Join(dir, root)
		}
		var walk func(d string, top bool)
		walk = func(d string, top bool) {
			if !top {
				if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
					return
				}
			}
			s := subdirNames(d)
			out[d] = s
			if s == "missing" || s == "" {
				return
			}
			for _, n := range strings.Split(s, "/") {
				walk(filepath.Join(d, n), false)
			}
		}
		walk(root, true)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
