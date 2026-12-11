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
	"slices"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

type genFlags struct {
	check  *bool
	target *string
	tags   *string
	output outputFlags
}

func newGenFlags() (*flag.FlagSet, *genFlags) {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	f := &genFlags{}
	f.check = fs.Bool("check", false, "write nothing, and exit 1 if an output is missing or stale")
	f.target = fs.String("target", "", "the target the files build for, as marmot build -target takes it (default: the target that each file's build constraint selects, else GOOS and GOARCH, else the host)")
	f.tags = fs.String("tags", "", "comma separated build tags, as marmot build -tags takes them")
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
	root, _ := rootdir.Find()
	all = append(all, files...)
	var tags []string
	if *gf.tags != "" {
		tags = strings.Split(*gf.tags, ",")
	}
	ctx, err := driver.SourceContext(*gf.target, tags)
	if err != nil {
		return rep.Usage("marmot gen: " + err.Error())
	}
	gen := func(ctx mgo.Context, files []mgo.File) ([]mgo.Output, error) {
		cache := ""
		if root != "" {
			cache = loader.GoCache(root)
		}
		env := ctx.Env(os.Environ(), cache)
		return mgo.Gen(files, mgo.PackagesArity(wd, mgo.HostEnv(wd, root, env, all), all))
	}
	outs, genErr := gen(ctx, files)
	if *gf.target == "" && len(tags) == 0 {
		outs, genErr = genOtherTargets(gen, ctx, files, outs, genErr)
	}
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

// genTargets are the targets marmot gen tries for the .mgo files of a
// package that the type pass did not load for the host.
var genTargets = []string{"web", "wasip1/wasm", "js/wasm", "workers"}

// genOtherTargets lowers again the files that the first run of gen, in
// ctx, reported as not loaded (mgo.CodeNotLoaded) and that ctx leaves out
// (their build constraint or file name). The files of each package go
// to the one target of genTargets that selects all of them: for a web
// program (//go:build marmot_web) that is -target web. Files with no such
// target, or more than one, keep their error: the user names the target.
func genOtherTargets(gen func(mgo.Context, []mgo.File) ([]mgo.Output, error), ctx mgo.Context, files []mgo.File, outs []mgo.Output, genErr error) ([]mgo.Output, error) {
	el, ok := genErr.(mgo.ErrorList)
	if !ok {
		return outs, genErr
	}
	left := map[string]bool{}
	for _, f := range files {
		left[f.Name] = !ctx.Includes(f)
	}
	notLoaded := map[string]bool{}
	for _, e := range el {
		if e.Code == mgo.CodeNotLoaded && left[e.File] {
			notLoaded[e.File] = true
		}
	}
	byDir := map[string][]mgo.File{}
	var dirs []string
	for _, f := range files {
		if !notLoaded[f.Name] {
			continue
		}
		d := filepath.Dir(f.Name)
		if byDir[d] == nil {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], f)
	}
	var rest error = slices.DeleteFunc(slices.Clone(el), func(e mgo.Error) bool { return notLoaded[e.File] })
	if len(rest.(mgo.ErrorList)) == 0 {
		rest = nil
	}
	for _, d := range dirs {
		var fit []string
		var fitCtx mgo.Context
		for _, t := range genTargets {
			c, err := driver.SourceContext(t, nil)
			if err == nil && !slices.ContainsFunc(byDir[d], func(f mgo.File) bool { return !c.Includes(f) }) {
				fit, fitCtx = append(fit, t), c
			}
		}
		if len(fit) != 1 {
			var keep mgo.ErrorList
			for _, e := range el {
				if notLoaded[e.File] && filepath.Dir(e.File) == d {
					if len(fit) > 1 {
						e.Msg += " (more than one target selects it: " + strings.Join(fit, ", ") + ")"
					}
					keep = append(keep, e)
				}
			}
			rest = joinGenErrs(rest, keep)
			continue
		}
		o, err := gen(fitCtx, byDir[d])
		if _, ok := err.(mgo.ErrorList); err != nil && !ok {
			return nil, err
		}
		outs = append(outs, o...)
		rest = joinGenErrs(rest, err)
	}
	return outs, rest
}

// joinGenErrs merges the gen errors of two runs. An error that is not an
// mgo.ErrorList stays as it is.
func joinGenErrs(a, b error) error {
	if b == nil {
		return a
	}
	if a == nil {
		return b
	}
	ea, oka := a.(mgo.ErrorList)
	eb, okb := b.(mgo.ErrorList)
	if !oka || !okb {
		return errors.Join(a, b)
	}
	el := append(append(mgo.ErrorList{}, ea...), eb...)
	sort.Slice(el, func(i, j int) bool {
		if el[i].File != el[j].File {
			return el[i].File < el[j].File
		}
		if el[i].Line != el[j].Line {
			return el[i].Line < el[j].Line
		}
		return el[i].Col < el[j].Col
	})
	return el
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
