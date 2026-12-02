package mgo

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
)

// Reached returns the files of files (the .mgo files of the module that
// holds dir) that a build of patterns in dir can use: those of the
// packages the patterns name, and of the packages of the module that
// these import, directly or not, through .go or .mgo files. Build
// constraints are not evaluated, so a file of any configuration counts.
// Patterns outside the module reach nothing.
//
// A build that reaches no .mgo file gets no overlay, and so stays byte
// for byte the build of today: any overlay turns off the incremental
// build, which emits other code.
func Reached(dir string, patterns []string, files []File) ([]File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	modPath := ""
	if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		modPath = modfile.ModulePath(data)
	}
	seen := map[string]bool{}
	var queue []string
	push := func(d string) {
		if !seen[d] {
			seen[d] = true
			queue = append(queue, d)
		}
	}
	inModule := func(ip string) (string, bool) {
		if modPath == "" || (ip != modPath && !strings.HasPrefix(ip, modPath+"/")) {
			return "", false
		}
		return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(ip, modPath))), true
	}
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	for _, p := range patterns {
		if p == "all" {
			walkDirs(root, push)
			continue
		}
		if strings.HasSuffix(p, ".go") || strings.HasSuffix(p, Ext) {
			// go run main.go: the package of the files
			push(filepath.Dir(join(abs, p)))
			continue
		}
		base, rec := strings.CutSuffix(p, "/...")
		if p == "..." {
			base, rec = ".", true
		}
		var d string
		if base == "." || base == ".." || strings.HasPrefix(base, "./") || strings.HasPrefix(base, "../") || filepath.IsAbs(base) {
			d = join(abs, base)
		} else if md, ok := inModule(base); ok {
			d = md
		} else {
			continue // the standard library or another module
		}
		if rec {
			walkDirs(d, push)
		} else {
			push(d)
		}
	}
	fset := token.NewFileSet()
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || !(strings.HasSuffix(n, ".go") || strings.HasSuffix(n, Ext)) {
				continue
			}
			src, err := os.ReadFile(filepath.Join(d, n))
			if err != nil {
				continue
			}
			f, _ := parser.ParseFile(fset, n, src, parser.ImportsOnly)
			if f == nil {
				continue
			}
			for _, is := range f.Imports {
				ip, err := strconv.Unquote(is.Path.Value)
				if err != nil {
					continue
				}
				if md, ok := inModule(ip); ok {
					push(md)
				}
			}
		}
	}
	var out []File
	for _, f := range files {
		if seen[filepath.Dir(f.Name)] {
			out = append(out, f)
		}
	}
	return out, nil
}

func join(abs, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(abs, p)
}

// walkDirs calls push for d and every directory under it that the go
// command would list: not testdata, vendor, hidden or _ prefixed, and not
// in a nested module.
func walkDirs(d string, push func(string)) {
	_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		if p != d {
			n := e.Name()
			if n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
		}
		push(p)
		return nil
	})
}
