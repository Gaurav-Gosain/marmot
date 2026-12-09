package diag

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// codeConsts returns the string constants named Code... of the Go files
// (tests excluded) of dir, by value, with their names.
func codeConsts(t *testing.T, dir string) map[string][]string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no Go files in %s: %v", dir, err)
	}
	out := map[string][]string{}
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), n, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec)
				for i, id := range vs.Names {
					if !strings.HasPrefix(id.Name, "Code") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, _ := strconv.Unquote(lit.Value)
					out[v] = append(out[v], id.Name)
				}
			}
		}
	}
	return out
}

// TestCodesUnique fails when two diagnostic codes share a value, in
// package diag or among the .mgo codes of package mgo, and when a code of
// package mgo is missing here. Two workers that pick the same next number
// on separate branches meet here at the land of the second.
func TestCodesUnique(t *testing.T) {
	here := codeConsts(t, ".")
	for v, names := range here {
		if len(names) > 1 {
			t.Errorf("code %s is declared more than once: %s", v, strings.Join(names, ", "))
		}
	}
	for v, names := range codeConsts(t, filepath.Join("..", "mgo")) {
		if len(names) > 1 {
			t.Errorf("package mgo declares code %s more than once: %s", v, strings.Join(names, ", "))
		}
		if strings.HasPrefix(v, "M04") && len(here[v]) == 0 {
			t.Errorf("package mgo declares code %s (%s), which package diag does not", v, names[0])
		}
	}
}
