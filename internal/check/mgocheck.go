package check

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// runMgo checks the .mgo files under the checked directory with marmot
// gen alone, with no gopls and no build: the gen errors (M0400 and up,
// with the exhaustiveness of match), and outputs on disk that marmot gen
// would write differently (M0416). Outputs that are not on disk are not
// checked: a program builds them from the .mgo files. The check runs only
// in modules that have .mgo files.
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
		if el, ok := err.(mgo.ErrorList); ok {
			for _, e := range el {
				code := e.Code
				if code == "" {
					code = diag.CodeSyntax
				}
				r.Findings = append(r.Findings, mgoDiag(e.File, e.Line, e.Col, code, e.Msg))
			}
		} else if err != nil {
			r.Notes = append(r.Notes, err.Error())
		}
		for _, o := range outs {
			disk, err := os.ReadFile(o.Name)
			if err != nil || bytes.Equal(disk, o.Src) {
				continue
			}
			r.Findings = append(r.Findings, mgoDiag(o.Mgo, 1, 1, diag.CodeMgoStale,
				filepath.Base(o.Name)+" is not what marmot gen writes from "+filepath.Base(o.Mgo)+": run marmot gen"))
		}
	}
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
