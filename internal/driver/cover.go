package driver

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Coverage as gc does it (-cover, -covermode, -coverpkg). The cover tool of
// the Go toolchain instruments the selected packages, as cmd/go runs it
// (cover -pkgcfg): the same blocks, meta-data and meta-data hash as gc, so
// go tool covdata reads what the program writes to GOCOVERDIR. The
// instrumented files reach the loader as an overlay, which keys their
// packages by content. What cmd/compile's coverage fixup adds to a package
// comes from a generated file in the overlay (coverInitFile): its first
// package variable registers the meta-data (rtcov.AddMeta, as
// runtime.addCovMeta) before any other variable initializer can run an
// instrumented function, and its init function registers the counter
// arrays. Counters have no linker section: internal/coverage/rtcov keeps
// the registered arrays (marmotAddCovCounters, in lib/src) and gives them
// to internal/coverage/cfile. In package main the file also runs
// runtime/coverage's init hook, which writes the meta-data file and
// adds the exit hook that writes the counters (the runtime runs exit hooks
// on return from main and on os.Exit).

// coverModes are the -covermode values and their coverage.CounterMode.
var coverModes = map[string]int{"set": 1, "count": 2, "atomic": 3}

// coverFixup is cmd/internal/cov/covcmd.CoverFixupConfig: what the cover
// tool tells the compiler (its OutConfig).
type coverFixup struct {
	MetaVar            string
	MetaLen            int
	MetaHash           string
	Strategy           string
	CounterPrefix      string
	PkgIdVar           string
	CounterMode        string
	CounterGranularity string
}

// coverPkgConfig is covcmd.CoverPkgConfig: the cover tool's input.
type coverPkgConfig struct {
	OutConfig    string
	PkgPath      string
	PkgName      string
	Granularity  string
	ModulePath   string
	Local        bool
	EmitMetaFile string
}

// coverPackage is a package to instrument, from go list.
type coverPackage struct {
	ImportPath string
	Name       string
	Dir        string
	GoFiles    []string
	Standard   bool
	Module     *struct{ Path string }
}

// coverOverlay instruments the packages that -cover selects and adds the
// outputs to the build's overlay.
func (b *build) coverOverlay() error {
	mode := b.cfg.CoverMode
	if mode == "" {
		mode = "set"
		if b.cfg.Race {
			mode = "atomic"
		}
	}
	if _, ok := coverModes[mode]; !ok {
		return fmt.Errorf("-covermode %q: want set, count or atomic", mode)
	}
	pats := b.cfg.CoverPkgs
	if len(pats) == 0 {
		pats = b.cfg.Patterns
		if len(pats) == 0 {
			pats = []string{"."}
		}
	}
	env := append(os.Environ(),
		"GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -tags="+strings.Join(b.loaderTags(), ",")),
		"GOOS="+b.srcGOOS(), "GOARCH="+b.goarch, "GOTOOLCHAIN=local")
	list := exec.Command("go", append([]string{"list", "-e", "-json=ImportPath,Name,Dir,GoFiles,Standard,Module"}, pats...)...)
	list.Dir, list.Env = b.cfg.Dir, env
	out, err := list.Output()
	if err != nil {
		return fmt.Errorf("-cover: go list: %v", err)
	}
	toolDir := exec.Command("go", "env", "GOTOOLDIR")
	toolDir.Env = env
	td, err := toolDir.Output()
	if err != nil {
		return fmt.Errorf("-cover: go env GOTOOLDIR: %v", err)
	}
	tool := filepath.Join(strings.TrimSpace(string(td)), "cover")
	over := maps.Clone(b.cfg.Overlay)
	if over == nil {
		over = map[string][]byte{}
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	var covered []string
	for dec.More() {
		var p coverPackage
		if err := dec.Decode(&p); err != nil {
			return fmt.Errorf("-cover: go list: %v", err)
		}
		// Standard packages are not covered yet: gc covers some of them
		// with -coverpkg, and the runtime's own packages never.
		if p.Standard || len(p.GoFiles) == 0 {
			continue
		}
		// Local (full file names in the meta-data) as cmd/go sets it: only
		// for a package outside any module (import path _/DIR); go test
		// -cover ./p in a module has Local false.
		files, err := b.coverPackage(tool, mode, strings.HasPrefix(p.ImportPath, "_/"), p)
		if err != nil {
			return fmt.Errorf("-cover: %s: %v", p.ImportPath, err)
		}
		for name, src := range files {
			over[name] = src
		}
		covered = append(covered, p.ImportPath)
	}
	if !b.cfg.Test && len(b.cfg.CoverPkgs) > 0 {
		if err := b.coverMainHook(env, covered, over); err != nil {
			return err
		}
	}
	if b.cfg.Test && len(covered) > 0 {
		// What go test's test main template adds with -cover. The file sits
		// in no package directory: only the loader adds it, to the test
		// main (loader.Config.TestmainFiles).
		b.coverTestmain = filepath.Join(b.cfg.Root, "build", "cover", "zz_marmotcover_testmain.go")
		over[b.coverTestmain] = coverTestmainFile(mode, b.cfg.CoverPkgs, covered)
	}
	b.cfg.Overlay = over
	b.logf("cover: %d packages instrumented (-covermode %s)", len(covered), mode)
	return nil
}

