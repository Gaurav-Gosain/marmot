package mgo

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestCachedArity: the same inputs reuse the stored answers, per package.
// An edit to a package asks again for it and for the packages that import
// it, and not for the others. A changed salt asks again for all.
func TestCachedArity(t *testing.T) {
	root := t.TempDir()
	put := func(rel, src string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("go.mod", "module example.com/m\n")
	put("b/b.go", "package b\n\nfunc F() (int, error) { return 0, nil }\n")
	put("a/x.go", "package a\n\nimport _ \"example.com/m/b\"\n")
	put("c/c.go", "package c\n\nfunc G() error { return nil }\n")
	files := []File{
		{Name: filepath.Join(root, "a", "a.mgo"), Src: []byte("package a\n\nimport \"example.com/m/b\"\n")},
		{Name: filepath.Join(root, "c", "c.mgo"), Src: []byte("package c\n")},
	}
	sa := Site{File: files[0].Name, Line: 5, Col: 4, Call: "b.F()"}
	sc := Site{File: files[1].Name, Line: 3, Col: 4, Call: "G()"}
	sites := []Site{sa, sc}
	var asked []string
	inner := func(ss []Site) (map[Site]Result, error) {
		res := map[Site]Result{}
		for _, s := range ss {
			asked = append(asked, filepath.Base(filepath.Dir(s.File)))
			res[s] = Result{N: 2, LastError: true}
		}
		return res, nil
	}
	cache := filepath.Join(t.TempDir(), "cache")
	run := func(step, salt string, want ...string) {
		t.Helper()
		asked = nil
		res, err := CachedArity(cache, root, salt, files, inner)(sites)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range sites {
			if res[s] != (Result{N: 2, LastError: true}) {
				t.Fatalf("%s: no answer for %v: %v", step, s, res)
			}
		}
		sort.Strings(asked)
		if len(asked) != len(want) || (len(want) > 0 && asked[0] != want[0]) || (len(want) > 1 && asked[1] != want[1]) {
			t.Fatalf("%s: asked %v, want %v", step, asked, want)
		}
	}
	run("cold", "salt", "a", "c")
	run("warm", "salt")
	put("c/c.go", "package c\n\nfunc G() (int, error) { return 0, nil }\n")
	run("edit c", "salt", "c")
	put("b/b.go", "package b\n\nfunc F() error { return nil }\n")
	run("edit b, imported by a", "salt", "a")
	files[1].Src = []byte("package c\n\nvar _ = 1\n")
	run("edit c.mgo", "salt", "c")
	run("salt", "other salt", "a", "c")
	put("go.sum", "x\n")
	run("go.sum", "other salt", "a", "c")
	// A module replaced by a directory turns the cache off.
	put("go.mod", "module example.com/m\n\nreplace example.com/x => ../x\n")
	run("replace 1", "salt", "a", "c")
	run("replace 2", "salt", "a", "c")
}
