package hostmod

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// repoRoot is the marmot repository this package's tests run in.
const repoRoot = "../.."

// notHost are the root's public library packages that are not host packages,
// each with the reason (cgo, assembly, a target gc does not build it for). A
// host package builds under gc from any module and on wasm.
var notHost = map[string]string{}

// tooling are the root's directories of tools and tests, whose packages are not
// for programs to import.
var tooling = map[string]bool{"cmd": true, "deploy": true, "tests": true, "verify": true, "lib": true, "backend": true, "scripts": true}

// Every public library package of the root is a host package (Packages) or in
// notHost: a new package (vec was one) cannot miss the host module and the lists
// derived from it.
func TestPackages(t *testing.T) {
	var found []string
	err := filepath.WalkDir(repoRoot, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(repoRoot, p)
		rel = filepath.ToSlash(rel)
		if n := e.Name(); rel != "." && (n == "testdata" || n == "node_modules" || n == "vendor" || n == "build" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
			return filepath.SkipDir
		}
		top, _, _ := strings.Cut(rel, "/")
		if tooling[top] || top == "internal" && rel != "internal" && rel != "internal/hostcall" {
			return filepath.SkipDir
		}
		if rel != "." && library(t, p) {
			found = append(found, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	want = append(want, Packages...)
	for p := range notHost {
		want = append(want, p)
	}
	slices.Sort(want)
	slices.Sort(found)
	if !slices.Equal(found, want) {
		t.Errorf("public library packages of the root: %v\nhostmod.Packages and notHost: %v\nadd a new package to Packages (or to notHost, with the reason)", found, want)
	}
}

// library reports whether dir holds Go files (not tests) of a package other than main.
func library(t *testing.T, dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.PackageClauseOnly)
		if err != nil {
			t.Fatal(err)
		}
		return f.Name.Name != "main"
	}
	return false
}

// No Go file of the repository (tests aside) other than this package's spells out a list of
// host packages: such a list falls behind when a host package is added (the
// playground's lists missed vec). A list is a composite literal with two or
// more host package paths, in the root's form (web/wgpu) or the import path.
func TestNoOtherLists(t *testing.T) {
	host := map[string]bool{}
	for _, p := range Packages {
		host[Module+"/"+p] = true
		if strings.Contains(p, "/") {
			host[p] = true
		}
	}
	skip := map[string]bool{"lib": true, "build": true, "node_modules": true, "testdata": true, "vendor": true}
	self, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	err = filepath.WalkDir(repoRoot, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := e.Name()
		if e.IsDir() {
			if p != repoRoot && (skip[n] || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			if abs, _ := filepath.Abs(p); abs == self {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			return nil // a test may name the packages it expects
		}
		files++
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil // not this test's business
		}
		ast.Inspect(f, func(x ast.Node) bool {
			lit, ok := x.(*ast.CompositeLit)
			if !ok {
				return true
			}
			var named []string
			for _, el := range lit.Elts {
				if b, ok := el.(*ast.BasicLit); ok && b.Kind == token.STRING {
					if s, err := strconv.Unquote(b.Value); err == nil && host[s] {
						named = append(named, s)
					}
				}
			}
			if len(named) >= 2 {
				t.Errorf("%s: a list of host packages %v: derive it from hostmod.Packages", fset.Position(lit.Pos()), named)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 1000 {
		t.Errorf("only %d Go files in the repository: the walk missed it", files)
	}
}
