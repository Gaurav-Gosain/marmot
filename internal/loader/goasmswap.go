package loader

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// Slice 1b of the assembly importer: a module package with a pure Go
// fallback behind a build tag (purego, noasm, math_big_pure_go) builds
// from its assembly files when the importer takes the assembly. The go
// command lists the fallback files (today's tags) and refuses overlays
// beneath GOMODCACHE, so the swap happens at parse time: a listed
// fallback file (the carrier) holds the merged assembly-only Go files,
// behind //line directives, and the other fallback-only files are empty.

// fallbackTags are the tags that select pure Go fallbacks (setup).
var fallbackTags = map[string]bool{"purego": true, "noasm": true, "math_big_pure_go": true}

// goasmSwapState is the file swap of the current load.
var goasmSwapState struct {
	sync.Mutex
	files  map[string][]byte   // listed file -> its content for the parser
	sfiles map[string][]string // package path -> its .s files
	extra  map[string][]string // package path -> imports only its assembly-side files have
}

// asmListPkg is the part of go list -json the pre-pass reads.
type asmListPkg struct {
	ImportPath, Name, Dir string
	GoFiles, SFiles       []string
	Imports               []string
	CgoFiles              []string
	Standard              bool
	Module                *struct{ Path string }
}

// goList runs go list -deps -e -json on patterns with GOFLAGS flags.
func goList(pcfg *packages.Config, patterns []string, flags string) (map[string]*asmListPkg, error) {
	args := []string{"list", "-e", "-deps", "-json=ImportPath,Name,Dir,GoFiles,SFiles,Imports,CgoFiles,Standard,Module"}
	args = append(args, pcfg.BuildFlags...)
	if len(pcfg.Overlay) > 0 {
		dir, err := os.MkdirTemp("", "goasm-overlay")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		rep := map[string]string{}
		for i, name := range slices.Sorted(maps.Keys(pcfg.Overlay)) {
			f := filepath.Join(dir, fmt.Sprintf("%d.go", i))
			if err := os.WriteFile(f, pcfg.Overlay[name], 0o644); err != nil {
				return nil, err
			}
			rep[name] = f
		}
		b, err := json.Marshal(map[string]any{"Replace": rep})
		if err != nil {
			return nil, err
		}
		ov := filepath.Join(dir, "overlay.json")
		if err := os.WriteFile(ov, b, 0o644); err != nil {
			return nil, err
		}
		args = append(args, "-overlay="+ov)
	}
	cmd := exec.Command("go", append(args, patterns...)...)
	cmd.Dir = pcfg.Dir
	cmd.Env = append(slices.Clone(pcfg.Env), "GOFLAGS="+flags)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s (GOFLAGS=%s): %v: %s", strings.Join(args, " "), flags, err, strings.TrimSpace(stderr.String()))
	}
	pkgs := map[string]*asmListPkg{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		p := new(asmListPkg)
		if err := dec.Decode(p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		pkgs[p.ImportPath] = p
	}
	return pkgs, nil
}

// asmFlags is GOFLAGS of the load without the fallback tags.
func asmFlags(env []string) (today, asm string) {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "GOFLAGS="); ok {
			today = v
		}
	}
	var fs []string
	for _, f := range strings.Fields(today) {
		if v, ok := strings.CutPrefix(f, "-tags="); ok {
			var keep []string
			for _, t := range strings.Split(v, ",") {
				if !fallbackTags[t] {
					keep = append(keep, t)
				}
			}
			f = "-tags=" + strings.Join(keep, ",")
		}
		fs = append(fs, f)
	}
	return today, strings.Join(fs, " ")
}

