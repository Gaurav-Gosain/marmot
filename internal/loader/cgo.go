package loader

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
	"golang.org/x/tools/go/packages"
)

// cgo packages. go list runs with CGO_ENABLED=0, so std never changes. A
// program whose module packages import "C" (their cgo files show up as
// ignored files) gets those packages again from go/build with cgo on, as gc
// would build them: their files, the Go and C that internal/cgo generates
// for the cgo files, and their imports. Packages that are imported only by
// the new files are listed in a second go list run. Programs without
// import "C" are loaded exactly as before.

// usesCgo reports whether a module package of all has a file importing "C".
// A file counts only if its build constraints hold with cgo on: x/sys has
// files for other systems, and files with //go:build ignore, that import
// "C" and are ignored for those reasons.
func usesCgo(all []*packages.Package, env []string) bool {
	goroot := envGOROOT(env)
	ctxt := cgoMatchContext(env)
	fset := token.NewFileSet()
	for _, p := range all {
		if isStdPkg(p, goroot) {
			continue
		}
		for _, f := range p.IgnoredFiles {
			if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
				continue
			}
			if ok, err := ctxt.MatchFile(filepath.Dir(f), filepath.Base(f)); err != nil || !ok {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil || !bytes.Contains(src, []byte(`"C"`)) {
				continue
			}
			af, err := parser.ParseFile(fset, f, src, parser.ImportsOnly)
			if err != nil {
				continue
			}
			for _, imp := range af.Imports {
				if imp.Path.Value == `"C"` {
					return true
				}
			}
		}
	}
	return false
}

// cgoMatchContext is go/build's context for the GOOS, GOARCH and tags of a
// go list environment, with cgo on.
func cgoMatchContext(env []string) build.Context {
	ctxt := build.Default
	ctxt.CgoEnabled = true
	var goamd64, goarm64, goexp string
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		switch k {
		case "GOOS":
			ctxt.GOOS = v
		case "GOARCH":
			ctxt.GOARCH = v
		case "GOFLAGS":
			ctxt.BuildTags = goFlagsTags(v)
		case "GOAMD64":
			goamd64 = v
		case "GOARM64":
			goarm64 = v
		case "GOEXPERIMENT":
			goexp = v
		}
	}
	// The target's tool tags, not the host's (an amd64 host has amd64.v1,
	// which a file for arm64.v8.0 does not match).
	ctxt.ToolTags = toolTags(build.Default.ToolTags, ctxt.GOOS, ctxt.GOARCH, dwarf5Off(runtime.Version(), goexp), goamd64, goarm64)
	return ctxt
}

func pkgDir(p *packages.Package) string {
	for _, fs := range [][]string{p.GoFiles, p.IgnoredFiles, p.OtherFiles} {
		if len(fs) > 0 {
			return filepath.Dir(fs[0])
		}
	}
	return ""
}

func isStdPkg(p *packages.Package, goroot string) bool {
	if p.Module != nil {
		return false
	}
	d := pkgDir(p)
	return d == "" || strings.HasPrefix(d, goroot+string(filepath.Separator))
}

// overlayName is the file setup adds to a list of files to import the
// runtime.
const overlayName = "zz_marmot_runtime.go"

// cgoRelist lists the patterns again with extra import paths: as more
// patterns, or for a list of files as imports of the runtime overlay.
func cgoRelist(light *packages.Config, patterns []string, cacheDir string) func([]string) ([]*packages.Package, error) {
	return func(extra []string) ([]*packages.Package, error) {
		if len(patterns) > 0 && strings.HasSuffix(patterns[0], ".go") {
			c := *light
			c.Overlay = map[string][]byte{}
			for k, v := range light.Overlay {
				if filepath.Base(k) == overlayName {
					v = append(append([]byte{}, v...), '\n')
					for _, e := range extra {
						v = append(v, fmt.Sprintf("import _ %q\n", e)...)
					}
				}
				c.Overlay[k] = v
			}
			roots, _, err := loadList(&c, patterns, cacheDir)
			return roots, err
		}
		roots, _, err := loadList(light, append(append([]string{}, patterns...), extra...), cacheDir)
		return roots, err
	}
}

