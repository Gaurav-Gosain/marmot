package mgo

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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
	seen, _, err := reach(dir, patterns)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, f := range files {
		if seen[filepath.Dir(f.Name)] {
			out = append(out, f)
		}
	}
	return out, nil
}

// ReachedFiles returns what Reached(dir, patterns, ModuleFiles(dir))
// returns, sorted, without the walk of the whole module: it reads only the
// packages that the build reaches. In the marmot tree the walk read every
// directory of build/, the cache that other builds write and remove.
func ReachedFiles(dir string, patterns []string) ([]File, error) {
	_, files, err := reach(dir, patterns)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, err
}

// reach returns the package directories a build of patterns in dir
// reaches, and the .mgo files among them that ModuleFiles lists.
func reach(dir string, patterns []string) (map[string]bool, []File, error) {
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, err
	}
	modPath := ""
	if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		modPath = modfile.ModulePath(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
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
			if err := walkDirs(root, push); err != nil {
				return nil, nil, err
			}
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
			if err := walkDirs(d, push); err != nil {
				return nil, nil, err
			}
		} else {
			push(d)
		}
	}
	fset := token.NewFileSet()
	var mgos []File
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		ents, err := os.ReadDir(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		keep := listed(root, d)
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || !(strings.HasSuffix(n, ".go") || strings.HasSuffix(n, Ext)) {
				continue
			}
			mgo := strings.HasSuffix(n, Ext)
			if mgo && !e.Type().IsRegular() {
				continue
			}
			src, err := os.ReadFile(filepath.Join(d, n))
			if errors.Is(err, fs.ErrNotExist) {
				continue // the entry vanished after ReadDir
			}
			if err != nil {
				return nil, nil, err
			}
			if keep && mgo {
				mgos = append(mgos, File{Name: filepath.Join(d, n), Src: src})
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
	return seen, mgos, nil
}

// listed reports whether ModuleFiles(root) walks directory d: d is under
// root, no directory from root down to d is testdata, vendor, hidden or _
// prefixed, and none below root holds a go.mod (a nested module).
func listed(root, d string) bool {
	rel, err := filepath.Rel(root, d)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if rel == "." {
		return true
	}
	p := root
	for _, n := range strings.Split(rel, string(filepath.Separator)) {
		if n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
			return false
		}
		p = filepath.Join(p, n)
		if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
			return false
		}
	}
	return true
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
func walkDirs(d string, push func(string)) error {
	return filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !e.IsDir() {
			return err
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