// goasmPrepass computes the file swap of the load (MARMOT_GOASM=1): for
// each module package whose file list differs without the fallback tags
// and whose assembly the importer takes. A package it refuses keeps its
// fallback files; the refusal shows when the package is planned again
// after the load (goasmTexts).
func goasmPrepass(pcfg *packages.Config, patterns []string) error {
	goasmSwapState.Lock()
	goasmSwapState.files, goasmSwapState.sfiles, goasmSwapState.extra = nil, nil, nil
	goasmSwapState.Unlock()
	today, asm := asmFlags(pcfg.Env)
	if today == asm {
		return nil
	}
	withAsm, err := goList(pcfg, patterns, asm)
	if err != nil {
		return err
	}
	var cands []string
	for path, p := range withAsm {
		if !p.Standard && p.Module != nil && len(p.SFiles) > 0 && len(p.CgoFiles) == 0 {
			cands = append(cands, path)
		}
	}
	if len(cands) == 0 {
		return nil
	}
	withFallback, err := goList(pcfg, cands, today)
	if err != nil {
		return err
	}
	goasmTool.Lock()
	tool := goasmTool.t
	goasmTool.Unlock()
	files, sfiles, extras := map[string][]byte{}, map[string][]string{}, map[string][]string{}
	refused := map[string]bool{} // candidates that keep their fallback
	own := map[string][]string{} // package path -> its keys in files
	for _, path := range slices.Sorted(slices.Values(cands)) {
		a, f := withAsm[path], withFallback[path]
		if f == nil || len(f.GoFiles) == 0 || slices.Equal(a.GoFiles, f.GoFiles) {
			continue // the same files: slice 1a plans it after the load
		}
		var ss []string
		for _, s := range a.SFiles {
			ss = append(ss, filepath.Join(a.Dir, s))
		}
		if !supportedTool(tool) {
			refused[path] = true
			continue
		}
		refuse := func(why string) {
			refused[path] = true
			fmt.Fprintf(os.Stderr, "marmot: MARMOT_GOASM: %s: %s. marmot builds the package from its pure Go files.\n", path, why)
		}
		// The swap happens at parse time, after go list: the imports only
		// the assembly-side files have get their packages and edges from
		// goasmAddImports.
		var extra []string
		for _, imp := range a.Imports {
			if !slices.Contains(f.Imports, imp) {
				extra = append(extra, imp)
			}
		}
		pk, err := tool.Assemble(path, ss)
		if err != nil {
			refuse(err.Error())
			continue
		}
		// Before the type check: a package-level var of the Go files the
		// swap keeps, which goasmGoVar accepts after it.
		vars := map[string]bool{}
		for _, g := range a.GoFiles {
			declaredVars(filepath.Join(a.Dir, g), path, vars)
		}
		if err := pk.Check(func(name string) bool { return vars[name] }); err != nil {
			refuse(err.Error())
			continue
		}
		inA := map[string]bool{}
		for _, g := range a.GoFiles {
			inA[g] = true
		}
		inF := map[string]bool{}
		var fOnly, common []string
		for _, g := range f.GoFiles {
			inF[g] = true
			if inA[g] {
				common = append(common, g)
			} else {
				fOnly = append(fOnly, g)
			}
		}
		var aOnly []string
		for _, g := range a.GoFiles {
			if !inF[g] {
				aOnly = append(aOnly, g)
			}
		}
		carrier := ""
		var names []string
		if len(fOnly) > 0 {
			carrier = fOnly[0]
		} else if len(aOnly) > 0 {
			carrier = common[0]
			names = append(names, carrier)
		} else {
			refused[path] = true
			continue
		}
		names = append(names, aOnly...)
		var srcs [][]byte
		var abs []string
		for _, n := range names {
			b, err := os.ReadFile(filepath.Join(a.Dir, n))
			if err != nil {
				return err
			}
			srcs = append(srcs, b)
			abs = append(abs, filepath.Join(a.Dir, n))
		}
		merged := []byte("package " + a.Name + "\n")
		if len(srcs) > 0 {
			if merged, err = mergeGoFiles(a.Name, abs, srcs); err != nil {
				refuse(err.Error())
				continue
			}
		}
		files[filepath.Join(f.Dir, carrier)] = merged
		own[path] = append(own[path], filepath.Join(f.Dir, carrier))
		for _, g := range fOnly {
			if g != carrier {
				files[filepath.Join(f.Dir, g)] = []byte("package " + a.Name + "\n")
				own[path] = append(own[path], filepath.Join(f.Dir, g))
			}
		}
		sfiles[path] = ss
		if len(extra) > 0 {
			extras[path] = extra
		}
	}
	// The packages of a module assume one another's choice: zstd picks its
	// decoder from internal/cpuinfo. A swapped package that imports a
	// package of its own module that keeps its fallback keeps its own.
	for changed := true; changed; {
		changed = false
		for _, path := range slices.Sorted(maps.Keys(sfiles)) {
			a := withAsm[path]
			for _, imp := range a.Imports {
				q := withAsm[imp]
				if !refused[imp] || q == nil || q.Module == nil || a.Module == nil || q.Module.Path != a.Module.Path {
					continue
				}
				fmt.Fprintf(os.Stderr, "marmot: MARMOT_GOASM: %s: %s of its module keeps its pure Go files. marmot builds the package from its pure Go files.\n", path, imp)
				for _, k := range own[path] {
					delete(files, k)
				}
				delete(sfiles, path)
				delete(extras, path)
				refused[path] = true
				changed = true
				break
			}
		}
	}
	goasmSwapState.Lock()
	goasmSwapState.files, goasmSwapState.sfiles, goasmSwapState.extra = files, sfiles, extras
	goasmSwapState.Unlock()
	return nil
}