// cgoTestmain lists the patterns again with the cgo build tag and returns
// the files of each generated test main (ID "p.test"). go list writes the
// test main from its cgo-off view, so tests in a _test.go file with
// //go:build cgo were compiled but never run (go-sqlite3: 4 of 110). With
// -tags cgo, go/build keeps such files and the files with //go:build !cgo
// go, as with CGO_ENABLED=1; a file that imports "C" stays ignored, so the
// listing runs no cgo. Only the test main is taken from this listing.
func cgoTestmain(light *packages.Config, patterns []string, cacheDir string) func() (map[string][]string, error) {
	return func() (map[string][]string, error) {
		c := *light
		c.Env = withTag(light.Env, "cgo")
		roots, _, err := loadList(&c, patterns, cacheDir)
		if err != nil {
			return nil, err
		}
		out := map[string][]string{}
		for _, r := range roots {
			if strings.HasSuffix(r.ID, ".test") {
				out[r.ID] = r.CompiledGoFiles
			}
		}
		return out, nil
	}
}

// withTag adds tag to the -tags of GOFLAGS in env.
func withTag(env []string, tag string) []string {
	out := make([]string, 0, len(env)+1)
	flags := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "GOFLAGS="); ok {
			flags = v
			continue
		}
		out = append(out, e)
	}
	var fs []string
	found := false
	for f := range strings.FieldsSeq(flags) {
		if t, ok := strings.CutPrefix(f, "-tags="); ok {
			f, found = "-tags="+t+","+tag, true
		}
		fs = append(fs, f)
	}
	if !found {
		fs = append(fs, "-tags="+tag)
	}
	return append(out, "GOFLAGS="+strings.Join(fs, " "))
}

// cgoPackages applies applyCgo to an incremental load.
// usesC is loadList's answer, so a program without import "C" costs
// nothing here.
func cgoPackages(cfg Config, pcfg *packages.Config, roots []*packages.Package, usesC bool,
	relist func(extra []string) ([]*packages.Package, error), testmain func() (map[string][]string, error)) ([]*packages.Package, map[string]*cgo.Package, error) {
	if !usesC {
		return roots, nil, nil
	}
	roots, _, out, err := applyCgo(cfg, envGOROOT(pcfg.Env), roots, relist, testmain)
	return roots, out, err
}

