package loader

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Method expressions of generic methods (Go 1.27): x/tools' SSA builder
// panics making the thunk of one whose receiver or method type arguments
// are type parameters of the enclosing function (func g[A, C any]()
// func(S[A]) string { return S[A].n[C] }: createThunk -> createWrapper ->
// types.Instantiate assertion). Calls and method values of generic methods
// build, and so does a method expression with concrete type arguments. The
// loader rewrites each method expression of a generic method that involves
// a type parameter into a function literal with the expression's type,
// which calls the method on its first parameter:
//
//	S[A].n[C]   ->  func(zz_r S[A], zz_p0 int) string { return zz_r.n[C](zz_p0) }
//
// on one line in place of the expression, so line numbers stay those of
// the user's source. Pointer receivers ((*S[A]).n[C]), variadic methods and
// several results are kept as the expression's type has them. A literal
// needs to name every type in it: a package that the file does not import
// is imported under a zz_marmot_gm name. An expression whose types include
// an unexported type of another package cannot be written as a literal in
// this file, and the builder would panic on it, so the load fails with a
// compile error that names the expression and the type.

// genMethExprUser reports whether info has a method expression of a
// generic method that the rewrite applies to.
func genMethExprUser(info *types.Info) bool {
	if info == nil {
		return false
	}
	for _, sel := range info.Selections {
		if sel.Kind() == types.MethodExpr && isGenericMethod(sel) {
			return true
		}
	}
	return false
}

func isGenericMethod(sel *types.Selection) bool {
	fn, ok := sel.Obj().(*types.Func)
	return ok && fn.Signature().TypeParams().Len() > 0
}

