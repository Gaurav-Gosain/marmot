package target

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestRuntimePointerParams compares each Go declaration of a C runtime
// function (a body-less func named rt_*, or one linked to rt_* by
// //go:linkname, in lib/src) with its prototype in runtime/core/include/rt.h.
// For every pointer parameter whose pointee both sides name with a basic
// type, the pointee sizes must agree on each target: C writes through the
// pointer with its own size, so a C intptr_t (4 bytes on wasm32) behind a Go
// *int (8 bytes on wasm) fills half the Go value, and the other half keeps
// what the slot held before.
func TestRuntimePointerParams(t *testing.T) {
	root := filepath.Join("..", "..")
	hdr, err := os.ReadFile(filepath.Join(root, "runtime", "core", "include", "rt.h"))
	if err != nil {
		t.Fatal(err)
	}
	protos := cPrototypes(string(hdr))
	if len(protos) < 100 {
		t.Fatalf("found %d prototypes in rt.h: the parser is out of date", len(protos))
	}
	decls := goRuntimeDecls(t, filepath.Join(root, "lib", "src"))
	if len(decls) < 50 {
		t.Fatalf("found %d Go declarations of rt_ functions: the parser is out of date", len(decls))
	}
	// Mismatches that the change to a 4-byte uintptr on wasm removes. An
	// entry that no longer mismatches fails too, so the list stays exact.
	known := map[string]bool{
		"wasm rt_gc_weak_register slot": true,
		"wasm rt_heap_object_span size": true,
		"wasm rt_pcln base":             true,
	}
	seen := map[string]bool{}
	compared := 0
	for _, d := range decls {
		cp, ok := protos[d.cname]
		if !ok || len(cp) != len(d.params) {
			continue
		}
		for i, gp := range d.params {
			cpt := cp[i]
			if !strings.HasSuffix(cpt, "*") || gp.ptr == "" {
				continue
			}
			for _, arch := range []string{"wasm", "amd64", "arm64"} {
				cs, ok1 := cSize(strings.TrimSpace(strings.TrimSuffix(cpt, "*")), arch)
				gs, ok2 := goSize(gp.ptr, arch)
				if !ok1 || !ok2 {
					continue
				}
				compared++
				key := arch + " " + d.cname + " " + gp.name
				if cs != gs {
					seen[key] = true
					if !known[key] {
						t.Errorf("%s: %s parameter %s: C writes %d bytes (%s) through it, Go declares *%s (%d bytes on %s) in %s",
							arch, d.cname, gp.name, cs, cpt, gp.ptr, gs, arch, d.pos)
					}
				}
			}
		}
	}
	for k := range known {
		if !seen[k] {
			t.Errorf("%s matches now: remove it from the known list", k)
		}
	}
	if compared < 20 {
		t.Fatalf("compared %d pointer parameters: the parsers are out of date", compared)
	}
}

// cPrototypes maps each rt_ function in the header to its parameter types.
func cPrototypes(src string) map[string][]string {
	src = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(src, "")
	src = regexp.MustCompile(`//[^\n]*`).ReplaceAllString(src, "")
	re := regexp.MustCompile(`\b(rt_\w+)\s*\(([^()]*)\)\s*(?:NORETURN\s*)?;`)
	out := map[string][]string{}
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		var ps []string
		args := strings.TrimSpace(m[2])
		if args != "" && args != "void" {
			for _, a := range strings.Split(args, ",") {
				a = strings.TrimSpace(strings.ReplaceAll(a, "const ", ""))
				// Drop the parameter name: the last identifier.
				if i := strings.LastIndexAny(a, " *"); i >= 0 {
					name := a[i+1:]
					if regexp.MustCompile(`^\w+$`).MatchString(name) && !cBasic[name] {
						a = a[:i+1]
					}
				}
				ps = append(ps, strings.Join(strings.Fields(strings.ReplaceAll(a, "*", " * ")), ""))
			}
		}
		out[m[1]] = ps
	}
	return out
}

var cBasic = map[string]bool{"int": true, "char": true, "long": true, "double": true, "float": true, "bool": true}

// cSize is the size of a C basic type on arch: wasm32 (ILP32) or LP64.
func cSize(ty, arch string) (int64, bool) {
	if strings.HasSuffix(ty, "*") {
		return PtrSize(arch), true
	}
	word := int64(8)
	if arch == "wasm" {
		word = 4
	}
	switch ty {
	case "int8_t", "uint8_t", "char", "bool":
		return 1, true
	case "int16_t", "uint16_t":
		return 2, true
	case "int32_t", "uint32_t", "int", "float":
		return 4, true
	case "int64_t", "uint64_t", "double":
		return 8, true
	case "intptr_t", "uintptr_t", "size_t", "long":
		return word, true
	}
	return 0, false
}

// goSize is the size of a Go basic type, a pointer or unsafe.Pointer on arch.
func goSize(ty, arch string) (int64, bool) {
	if strings.HasPrefix(ty, "*") || ty == "unsafe.Pointer" {
		return PtrSize(arch), true
	}
	if o := types.Universe.Lookup(ty); o != nil {
		if b, ok := o.Type().(*types.Basic); ok && b.Kind() != types.UntypedNil {
			return Sizes(arch).Sizeof(b), true
		}
	}
	return 0, false
}

type goParam struct {
	name string
	ptr  string // the pointee of a pointer parameter, as written
}

type goDecl struct {
	cname  string
	pos    string
	params []goParam
}

// goRuntimeDecls finds the body-less Go declarations of rt_ functions.
func goRuntimeDecls(t *testing.T, dir string) []goDecl {
	var out []goDecl
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil // a file of another build; the compile checks it
		}
		link := map[string]string{}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if w := strings.Fields(c.Text); len(w) == 3 && w[0] == "//go:linkname" && strings.HasPrefix(w[2], "rt_") {
					link[w[1]] = w[2]
				}
			}
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body != nil || fd.Recv != nil {
				continue
			}
			cname := link[fd.Name.Name]
			if cname == "" && strings.HasPrefix(fd.Name.Name, "rt_") {
				cname = fd.Name.Name
			}
			if cname == "" {
				continue
			}
			g := goDecl{cname: cname, pos: fset.Position(fd.Pos()).String()}
			for _, fld := range fd.Type.Params.List {
				ptr := ""
				if st, ok := fld.Type.(*ast.StarExpr); ok {
					ptr = exprString(st.X)
				}
				n := len(fld.Names)
				if n == 0 {
					n = 1
				}
				for i := 0; i < n; i++ {
					name := "_"
					if i < len(fld.Names) {
						name = fld.Names[i].Name
					}
					g.params = append(g.params, goParam{name, ptr})
				}
			}
			out = append(out, g)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func exprString(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprString(e.X) + "." + e.Sel.Name
	case *ast.StarExpr:
		return "*" + exprString(e.X)
	}
	return ""
}
