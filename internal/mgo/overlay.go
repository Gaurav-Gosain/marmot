package mgo

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ModuleFiles returns the .mgo files of the module that holds dir (or of
// dir alone outside a module), with absolute names, sorted. It skips what
// the go command skips: testdata and vendor directories, names that start
// with a dot or an underscore, and nested modules.
func ModuleFiles(dir string) ([]File, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root := dir
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			root = d
			break
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	var files []File
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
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
		if err != nil {
			return err
		}
		files = append(files, File{Name: p, Src: src})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, err
}

// ModuleOverlay lowers every .mgo file of the module that holds dir and
// returns a build overlay: the path of each output to its text. env is
// the environment of the go command for the type pass. The files with gen
// errors are left out of the overlay, and their errors returned in errs:
// they matter only when the build needs their package.
func ModuleOverlay(dir string, env []string) (over map[string][]byte, errs ErrorList, err error) {
	files, err := ModuleFiles(dir)
	if err != nil || len(files) == 0 {
		return nil, nil, err
	}
	outs, err := Gen(files, PackagesArity(dir, env, files))
	if el, ok := err.(ErrorList); ok {
		errs, err = el, nil
	}
	if err != nil {
		return nil, nil, err
	}
	over = make(map[string][]byte, len(outs))
	for _, o := range outs {
		over[o.Name] = o.Src
	}
	return over, errs, nil
}
