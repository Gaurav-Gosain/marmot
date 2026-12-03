package check

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// runMgo checks the .mgo files under the checked directory with marmot
// gen alone, with no gopls and no build: the gen errors (M0400 and up,
// with the exhaustiveness of match), the gen warnings (M0402), outputs on
// disk that marmot gen would write differently (M0416), and library files
// without an output on disk (M0405: gc users of the library need it).
// The warnings (M0402, M0405) show but do not fail the check: M0402
// changes nothing in the build, and marmot gen -check in a library's CI
// is the guard for M0405 (finish). A
// program (package main) needs no outputs on disk: it builds them from the
// .mgo files. The check runs only in modules that have .mgo files.
func runMgo(sc *scope, opts Options, r *CheckResult) {
	for _, m := range sc.modules {
		all, err := mgo.ModuleFiles(m.Dir)
		if err != nil {
			r.Notes = append(r.Notes, err.Error())
			continue
		}
		var files []mgo.File
		onDisk := false
		for _, f := range all {
			if !sc.mgoInScope(f.Name) {
				continue
			}
			files = append(files, f)
			if _, err := os.Stat(mgo.OutputName(f.Name)); err == nil {
				onDisk = true
			}
		}
		if len(files) == 0 {
			continue
		}
		// The type pass, which needs the go command, matters only for the
		// text of the outputs: run it only to compare outputs on disk.
		var arity mgo.Arity
		if onDisk {
			arity = mgo.PackagesArity(m.Dir, mgoEnv(opts), all)
		}
		outs, err := mgo.Gen(files, arity)
		genErr := map[string]bool{} // files with a gen error
		if el, ok := err.(mgo.ErrorList); ok {
			for _, e := range el {
				genErr[e.File] = true
				code := e.Code
				if code == "" {
					code = diag.CodeSyntax
				}
				r.Findings = append(r.Findings, mgoDiag(e.File, e.Line, e.Col, code, e.Msg))
			}
		} else if err != nil {
			r.Notes = append(r.Notes, err.Error())
		}
		// M0405 skips files with a gen error: marmot gen cannot write
		// their output until the error is fixed.
		for _, f := range files {
			out := mgo.OutputName(f.Name)
			if _, err := os.Stat(out); os.IsNotExist(err) && !genErr[f.Name] && !strings.HasSuffix(f.Name, "_test"+mgo.Ext) && !isMain(f.Name) {
				d := mgoDiag(f.Name, 1, 1, diag.CodeMgoNoOutput,
					filepath.Base(f.Name)+" is in a library package without "+filepath.Base(out)+": run marmot gen and commit the output, so gc users can build the package")
				d.Severity = diag.Warning
				r.Findings = append(r.Findings, d)
			}
		}
		for _, o := range outs {
			for _, w := range o.Warnings {
				d := mgoDiag(w.File, w.Line, w.Col, w.Code, w.Msg)
				d.Severity = diag.Warning
				r.Findings = append(r.Findings, d)
			}
			disk, err := os.ReadFile(o.Name)
			if err != nil || bytes.Equal(disk, o.Src) {
				continue
			}
			r.Findings = append(r.Findings, mgoDiag(o.Mgo, 1, 1, diag.CodeMgoStale,
				filepath.Base(o.Name)+" is not what marmot gen writes from "+filepath.Base(o.Mgo)+": run marmot gen"))
		}
	}
}

// isMain reports whether the .mgo file belongs to package main.
func isMain(name string) bool {
	src, err := os.ReadFile(name)
	if err != nil {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.PackageClauseOnly)
	return err == nil && f.Name.Name == "main"
}

func mgoDiag(file string, line, col int, code, msg string) diag.Diagnostic {
	return diag.Diagnostic{Kind: "diagnostic", Severity: diag.Error, Code: code, Message: msg, Check: "mgo", Analyzer: "gen",
		Span: diag.Span{File: file, Line: line, Col: col, EndLine: line, EndCol: col + 1}}
}

// mgoEnv is the environment of the type pass: the build tags of the run
// added to the user's GOFLAGS.
func mgoEnv(opts Options) []string {
	env := os.Environ()
	if len(opts.Tags) > 0 {
		env = append(env, "GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -tags="+strings.Join(opts.Tags, ",")))
	}
	return env
}

// mgoInScope reports whether the .mgo file name is one the run checks:
// under the checked directory and, in -changed mode, changed itself or
// with a changed output.
func (sc *scope) mgoInScope(name string) bool {
	if name != sc.dir && !strings.HasPrefix(name, sc.dir+string(os.PathSeparator)) {
		return false
	}
	return sc.changed == nil || sc.changed[name] || sc.changed[mgo.OutputName(name)]
}

// hasMgo reports whether the run checks a .mgo file.
func (sc *scope) hasMgo() bool {
	for p := range sc.walkTrees().all {
		if strings.HasSuffix(p, mgo.Ext) && sc.mgoInScope(p) {
			return true
		}
	}
	return false
}
