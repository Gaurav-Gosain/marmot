package mgo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestReached checks which .mgo packages a build of patterns can use.
// The module: the root imports b (.go), which imports a (.mgo), which
// imports d (.mgo); c (.mgo) is imported by nothing.
func TestReached(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport _ \"example.com/m/b\"\n\nfunc main() {}\n")
	write("b/b.go", "package b\n\nimport _ \"example.com/m/a\"\n")
	write("a/a.mgo", "package a\n\nimport (\n\t_ \"example.com/m/d\"\n\t_ \"fmt\"\n)\n\nenum E { X }\n")
	write("d/d.mgo", "package d\n")
	write("c/c.mgo", "package c\n")
	write("other/o.go", "package other\n")
	files, err := ModuleFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir      string
		patterns []string
		want     []string
	}{
		{".", nil, []string{"a", "d"}},
		{".", []string{"./..."}, []string{"a", "c", "d"}},
		{".", []string{"./c"}, []string{"c"}},
		{".", []string{"example.com/m/b"}, []string{"a", "d"}},
		{".", []string{"./other", "fmt"}, nil},
		{"other", nil, nil},
		{"b", []string{"."}, []string{"a", "d"}},
		{".", []string{"main.go"}, []string{"a", "d"}},
	} {
		got, err := Reached(filepath.Join(root, c.dir), c.patterns, files)
		if err != nil {
			t.Fatal(err)
		}
		var dirs []string
		for _, f := range got {
			rel, _ := filepath.Rel(root, filepath.Dir(f.Name))
			dirs = append(dirs, rel)
		}
		if !slices.Equal(dirs, c.want) {
			t.Errorf("Reached(%s, %v) = %v, want %v", c.dir, c.patterns, dirs, c.want)
		}
	}
}
