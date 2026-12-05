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
func lowerMgo(root string, src []byte, frontEnd bool) (code, plain []byte, diags []Diagnostic) {
	outs, err := mgo.Gen([]mgo.File{{Name: mgoName, Src: src}}, typesArity(root, src, frontEnd))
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
// main) against the packages it imports, loaded as the hovers load them.
func typesArity(root string, src []byte, frontEnd bool) mgo.Arity {
	return func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
		outs := mgo.TypePass([]mgo.File{{Name: mgoName, Src: src}})
		if len(outs) != 1 {
			return nil, nil // Gen reports the errors
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, outs[0].Name, outs[0].Src, parser.ParseComments)
		if err != nil {
			return nil, nil
		}
		var paths []string
		for _, im := range f.Imports {
			if p, err := strconv.Unquote(im.Path.Value); err == nil {
				paths = append(paths, p)
			}
		}
		imported, _ := loadImports(root, paths, frontEnd) // a missing import: the build says so
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
		conf := types.Config{
			Importer: importerFunc(func(path string) (*types.Package, error) {
				if p := imported[path]; p != nil {
					return p, nil
				}
				return nil, errNotLoaded(path)
			}),
			Error: func(error) {},
		}
		_, _ = conf.Check("main", fset, []*ast.File{f}, info)
		type pos struct{ line, col int }
		want := map[pos]mgo.Site{}
		for _, s := range sites {
			want[pos{s.Line, s.Col}] = s
		}
		errType := types.Universe.Lookup("error").Type()
		res := map[mgo.Site]mgo.Result{}
		for e, tv := range info.Types {
			c, ok := e.(*ast.CallExpr)
			if !ok {
				continue
			}
			at := fset.Position(c.Rparen) // //line comments: the .mgo position
			s, ok := want[pos{at.Line, at.Column}]
			if !ok {
				continue
			}
			var r mgo.Result
			switch t := tv.Type.(type) {
			case *types.Tuple:
				if r.N = t.Len(); r.N > 0 {
					r.LastError = types.Identical(t.At(r.N-1).Type(), errType)
				}
			default:
				if !tv.IsVoid() && t != nil {
					r.N, r.LastError = 1, types.Identical(t, errType)
				}
			}
			res[s] = r
		}
		return res, nil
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
	code, plain, diags := lowerMgo(s.opt.Root, []byte(q.Source), s.opt.FrontEnd)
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
