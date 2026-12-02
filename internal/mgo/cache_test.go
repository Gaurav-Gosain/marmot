package mgo

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCachedArity: the same inputs reuse the stored answer; a change to a
// .go file of the module (where a signature can change) asks again.
func TestCachedArity(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "go.mod"), []byte("module m\n"), 0o644)
	gofile := filepath.Join(root, "f.go")
	os.WriteFile(gofile, []byte("package m\n\nfunc f() (int, error) { return 0, nil }\n"), 0o644)
	files := []File{{Name: filepath.Join(root, "a.mgo"), Src: []byte("package m\n")}}
	sites := []Site{{File: files[0].Name, Line: 3, Col: 4, Call: "f()"}}
	calls := 0
	inner := func(s []Site) (map[Site]Result, error) {
		calls++
		return map[Site]Result{s[0]: {N: 2, LastError: true}}, nil
	}
	cache := filepath.Join(t.TempDir(), "cache")
	for i, want := range []int{1, 1} {
		res, err := CachedArity(cache, root, "salt", files, inner)(sites)
		if err != nil {
			t.Fatal(err)
		}
		if res[sites[0]] != (Result{N: 2, LastError: true}) || calls != want {
			t.Fatalf("run %d: %v, %d calls, want %d", i, res, calls, want)
		}
	}
	os.WriteFile(gofile, []byte("package m\n\nfunc f() error { return nil }\n"), 0o644)
	CachedArity(cache, root, "salt", files, inner)(sites)
	if calls != 2 {
		t.Fatalf("a changed .go file reused the cache (%d calls)", calls)
	}
	CachedArity(cache, root, "other salt", files, inner)(sites)
	if calls != 3 {
		t.Fatalf("a changed salt reused the cache (%d calls)", calls)
	}
}
