package loader

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"
)

// Each input of the go list cache, changed once, makes the next read a
// miss: go.mod, a Go file's imports, a new .go file in a package, a new
// package below a directory without Go files (a ./... pattern), the go
// command, and GOROOT's VERSION file. An unchanged tree is a hit.
func TestListCacheKey(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	dir := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/lk\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport _ \"example.com/lk/p\"\n\nfunc main() {}\n")
	write("p/p.go", "package p\n")
	os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755) // no Go files
	cache := t.TempDir()
	cfg := &packages.Config{Dir: dir, Mode: lightConfig(&packages.Config{}).Mode, Env: append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off")}
	pats := []string{"./..."}
	fill := func() string {
		t.Helper()
		if _, _, err := loadList(cfg, pats, cache); err != nil {
			t.Fatal(err)
		}
		return listSig(cfg, pats)
	}
	hit := func() bool {
		sig := listSig(cfg, pats)
		_, _, ok := readListCache(listCachePath(cache, sig), sig, dir)
		return ok
	}
	tick := func() { time.Sleep(20 * time.Millisecond) } // a new mtime
	fill()
	if !hit() {
		t.Fatal("an unchanged tree misses")
	}
	for _, c := range []struct {
		name   string
		change func()
	}{
		{"go.mod", func() { write("go.mod", "module example.com/lk\n\ngo 1.25\n") }},
		{"imports", func() { write("p/p.go", "package p\n\nimport _ \"strings\"\n") }},
		{"new file", func() { write("p/q.go", "package p\n") }},
		{"new package below a directory without Go files", func() { write("a/b/c/c.go", "package c\n") }},
	} {
		tick()
		c.change()
		if hit() {
			t.Errorf("%s: changed, but the cache still hits", c.name)
		}
		fill()
		if !hit() {
			t.Fatalf("%s: no hit after the refill", c.name)
		}
	}
	// The go command: another go first on PATH (a wrapper of the real one).
	real, _ := exec.LookPath("go")
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nexec "+real+" \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if hit() {
		t.Error("another go command: the cache still hits")
	}
	// GOROOT's VERSION file (the key stats it; GOROOT's path is in the env).
	g := t.TempDir()
	os.WriteFile(filepath.Join(g, "VERSION"), []byte("go1.99\n"), 0o644)
	cfg.Env = append(cfg.Env, "GOROOT="+g)
	s1 := listSig(cfg, pats)
	tick()
	os.WriteFile(filepath.Join(g, "VERSION"), []byte("go1.99.1\n"), 0o644)
	if listSig(cfg, pats) == s1 {
		t.Error("a new GOROOT VERSION file gives the same key")
	}
}
