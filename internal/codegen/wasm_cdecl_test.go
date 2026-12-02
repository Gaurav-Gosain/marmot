package codegen

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestRuntimeCDeclsWasmWidths checks every Go declaration of a runtime core
// C function (a bodiless func with //go:linkname rt_X rt_X under lib/src)
// against the C prototype or definition of rt_X in runtime/core, as wasm32
// sees them. On wasm a Go int, uint or uintptr is 8 bytes, and the call
// truncates it to the C word (cWordWrapper); C has uintptr_t and size_t as 4
// bytes and int64_t as 8. A Go word against a C int64_t, or a Go int64
// against a C size_t, gives the call another wasm signature than the
// definition: wasm-ld turns the call into a trap ("function signature
// mismatch"). Native targets do not see it, since both are 8 bytes there.
func TestRuntimeCDeclsWasmWidths(t *testing.T) {
	root := filepath.Join("..", "..")
	csigs := cRuntimeSigs(t, filepath.Join(root, "runtime", "core"))
	if len(csigs) < 100 {
		t.Fatalf("found %d C functions named rt_*, want at least 100: the C parser is broken", len(csigs))
	}
	decls := goRuntimeCDecls(t, filepath.Join(root, "lib", "src"))
	if len(decls) < 50 {
		t.Fatalf("found %d Go declarations of rt_* functions, want at least 50", len(decls))
	}
	var bad []string
	for _, d := range decls {
		cs, ok := csigs[d.name]
		if !ok {
			bad = append(bad, d.pos+": "+d.name+": no C prototype or definition in runtime/core")
			continue
		}
		for _, c := range cs {
			if !sameWasm(d.params, c.params) || d.result != c.result {
				bad = append(bad, d.pos+": "+d.name+": Go ("+strings.Join(d.params, ", ")+") "+d.result+
					" against C ("+strings.Join(c.params, ", ")+") "+c.result+" at "+c.pos)
			}
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
}

func sameWasm(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type cdecl struct {
	name, pos, result string
	params            []string // wasm value types: i32, i64, f32, f64
}

var (
	cComment = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
	cAttrs   = regexp.MustCompile(`^(\s*(NORETURN|[A-Z][A-Z0-9_]+|__attribute__\s*\(\([^;{]*?\)\)))+`)
	cAttrAny = regexp.MustCompile(`__attribute__\s*\(\(.*?\)\)`)
	cMacro   = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)
	cStart   = regexp.MustCompile(`(?m)^[A-Za-z_][\w \t\*]*?\b(rt_\w+)\s*\(`)
)

// cRuntimeSigs reads the prototypes and definitions of rt_* functions in the
// headers and C files of runtime/core that a wasm build compiles (it skips
// files named for another OS or architecture).
func cRuntimeSigs(t *testing.T, dir string) map[string][]cdecl {
	out := map[string][]cdecl{}
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			switch e.Name() {
			case "test", "bench", "gpu", "race":
				return filepath.SkipDir
			}
			return nil
		}
		n := e.Name()
		if !strings.HasSuffix(n, ".c") && !strings.HasSuffix(n, ".h") {
			return nil
		}
		for _, other := range []string{"_darwin", "_linux", "_windows", "_amd64", "_arm64", "_x86", "_aarch64"} {
			if strings.Contains(n, other) {
				return nil
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := cComment.ReplaceAllStringFunc(string(b), func(s string) string {
			return strings.Repeat("\n", strings.Count(s, "\n")) // keep line numbers
		})
		for _, m := range cStart.FindAllStringSubmatchIndex(src, -1) {
			head := src[m[0]:m[2]]
			if strings.Contains(head, "#") || strings.Contains(head, "return") || strings.Contains(head, "typedef") {
				continue
			}
			name := src[m[2]:m[3]]
			open := m[1] - 1
			end := matchParen(src, open)
			if end < 0 {
				continue
			}
			rest := cAttrs.ReplaceAllString(src[end+1:min(len(src), end+400)], "")
			rest = strings.TrimSpace(rest)
			if strings.TrimSpace(head) == "" || rest == "" || (rest[0] != ';' && rest[0] != '{') {
				continue // a call or a macro, not a declaration
			}
			pos := p + ":" + itoa(strings.Count(src[:m[0]], "\n")+1)
			ret := cRet(head)
			params, ok := cParams(src[open+1 : end])
			if !ok || ret == "?" {
				t.Errorf("%s: %s: C types this test does not know: %q", pos, name, strings.TrimSpace(src[m[0]:end+1]))
				continue
			}
			out[name] = append(out[name], cdecl{name: name, pos: pos, result: ret, params: params})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func matchParen(s string, open int) int {
	if open < 0 || open >= len(s) || s[open] != '(' {
		return -1
	}
	d := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			d++
		case ')':
			d--
			if d == 0 {
				return i
			}
		}
	}
	return -1
}

// cRet is the wasm type of the return type in head ("RT_API int64_t ").
func cRet(head string) string {
	head = cAttrAny.ReplaceAllString(head, " ")
	var kept []string
	for _, w := range strings.Fields(strings.ReplaceAll(head, "*", " * ")) {
		if w == "static" || w == "inline" || w == "extern" || cMacro.MatchString(w) {
			continue // storage class or an attribute macro (RT_API, NORETURN)
		}
		kept = append(kept, w)
	}
	return cType(strings.Join(kept, " "))
}

func cParams(s string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "void" {
		return nil, true
	}
	var out []string
	d, start := 0, 0
	split := func(p string) bool {
		p = strings.TrimSpace(p)
		if strings.Contains(p, "(") { // a function pointer
			out = append(out, "i32")
			return true
		}
		// drop the parameter name: the last word, unless the type is one word
		w := strings.Fields(strings.ReplaceAll(p, "*", " * "))
		ty := p
		if len(w) > 1 && w[len(w)-1] != "*" && !isCTypeWord(w[len(w)-1]) {
			ty = strings.Join(w[:len(w)-1], " ")
		}
		if strings.HasSuffix(strings.TrimSpace(p), "]") {
			ty = "*"
		}
		ct := cType(ty)
		if ct == "?" {
			return false
		}
		out = append(out, ct)
		return true
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			d++
		case ')':
			d--
		case ',':
			if d == 0 {
				if !split(s[start:i]) {
					return nil, false
				}
				start = i + 1
			}
		}
	}
	if !split(s[start:]) {
		return nil, false
	}
	return out, true
}

func isCTypeWord(w string) bool {
	return cType(w) != "?" || w == "unsigned" || w == "long" || w == "signed"
}

// cType maps a C type to its wasm32 value type, "" for void, "?" when unknown.
func cType(s string) string {
	if strings.Contains(s, "*") {
		return "i32"
	}
	var w []string
	for _, f := range strings.Fields(s) {
		switch f {
		case "const", "volatile", "restrict", "struct", "enum", "signed", "_Atomic":
			continue
		}
		w = append(w, f)
	}
	switch strings.Join(w, " ") {
	case "void":
		return ""
	case "int64_t", "uint64_t", "long long", "unsigned long long":
		return "i64"
	case "double":
		return "f64"
	case "float":
		return "f32"
	case "bool", "_Bool", "char", "unsigned char", "short", "unsigned short", "int", "unsigned", "unsigned int",
		"int8_t", "uint8_t", "int16_t", "uint16_t", "int32_t", "uint32_t",
		"uintptr_t", "intptr_t", "size_t", "ssize_t", "ptrdiff_t", "long", "unsigned long":
		return "i32"
	}
	return "?"
}

// goRuntimeCDecls finds the bodiless Go functions under lib/src linked to an
// rt_* symbol of the same name, in files a wasip1/wasm build may compile
// (with or without the optional marmot tags).
func goRuntimeCDecls(t *testing.T, dir string) []cdecl {
	var out []cdecl
	seen := map[string]bool{}
	ctxs := []build.Context{build.Default, build.Default}
	for i := range ctxs {
		ctxs[i].GOOS, ctxs[i].GOARCH, ctxs[i].CgoEnabled = "wasip1", "wasm", false
		ctxs[i].BuildTags = []string{"marmot", "purego", "noasm", "math_big_pure_go"}
	}
	ctxs[1].BuildTags = append(ctxs[1].BuildTags, "marmot_tracev2", "race", "marmot_buildinfo")
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || seen[p] {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), "//go:linkname rt_") {
			return err
		}
		ok := false
		for _, c := range ctxs {
			if m, _ := c.MatchFile(filepath.Dir(p), e.Name()); m {
				ok = true
			}
		}
		if !ok {
			return nil
		}
		seen[p] = true
		f, err := parser.ParseFile(fset, p, b, parser.ParseComments)
		if err != nil {
			return err
		}
		links := map[string]bool{}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if w := strings.Fields(c.Text); len(w) == 3 && w[0] == "//go:linkname" && w[1] == w[2] && strings.HasPrefix(w[1], "rt_") {
					links[w[1]] = true
				}
			}
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body != nil || fd.Recv != nil || !links[fd.Name.Name] {
				continue
			}
			pos := fset.Position(fd.Pos()).String()
			cd := cdecl{name: fd.Name.Name, pos: pos}
			good := true
			for _, fl := range fd.Type.Params.List {
				ty := goWasmType(fl.Type)
				if ty == "?" {
					good = false
				}
				n := len(fl.Names)
				if n == 0 {
					n = 1
				}
				for range n {
					cd.params = append(cd.params, ty)
				}
			}
			if r := fd.Type.Results; r != nil {
				if r.NumFields() != 1 {
					good = false
				} else {
					cd.result = goWasmType(r.List[0].Type)
				}
			}
			if !good || cd.result == "?" {
				t.Errorf("%s: %s: Go types this test does not know", pos, cd.name)
				continue
			}
			out = append(out, cd)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// goWasmType is the wasm value type a Go parameter of type e has at the C
// call on wasm: a word (int, uint, uintptr) is truncated to the C word, i32.
func goWasmType(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr, *ast.FuncType:
		return "i32"
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "unsafe" && e.Sel.Name == "Pointer" {
			return "i32"
		}
	case *ast.Ident:
		switch e.Name {
		case "int", "uint", "uintptr", "int32", "uint32", "int16", "uint16", "int8", "uint8", "byte", "rune", "bool":
			return "i32"
		case "int64", "uint64":
			return "i64"
		case "float64":
			return "f64"
		case "float32":
			return "f32"
		}
	}
	return "?"
}