// coverMainHook adds the init hook file to each main package of the build
// that -coverpkg does not select, as cmd/go's regonly mode does: the hook
// writes the meta-data file and adds the exit hook that writes the
// counters, so the profile of the selected packages is written too.
func (b *build) coverMainHook(env, covered []string, over map[string][]byte) error {
	pats := b.cfg.Patterns
	if len(pats) == 0 {
		pats = []string{"."}
	}
	list := exec.Command("go", append([]string{"list", "-e", "-json=ImportPath,Name,Dir"}, pats...)...)
	list.Dir, list.Env = b.cfg.Dir, env
	out, err := list.Output()
	if err != nil {
		return fmt.Errorf("-coverpkg: go list: %v", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for dec.More() {
		var p coverPackage
		if err := dec.Decode(&p); err != nil {
			return fmt.Errorf("-coverpkg: go list: %v", err)
		}
		if p.Name != "main" || p.Dir == "" || slices.Contains(covered, p.ImportPath) {
			continue
		}
		over[filepath.Join(p.Dir, "0_marmotcover_init.go")] = []byte("// Code generated by marmot -cover. DO NOT EDIT.\n\npackage main\n\n" +
			"import (\n\t_ \"runtime/coverage\"\n\t_ \"unsafe\"\n)\n\n" +
			"//go:linkname marmotCovInitHook runtime/coverage.initHook\nfunc marmotCovInitHook(istest bool)\n\n" +
			"func init() { marmotCovInitHook(false) }\n")
	}
	return nil
}

// coverTestmainFiles are the files -cover adds to the test main.
func (b *build) coverTestmainFiles() []string {
	if b.coverTestmain == "" {
		return nil
	}
	return []string{b.coverTestmain}
}

// coverTestmainFile is the Go source of what go test's test main template
// adds with -cover (cmd/go/internal/load testmainTmpl), plus the init hook
// call that cmd/compile adds to a test main (cover mode testmain:
// runtime/coverage.initHook(true)). coverPkgs are the -coverpkg patterns
// (nil without -coverpkg), covered the import paths of the instrumented
// packages.
func coverTestmainFile(mode string, coverPkgs, covered []string) []byte {
	var w strings.Builder
	w.WriteString("// Code generated by marmot test -cover. DO NOT EDIT.\n\npackage main\n\n")
	w.WriteString("import (\n\t\"internal/coverage/cfile\"\n\t\"testing/internal/testdeps\"\n\t_ \"unsafe\"\n)\n\n")
	w.WriteString("//go:linkname marmotCovInitHook runtime/coverage.initHook\n")
	w.WriteString("func marmotCovInitHook(istest bool)\n\n")
	w.WriteString("func init() {\n")
	fmt.Fprintf(&w, "\ttestdeps.CoverMode = %q\n", mode)
	// Covered and CoverSelectedPackages as testFuncs.Covered and
	// testFuncs.CoverSelectedPackages give them.
	label := ""
	if coverPkgs != nil {
		label = " in " + strings.Join(coverPkgs, ", ")
	}
	fmt.Fprintf(&w, "\ttestdeps.Covered = %q\n", label)
	w.WriteString("\ttestdeps.CoverSelectedPackages = []string{")
	for i, p := range covered {
		if i > 0 {
			w.WriteString(", ")
		}
		fmt.Fprintf(&w, "%q", p)
	}
	w.WriteString("}\n")
	w.WriteString("\ttestdeps.CoverSnapshotFunc = cfile.Snapshot\n")
	w.WriteString("\ttestdeps.CoverProcessTestDirFunc = cfile.ProcessCoverTestDir\n")
	w.WriteString("\ttestdeps.CoverMarkProfileEmittedFunc = cfile.MarkProfileEmitted\n")
	w.WriteString("\tmarmotCovInitHook(true)\n}\n")
	return []byte(w.String())
}

// coverPackage runs the cover tool on one package and returns the overlay
// files: each source file instrumented, the tool's variables file, and the
// registration file.
func (b *build) coverPackage(tool, mode string, local bool, p coverPackage) (map[string][]byte, error) {
	dir, err := os.MkdirTemp(b.work, "cover-")
	if err != nil {
		return nil, err
	}
	pc := coverPkgConfig{OutConfig: filepath.Join(dir, "coveragecfg"), PkgPath: p.ImportPath, PkgName: p.Name,
		Granularity: "perblock", Local: local}
	if p.Module != nil {
		pc.ModulePath = p.Module.Path
	}
	data, err := json.Marshal(pc)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "pkgcfg.txt"), append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	var ins []string
	outs := []string{filepath.Join(dir, "covervars.go")}
	for _, f := range p.GoFiles {
		ins = append(ins, filepath.Join(p.Dir, f))
		outs = append(outs, filepath.Join(dir, strings.TrimSuffix(f, ".go")+".cover.go"))
	}
	if err := os.WriteFile(filepath.Join(dir, "coveroutfiles.txt"), []byte(strings.Join(outs, "\n")+"\n"), 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(p.ImportPath))
	args := append([]string{"-pkgcfg", filepath.Join(dir, "pkgcfg.txt"), "-mode", mode,
		"-var", fmt.Sprintf("goCover_%x_", sum[:6]), "-outfilelist", filepath.Join(dir, "coveroutfiles.txt")}, ins...)
	cmd := exec.Command(tool, args...)
	cmd.Dir = dir
	if msg, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, msg)
	}
	var fix coverFixup
	data, err = os.ReadFile(pc.OutConfig)
	if err == nil {
		err = json.Unmarshal(data, &fix)
	}
	if err != nil {
		return nil, fmt.Errorf("the cover tool's config: %v", err)
	}
	files := map[string][]byte{}
	var counters []string
	var meta []byte
	for i, o := range outs {
		src, err := os.ReadFile(o)
		if err != nil {
			return nil, err
		}
		name := filepath.Join(p.Dir, "zz_marmotcover_vars.go")
		if i > 0 {
			name = ins[i-1]
		}
		if i == 0 {
			if src, meta, err = takeMeta(o, src, fix.MetaVar); err != nil {
				return nil, err
			}
			if len(meta) != fix.MetaLen {
				return nil, fmt.Errorf("the cover tool's meta-data: %d bytes, its config says %d", len(meta), fix.MetaLen)
			}
		}
		files[name] = src
		for _, c := range counterVars(o, src, fix.CounterPrefix) {
			// The meta-data and package id vars share the prefix.
			if c != fix.MetaVar && c != fix.PkgIdVar {
				counters = append(counters, c)
			}
		}
	}
	sort.Strings(counters)
	// In a test the package under test is not the program's main package,
	// even when its name is main: the test main runs the hook.
	init, err := coverInitFile(p, mode, fix, meta, counters, p.Name == "main" && !b.cfg.Test)
	if err != nil {
		return nil, err
	}
	// The first file of the package (go list sorts them): its variable is
	// the first one initialized.
	files[filepath.Join(p.Dir, "0_marmotcover_init.go")] = init
	return files, nil
}

