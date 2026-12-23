package mgo

import (
	"errors"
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
	// Imported, but not listed by ModuleFiles: a nested module and testdata.
	write("other/x.go", "package other\n\nimport (\n\t_ \"example.com/m/nested\"\n\t_ \"example.com/m/testdata/t\"\n)\n")
	write("nested/go.mod", "module example.com/m/nested\n\ngo 1.24\n")
	write("nested/n.mgo", "package nested\n")
	write("testdata/t/t.mgo", "package t\n")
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
		// ReachedFiles gives the same files without the walk.
		fast, err := ReachedFiles(filepath.Join(root, c.dir), c.patterns)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(fast, got, func(a, b File) bool { return a.Name == b.Name && string(a.Src) == string(b.Src) }) {
			t.Errorf("ReachedFiles(%s, %v) = %v, want the files of %v", c.dir, c.patterns, names(fast), dirs)
		}
	}
}

func names(fs []File) []string {
	var s []string
	for _, f := range fs {
		s = append(s, f.Name)
	}
	return s
}

// TestReachedFilesNoWalk: a build reads only the packages it reaches. A
// directory it cannot read (build output of another user, or one that a
// concurrent build removes) elsewhere in the module stays out of it. The
// walk of the whole module before ReachedFiles failed on it.
func TestReachedFilesNoWalk(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a directory of mode 000")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n\ngo 1.24\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main"+Ext), []byte("package main\n"), 0o644)
	locked := filepath.Join(root, "build", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(locked, "x"+Ext), []byte("package x\n"), 0o644)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	if _, err := ModuleFiles(root); err == nil {
		t.Fatal("ModuleFiles read a directory of mode 000: the test shows nothing")
	}
	files, err := ReachedFiles(root, nil)
	if err != nil {
		t.Fatalf("ReachedFiles: %v", err)
	}
	if len(files) != 1 || files[0].Name != filepath.Join(root, "main"+Ext) {
		t.Fatalf("ReachedFiles = %v, want main%s only", names(files), Ext)
	}
}

func TestReachedFilesReadErrors(t *testing.T) {
	for _, name := range []string{"extra.mgo", "imports.go", "sub", "go.mod"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, src := range map[string]string{
				"go.mod": "module m\n", "main.go": "package main\nfunc main() {}\n",
				"extra.mgo":  "package main\nfunc init() { println(1) }\n",
				"imports.go": "package main\nimport _ \"m/sub\"\n",
			} {
				if err := os.WriteFile(filepath.Join(root, file), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, name)
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(path, 0o755)
			if f, err := os.Open(path); err == nil {
				f.Close()
				t.Skip("this user can read files with mode 000")
			}
			for _, pattern := range []string{".", "./...", "all"} {
				_, err := ReachedFiles(root, []string{pattern})
				var pe *os.PathError
				if !errors.As(err, &pe) || pe.Path != path || !errors.Is(err, os.ErrPermission) {
					t.Errorf("ReachedFiles(%s) = %v, want permission error for %s", pattern, err, path)
				}
			}
		})
	}
}
