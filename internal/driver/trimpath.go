package driver

import (
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
)

// trimNames maps each source file of the program to the name a -trimpath
// build records for it (in the pc table, DWARF and so in tracebacks), as go
// build -trimpath names files: a standard library file by its path under
// GOROOT/src (runtime/proc.go), a module's file by the module path, with
// @version for a dependency, and its path in the module
// (example.com/app/cmd/app/main.go, golang.org/x/text@v0.20.0/width/kind.go),
// and anything else (generated files in a cache: cgo's, -cover's) by the
// package path and the file's name. cgo's files name their source file in
// //line comments, so positions in them name the file in the package
// directory: those files get their names too. No name keeps a directory of
// this machine.
func trimNames(goroot string, pkgs []*packages.Package) map[string]string {
	out := map[string]string{}
	src := ""
	if goroot != "" {
		src = filepath.Clean(goroot) + string(filepath.Separator) + "src" + string(filepath.Separator)
	}
	for _, p := range pkgs {
		for _, f := range append(append([]string(nil), p.GoFiles...), p.CompiledGoFiles...) {
			if _, ok := out[f]; !ok {
				out[f] = trimName(src, p, f)
			}
			// cgo's x.cgo1.go has //line comments that name x.go in the
			// package directory (internal/cgo runs cgo -srcdir there).
			if base, ok := strings.CutSuffix(filepath.Base(f), ".cgo1.go"); ok && p.Dir != "" {
				if orig := filepath.Join(p.Dir, base+".go"); out[orig] == "" {
					out[orig] = trimName(src, p, orig)
				}
			}
		}
	}
	return out
}

// trimDirs maps each package directory, module directory and GOROOT/src to
// the name a -trimpath build gives it: the package path, the module path
// (with @version for a dependency), and "" for GOROOT/src. A //line comment
// can name a file that is not a source file of the program (marmot gen's
// output names main.mgo), and go/scanner makes a relative name absolute with
// the directory of the file that holds the comment. Such a file is named by
// its nearest directory here and the rest of its path, as gc's -trimpath
// rewrites dir=>importpath in every position.
func trimDirs(goroot string, pkgs []*packages.Package) map[string]string {
	out := map[string]string{}
	if goroot != "" {
		out[filepath.Join(filepath.Clean(goroot), "src")] = ""
	}
	src := ""
	if goroot != "" {
		src = filepath.Clean(goroot) + string(filepath.Separator) + "src" + string(filepath.Separator)
	}
	for _, p := range pkgs {
		if m := p.Module; m != nil && m.Dir != "" {
			mp := m.Path
			if m.Version != "" {
				mp += "@" + m.Version
			}
			if _, ok := out[filepath.Clean(m.Dir)]; !ok {
				out[filepath.Clean(m.Dir)] = mp
			}
		}
		if p.Dir == "" {
			continue
		}
		d := filepath.Clean(p.Dir)
		if _, ok := out[d]; !ok {
			out[d] = path.Dir(trimName(src, p, filepath.Join(d, "x.go")))
		}
	}
	return out
}

func trimName(gorootSrc string, p *packages.Package, f string) string {
	if gorootSrc != "" && strings.HasPrefix(f, gorootSrc) {
		return filepath.ToSlash(f[len(gorootSrc):])
	}
	// A file outside the package directory was generated in a cache (cgo's
	// files are in build/cache/cgo, which is in the module of a program in
	// marmot's own tree).
	if p.Dir != "" && !within(p.Dir, f) {
		return p.PkgPath + "/" + filepath.Base(f)
	}
	if m := p.Module; m != nil && m.Dir != "" {
		if rel, err := filepath.Rel(m.Dir, f); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			mp := m.Path
			if m.Version != "" {
				mp += "@" + m.Version
			}
			return mp + "/" + filepath.ToSlash(rel)
		}
	}
	return p.PkgPath + "/" + filepath.Base(f)
}

// within reports whether file f is in directory dir or below it.
func within(dir, f string) bool {
	rel, err := filepath.Rel(dir, f)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
