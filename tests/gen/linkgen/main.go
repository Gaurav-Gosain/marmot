// Command linkgen lists every symbol gc's standard library makes linkable on linux/amd64: a function or
// variable named by a one-argument //go:linkname (gc's "push"), and the target of a two-argument
// //go:linkname on a function with a body (runtime's reflect_makemap -> reflect.makemap), less the names
// cmd/link's blockedLinknames reserves for the standard library, C symbols, and packages that do not build
// for linux/amd64 by default. Any module may pull these (goccy/go-json, modern-go/reflect2, bytedance/sonic),
// so marmot must define each one or the module does not link.
//
// Run with the GOROOT of the toolchain whose standard library marmot follows:
//
//	go run ./tests/gen/linkgen > tests/std/linknames.txt
//
// One line per symbol: the symbol, func or var, then the pullers gc's comment names ("linkname by").
// TestStdLinknames (internal/driver) checks how marmot serves each one.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type sym struct {
	name  string // the linker symbol, pkgpath.name
	isVar bool
	by    []string // "linkname by" packages from gc's comment
}

func goroot() string {
	if r := os.Getenv("GOROOT"); r != "" {
		return r
	}
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(out))
}

func scan(root string) map[string]*sym {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", false
	src := filepath.Join(root, "src")
	syms := map[string]*sym{}
	filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if rel == "cmd" || d.Name() == "testdata" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Dir(rel)
		if ok, _ := ctx.MatchFile(filepath.Join(src, dir), d.Name()); !ok {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil
		}
		bodies, vars := map[string]bool{}, map[string]bool{}
		for _, decl := range f.Decls {
			switch x := decl.(type) {
			case *ast.FuncDecl:
				if x.Recv == nil && x.Body != nil {
					bodies[x.Name.Name] = true
				}
			case *ast.GenDecl:
				if x.Tok == token.VAR {
					for _, s := range x.Specs {
						for _, n := range s.(*ast.ValueSpec).Names {
							vars[n.Name] = true
						}
					}
				}
			}
		}
		pkg := filepath.ToSlash(dir)
		for _, cg := range f.Comments {
			var by []string
			for _, c := range cg.List {
				t := c.Text
				if b, ok := strings.CutPrefix(t, "//   - "); ok {
					by = append(by, strings.TrimSpace(b))
					continue
				}
				fsf := strings.Fields(t)
				if len(fsf) == 0 || fsf[0] != "//go:linkname" {
					continue
				}
				var name string
				isVar := false
				switch {
				case len(fsf) == 2 && (bodies[fsf[1]] || vars[fsf[1]]):
					name, isVar = pkg+"."+fsf[1], vars[fsf[1]]
				case len(fsf) == 3 && bodies[fsf[1]]:
					name = fsf[2]
				default:
					continue
				}
				if s := syms[name]; s != nil {
					s.by = append(s.by, by...)
				} else {
					syms[name] = &sym{name: name, isVar: isVar, by: by}
				}
				by = nil
			}
		}
		return nil
	})
	return syms
}

// blocked reads cmd/link's blockedLinknames: symbols only the std packages listed there may pull. gc's linker
// refuses a pull of one from any other package, so user code cannot depend on them.
func blocked(root string) map[string]bool {
	path := filepath.Join(root, "src", "cmd", "link", "internal", "loader", "loader.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		panic(err)
	}
	out := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "blockedLinknames" || len(vs.Values) != 1 {
			return true
		}
		for _, e := range vs.Values[0].(*ast.CompositeLit).Elts {
			if k, ok := e.(*ast.KeyValueExpr).Key.(*ast.BasicLit); ok {
				out[strings.Trim(k.Value, "`\"")] = true
			}
		}
		return false
	})
	if len(out) == 0 {
		panic("no blockedLinknames in " + path)
	}
	return out
}

func list(root string) []byte {
	syms := scan(root)
	block := blocked(root)
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", false
	buildable := map[string]bool{}
	var names []string
	for n := range syms {
		if !strings.Contains(n, ".") || block[n] {
			continue // a C symbol (crosscall2, _cgo_*), or reserved for the standard library
		}
		// A package that does not build on linux/amd64 by default (arena needs GOEXPERIMENT=arenas) cannot be
		// linked.
		pkg := n[:strings.LastIndex(n, ".")]
		ok, seen := buildable[pkg]
		if !seen {
			_, err := ctx.ImportDir(filepath.Join(root, "src", pkg), 0)
			ok = err == nil
			buildable[pkg] = ok
		}
		if ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var b bytes.Buffer
	b.WriteString("# Symbols gc's standard library makes linkable on linux/amd64 (tests/gen/linkgen): symbol, func or var, then the pullers gc names.\n")
	for _, n := range names {
		s := syms[n]
		kind := "func"
		if s.isVar {
			kind = "var"
		}
		var by []string
		for _, p := range s.by {
			if f := strings.Fields(p); len(f) > 0 && !slices.Contains(by, f[0]) {
				by = append(by, f[0])
			}
		}
		fmt.Fprintf(&b, "%s %s %s\n", n, kind, strings.Join(by, " "))
	}
	return bytes.ReplaceAll(b.Bytes(), []byte(" \n"), []byte("\n"))
}

func main() {
	if _, err := os.Stdout.Write(list(goroot())); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
