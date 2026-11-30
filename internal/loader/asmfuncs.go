package loader

import (
	"bufio"
	"go/ast"
	"os"
	"strings"

	"golang.org/x/tools/go/packages"
)

// AsmFunc is a function of a module package whose body is Go assembly that
// marmot does not build: a declaration without a Go body, implemented by a
// TEXT symbol of a .s file of the package, with no jump stub the loader
// rewrites (asmJumps) and no //go:linkname. The driver names it when the
// link fails on its symbol (fzf's algo.IndexByteTwo in indexbyte2_arm64.s).
type AsmFunc struct {
	Pkg, Name, File string
}

// AsmFuncs lists the AsmFuncs of pkgs (the standard library is left out:
// lib/src replaces its assembly).
func AsmFuncs(pkgs []*packages.Package) []AsmFunc {
	var out []AsmFunc
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		texts := asmTexts(p.OtherFiles)
		if len(texts) == 0 {
			continue
		}
		jumps := asmJumps(p)
		linked := map[string]bool{}
		for _, f := range p.Syntax {
			for _, cg := range f.Comments {
				for _, c := range cg.List {
					if rest, ok := strings.CutPrefix(c.Text, "//go:linkname "); ok {
						if fs := strings.Fields(rest); len(fs) > 0 {
							linked[fs[0]] = true
						}
					}
				}
			}
		}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body != nil || fd.Recv != nil {
					continue
				}
				name := fd.Name.Name
				if _, ok := jumps[name]; ok || linked[name] {
					continue
				}
				if file, ok := texts[name]; ok {
					out = append(out, AsmFunc{Pkg: p.PkgPath, Name: name, File: file})
				}
			}
		}
	}
	return out
}

// asmTexts maps the package-level TEXT symbols (TEXT ·Name(SB), also with
// an ABI selector, ·Name<ABIInternal>(SB)) of the .s files to their file.
func asmTexts(files []string) map[string]string {
	out := map[string]string{}
	for _, file := range files {
		if !strings.HasSuffix(file, ".s") {
			continue
		}
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			rest, ok := strings.CutPrefix(line, "TEXT")
			if !ok {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) == 0 || !strings.HasPrefix(fields[0], "·") {
				continue
			}
			name := strings.TrimPrefix(fields[0], "·")
			if i := strings.IndexAny(name, "<("); i >= 0 {
				name = name[:i]
			}
			if name != "" {
				if _, seen := out[name]; !seen {
					out[name] = file
				}
			}
		}
		_ = f.Close() // read only
	}
	return out
}
