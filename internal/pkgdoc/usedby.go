package pkgdoc

import (
	"go/types"
	"sort"
)

// usedBy maps a symbol of the site, "path Name" or "path Type.Method", to
// the packages of the site that use it, with their numbers of uses.
type usedBy map[string]map[string]int

// uses finds, in the type information of every package of the site, the
// uses of exported symbols of other packages. Objects are named by path
// and name, since a package that another one imports is loaded again from
// export data, with objects of its own.
func uses(pkgs []*Package) usedBy {
	u := usedBy{}
	for _, q := range pkgs {
		for pos, obj := range q.objs {
			if q.defs[pos] || obj == nil || !obj.Exported() || obj.Pkg() == nil || obj.Pkg().Path() == q.Path {
				continue
			}
			k := useKey(obj)
			if k == "" {
				continue
			}
			m := u[k]
			if m == nil {
				m = map[string]int{}
				u[k] = m
			}
			m[q.Path]++
		}
	}
	return u
}

// useKey names obj as usedBy does, or returns "" for an object that the
// pages do not document on its own: a field, a local or a method of an
// unnamed type.
func useKey(obj types.Object) string {
	if f, ok := obj.(*types.Func); ok {
		if r := f.Signature().Recv(); r != nil {
			t := r.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if n, ok := types.Unalias(t).(*types.Named); ok {
				return f.Pkg().Path() + " " + n.Obj().Name() + "." + f.Name()
			}
			return ""
		}
	}
	if obj.Parent() != nil && obj.Parent() == obj.Pkg().Scope() {
		return obj.Pkg().Path() + " " + obj.Name()
	}
	return ""
}

// usedView is one package that uses a symbol.
type usedView struct {
	Name, URL string
	Count     int
}

// list returns the users of the symbols names of package path, most uses
// first.
func (u usedBy) list(l *linker, path string, names ...string) []usedView {
	n := map[string]int{}
	for _, name := range names {
		for q, c := range u[path+" "+name] {
			n[q] += c
		}
	}
	var out []usedView
	for q, c := range n {
		out = append(out, usedView{Name: q, URL: l.pkgURL(q), Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}
