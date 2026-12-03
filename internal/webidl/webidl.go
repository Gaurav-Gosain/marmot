// Package webidl parses the subset of Web IDL that browser API definitions
// such as WebGPU and WebGL use (https://webidl.spec.whatwg.org/), for
// generating Go bindings: interfaces, mixins, partial interfaces,
// includes statements, dictionaries, enums, typedefs, namespaces and
// callbacks, with their attributes, operations, constants and types.
package webidl

import (
	"fmt"
	"strings"
)

// A File is the definitions of one IDL file, in source order.
type File struct {
	Defs []*Def
}

// A Def is one top-level definition.
type Def struct {
	Kind     string // interface, mixin, dictionary, enum, typedef, namespace, callback, includes
	Name     string
	Partial  bool
	Inherits string   // interface and dictionary: the parent
	Ext      []string // extended attributes, as written: Exposed=(Window, Worker)
	Members  []*Member
	Values   []string // enum values
	Type     *Type    // typedef: the type; callback: the result
	Args     []*Arg   // callback arguments
	Target   string   // includes: the mixin; Name is the interface
}

// A Member is an attribute, an operation, a constant or a dictionary field.
type Member struct {
	Kind     string // attribute, operation, constructor, const, field, setlike, maplike
	Name     string
	Type     *Type // attribute, const and field type; operation result
	Args     []*Arg
	Readonly bool
	Static   bool
	Required bool   // dictionary field
	Default  string // dictionary field or const value, as written
	Ext      []string
}

// An Arg is an operation argument.
type Arg struct {
	Name     string
	Type     *Type
	Optional bool
	Variadic bool
	Default  string
}

// A Type is a Web IDL type.
type Type struct {
	Name     string  // a builtin (unsigned long, DOMString, any, undefined) or a defined name; "" for a union
	Generic  string  // sequence, record, Promise, FrozenArray, ObservableArray, or ""
	Params   []*Type // generic parameters, or union members
	Nullable bool
	Ext      []string // extended attributes on the type: EnforceRange, Clamp, AllowShared
}

// Union reports whether t is a union (A or B).
func (t *Type) Union() bool { return t.Name == "" && t.Generic == "" }

func (t *Type) String() string {
	var s string
	switch {
	case t.Generic != "":
		ps := make([]string, len(t.Params))
		for i, p := range t.Params {
			ps[i] = p.String()
		}
		s = t.Generic + "<" + strings.Join(ps, ", ") + ">"
	case t.Union():
		ps := make([]string, len(t.Params))
		for i, p := range t.Params {
			ps[i] = p.String()
		}
		s = "(" + strings.Join(ps, " or ") + ")"
	default:
		s = t.Name
	}
	if t.Nullable {
		s += "?"
	}
	return s
}

// Lookup returns the definitions named name (an interface with its
// partials, for example), in source order.
func (f *File) Lookup(name string) []*Def {
	var out []*Def
	for _, d := range f.Defs {
		if d.Name == name && d.Kind != "includes" {
			out = append(out, d)
		}
	}
	return out
}

// Parse parses the text of an IDL file.
func Parse(src string) (*File, error) {
	p := &parser{toks: tokenize(src)}
	f := &File{}
	for !p.at("") {
		d, err := p.def()
		if err != nil {
			return nil, err
		}
		f.Defs = append(f.Defs, d)
	}
	return f, nil
}

type token struct {
	s    string
	line int
}

// tokenize splits src into identifiers, numbers, strings and punctuation,
// without comments. "..." is one token.
func tokenize(src string) []token {
	var out []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				j = len(src) - i - 2
			}
			line += strings.Count(src[i:i+2+j], "\n")
			i += j + 4
		case c == '"':
			j := i + 1
			for j < len(src) && src[j] != '"' {
				j++
			}
			out = append(out, token{src[i:min(j+1, len(src))], line})
			i = j + 1
		case strings.HasPrefix(src[i:], "..."):
			out = append(out, token{"...", line})
			i += 3
		case isWord(c) || c == '-' && i+1 < len(src) && (isWord(src[i+1]) || src[i+1] == '.'):
			j := i + 1
			for j < len(src) && (isWord(src[j]) || src[j] == '.') {
				j++
			}
			out = append(out, token{src[i:j], line})
			i = j
		default:
			out = append(out, token{string(c), line})
			i++
		}
	}
	return out
}

func isWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

type parser struct {
	toks []token
	i    int
}

func (p *parser) peek() string {
	if p.i < len(p.toks) {
		return p.toks[p.i].s
	}
	return ""
}

func (p *parser) at(s string) bool { return p.peek() == s }

func (p *parser) next() string {
	s := p.peek()
	if p.i < len(p.toks) {
		p.i++
	}
	return s
}

func (p *parser) errorf(format string, a ...any) error {
	line := 0
	if p.i < len(p.toks) {
		line = p.toks[p.i].line
	} else if len(p.toks) > 0 {
		line = p.toks[len(p.toks)-1].line
	}
	return fmt.Errorf("webidl: line %d: %s", line, fmt.Sprintf(format, a...))
}

func (p *parser) expect(s string) error {
	if got := p.next(); got != s {
		p.i--
		return p.errorf("want %q, got %q", s, got)
	}
	return nil
}

func (p *parser) accept(s string) bool {
	if p.at(s) {
		p.i++
		return true
	}
	return false
}

// ext parses an optional extended attribute list [A, B=C, D=(E, F)] and
// returns its entries as written, with single spaces.
func (p *parser) ext() ([]string, error) {
	if !p.accept("[") {
		return nil, nil
	}
	var out []string
	var cur strings.Builder
	depth := 0
	for {
		t := p.next()
		switch {
		case t == "":
			return nil, p.errorf("unterminated extended attributes")
		case t == "(":
			depth++
			cur.WriteString(t)
		case t == ")":
			depth--
			cur.WriteString(t)
		case t == "," && depth == 0:
			out = append(out, cur.String())
			cur.Reset()
		case t == "]" && depth == 0:
			if cur.Len() > 0 {
				out = append(out, cur.String())
			}
			return out, nil
		case t == ",":
			cur.WriteString(", ")
		default:
			cur.WriteString(t)
		}
	}
}

func (p *parser) def() (*Def, error) {
	ext, err := p.ext()
	if err != nil {
		return nil, err
	}
	d := &Def{Ext: ext}
	if p.accept("partial") {
		d.Partial = true
	}
	switch kw := p.next(); kw {
	case "interface":
		d.Kind = "interface"
		if p.accept("mixin") {
			d.Kind = "mixin"
		}
		return d, p.body(d)
	case "namespace":
		d.Kind = "namespace"
		return d, p.body(d)
	case "dictionary":
		d.Kind = "dictionary"
		return d, p.body(d)
	case "enum":
		d.Kind = "enum"
		d.Name = p.next()
		if err := p.expect("{"); err != nil {
			return nil, err
		}
		for !p.accept("}") {
			v := p.next()
			if !strings.HasPrefix(v, "\"") {
				return nil, p.errorf("enum %s: want a string, got %q", d.Name, v)
			}
			d.Values = append(d.Values, strings.Trim(v, "\""))
			p.accept(",")
		}
		return d, p.expect(";")
	case "typedef":
		d.Kind = "typedef"
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		d.Type = t
		d.Name = p.next()
		return d, p.expect(";")
	case "callback":
		d.Kind = "callback"
		if p.accept("interface") {
			return nil, p.errorf("callback interfaces are not supported")
		}
		d.Name = p.next()
		if err := p.expect("="); err != nil {
			return nil, err
		}
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		d.Type = t
		if d.Args, err = p.args(); err != nil {
			return nil, err
		}
		return d, p.expect(";")
	default:
		// Name includes Mixin;
		if p.accept("includes") {
			d.Kind, d.Name, d.Target = "includes", kw, p.next()
			return d, p.expect(";")
		}
		return nil, p.errorf("unknown definition %q", kw)
	}
}

// body parses NAME [: PARENT] { members } ;
func (p *parser) body(d *Def) error {
	d.Name = p.next()
	if p.accept(":") {
		d.Inherits = p.next()
	}
	if err := p.expect("{"); err != nil {
		return err
	}
	for !p.accept("}") {
		m, err := p.member(d.Kind == "dictionary")
		if err != nil {
			return err
		}
		d.Members = append(d.Members, m)
	}
	return p.expect(";")
}