// counterVars returns the variables with the prefix that src declares as
// arrays (the counters; the meta-data var is an array too, the caller
// drops it).
func counterVars(name string, src []byte, prefix string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil || prefix == "" {
		return nil
	}
	var out []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			if _, ok := vs.Type.(*ast.ArrayType); !ok {
				continue
			}
			for _, id := range vs.Names {
				if strings.HasPrefix(id.Name, prefix) {
					out = append(out, id.Name)
				}
			}
		}
	}
	return out
}

// takeMeta removes the meta-data variable metaVar from src, the cover
// tool's variables file, and returns the file and the meta-data bytes.
// coverInitFile gives the bytes as a constant: an initializer that read the
// variable would depend on it, and Go's initialization order could then run
// other initializers of the package first (cmd/compile registers the
// meta-data before any of them, outside that order).
func takeMeta(name string, src []byte, metaVar string) ([]byte, []byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR || len(g.Specs) != 1 {
			continue
		}
		vs := g.Specs[0].(*ast.ValueSpec)
		if len(vs.Names) != 1 || vs.Names[0].Name != metaVar || len(vs.Values) != 1 {
			continue
		}
		lit, ok := vs.Values[0].(*ast.CompositeLit)
		if !ok {
			break
		}
		meta := make([]byte, 0, len(lit.Elts))
		for _, e := range lit.Elts {
			b, ok := e.(*ast.BasicLit)
			if !ok {
				return nil, nil, fmt.Errorf("%s: meta-data element %T", name, e)
			}
			v, err := strconv.ParseUint(b.Value, 0, 8)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: meta-data element: %v", name, err)
			}
			meta = append(meta, byte(v))
		}
		start, end := fset.Position(g.Pos()).Offset, fset.Position(g.End()).Offset
		out := append(append([]byte{}, src[:start]...), src[end:]...)
		return out, meta, nil
	}
	return nil, nil, fmt.Errorf("%s: no meta-data variable %s", name, metaVar)
}