// genMethExprEdits returns the edits of f for genMethExprUser's rewrite.
func genMethExprEdits(p *packages.Package, f *ast.File) ([]embedEditAt, error) {
	info := p.TypesInfo
	if !genMethExprUser(info) {
		return nil, nil
	}
	off := func(pos ast.Node) (int, int) {
		return p.Fset.Position(pos.Pos()).Offset, p.Fset.Position(pos.End()).Offset
	}
	// Local names of the imported packages; packages to add.
	local := map[string]string{}
	for _, imp := range f.Imports {
		path := strings.Trim(imp.Path.Value, "`\"")
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				local[path] = imp.Name.Name
			}
			continue
		}
		if pn, ok := info.Implicits[imp].(*types.PkgName); ok {
			local[path] = pn.Name()
		}
	}
	added := map[string]string{}
	exported := true
	qual := func(pkg *types.Package) string {
		if pkg == p.Types {
			return ""
		}
		if n, ok := local[pkg.Path()]; ok {
			return n
		}
		n, ok := added[pkg.Path()]
		if !ok {
			n = fmt.Sprintf("zz_marmot_gm%d", len(added))
			added[pkg.Path()] = n
		}
		return n
	}
	unexported := ""
	typ := func(t types.Type) string {
		if u := foreignUnexported(t, p.Types); u != "" && unexported == "" {
			unexported = u
			exported = false
		}
		return types.TypeString(t, qual)
	}
	var edits []embedEditAt
	var errs []string
	ast.Inspect(f, func(n ast.Node) bool {
		var se *ast.SelectorExpr
		var whole ast.Expr
		switch x := n.(type) {
		case *ast.IndexExpr:
			se, _ = x.X.(*ast.SelectorExpr)
			whole = x
		case *ast.IndexListExpr:
			se, _ = x.X.(*ast.SelectorExpr)
			whole = x
		case *ast.SelectorExpr:
			se, whole = x, x
		}
		if se == nil {
			return true
		}
		sel, ok := info.Selections[se]
		if !ok || sel.Kind() != types.MethodExpr || !isGenericMethod(sel) {
			return true
		}
		sig, ok := info.TypeOf(whole).(*types.Signature)
		if !ok {
			return true // a SelectorExpr inside an index expression: the index expression has the type
		}
		inst := info.Instances[se.Sel]
		if !mentionsTypeParam(sel.Recv()) && !typeListMentionsTypeParam(inst.TypeArgs) {
			return false // concrete type arguments build
		}
		exported, unexported = true, ""
		var params, args []string
		for i := range sig.Params().Len() {
			pt := sig.Params().At(i).Type()
			name := fmt.Sprintf("zz_p%d", i)
			if i == 0 {
				name = "zz_r"
			}
			if sig.Variadic() && i == sig.Params().Len()-1 {
				params = append(params, name+" ..."+typ(pt.(*types.Slice).Elem()))
				args = append(args, name+"...")
				continue
			}
			params = append(params, name+" "+typ(pt))
			if i > 0 {
				args = append(args, name)
			}
		}
		var results []string
		for i := range sig.Results().Len() {
			results = append(results, typ(sig.Results().At(i).Type()))
		}
		var targs []string
		for i := range inst.TypeArgs.Len() {
			targs = append(targs, typ(inst.TypeArgs.At(i)))
		}
		if !exported {
			a, b := off(whole)
			errs = append(errs, fmt.Sprintf("%s: method expression %s of a generic method with type parameter arguments: its type names %s, unexported in another package, so marmot cannot rewrite it, and x/tools' SSA builder cannot build it; use a function literal that calls the method (func(r T, ...) { return r.m[...](...) }) in the package that defines %s",
				p.Fset.Position(whole.Pos()), string(srcOf(p, f, a, b)), unexported, unexported))
			return false
		}
		call := fmt.Sprintf("zz_r.%s[%s](%s)", se.Sel.Name, strings.Join(targs, ", "), strings.Join(args, ", "))
		body := call
		if len(results) > 0 {
			body = "return " + call
		}
		res := ""
		switch len(results) {
		case 0:
		case 1:
			res = " " + results[0]
		default:
			res = " (" + strings.Join(results, ", ") + ")"
		}
		lit := fmt.Sprintf("func(%s)%s { %s }", strings.Join(params, ", "), res, body)
		a, b := off(whole)
		edits = append(edits, embedEditAt{pos: a, del: b - a, text: lit})
		return false
	})
	if len(edits) > 0 && len(added) > 0 {
		paths := make([]string, 0, len(added))
		for path := range added {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		var imp strings.Builder
		imp.WriteString("; import (")
		for i, path := range paths {
			if i > 0 {
				imp.WriteString("; ")
			}
			fmt.Fprintf(&imp, "%s %q", added[path], path)
		}
		imp.WriteString(")")
		_, end := off(f.Name)
		edits = append(edits, embedEditAt{pos: end, text: imp.String()})
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return edits, nil
}

// srcOf returns the source bytes [a, b) of f.
func srcOf(p *packages.Package, f *ast.File, a, b int) []byte {
	data, err := os.ReadFile(p.Fset.File(f.Pos()).Name())
	if err != nil || b > len(data) {
		return nil
	}
	return data[a:b]
}

func typeListMentionsTypeParam(l *types.TypeList) bool {
	for i := range l.Len() {
		if mentionsTypeParam(l.At(i)) {
			return true
		}
	}
	return false
}

// mentionsTypeParam reports whether t contains a type parameter.
func mentionsTypeParam(t types.Type) bool {
	switch t := t.(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		return typeListMentionsTypeParam(t.TypeArgs())
	case *types.Alias:
		return mentionsTypeParam(types.Unalias(t))
	case *types.Pointer:
		return mentionsTypeParam(t.Elem())
	case *types.Slice:
		return mentionsTypeParam(t.Elem())
	case *types.Array:
		return mentionsTypeParam(t.Elem())
	case *types.Map:
		return mentionsTypeParam(t.Key()) || mentionsTypeParam(t.Elem())
	case *types.Chan:
		return mentionsTypeParam(t.Elem())
	case *types.Signature:
		return tupleMentions(t.Params()) || tupleMentions(t.Results())
	case *types.Struct:
		for i := range t.NumFields() {
			if mentionsTypeParam(t.Field(i).Type()) {
				return true
			}
		}
	}
	return false
}

func tupleMentions(t *types.Tuple) bool {
	for i := range t.Len() {
		if mentionsTypeParam(t.At(i).Type()) {
			return true
		}
	}
	return false
}

// foreignUnexported returns the name (pkgpath.Name) of an unexported type
// of a package other than pkg that t names, which a literal in pkg cannot
// name, or "".
func foreignUnexported(t types.Type, pkg *types.Package) string {
	found := ""
	var walk func(types.Type)
	walk = func(t types.Type) {
		if found != "" {
			return
		}
		switch t := t.(type) {
		case *types.Named:
			if o := t.Obj(); o.Pkg() != nil && o.Pkg() != pkg && !o.Exported() {
				found = o.Pkg().Path() + "." + o.Name()
				return
			}
			for i := range t.TypeArgs().Len() {
				walk(t.TypeArgs().At(i))
			}
		case *types.Alias:
			walk(types.Unalias(t))
		case *types.Pointer:
			walk(t.Elem())
		case *types.Slice:
			walk(t.Elem())
		case *types.Array:
			walk(t.Elem())
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case *types.Chan:
			walk(t.Elem())
		case *types.Signature:
			for i := range t.Params().Len() {
				walk(t.Params().At(i).Type())
			}
			for i := range t.Results().Len() {
				walk(t.Results().At(i).Type())
			}
		case *types.Struct:
			for i := range t.NumFields() {
				walk(t.Field(i).Type())
			}
		}
	}
	walk(t)
	return found
}
