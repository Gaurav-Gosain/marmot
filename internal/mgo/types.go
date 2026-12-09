package mgo

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// PackagesArity returns an Arity that type checks the packages of the
// sites with go/packages, in dir with the environment env. files are all
// .mgo files the packages may import (with absolute names): the type pass
// lowers each of them (TypePass) and gives the results to go/packages as
// an overlay.
func PackagesArity(dir string, env []string, files []File) Arity {
	return func(sites []Site) (map[Site]Result, error) {
		dirs := map[string]bool{}
		for _, s := range sites {
			dirs[filepath.Dir(s.File)] = true
		}
		var pats []string
		for d := range dirs {
			pats = append(pats, d)
		}
		sort.Strings(pats)
		return Answer(files, sites, PackagesChecker(dir, env, pats))
	}
}

// PackagesChecker returns a Checker that loads the packages of patterns
// with go/packages, in dir with the environment env, with the outputs as
// an overlay.
func PackagesChecker(dir string, env, patterns []string) Checker {
	return func(outs []Output) ([]Typed, error) {
		over := map[string][]byte{}
		byName := map[string]Output{}
		for _, o := range outs {
			over[o.Name] = o.Src
			byName[filepath.Clean(o.Name)] = o
		}
		env, flags := modfileFlag(env)
		cfg := &packages.Config{
			Mode:       packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
			Dir:        dir,
			Env:        env,
			BuildFlags: flags,
			Tests:      true,
			Overlay:    over,
		}
		pkgs, err := packages.Load(cfg, patterns...)
		if err != nil {
			return nil, fmt.Errorf("mgo type pass: %v", err)
		}
		var typed []Typed
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			if p.TypesInfo == nil {
				return
			}
			for _, f := range p.Syntax {
				tf := p.Fset.File(f.Pos())
				if tf == nil {
					continue
				}
				o, ok := byName[filepath.Clean(tf.Name())]
				if !ok {
					continue
				}
				typed = append(typed, Typed{Mgo: o.Mgo, Src: o.Src, Map: o.Map, Fset: p.Fset, File: f, Info: p.TypesInfo, Pkg: p.Types})
			}
		})
		return typed, nil
	}
}

// modfileFlag moves a -modfile flag from the last GOFLAGS of env to the
// build flags. go/packages asks the go command its version with
// GO111MODULE=off, where -modfile in GOFLAGS is an error ("only valid when
// using modules"); on the command line of go list it works.
func modfileFlag(env []string) ([]string, []string) {
	for i := len(env) - 1; i >= 0; i-- {
		v, ok := strings.CutPrefix(env[i], "GOFLAGS=")
		if !ok {
			continue
		}
		var keep, flags []string
		for _, f := range strings.Fields(v) {
			if strings.HasPrefix(f, "-modfile=") || strings.HasPrefix(f, "--modfile=") {
				flags = append(flags, f)
			} else {
				keep = append(keep, f)
			}
		}
		if flags == nil {
			return env, nil
		}
		out := append([]string{}, env...)
		out[i] = "GOFLAGS=" + strings.Join(keep, " ")
		return out, flags
	}
	return env, nil
}
