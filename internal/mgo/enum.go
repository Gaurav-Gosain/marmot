package mgo

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

// Codes of enum and match errors.
const (
	CodeMatchMissing = "M0401" // a match without a default misses variants
	CodeMatchOther   = "M0412" // a match on an enum of another package
	CodeMatchPattern = "M0413" // a case pattern that is not a variant, or a bad field binding
	CodeMatchFall    = "M0414" // fallthrough in a match
	CodeEnumDecl     = "M0415" // an enum declaration the lowering cannot take
)

// enumDecl is an enum declaration, in original offsets.
type enumDecl struct {
	name     string
	plain    bool     // no variant has a payload
	tparams  string   // the text of the type parameter list, or ""
	tnames   []string // the type parameter names
	kw       int      // the enum keyword
	lbrace   int
	rbrace   int
	variants []*variant
}

type variant struct {
	name             string
	nameOff, nameEnd int
	payload          bool
	lbrace, rbrace   int // the braces of the payload
	fields           map[string]bool
}

func (e *enumDecl) variant(name string) *variant {
	for _, v := range e.variants {
		if v.name == name {
			return v
		}
	}
	return nil
}

// marker is the name of the unexported method that seals a union enum.
func (e *enumDecl) marker() string { return "mgo" + e.name + "_" }

// enumOf reads an enum declaration from its pass 1 form, a struct type
// whose first field is mgoEnum_. It returns nil for any other type.
func (l *lowered) enumOf(d *ast.GenDecl, ts *ast.TypeSpec, tf *token.File) (*enumDecl, ErrorList) {
	st, ok := ts.Type.(*ast.StructType)
	if !ok || len(st.Fields.List) == 0 || len(st.Fields.List[0].Names) != 1 ||
		st.Fields.List[0].Names[0].Name != "mgoEnum_" || !l.m.inMarker(tf.Offset(st.Fields.List[0].Pos())) {
		return nil, nil
	}
	m := l.m
	off := func(p token.Pos) int { return m.orig(tf.Offset(p)) }
	e := &enumDecl{name: ts.Name.Name, plain: true, kw: off(d.TokPos), lbrace: off(st.Fields.Opening), rbrace: off(st.Fields.Closing)}
	if tp := ts.TypeParams; tp != nil {
		e.tparams = string(m.src[off(tp.Opening) : off(tp.Closing)+1])
		for _, f := range tp.List {
			for _, n := range f.Names {
				e.tnames = append(e.tnames, n.Name)
			}
		}
	}
	for _, f := range st.Fields.List[1:] {
		vt := f.Type.(*ast.StructType)
		v := &variant{name: f.Names[0].Name, nameOff: off(f.Names[0].Pos()), nameEnd: off(f.Names[0].End()), fields: map[string]bool{}}
		if !m.inMarker(tf.Offset(vt.Fields.Opening)) {
			v.payload, e.plain = true, false
			v.lbrace, v.rbrace = off(vt.Fields.Opening), off(vt.Fields.Closing)
			for _, pf := range vt.Fields.List {
				for _, n := range pf.Names {
					v.fields[n.Name] = true
				}
				if len(pf.Names) == 0 {
					v.fields[types_ExprName(pf.Type)] = true
				}
			}
		}
		e.variants = append(e.variants, v)
	}
	switch {
	case len(e.variants) == 0:
		return nil, ErrorList{m.errAt(e.kw, CodeEnumDecl, "an enum needs at least one variant")}
	case e.plain && e.tparams != "":
		return nil, ErrorList{m.errAt(e.kw, CodeEnumDecl, "an enum without payloads cannot have type parameters")}
	}
	return e, nil
}

