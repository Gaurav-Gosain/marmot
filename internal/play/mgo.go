package play

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// A request with Lang "mgo" holds a program in marmot's Go superset. The service lowers it to
// Go before it compiles (lowerMgo), with no go command: the type pass that counts the results
// of each call? type checks with the loader the service already uses (typesArity), so the
// browser's front end can do it too.

// mgoName is the name of the superset file; the lowered file's //line comments name main.go
// instead, with the lines of the .mgo source, so the diagnostics and the stage line maps point
// into the source the person edits.
const mgoName = "main.mgo"

var lineComment = regexp.MustCompile(`(?m)^//line [^\n]*\n|/\*line [^*]*\*/`)

// lowerMgo lowers src. It returns the Go to compile, the Go to show (the "go" stage: no
// //line comments), and the gen errors as diagnostics (then no Go).
func lowerMgo(root string, src []byte, frontEnd, web bool, userMod string) (code, plain []byte, diags []Diagnostic) {
	outs, err := mgo.Gen([]mgo.File{{Name: mgoName, Src: src}}, typesArity(root, src, frontEnd, web, userMod))
	if err != nil || len(outs) != 1 {
		el, _ := err.(mgo.ErrorList)
		for _, e := range el {
			diags = append(diags, Diagnostic{Severity: "error", Code: e.Code, Message: e.Msg, File: "main.go", Line: e.Line, Col: e.Col})
		}
		if len(diags) == 0 {
			msg := "marmot gen did not lower the program"
			if err != nil {
				msg = err.Error()
			}
			diags = append(diags, Diagnostic{Severity: "error", Message: msg, File: "main.go", Line: 1, Col: 1})
		}
		return nil, nil, diags
	}
	out := outs[0].Src
	code = bytes.ReplaceAll(out, []byte("//line "+mgoName+":"), []byte("//line main.go:"))
	code = bytes.ReplaceAll(code, []byte("/*line "+mgoName+":"), []byte("/*line main.go:"))
	return code, lineComment.ReplaceAll(out, nil), nil
}

// typesArity is an mgo.Arity that type checks the type pass lowering of src (one file, package
// main) against the packages it imports, loaded as the compile loads them (web: for a web
// page; userMod: the program's go.mod). An import that does not load is an error that names
// it: without its types, the operators and swizzles on its types would stay as written.
func typesArity(root string, src []byte, frontEnd, web bool, userMod string) mgo.Arity {
	files := []mgo.File{{Name: mgoName, Src: src}}
	return func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
		var imported map[string]*types.Package
		check := func(outs []mgo.Output) ([]mgo.Typed, error) {
			if len(outs) != 1 {
				return nil, nil // Gen reports the errors
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, outs[0].Name, outs[0].Src, parser.ParseComments)
			if err != nil {
				return nil, nil
			}
			var paths []string
			specs := map[string]*ast.ImportSpec{}
			for _, im := range f.Imports {
				if p, err := strconv.Unquote(im.Path.Value); err == nil && p != "C" && p != "unsafe" {
					paths = append(paths, p)
					specs[p] = im
				}
			}
			if imported == nil {
				var lerr error
				var bad map[string]error
				imported, bad, lerr = loadImportsChecked(root, paths, frontEnd, web, userMod)
				for _, p := range paths {
					if imported[p] != nil && bad[p] == nil {
						continue
					}
					if bad[p] != nil {
						lerr = bad[p]
					} else if lerr == nil {
						lerr = errNotLoaded(p)
					}
					pos := fset.PositionFor(specs[p].Pos(), true)
					return nil, mgo.ErrorList{{File: mgoName, Line: pos.Line, Col: pos.Column, Code: mgo.CodeNotLoaded,
						Msg: fmt.Sprintf("the type pass did not load package %s, so the operators and swizzles on its types cannot be lowered: %v", p, lerr)}}
				}
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
				Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
			conf := types.Config{
				Importer: importerFunc(func(path string) (*types.Package, error) {
					if p := imported[path]; p != nil {
						return p, nil
					}
					return nil, errNotLoaded(path)
				}),
				Error: func(error) {},
			}
			pkg, _ := conf.Check("main", fset, []*ast.File{f}, info)
			o := outs[0]
			return []mgo.Typed{{Mgo: o.Mgo, Src: o.Src, Map: o.Map, Fset: fset, File: f, Info: info, Pkg: pkg}}, nil
		}
		return mgo.Answer(files, sites, check)
	}
}

type errNotLoaded string

func (e errNotLoaded) Error() string { return string(e) + " not loaded" }

// compileMgo answers a request with Lang "mgo": it lowers the source and compiles the Go.
func (s *Server) compileMgo(ctx context.Context, q *Request) (*Response, error) {
	if q.Txtar != "" {
		return nil, errors.New("lang mgo: send source, not txtar")
	}
	t0 := time.Now()
	code, plain, diags := lowerMgo(s.opt.Root, []byte(q.Source), s.opt.FrontEnd, q.Target == "web", q.GoMod)
	if diags != nil {
		var b strings.Builder
		for _, d := range diags {
			code := ""
			if d.Code != "" {
				code = "[" + d.Code + "]"
			}
			fmt.Fprintf(&b, "\x1b[1;31merror%s\x1b[0m: %s\n --> main.mgo:%d:%d\n", code, d.Message, d.Line, d.Col)
		}
		return &Response{Stages: map[string]Stage{}, Diagnostics: diags, Human: b.String(), Millis: time.Since(t0).Milliseconds()}, nil
	}
	g := *q
	g.Source, g.Lang = string(code), ""
	res, err := s.Compile(ctx, &g)
	if res == nil || err != nil {
		return res, err
	}
	out := *res // a reply may be cached: add the stage to a copy
	if len(q.Stages) > 0 && res.OK {
		out.Stages = make(map[string]Stage, len(res.Stages)+1)
		maps.Copy(out.Stages, res.Stages)
		out.Stages["go"] = Stage{Text: string(plain)}
	}
	return &out, nil
}
