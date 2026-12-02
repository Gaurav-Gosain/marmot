package mgo

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"sort"

	"golang.org/x/tools/go/packages"
)

// PackagesArity returns an Arity that type checks the packages of the
// sites with go/packages, in dir with the environment env. files are all
// .mgo files the packages may import (with absolute names): the type pass
// lowers each of them (TypePass) and gives the results to go/packages as
// an overlay.
func PackagesArity(dir string, env []string, files []File) Arity {
	return func(sites []Site) (map[Site]Result, error) {
		outs := TypePass(files)
		over := map[string][]byte{}
		for _, o := range outs {
			over[o.Name] = o.Src
		}
		type pos struct {
			file      string
			line, col int
		}
		want := map[pos]Site{}
		dirs := map[string]bool{}
		for _, s := range sites {
			want[pos{s.File, s.Line, s.Col}] = s
			dirs[filepath.Dir(s.File)] = true
		}
		var pats []string
		for d := range dirs {
			pats = append(pats, d)
		}
		sort.Strings(pats)
		cfg := &packages.Config{
			Mode:    packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
			Dir:     dir,
			Env:     env,
			Tests:   true,
			Overlay: over,
		}
		pkgs, err := packages.Load(cfg, pats...)
		if err != nil {
			return nil, fmt.Errorf("mgo type pass: %v", err)
		}
		res := map[Site]Result{}
		errType := types.Universe.Lookup("error").Type()
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			if p.TypesInfo == nil {
				return
			}
			for e, tv := range p.TypesInfo.Types {
				c, ok := e.(*ast.CallExpr)
				if !ok {
					continue
				}
				at := p.Fset.Position(c.Rparen)
				s, ok := want[pos{filepath.Clean(at.Filename), at.Line, at.Column}]
				if !ok {
					continue
				}
				var r Result
				switch t := tv.Type.(type) {
				case *types.Tuple:
					if r.N = t.Len(); r.N > 0 {
						r.LastError = types.Identical(t.At(r.N-1).Type(), errType)
					}
				default:
					if tv.IsVoid() || t == nil {
						break
					}
					r.N, r.LastError = 1, types.Identical(t, errType)
				}
				res[s] = r
			}
		})
		return res, nil
	}
}
