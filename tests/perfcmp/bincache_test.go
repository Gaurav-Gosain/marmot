package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Every input of a build changes the key: a file of build/bin, build/lib or lib, a file of the
// program, the package, the mode, the arguments, a MARMOT_*, GO* or CGO_* variable, the side's
// env. A variable outside those (HOME) does not. A kept binary comes back byte for byte.
func TestBinKey(t *testing.T) {
	root, prog := t.TempDir(), t.TempDir()
	write := func(p, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "build/bin/marmot"), "m1")
	write(filepath.Join(root, "build/lib/librtcore.a"), "r1")
	write(filepath.Join(root, "lib/src/runtime/x.go"), "package runtime")
	write(filepath.Join(prog, "main.go"), "package main")
	env := []string{"HOME=/h", "MARMOT_ROOT=" + root, "GOAMD64=v1", "CGO_ENABLED=0"}
	key := func(pkg, mode string, args, env []string) string {
		t.Helper()
		treeSigs.Clear()
		k, err := binKey(root, prog, pkg, mode, args, env)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	base := key(".", "dev", []string{"build", "-o", "x", "."}, env)
	if key(".", "dev", []string{"build", "-o", "x", "."}, env) != base {
		t.Fatal("the same inputs give another key")
	}
	if key(".", "dev", []string{"build", "-o", "x", "."}, append(env, "HOME=/other")) != base {
		t.Error("HOME changed the key")
	}
	for _, c := range []struct {
		name   string
		change func() string
	}{
		{"compiler", func() string {
			write(filepath.Join(root, "build/bin/marmot"), "m2")
			return key(".", "dev", []string{"build", "-o", "x", "."}, env)
		}},
		{"runtime library", func() string {
			write(filepath.Join(root, "build/lib/librtcore.a"), "r2")
			return key(".", "dev", []string{"build", "-o", "x", "."}, env)
		}},
		{"lib source", func() string {
			write(filepath.Join(root, "lib/src/runtime/x.go"), "package runtime // 2")
			return key(".", "dev", []string{"build", "-o", "x", "."}, env)
		}},
		{"program", func() string {
			write(filepath.Join(prog, "main.go"), "package main // 2")
			return key(".", "dev", []string{"build", "-o", "x", "."}, env)
		}},
		{"package", func() string { return key("./cmd/x", "dev", []string{"build", "-o", "x", "."}, env) }},
		{"mode", func() string { return key(".", "release", []string{"build", "-o", "x", "."}, env) }},
		{"arguments", func() string { return key(".", "dev", []string{"build", "-release", "-o", "x", "."}, env) }},
		{"MARMOT variable", func() string {
			return key(".", "dev", []string{"build", "-o", "x", "."}, append(env, "MARMOT_LAYOUT_PAD=16"))
		}},
		{"GOAMD64", func() string { return key(".", "dev", []string{"build", "-o", "x", "."}, append(env, "GOAMD64=v3")) }},
		{"CGO variable", func() string {
			return key(".", "dev", []string{"build", "-o", "x", "."}, append(env, "CGO_CFLAGS=-O1"))
		}},
	} {
		if k := c.change(); k == base {
			t.Errorf("%s: changed, but the key is the same", c.name)
		} else {
			base = k
		}
	}
	dir, bin := t.TempDir(), filepath.Join(t.TempDir(), "b")
	write(bin, "binary bytes")
	if err := cachePut(dir, base, bin, 20); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "o")
	if ok, err := cacheGet(dir, base, out); !ok || err != nil {
		t.Fatalf("cacheGet: %v %v", ok, err)
	}
	if b, _ := os.ReadFile(out); string(b) != "binary bytes" {
		t.Errorf("kept binary %q", b)
	}
	if ok, _ := cacheGet(dir, "nokey", out); ok {
		t.Error("a missing key hits")
	}
}