// coverInitFile is the Go source of what cmd/compile's coverage fixup adds
// to package p: the meta-data registration (runtime.addCovMeta), the
// counter registration, and in the program's main package (main)
// runtime/coverage's init hook.
//
// cmd/compile registers the meta-data first in the package's init, before
// any variable initializer, as instrumented functions that such an
// initializer calls write the package id into their counters. Here the
// registration is the initializer of the first variable of the package
// (the file sorts first), and it reads only the package id variable. Every
// instrumented function reads that variable too, so Go's initialization
// order puts the registration before any initializer that calls one. The
// counter arrays are registered in an init function: only the exit hook
// reads the list, and counts written before that are in the arrays.
func coverInitFile(p coverPackage, mode string, fix coverFixup, meta []byte, counters []string, main bool) ([]byte, error) {
	if len(fix.MetaHash) != 32 {
		return nil, fmt.Errorf("meta-data hash %q", fix.MetaHash)
	}
	var hash strings.Builder
	for i := 0; i < 32; i += 2 {
		fmt.Fprintf(&hash, "0x%s, ", fix.MetaHash[i:i+2])
	}
	var w strings.Builder
	fmt.Fprintf(&w, "// Code generated by marmot -cover. DO NOT EDIT.\n\npackage %s\n\n", p.Name)
	w.WriteString("import (\n\t_ \"runtime/coverage\"\n\t\"unsafe\"\n)\n\n")
	w.WriteString("//go:linkname marmotCovAddMeta internal/coverage/rtcov.AddMeta\n")
	w.WriteString("func marmotCovAddMeta(p unsafe.Pointer, dlen uint32, hash [16]byte, pkgpath string, pkgid int, cmode uint8, cgran uint8) uint32\n\n")
	w.WriteString("//go:linkname marmotCovAddCounters internal/coverage/rtcov.marmotAddCovCounters\n")
	w.WriteString("func marmotCovAddCounters(p unsafe.Pointer, n int)\n\n")
	if main {
		w.WriteString("//go:linkname marmotCovInitHook runtime/coverage.initHook\n")
		w.WriteString("func marmotCovInitHook(istest bool)\n\n")
	}
	fmt.Fprintf(&w, "const marmotCovMeta = %q\n\n", meta)
	w.WriteString("var _ = marmotCovRegister()\n\n")
	w.WriteString("func marmotCovRegister() int {\n")
	// The data pointer of the string, without unsafe.StringData (Go 1.20):
	// the module's go version may be older.
	w.WriteString("\tm := marmotCovMeta\n")
	// pkgid -1: not one of the runtime packages that have fixed ids
	// (internal/coverage HardCodedPkgID), as std is not covered.
	fmt.Fprintf(&w, "\tid := marmotCovAddMeta(*(*unsafe.Pointer)(unsafe.Pointer(&m)), %d, [16]byte{%s}, %q, -1, %d, 1)\n",
		len(meta), hash.String(), p.ImportPath, coverModes[mode])
	w.WriteString("\tif id == 0 {\n\t\tpanic(\"coverage: package map collision\")\n\t}\n")
	fmt.Fprintf(&w, "\t%s = id\n", fix.PkgIdVar)
	w.WriteString("\treturn 0\n}\n\n")
	w.WriteString("func init() {\n")
	for _, c := range counters {
		fmt.Fprintf(&w, "\tmarmotCovAddCounters(unsafe.Pointer(&%s[0]), len(%s))\n", c, c)
	}
	if main {
		w.WriteString("\tmarmotCovInitHook(false)\n")
	}
	w.WriteString("}\n")
	return []byte(w.String()), nil
}
