package webidl

import (
	"fmt"
	"go/format"
	"sort"
	"strings"
	"unicode"
)

// A Config says what to generate from a set of IDL files: the methods of
// one root interface (with its mixins and partials) on a Go handle type,
// handle types for the other interfaces it uses, with getters for their
// attributes, and the constants of the root.
type Config struct {
	Package    string // the Go package name
	Module     string // the wasm import module, and the JavaScript shim's name
	Root       string // the root interface, such as WebGL2RenderingContext
	RootGo     string // the root's Go type, such as Context
	TrimPrefix string // removed from interface names: WebGL
	BuildTag   string // the build constraint of the file with the imports
	// Overloads names the Go method of each overload of an overloaded
	// operation, in source order. "" skips that overload.
	Overloads map[string][]string
	// Skip lists operations and attributes that are not generated.
	Skip map[string]bool
	// ExtraJS is more entries of the import object, as written: the
	// JavaScript side of hand-written Go functions.
	ExtraJS string
}

// Output is what Generate writes: the Go file with the types and
// constants (all builds), the Go file with the imports and methods
// (BuildTag), and the JavaScript shim module.
type Output struct {
	Types, Methods []byte
	JS             []byte
	Skipped        []string // members that were left out, with the reason
}

type kind int

const (
	kNone   kind = iota // undefined
	kNum                // fixed-size numbers and booleans
	kString             // DOMString and friends
	kHandle             // an interface
	kBytes              // ArrayBufferView, BufferSource: []byte
	kList               // Float32List and typed arrays of one element type: []T
	kSeq                // sequence<number>: []T, an Array in JavaScript
	kAny                // an any result: a float64 (a boolean is 0 or 1, other values NaN)
)

// gtype is the Go and wasm form of an IDL type.
type gtype struct {
	k       kind
	goType  string // in the Go API
	wasm    string // in the import declaration (numbers only)
	js      string // the typed array of kList and kSeq: Float32Array
	elem    int    // element size of kList and kSeq
	i64     bool   // a BigInt in JavaScript
	boolean bool
	null    bool
}

type gen struct {
	cfg      Config
	defs     map[string][]*Def
	handles  map[string]bool // IDL interfaces used as types
	skipped  []string
	types    strings.Builder
	methods  strings.Builder
	js       strings.Builder
	consts   []*Member
	seenName map[string]bool
}

var numbers = map[string][2]string{ // IDL builtin: Go type, wasm type
	"boolean": {"bool", "bool"}, "byte": {"int8", "int32"}, "octet": {"uint8", "uint32"},
	"short": {"int16", "int32"}, "unsigned short": {"uint16", "uint32"},
	"long": {"int32", "int32"}, "unsigned long": {"uint32", "uint32"},
	"long long": {"int64", "int64"}, "unsigned long long": {"uint64", "uint64"},
	"float": {"float32", "float32"}, "unrestricted float": {"float32", "float32"},
	"double": {"float64", "float64"}, "unrestricted double": {"float64", "float64"},
}

var typedArrays = map[string]struct {
	goElem string
	size   int
}{
	"Float32Array": {"float32", 4}, "Float64Array": {"float64", 8}, "Int32Array": {"int32", 4}, "Uint32Array": {"uint32", 4},
	"Int16Array": {"int16", 2}, "Uint16Array": {"uint16", 2}, "Int8Array": {"int8", 1}, "Uint8Array": {"uint8", 1},
}

