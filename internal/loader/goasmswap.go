package loader

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	goasmSwapState.files, goasmSwapState.sfiles = nil, nil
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
	files, sfiles := map[string][]byte{}, map[string][]string{}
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
			continue
		}
		refuse := func(why string) {
			fmt.Fprintf(os.Stderr, "marmot: MARMOT_GOASM: %s: %s. marmot builds the package from its pure Go files.\n", path, why)
		}
		// The swap happens at parse time, after go list: a package the
		// assembly-only files import must already be an import of the
		// fallback files, or the type checker cannot resolve it.
		var extra []string
		for _, imp := range a.Imports {
			if !slices.Contains(f.Imports, imp) {
				extra = append(extra, imp)
			}
		}
		if len(extra) > 0 {
			refuse("its assembly files need imports that its pure Go files do not have (" + strings.Join(extra, ", ") + ")")
			continue
		}
		pk, err := tool.Assemble(path, ss)
		if err != nil {
			refuse(err.Error())
			continue
		}
		if err := pk.Check(func(string) bool { return false }); err != nil {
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
		for _, g := range fOnly {
			if g != carrier {
				files[filepath.Join(f.Dir, g)] = []byte("package " + a.Name + "\n")
			}
		}
		sfiles[path] = ss
	}
	goasmSwapState.Lock()
	goasmSwapState.files, goasmSwapState.sfiles = files, sfiles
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