func (p *parser) member(field bool) (*Member, error) {
	ext, err := p.ext()
	if err != nil {
		return nil, err
	}
	m := &Member{Ext: ext}
	if field {
		m.Kind = "field"
		m.Required = p.accept("required")
		if m.Type, err = p.typ(); err != nil {
			return nil, err
		}
		m.Name = p.next()
		if p.accept("=") {
			m.Default = p.value()
		}
		return m, p.expect(";")
	}
	if p.accept("const") {
		m.Kind = "const"
		if m.Type, err = p.typ(); err != nil {
			return nil, err
		}
		m.Name = p.next()
		if err := p.expect("="); err != nil {
			return nil, err
		}
		m.Default = p.value()
		return m, p.expect(";")
	}
	if p.accept("constructor") {
		m.Kind = "constructor"
		m.Args, err = p.args()
		if err != nil {
			return nil, err
		}
		return m, p.expect(";")
	}
	m.Static = p.accept("static")
	m.Readonly = p.accept("readonly")
	if p.at("setlike") || p.at("maplike") {
		// readonly setlike<T>; the type holds the parameters.
		m.Kind = p.peek()
		if m.Type, err = p.typ(); err != nil {
			return nil, err
		}
		return m, p.expect(";")
	}
	if p.accept("attribute") {
		m.Kind = "attribute"
		if m.Type, err = p.typ(); err != nil {
			return nil, err
		}
		m.Name = p.next()
		return m, p.expect(";")
	}
	if p.at("iterable") || p.at("async") || p.at("stringifier") || p.at("getter") || p.at("setter") || p.at("deleter") {
		return nil, p.errorf("%s members are not supported", p.peek())
	}
	m.Kind = "operation"
	if m.Type, err = p.typ(); err != nil {
		return nil, err
	}
	m.Name = p.next()
	if m.Args, err = p.args(); err != nil {
		return nil, err
	}
	return m, p.expect(";")
}

func (p *parser) args() ([]*Arg, error) {
	if err := p.expect("("); err != nil {
		return nil, err
	}
	var out []*Arg
	for !p.accept(")") {
		if _, err := p.ext(); err != nil {
			return nil, err
		}
		a := &Arg{Optional: p.accept("optional")}
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		a.Type = t
		a.Variadic = p.accept("...")
		a.Name = p.next()
		if p.accept("=") {
			a.Default = p.value()
		}
		out = append(out, a)
		p.accept(",")
	}
	return out, nil
}

// value parses a default or constant value: a literal, {}, [] or null.
func (p *parser) value() string {
	switch t := p.next(); t {
	case "{":
		p.accept("}")
		return "{}"
	case "[":
		p.accept("]")
		return "[]"
	default:
		return t
	}
}

// typ parses a type, with extended attributes in front of it.
func (p *parser) typ() (*Type, error) {
	ext, err := p.ext()
	if err != nil {
		return nil, err
	}
	t := &Type{Ext: ext}
	if p.accept("(") {
		for {
			u, err := p.typ()
			if err != nil {
				return nil, err
			}
			t.Params = append(t.Params, u)
			if p.accept(")") {
				break
			}
			if err := p.expect("or"); err != nil {
				return nil, err
			}
		}
	} else {
		name := p.next()
		switch name {
		case "unsigned", "unrestricted":
			name += " " + p.next()
			if p.at("long") && strings.HasSuffix(name, "long") {
				name += " " + p.next()
			}
		case "long":
			if p.at("long") {
				name += " " + p.next()
			}
		case "":
			return nil, p.errorf("want a type")
		}
		t.Name = name
		if p.accept("<") {
			t.Generic, t.Name = name, ""
			for {
				u, err := p.typ()
				if err != nil {
					return nil, err
				}
				t.Params = append(t.Params, u)
				if p.accept(">") {
					break
				}
				if err := p.expect(","); err != nil {
					return nil, err
				}
			}
		}
	}
	t.Nullable = p.accept("?")
	return t, nil
}