// Generate generates bindings for cfg from files.
func Generate(cfg Config, files ...*File) (*Output, error) {
	g := &gen{cfg: cfg, defs: map[string][]*Def{}, handles: map[string]bool{}, seenName: map[string]bool{}}
	for _, f := range files {
		for _, d := range f.Defs {
			if d.Kind == "includes" {
				continue
			}
			g.defs[d.Name] = append(g.defs[d.Name], d)
		}
	}
	includes := map[string][]string{}
	for _, f := range files {
		for _, d := range f.Defs {
			if d.Kind == "includes" {
				includes[d.Name] = append(includes[d.Name], d.Target)
			}
		}
	}
	if len(g.defs[cfg.Root]) == 0 {
		return nil, fmt.Errorf("webidl: no interface %s", cfg.Root)
	}
	// The root's members: its own (with partials) and its mixins', in order.
	var members []*Member
	var collect func(name string)
	collect = func(name string) {
		for _, d := range g.defs[name] {
			members = append(members, d.Members...)
		}
		for _, m := range includes[name] {
			collect(m)
		}
	}
	collect(cfg.Root)
	g.handles[cfg.Root] = true

	byName := map[string][]*Member{}
	for _, m := range members {
		if m.Kind == "operation" {
			byName[m.Name] = append(byName[m.Name], m)
		}
	}
	g.header()
	seenOp := map[string]int{}
	for _, m := range members {
		switch m.Kind {
		case "const":
			g.consts = append(g.consts, m)
		case "attribute":
			g.attribute(cfg.Root, m)
		case "operation":
			i := seenOp[m.Name]
			seenOp[m.Name]++
			name := exported(m.Name)
			if ov := byName[m.Name]; len(ov) > 1 {
				names, ok := cfg.Overloads[m.Name]
				if !ok || len(names) != len(ov) {
					return nil, fmt.Errorf("webidl: %s has %d overloads: Config.Overloads must name each", m.Name, len(ov))
				}
				if name = names[i]; name == "" {
					continue
				}
			}
			g.operation(cfg.Root, m, name)
		}
	}
	// Attribute getters of the other interfaces that the methods use.
	done := map[string]bool{cfg.Root: true}
	for {
		var next []string
		for h := range g.handles {
			if !done[h] {
				next = append(next, h)
			}
		}
		if len(next) == 0 {
			break
		}
		sort.Strings(next)
		for _, h := range next {
			done[h] = true
			for _, d := range g.defs[h] {
				for _, m := range d.Members {
					if m.Kind == "attribute" {
						g.attribute(h, m)
					}
				}
			}
		}
	}
	out := &Output{Skipped: g.skipped}
	var err error
	if out.Types, err = g.typesFile(); err != nil {
		return nil, err
	}
	g.releases()
	if out.Methods, err = format.Source([]byte(g.methods.String())); err != nil {
		return nil, fmt.Errorf("webidl: generated methods: %v", err)
	}
	g.js.WriteString(g.cfg.ExtraJS)
	g.js.WriteString("  };\n}\n")
	out.JS = []byte(g.js.String())
	return out, nil
}

func (g *gen) header() {
	fmt.Fprintf(&g.methods, "// Code generated by marmot's webidl package from Web IDL; DO NOT EDIT.\n\n//go:build %s\n\npackage %s\n\nimport \"unsafe\"\n\nvar _ unsafe.Pointer\n\n", g.cfg.BuildTag, g.cfg.Package)
	fmt.Fprintf(&g.js, "// Code generated by marmot's webidl package from Web IDL; DO NOT EDIT.\n//\n// The %s import module of a marmot -target web program: one function\n// per method of package %s. rt is app.mjs's runtime: objs (the object\n// table), put, release, str, mem, view, retString and num.\nexport function imports(rt) {\n  const { objs, put, str, view, retString, num } = rt;\n  return {\n    release: rt.release,\n", g.cfg.Module, g.cfg.Package)
}

// goName is the Go name of interface name.
func (g *gen) goName(name string) string {
	if name == g.cfg.Root {
		return g.cfg.RootGo
	}
	return strings.TrimPrefix(name, g.cfg.TrimPrefix)
}