// types_ExprName is the field name of an embedded field type.
func types_ExprName(x ast.Expr) string {
	switch t := x.(type) {
	case *ast.StarExpr:
		return types_ExprName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.IndexExpr:
		return types_ExprName(t.X)
	case *ast.IndexListExpr:
		return types_ExprName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// enumEdits lowers an enum declaration in place. Each variant stays on
// its line, so every line keeps its number:
//
//	enum Color { Red, Green }    =>  type Color int; const ( Red Color = iota; Green ); func (x Color) String() ...
//	enum Shape { Circle{R int} } =>  type Shape interface{ mgoShape_() }; type Circle struct{R int}; func (Circle) mgoShape_() {}
func (l *lowered) enumEdits(e *enumDecl) []edit {
	eds := []edit{{e.kw, e.kw + len("enum"), "type"}}
	for _, c := range l.m.commas {
		if c > e.lbrace && c < e.rbrace {
			eds = append(eds, edit{c, c + 1, ";"})
		}
	}
	if e.plain {
		eds = append(eds, edit{e.lbrace, e.lbrace + 1, " int; const ("},
			edit{e.variants[0].nameEnd, e.variants[0].nameEnd, " " + e.name + " = iota"},
			edit{e.rbrace, e.rbrace + 1, "); " + stringMethod(e)})
		return eds
	}
	targs := strings.Join(e.tnames, ", ")
	recvArgs := ""
	if targs != "" {
		recvArgs = "[" + targs + "]"
	}
	eds = append(eds, edit{e.lbrace, e.lbrace + 1, " interface{ " + e.marker() + "(" + targs + ") };"})
	for _, v := range e.variants {
		method := "; func (" + v.name + recvArgs + ") " + e.marker() + "(" + targs + ") {}"
		eds = append(eds, edit{v.nameOff, v.nameOff, "type "})
		if v.payload {
			eds = append(eds, edit{v.nameEnd, v.nameEnd, e.tparams + " struct"}, edit{v.rbrace + 1, v.rbrace + 1, method})
		} else {
			eds = append(eds, edit{v.nameEnd, v.nameEnd, e.tparams + " struct{}" + method})
		}
	}
	return append(eds, edit{e.rbrace, e.rbrace + 1, ""})
}

// stringMethod is the String method of a plain enum, on one line.
func stringMethod(e *enumDecl) string {
	var b strings.Builder
	fmt.Fprintf(&b, "func (x %s) String() string { switch x {", e.name)
	for _, v := range e.variants {
		fmt.Fprintf(&b, " case %s: return %q;", v.name, v.name)
	}
	fmt.Fprintf(&b, " }; var b [20]byte; i := len(b); n := int64(x); u := uint64(n); if n < 0 { u = -u }; "+
		"for { i--; b[i] = byte('0' + u%%10); u /= 10; if u == 0 { break } }; if n < 0 { i--; b[i] = '-' }; "+
		"return %q + string(b[i:]) + \")\" }", e.name+"(")
	return b.String()
}

// matchSite is a match statement, in original offsets.
type matchSite struct {
	sw      *ast.SwitchStmt
	subject ast.Expr
	kw      int
	rbrace  int
}

// matchEdits lowers a match statement on an enum of the package.
func (l *lowered) matchEdits(s *matchSite, tf *token.File, enums map[string]*enumDecl, k int) ([]edit, ErrorList) {
	m := l.m
	off := func(p token.Pos) int { return m.orig(tf.Offset(p)) }
	errAt := func(p token.Pos, code, msg string) ErrorList { return ErrorList{m.errAt(off(p), code, msg)} }
	// The enum is the one of the first variant a case names.
	var e *enumDecl
	for _, c := range s.sw.Body.List {
		for _, x := range c.(*ast.CaseClause).List {
			name, pos, other := patternName(x)
			if other {
				return nil, errAt(pos, CodeMatchOther, "match on an enum of another package is not supported yet")
			}
			if name == "" || name == "nil" || e != nil {
				continue
			}
			if e = enums[name]; e == nil {
				return nil, errAt(pos, CodeMatchPattern, name+" is not an enum variant of this package")
			}
		}
	}
	if e == nil {
		return nil, errAt(s.sw.Switch, CodeMatchPattern, "match needs a case that names an enum variant")
	}
	v := fmt.Sprintf("_mgoM%d", k)
	line, _ := m.pos(s.kw)
	where := fmt.Sprintf("%s:%d", base(m.name), line)
	var eds []edit
	var errs ErrorList
	covered := map[string]bool{}
	hasDefault, hasNil, binds := false, false, false
	for _, c := range s.sw.Body.List {
		cc := c.(*ast.CaseClause)
		if cc.List == nil {
			hasDefault = true
		}
		if n := len(cc.Body); n > 0 {
			if br, ok := cc.Body[n-1].(*ast.BranchStmt); ok && br.Tok == token.FALLTHROUGH {
				errs = append(errs, errAt(br.Pos(), CodeMatchFall, "fallthrough is not allowed in match")...)
			}
		}
		var bound []string
		for _, x := range cc.List {
			name, pos, _ := patternName(x)
			if name == "nil" {
				if e.plain {
					errs = append(errs, errAt(pos, CodeMatchPattern, "a value of "+e.name+" cannot be nil")...)
				}
				hasNil = true
				continue
			}
			vr := e.variant(name)
			if vr == nil {
				errs = append(errs, errAt(pos, CodeMatchPattern, name+" is not a variant of "+e.name)...)
				continue
			}
			covered[name] = true
			cl, ok := x.(*ast.CompositeLit)
			if !ok {
				continue
			}
			if e.plain || !vr.payload {
				errs = append(errs, errAt(cl.Lbrace, CodeMatchPattern, name+" has no fields")...)
				continue
			}
			if len(cc.List) > 1 && len(cl.Elts) > 0 {
				errs = append(errs, errAt(cl.Lbrace, CodeMatchPattern, "bind fields only in a case with one variant")...)
				continue
			}
			for _, el := range cl.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				key, ok1 := kvIdent(kv, ok, true)
				val, ok2 := kvIdent(kv, ok, false)
				if !ok1 || !ok2 {
					errs = append(errs, errAt(el.Pos(), CodeMatchPattern, "write a field pattern as Field: name")...)
					continue
				}
				if !vr.fields[key.Name] {
					errs = append(errs, errAt(key.Pos(), CodeMatchPattern, name+" has no field "+key.Name)...)
					continue
				}
				if val.Name == "_" {
					continue
				}
				vl, vc := m.pos(off(val.Pos()))
				bound = append(bound, fmt.Sprintf(" /*line %s:%d:%d*/%s := %s.%s;", base(m.name), vl, vc, val.Name, v, key.Name))
			}
			eds = append(eds, edit{off(cl.Lbrace), off(cl.Rbrace) + 1, ""})
		}
		if len(bound) > 0 {
			binds = true
			p := off(cc.Colon) + 1
			eds = append(eds, edit{p, p, strings.Join(bound, "")})
		}
	}
	if !hasDefault {
		var missing []string
		for _, vr := range e.variants {
			if !covered[vr.name] {
				missing = append(missing, vr.name)
			}
		}
		if len(missing) > 0 {
			errs = append(errs, errAt(s.sw.Switch, CodeMatchMissing,
				fmt.Sprintf("match on %s does not handle %s; add the cases or a default", e.name, strings.Join(missing, ", ")))...)
		}
	}
	if errs != nil {
		return nil, errs
	}
	if e.plain {
		eds = append(eds, edit{s.kw, s.kw + len("match"), "switch"})
		if !hasDefault {
			eds = append(eds, edit{s.rbrace, s.rbrace, fmt.Sprintf("; default: panic(%q) ", "mgo: match on a "+e.name+" value that is not a variant at "+where)})
		}
		return eds, nil
	}
	kw := "switch "
	if binds {
		kw = "switch " + v + " := "
	}
	eds = append(eds, edit{s.kw, s.kw + len("match"), kw})
	start, end := off(s.subject.Pos()), off(s.subject.End())
	switch s.subject.(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.CallExpr, *ast.IndexExpr, *ast.IndexListExpr, *ast.ParenExpr:
		eds = append(eds, edit{end, end, ".(type)"})
	default:
		eds = append(eds, edit{start, start, "("}, edit{end, end, ").(type)"})
	}
	if !hasDefault && !hasNil {
		eds = append(eds, edit{s.rbrace, s.rbrace, fmt.Sprintf("; default: panic(%q) ", "mgo: match on nil "+e.name+" at "+where)})
	}
	return eds, nil
}

// patternName returns the variant name a case pattern names, its
// position, and whether it names one of another package.
func patternName(x ast.Expr) (string, token.Pos, bool) {
	if cl, ok := x.(*ast.CompositeLit); ok && cl.Type != nil {
		x = cl.Type
	}
	switch t := x.(type) {
	case *ast.Ident:
		return t.Name, t.Pos(), false
	case *ast.SelectorExpr:
		return "", t.Pos(), true
	case *ast.IndexExpr:
		return patternName(t.X)
	case *ast.IndexListExpr:
		return patternName(t.X)
	}
	return "", x.Pos(), false
}

func kvIdent(kv *ast.KeyValueExpr, ok, key bool) (*ast.Ident, bool) {
	if !ok {
		return nil, false
	}
	x := kv.Value
	if key {
		x = kv.Key
	}
	id, ok := x.(*ast.Ident)
	return id, ok
}
