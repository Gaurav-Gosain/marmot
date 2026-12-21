package mgo

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
)

// ModuleFiles returns the .mgo files of the module that holds dir (or of
// dir alone outside a module), with absolute names, sorted. It skips what
// the go command skips: testdata and vendor directories, names that start
// with a dot or an underscore, and nested modules. An entry that goes away
// during the walk is skipped: the module may hold directories that other
// processes write and remove, such as build output (a backend lit test
// failed when the example it built walked the tree while another test
// removed its cache directory).
func ModuleFiles(dir string) ([]File, error) {
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, err
	}
	var files []File
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p != root {
				return nil
			}
			return err
		}
		name := e.Name()
		if e.IsDir() {
			if p == root {
				return nil
			}
			if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, Ext) || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !e.Type().IsRegular() {
			return nil
		}
		src, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		files = append(files, File{Name: p, Src: src})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, err
}

// ModuleRoot returns the directory of the go.mod that holds dir, or dir
// itself outside a module.
func ModuleRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		up := filepath.Dir(d)
		if up == d {
			return dir, nil
		}
		d = up
	}
}

// ListOverlay returns an overlay for go list over patterns in dir: the
// outputs of the reached .mgo files as the type pass lowers them, which
// have the right package clauses and imports without running the go
// command. WriteOverlay turns it into a go -overlay file.
func ListOverlay(dir string, patterns []string) (map[string][]byte, error) {
	files, err := ModuleFiles(dir)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	if files, err = Reached(dir, patterns, files); err != nil || len(files) == 0 {
		return nil, err
	}
	over := map[string][]byte{}
	for _, o := range TypePass(files) {
		over[o.Name] = o.Src
	}
	return over, nil
}

// WriteOverlay writes over to files under tmp and returns the path of a go
// -overlay JSON file that names them.
func WriteOverlay(over map[string][]byte, tmp string) (string, error) {
	repl := map[string]string{}
	i := 0
	for name, src := range over {
		p := filepath.Join(tmp, strconv.Itoa(i)+".go")
		i++
		if err := os.WriteFile(p, src, 0o644); err != nil {
			return "", err
		}
		repl[name] = p
	}
	data, err := json.Marshal(map[string]any{"Replace": repl})
	if err != nil {
		return "", err
	}
	p := filepath.Join(tmp, "overlay.json")
	return p, os.WriteFile(p, data, 0o644)
}

// ModuleOverlay lowers the .mgo files of the module that holds dir that a
// build of patterns can use (Reached) and returns a build overlay: the
// path of each output to its text. root is the marmot root, whose host
// packages the files may import (HostEnv). env is
// the environment of the go command for the type pass. cache, when not
// empty, is the directory of the type pass cache, and salt names what
// else its answers depend on (the tool and the target). The files with gen
// errors are left out of the overlay, and their errors returned in errs:
// they matter only when the build needs their package.
func ModuleOverlay(dir, root string, patterns, env []string, cache, salt string) (over map[string][]byte, errs ErrorList, err error) {
	files, err := ModuleFiles(dir)
	if err != nil || len(files) == 0 {
		return nil, nil, err
	}
	if files, err = Reached(dir, patterns, files); err != nil || len(files) == 0 {
		return nil, nil, err
	}
	arity := PackagesArity(dir, HostEnv(dir, root, env, files), files)
	if cache != "" {
		root, err := ModuleRoot(dir)
		if err != nil {
			return nil, nil, err
		}
		arity = CachedArity(cache, root, salt, files, arity)
	}
	outs, err := Gen(files, arity)
	if el, ok := err.(ErrorList); ok {
		errs, err = el, nil
	}
	if err != nil {
		return nil, nil, err
	}
	over = make(map[string][]byte, len(outs))
	for _, o := range outs {
		if o.Cgo || importsC(o.Src) {
			// The cgo steps of the build read their files from disk, not
			// from the overlay: a file with a C import builds from the
			// output marmot gen wrote.
			if disk, err := os.ReadFile(o.Name); err != nil || !bytes.Equal(disk, o.Src) {
				errs = append(errs, Error{File: o.Mgo, Line: 1, Col: 1, Code: CodeCImport,
					Msg: "a .mgo file with a C import builds from its output on disk: run marmot gen to write " + filepath.Base(o.Name)})
			}
			continue
		}
		over[o.Name] = o.Src
	}
	errs.sort()
	if len(errs) == 0 {
		errs = nil
	}
	return over, errs, nil
}

// importsC reports whether src imports "C": a cgo file, whose cgo step
// reads it from disk.
func importsC(src []byte) bool {
	if !bytes.Contains(src, []byte(`"C"`)) {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.ImportsOnly)
	if err != nil {
		return false
	}
	for _, is := range f.Imports {
		if is.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// HostEnv returns env for the go command of the type pass. When a file
// imports a host package of marmot (vec, web, workers) from a module that
// does not require marmot, GOFLAGS gets the -modfile of package hostmod
// (PackagesChecker moves it to the go list command line),
// as the build's load does: the type pass then resolves the package from
// any module, on any target.
func HostEnv(dir, root string, env []string, files []File) []string {
	if root == "" {
		return env
	}
	var b strings.Builder
	for _, f := range files {
		af, err := parser.ParseFile(token.NewFileSet(), "", f.Src, parser.ImportsOnly)
		if err != nil {
			continue
		}
		for _, is := range af.Imports {
			b.WriteString(is.Path.Value + "\n")
		}
	}
	flag := hostmod.Retry(dir, root, env, b.String())
	if flag == "" {
		return env
	}
	out := append([]string{}, env...)
	for i := len(out) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(out[i], "GOFLAGS="); ok {
			out[i] = "GOFLAGS=" + strings.TrimSpace(v+" "+flag)
			return out
		}
	}
	return append(out, "GOFLAGS="+flag)
}