func exported(s string) string {
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

var goKeywords = map[string]bool{"type": true, "func": true, "range": true, "map": true, "string": true, "select": true, "default": true, "go": true, "var": true, "len": true, "cap": true}

func param(s string) string {
	if goKeywords[s] {
		return s + "_"
	}
	return s
}

// resolve follows typedefs.
func (g *gen) resolve(t *Type) *Type {
	for t.Generic == "" && !t.Union() {
		ds := g.defs[t.Name]
		if len(ds) == 0 || ds[0].Kind != "typedef" {
			return t
		}
		n := *ds[0].Type
		n.Nullable = n.Nullable || t.Nullable
		t = &n
	}
	return t
}

// classify returns the Go form of t, or an error for a type that is not
// supported.
func (g *gen) classify(t *Type) (gtype, error) {
	t = g.resolve(t)
	if t.Union() {
		// A list: (Float32Array or sequence<GLfloat>), as Float32List.
		for _, p := range t.Params {
			p = g.resolve(p)
			if ta, ok := typedArrays[p.Name]; ok {
				return gtype{k: kList, goType: "[]" + ta.goElem, js: p.Name, elem: ta.size, null: t.Nullable}, nil
			}
		}
		for _, p := range t.Params {
			if n := g.resolve(p).Name; n == "ArrayBuffer" || n == "ArrayBufferView" {
				return gtype{k: kBytes, goType: "[]byte", null: t.Nullable}, nil
			}
		}
		return gtype{}, fmt.Errorf("union %s", t)
	}
	switch t.Generic {
	case "":
	case "sequence":
		e := g.resolve(t.Params[0])
		if n, ok := numbers[e.Name]; ok && e.Name != "boolean" {
			js := map[string]string{"float32": "Float32Array", "float64": "Float64Array", "int32": "Int32Array", "uint32": "Uint32Array", "int16": "Int16Array", "uint16": "Uint16Array", "int8": "Int8Array", "uint8": "Uint8Array"}[n[0]]
			if js != "" {
				return gtype{k: kSeq, goType: "[]" + n[0], js: js, elem: typedArrays[js].size, null: t.Nullable}, nil
			}
		}
		return gtype{}, fmt.Errorf("%s", t)
	default:
		return gtype{}, fmt.Errorf("%s", t)
	}
	if t.Name == "undefined" {
		return gtype{k: kNone}, nil
	}
	if t.Name == "any" {
		return gtype{k: kAny, goType: "float64", wasm: "float64"}, nil
	}
	if n, ok := numbers[t.Name]; ok {
		return gtype{k: kNum, goType: n[0], wasm: n[1], i64: strings.HasSuffix(n[1], "64") && !strings.HasPrefix(n[1], "float"), boolean: t.Name == "boolean"}, nil
	}
	switch t.Name {
	case "DOMString", "USVString", "ByteString":
		return gtype{k: kString, goType: "string", null: t.Nullable}, nil
	case "ArrayBufferView", "BufferSource", "AllowSharedBufferSource", "ArrayBuffer":
		return gtype{k: kBytes, goType: "[]byte", null: t.Nullable}, nil
	}
	if ta, ok := typedArrays[t.Name]; ok {
		return gtype{k: kList, goType: "[]" + ta.goElem, js: t.Name, elem: ta.size, null: t.Nullable}, nil
	}
	if ds := g.defs[t.Name]; len(ds) > 0 && ds[0].Kind == "enum" {
		return gtype{k: kString, goType: "string", null: t.Nullable}, nil
	}
	if ds := g.defs[t.Name]; len(ds) > 0 && ds[0].Kind == "interface" {
		g.handles[t.Name] = true
		return gtype{k: kHandle, goType: g.goName(t.Name), null: t.Nullable}, nil
	}
	return gtype{}, fmt.Errorf("%s", t)
}

func (g *gen) skip(iface, name, why string) {
	g.skipped = append(g.skipped, fmt.Sprintf("%s.%s: %s", iface, name, why))
}

// pixelTypes: a method with an argument named type passes an
// ArrayBufferView as the typed array that type names (WebGL needs a
// Float32Array for FLOAT, for example).
func hasTypeArg(args []*Arg) bool {
	for _, a := range args {
		if a.Name == "type" {
			return true
		}
	}
	return false
}

func (g *gen) operation(iface string, m *Member, name string) {
	key := iface + "." + name
	if g.cfg.Skip[m.Name] || g.cfg.Skip[name] || g.seenName[key] {
		return
	}
	g.seenName[key] = true
	var args []*Arg
	for _, a := range m.Args {
		if a.Optional || a.Variadic {
			break
		}
		args = append(args, a)
	}
	res, err := g.classify(m.Type)
	if err != nil {
		g.skip(iface, m.Name, "result "+err.Error())
		return
	}
	if res.k == kBytes || res.k == kList || res.k == kSeq {
		g.skip(iface, m.Name, "result "+m.Type.String())
		return
	}
	types := make([]gtype, len(args))
	for i, a := range args {
		t, err := g.classify(a.Type)
		if err == nil && t.k == kAny {
			err = fmt.Errorf("any")
		}
		if err != nil {
			g.skip(iface, m.Name, "argument "+a.Name+": "+err.Error())
			return
		}
		types[i] = t
	}
	recv := g.goName(iface)
	imp := name
	if iface != g.cfg.Root {
		imp = recv + "_" + name
	}
	// The import declaration and its JavaScript side.
	var decl, call, jsParams, jsArgs []string
	decl = append(decl, "h int32")
	call = append(call, "g.h")
	jsParams = append(jsParams, "h")
	pixel := hasTypeArg(args)
	for i, a := range args {
		t, p := types[i], param(a.Name)
		switch t.k {
		case kNum:
			decl = append(decl, p+" "+t.wasm)
			if t.wasm != t.goType {
				call = append(call, t.wasm+"("+p+")")
			} else {
				call = append(call, p)
			}
			jsParams = append(jsParams, p)
			switch {
			case t.boolean:
				jsArgs = append(jsArgs, "!!"+p)
			case t.i64:
				jsArgs = append(jsArgs, "Number("+p+")")
			default:
				jsArgs = append(jsArgs, p)
			}
		case kString:
			decl = append(decl, p+" string")
			call = append(call, p)
			jsParams = append(jsParams, p+"p", p+"n")
			jsArgs = append(jsArgs, "str("+p+"p, "+p+"n)")
		case kHandle:
			decl = append(decl, p+" int32")
			call = append(call, p+".h")
			jsParams = append(jsParams, p)
			jsArgs = append(jsArgs, "objs["+p+"]")
		case kBytes, kList, kSeq:
			decl = append(decl, p+" unsafe.Pointer", p+"Len int32")
			call = append(call, "sliceData("+p+")", "int32(len("+p+"))")
			jsParams = append(jsParams, p+"p", p+"n")
			var v string
			switch {
			case t.k == kBytes && pixel:
				v = "view(type_, " + p + "p, " + p + "n)"
			case t.k == kBytes:
				v = "view(0, " + p + "p, " + p + "n)"
			case t.k == kList:
				v = "new " + t.js + "(rt.mem(), " + p + "p, " + p + "n)"
			default:
				v = "Array.from(new " + t.js + "(rt.mem(), " + p + "p, " + p + "n))"
			}
			if t.null {
				v = "(" + p + "n === 0 && " + p + "p === 0 ? null : " + v + ")"
			}
			jsArgs = append(jsArgs, v)
		}
	}
	ret, wasmRet := "", ""
	switch res.k {
	case kNum, kAny:
		ret, wasmRet = res.goType, res.wasm
	case kString:
		ret, wasmRet = "string", "int32"
	case kHandle:
		ret, wasmRet = res.goType, "int32"
	}
	// Go: the import and the method.
	fmt.Fprintf(&g.methods, "//go:wasmimport %s %s\nfunc imp%s(%s) %s\n\n", g.cfg.Module, imp, imp, strings.Join(decl, ", "), wasmRet)
	var gparams []string
	for i, a := range args {
		gparams = append(gparams, param(a.Name)+" "+types[i].goType)
	}
	fmt.Fprintf(&g.methods, "// %s calls %s.%s.\nfunc (g %s) %s(%s) %s {\n", name, iface, m.Name, recv, name, strings.Join(gparams, ", "), ret)
	c := "imp" + imp + "(" + strings.Join(call, ", ") + ")"
	switch res.k {
	case kNone:
		fmt.Fprintf(&g.methods, "\t%s\n}\n\n", c)
	case kNum, kAny:
		if res.wasm != res.goType {
			c = res.goType + "(" + c + ")"
		}
		fmt.Fprintf(&g.methods, "\treturn %s\n}\n\n", c)
	case kString:
		fmt.Fprintf(&g.methods, "\treturn takeString(%s)\n}\n\n", c)
	case kHandle:
		fmt.Fprintf(&g.methods, "\treturn %s{%s}\n}\n\n", res.goType, c)
	}
	// JavaScript.
	jc := "objs[h]." + m.Name + "(" + strings.Join(jsArgs, ", ") + ")"
	switch res.k {
	case kNum:
		switch {
		case res.boolean:
			jc = "(" + jc + " ? 1 : 0)"
		case res.i64:
			jc = "BigInt(" + jc + ")"
		}
	case kAny:
		jc = "num(" + jc + ")"
	case kString:
		jc = "retString(" + jc + ")"
	case kHandle:
		jc = "put(" + jc + ")"
	}
	fmt.Fprintf(&g.js, "    %s: (%s) => %s,\n", imp, strings.Join(jsParams, ", "), jc)
}

// attribute generates a getter for an attribute of a supported type.
func (g *gen) attribute(iface string, m *Member) {
	name := exported(m.Name)
	if g.cfg.Skip[m.Name] || m.Static {
		return
	}
	t, err := g.classify(m.Type)
	if err != nil || t.k == kBytes || t.k == kList || t.k == kSeq || t.k == kNone || t.k == kAny {
		why := "type " + m.Type.String()
		g.skip(iface, m.Name, why)
		return
	}
	recv := g.goName(iface)
	imp := recv + "_get_" + m.Name
	key := iface + ".get." + name
	if g.seenName[key] {
		return
	}
	g.seenName[key] = true
	var wasmRet, ret, conv, jc string
	switch t.k {
	case kNum:
		wasmRet, ret = t.wasm, t.goType
		conv = "imp" + imp + "(g.h)"
		if t.wasm != t.goType {
			conv = t.goType + "(" + conv + ")"
		}
		jc = "objs[h]." + m.Name
		if t.boolean {
			jc = "(" + jc + " ? 1 : 0)"
		} else if t.i64 {
			jc = "BigInt(" + jc + ")"
		}
	case kString:
		wasmRet, ret, conv = "int32", "string", "takeString(imp"+imp+"(g.h))"
		jc = "retString(objs[h]." + m.Name + ")"
	case kHandle:
		wasmRet, ret, conv = "int32", t.goType, t.goType+"{imp"+imp+"(g.h)}"
		jc = "put(objs[h]." + m.Name + ")"
	}
	fmt.Fprintf(&g.methods, "//go:wasmimport %s %s\nfunc imp%s(h int32) %s\n\n", g.cfg.Module, imp, imp, wasmRet)
	fmt.Fprintf(&g.methods, "// %s returns %s.%s.\nfunc (g %s) %s() %s {\n\treturn %s\n}\n\n", name, iface, m.Name, recv, name, ret, conv)
	fmt.Fprintf(&g.js, "    %s: (h) => %s,\n", imp, jc)
}

func (g *gen) typesFile() ([]byte, error) {
	b := &g.types
	fmt.Fprintf(b, "// Code generated by marmot's webidl package from Web IDL; DO NOT EDIT.\n\npackage %s\n\n", g.cfg.Package)
	var hs []string
	for h := range g.handles {
		hs = append(hs, h)
	}
	sort.Strings(hs)
	for _, h := range hs {
		n := g.goName(h)
		fmt.Fprintf(b, "// %s is a %s, or null when it is the zero value.\ntype %s struct{ h int32 }\n\n", n, h, n)
		fmt.Fprintf(b, "// Null reports whether g is null.\nfunc (g %s) Null() bool { return g.h == 0 }\n\n", n)
	}
	if len(g.consts) > 0 {
		fmt.Fprintf(b, "// The constants of %s.\nconst (\n", g.cfg.Root)
		seen := map[string]bool{}
		for _, c := range g.consts {
			if seen[c.Name] {
				continue
			}
			seen[c.Name] = true
			fmt.Fprintf(b, "\t%s = %s\n", c.Name, c.Default)
		}
		b.WriteString(")\n")
	}
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return nil, fmt.Errorf("webidl: generated types: %v", err)
	}
	return src, nil
}

// releases gives each handle type a Release method: the JavaScript object
// table forgets the object, so that a program that gets an object each
// frame (a uniform location, for example) does not fill the table.
func (g *gen) releases() {
	var hs []string
	for h := range g.handles {
		hs = append(hs, g.goName(h))
	}
	sort.Strings(hs)
	fmt.Fprintf(&g.methods, "//go:wasmimport %s release\nfunc impRelease(h int32)\n\n", g.cfg.Module)
	for _, n := range hs {
		fmt.Fprintf(&g.methods, "// Release forgets g on the JavaScript side. g must not be used after it.\nfunc (g %s) Release() { impRelease(g.h) }\n\n", n)
	}
}
