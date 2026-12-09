package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

type genFlags struct {
	check  *bool
	output outputFlags
}

func newGenFlags() (*flag.FlagSet, *genFlags) {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	f := &genFlags{}
	f.check = fs.Bool("check", false, "write nothing, and exit 1 if an output is missing or stale")
	f.output = addOutputFlags(fs)
	return fs, f
}

// cmdGen implements marmot gen [-check] [files, dirs or ./...]: it lowers
// .mgo files to NAME.mgo.go files that gc builds. With -check it writes
// nothing and exits 1 when an output on disk is missing or differs.
func cmdGen(args []string) int {
	flags, gf := newGenFlags()
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		return usageError("gen", err)
	}
	rep := gf.output.reporter("gen")
	targets := flags.Args()
	if len(targets) == 0 {
		targets = []string{"./..."}
	}
	names, err := mgoFiles(targets)
	if err != nil {
		return rep.Usage("marmot gen: " + err.Error())
	}
	if len(names) == 0 {
		fmt.Fprintln(os.Stderr, "marmot gen: no .mgo files")
		return 0
	}
	// The type pass sees every .mgo file of the module, since a package
	// may import another package that has .mgo files.
	all, err := mgo.ModuleFiles(".")
	if err != nil {
		return rep.Fail(err)
	}
	var files []mgo.File
	for _, n := range names {
		src, err := os.ReadFile(n)
		if err != nil {
			return rep.Fail(err)
		}
		files = append(files, mgo.File{Name: n, Src: src})
	}
	wd, _ := os.Getwd()
	// A program outside marmot's module may import its host packages (vec):
	// the type pass finds them through the root, as a build does.
	root, _ := driver.FindRoot()
	all = append(all, files...)
	outs, genErr := mgo.Gen(files, mgo.PackagesArity(wd, mgo.HostEnv(wd, root, os.Environ(), all), all))
	if _, ok := genErr.(mgo.ErrorList); genErr != nil && !ok {
		return rep.Fail(genErr)
	}
	status := 0
	for _, o := range outs {
		old, err := os.ReadFile(o.Name)
		if err == nil && bytes.Equal(old, o.Src) {
			continue
		}
		rel := diag.RelPath(rep.Dir, o.Name)
		if *gf.check {
			what := "stale"
			if errors.Is(err, fs.ErrNotExist) {
				what = "missing"
			}
			fmt.Printf("%s: %s\n", rel, what)
			status = 1
			continue
		}
		if err := os.WriteFile(o.Name, o.Src, 0o644); err != nil {
			return rep.Fail(err)
		}
		fmt.Println(rel)
	}
	if genErr != nil {
		return rep.Fail(genErr)
	}
	return status
}

// mgoFiles expands files, directories and dir/... patterns to .mgo files,
// skipping testdata, vendor and hidden directories.
func mgoFiles(targets []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, t := range targets {
		recursive := strings.HasSuffix(t, "/...")
		t = strings.TrimSuffix(t, "/...")
		if t == "" {
			t = "."
		}
		st, err := os.Stat(t)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			if !strings.HasSuffix(t, mgo.Ext) {
				return nil, fmt.Errorf("%s is not a %s file", t, mgo.Ext)
			}
			if a, err := filepath.Abs(t); err == nil && !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
			continue
		}
		_ = filepath.WalkDir(t, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			n := d.Name()
			if d.IsDir() {
				if p != t && (!recursive || n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(n, mgo.Ext) && !strings.HasPrefix(n, ".") && !strings.HasPrefix(n, "_") {
				if a, err := filepath.Abs(p); err == nil && !seen[a] {
					seen[a] = true
					out = append(out, a)
				}
			}
			return nil
		})
	}
	sort.Strings(out)
	return out, nil
}