func supportedTool(t goasmToolT) bool { return t.Asm != "" && goasmSupported(t.GOOS, t.GOARCH) }

// goasmSwapFiles is the file swap of the current load.
func goasmSwapFiles() map[string][]byte {
	goasmSwapState.Lock()
	defer goasmSwapState.Unlock()
	return goasmSwapState.files
}

// goasmSwapSFiles is the .s files of a swapped package, or nil.
func goasmSwapSFiles(path string) []string {
	goasmSwapState.Lock()
	defer goasmSwapState.Unlock()
	return goasmSwapState.sfiles[path]
}

// goasmSwapSig hashes the swap into the configuration signature.
func goasmSwapSig(h interface{ Write([]byte) (int, error) }) {
	files := goasmSwapFiles()
	for _, n := range slices.Sorted(maps.Keys(files)) {
		s := sha256.Sum256(files[n])
		fmt.Fprintf(h, "goasm swap %s %x\n", n, s[:8])
	}
}

// readSource reads a source file as the parser sees it: the swap first.
func readSource(name string) ([]byte, error) {
	if b, ok := goasmSwapFiles()[name]; ok {
		return b, nil
	}
	return os.ReadFile(name)
}

// goasmAddImports gives the swapped packages of the graph under roots the
// imports only their assembly-side files have. go list did not see those
// files: it lists the missing packages here, without test variants, merges
// them into the graph by ID and adds the import edges, before any type
// check. The packages are reachable only through the swapped packages, so
// they are never roots: marmot test builds no test main for them.
func goasmAddImports(light *packages.Config, roots []*packages.Package) error {
	goasmSwapState.Lock()
	extra := goasmSwapState.extra
	goasmSwapState.Unlock()
	if len(extra) == 0 {
		return nil
	}
	byID := map[string]*packages.Package{}
	var swapped []*packages.Package
	packages.Visit(roots, nil, func(p *packages.Package) {
		byID[p.ID] = p
		if extra[p.PkgPath] != nil {
			swapped = append(swapped, p) // the package and its test variant
		}
	})
	var missing []string
	for _, p := range swapped {
		for _, imp := range extra[p.PkgPath] {
			if byID[imp] == nil && !slices.Contains(missing, imp) {
				missing = append(missing, imp)
			}
		}
	}
	if len(missing) > 0 {
		l := *light
		l.Tests = false
		pkgs, err := packages.Load(&l, missing...)
		if err != nil {
			return fmt.Errorf("MARMOT_GOASM: go list %s: %v", strings.Join(missing, " "), err)
		}
		mergeGraph(byID, pkgs)
	}
	for _, p := range swapped {
		for _, imp := range extra[p.PkgPath] {
			q := byID[imp]
			if q == nil {
				return fmt.Errorf("MARMOT_GOASM: %s: import %q not listed", p.ID, imp)
			}
			if p.Imports == nil {
				p.Imports = map[string]*packages.Package{}
			}
			if p.Imports[imp] == nil {
				p.Imports[imp] = q
			}
		}
	}
	return nil
}

// mergeGraph adds the packages of a second go list to byID: a package
// whose ID is there already is replaced by that one, in the imports of the
// new packages too.
func mergeGraph(byID map[string]*packages.Package, pkgs []*packages.Package) {
	var added []*packages.Package
	packages.Visit(pkgs, nil, func(q *packages.Package) {
		if byID[q.ID] == nil {
			byID[q.ID] = q
			added = append(added, q)
		}
	})
	for _, q := range added {
		for k, d := range q.Imports {
			q.Imports[k] = byID[d.ID]
		}
	}
}

// declaredVars adds the package-level variables of a Go file to vars, as
// path.name. A file that does not parse adds none.
func declaredVars(file, path string, vars map[string]bool) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
	if err != nil {
		return
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			for _, n := range s.(*ast.ValueSpec).Names {
				if n.Name != "_" {
					vars[path+"."+n.Name] = true
				}
			}
		}
	}
}