// applyCgo rewrites the module packages of a cgo program (one that
// usesCgo). relist lists the
// patterns plus extra import paths again. It returns the roots and every
// package (dependencies first), and the cgo packages by package path.
// testmain, if not nil, gives the test mains of a listing with the cgo
// build tag (cgoTestmain): a test build takes its test main from there.
func applyCgo(cfg Config, goroot string, roots []*packages.Package,
	relist func(extra []string) ([]*packages.Package, error), testmain func() (map[string][]string, error)) ([]*packages.Package, []*packages.Package, map[string]*cgo.Package, error) {
	var all []*packages.Package
	packages.Visit(roots, nil, func(p *packages.Package) { all = append(all, p) })
	realRoot, err := goEnv("GOROOT")
	if err != nil {
		return nil, nil, nil, err
	}
	// No default: a bare "clang" is whatever PATH has, and C from another
	// LLVM than the backend's breaks the build far from the cause. The
	// driver passes the clang it resolves (LLVMTool).
	cc := cfg.CC
	if cc == "" {
		return nil, nil, nil, errors.New("loader: no C compiler for cgo (Config.CC is empty)")
	}
	ccfg := cgo.Config{RecordInput: cfg.RecordInput, CC: cc, CCFlags: cfg.CCFlags, GOOS: cfg.GOOS, GOARCH: cfg.GOARCH,
		Tags:       append([]string{"marmot", "purego", "noasm", "math_big_pure_go"}, cfg.Tags...),
		RealGOROOT: realRoot, CacheDir: filepath.Join(cfg.Root, "build", "cache", "cgo"), Root: cfg.Root}
	type change struct {
		p       *packages.Package
		files   []string // CompiledGoFiles
		imports []string
		cgo     *cgo.Package
	}
	// A package that only cgo files import is missing from go list's graph (go list ran with
	// CGO_ENABLED=0, so it skipped those files). It is listed again, and it may use cgo too and
	// import more such packages (main -> a -> c, all cgo; issue #2). So the pass repeats until no
	// change imports a missing package. extra holds every path listed again so far: each relist
	// lists the whole graph.
	var changes []change
	done := map[string]bool{} // package IDs already looked at
	var extra []string
	rootIDs := map[string]bool{} // the roots go list gave for the patterns
	for _, r := range roots {
		rootIDs[r.ID] = true
	}
	for {
		for _, p := range all {
			if done[p.ID] || isStdPkg(p, goroot) {
				continue
			}
			done[p.ID] = true
			// With tests: the generated test main has no files of the package.
			if strings.HasSuffix(p.ID, ".test") {
				continue
			}
			dir := pkgDir(p)
			if dir == "" {
				continue
			}
			// Test files are selected with cgo on too, as gc selects them with CGO_ENABLED=1: go
			// list's cgo-off view keeps a _test.go file with //go:build !cgo and drops one with
			// //go:build cgo (go-sqlite3's TempFilename). The external test package (p_test, in
			// the same directory) has no cgo files of its own (gc refuses import "C" in tests).
			if strings.HasSuffix(p.Name, "_test") {
				bp, err := ccfg.Import(dir, nil)
				if err != nil {
					continue
				}
				files := inDir(dir, bp.XTestGoFiles)
				if !sameFiles(files, p.GoFiles) {
					changes = append(changes, change{p, files, bp.XTestImports, nil})
				}
				continue
			}
			// The test variant of the package (ID "p [p.test]") also has the
			// package's _test.go files.
			var testFiles, testImports []string
			if strings.Contains(p.ID, " [") {
				if bp, err := ccfg.Import(dir, nil); err == nil {
					testFiles, testImports = inDir(dir, bp.TestGoFiles), bp.TestImports
				}
			}
			// go build file.go: the package is the named files, plus the
			// overlay that imports the runtime.
			var named, overlay []string
			if p.ID == "command-line-arguments" {
				for _, f := range append(append([]string{}, p.GoFiles...), p.IgnoredFiles...) {
					if filepath.Base(f) == overlayName {
						overlay = append(overlay, f)
					} else if strings.HasSuffix(f, ".go") {
						named = append(named, f)
					}
				}
			}
			cp, err := cgo.Prepare(ccfg, dir, p.PkgPath, named)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %v", p.PkgPath, err)
			}
			var files, imports []string
			if cp != nil {
				files, imports = cp.GoFiles, cp.Imports
			} else {
				// No cgo files, but the cgo build tag may still pick other files.
				bp, err := ccfg.Import(dir, named)
				if err != nil {
					continue
				}
				for _, f := range bp.GoFiles {
					files = append(files, filepath.Join(dir, f))
				}
				imports = bp.Imports
				if sameFiles(append(append(append([]string{}, files...), overlay...), testFiles...), p.GoFiles) {
					continue
				}
			}
			files = append(files, testFiles...)
			imports = append(imports, testImports...)
			if len(overlay) > 0 {
				files = append(files, overlay...)
				imports = append(imports, "runtime")
			}
			changes = append(changes, change{p, files, imports, cp})
		}
		byPath := map[string]*packages.Package{}
		for _, p := range all {
			byPath[p.PkgPath] = p
		}
		var missing []string
		for _, c := range changes {
			for _, i := range c.imports {
				if byPath[i] == nil && i != "C" && !contains(missing, i) {
					missing = append(missing, i)
				}
			}
		}
		var add []string
		for _, m := range missing {
			if !contains(extra, m) {
				add = append(add, m)
			}
		}
		// Done, or no progress: a path that go list cannot find stays missing, and the
		// import check below names it.
		if len(add) == 0 {
			break
		}
		extra = append(extra, add...)
		sort.Strings(extra)
		nroots, err := relist(extra)
		if err != nil {
			return nil, nil, nil, err
		}
		// The roots are the patterns' own: in a test build go list also
		// gives each extra path its test variant, external test and test
		// main, which are not part of the program (go-sqlite3: a cgo test
		// file's import made "build of 3 packages"). The graph keeps the
		// plain extra packages only, so a path names one package.
		var keep, visit []*packages.Package
		for _, r := range nroots {
			switch {
			case rootIDs[r.ID]:
				keep = append(keep, r)
				visit = append(visit, r)
			case contains(extra, r.PkgPath) && r.ID == r.PkgPath:
				visit = append(visit, r)
			}
		}
		byID := map[string]*packages.Package{}
		packages.Visit(nroots, nil, func(p *packages.Package) { byID[p.ID] = p })
		for i := range changes {
			changes[i].p = byID[changes[i].p.ID]
		}
		roots = keep
		// The packages listed again are roots of the new graph until the changes import them.
		all = nil
		packages.Visit(visit, nil, func(p *packages.Package) { all = append(all, p) })
	}
	byPath := map[string]*packages.Package{}
	for _, p := range all {
		byPath[p.PkgPath] = p
	}
	out := map[string]*cgo.Package{}
	for _, c := range changes {
		p := c.p
		p.GoFiles = c.files
		p.CompiledGoFiles = c.files
		p.IgnoredFiles = nil
		// Keep go list's imports (they name the right test variants) and
		// add those of the new files.
		imps := map[string]*packages.Package{}
		for k, v := range p.Imports {
			imps[k] = v
		}
		for _, i := range c.imports {
			if imps[i] != nil || i == "C" {
				continue
			}
			if d := byPath[i]; d != nil {
				imps[i] = d
			} else {
				return nil, nil, nil, fmt.Errorf("%s: import %q not found", p.PkgPath, i)
			}
		}
		p.Imports = imps
		// go list's view without cgo ("build constraints exclude all Go
		// files") no longer holds.
		p.Errors = nil
		if c.cgo != nil {
			out[p.PkgPath] = c.cgo
		}
	}
	if testmain != nil && slices.ContainsFunc(roots, func(r *packages.Package) bool { return strings.HasSuffix(r.ID, ".test") }) {
		mains, err := testmain()
		if err != nil {
			return nil, nil, nil, err
		}
		byID := map[string]*packages.Package{}
		packages.Visit(roots, nil, func(p *packages.Package) { byID[p.ID] = p })
		for _, r := range roots {
			files, ok := mains[r.ID]
			if !strings.HasSuffix(r.ID, ".test") || !ok || sameFiles(files, r.CompiledGoFiles) {
				continue
			}
			if err := setTestmain(r, files, byID, nil); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	all = nil
	packages.Visit(roots, nil, func(p *packages.Package) { all = append(all, p) })
	return roots, all, out, nil
}

// addTestmainFiles adds files (their text in overlay) to the test main of
// each test root.
func addTestmainFiles(roots []*packages.Package, files []string, overlay map[string][]byte) error {
	if len(files) == 0 {
		return nil
	}
	byID := map[string]*packages.Package{}
	packages.Visit(roots, nil, func(p *packages.Package) { byID[p.ID] = p })
	for _, r := range roots {
		if !strings.HasSuffix(r.ID, ".test") {
			continue
		}
		if err := setTestmain(r, append(slices.Clip(r.CompiledGoFiles), files...), byID, overlay); err != nil {
			return err
		}
	}
	return nil
}

// setTestmain makes files the test main's: its imports must be packages
// of the graph (the package under test and its external test, by the
// import paths go list gave the old test main). A file in overlay is read
// from there.
func setTestmain(main *packages.Package, files []string, byID map[string]*packages.Package, overlay map[string][]byte) error {
	fset := token.NewFileSet()
	imps := map[string]*packages.Package{}
	for _, f := range files {
		var src any
		if text, ok := overlay[f]; ok {
			src = text
		}
		af, err := parser.ParseFile(fset, f, src, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("%s: %v", main.ID, err)
		}
		for _, is := range af.Imports {
			path := strings.Trim(is.Path.Value, `"`)
			if d := main.Imports[path]; d != nil {
				imps[path] = d
				continue
			}
			// An import the cgo-off test main did not have: the external
			// test package when only cgo test files have one.
			var found *packages.Package
			for _, p := range byID {
				if p.PkgPath == path && (found == nil || strings.Contains(p.ID, " [")) {
					found = p
				}
			}
			if found == nil {
				return fmt.Errorf("%s: the test main imports %q, which is not in the program", main.ID, path)
			}
			imps[path] = found
		}
	}
	main.GoFiles, main.CompiledGoFiles, main.Imports = files, files, imps
	return nil
}

// inDir joins dir to each of names.
func inDir(dir string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, filepath.Join(dir, n))
	}
	return out
}

func sameFiles(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, f := range a {
		m[f] = true
	}
	for _, f := range b {
		if !m[f] {
			return false
		}
	}
	return true
}

func contains(s []string, x string) bool {
	return slices.Contains(s, x)
}
