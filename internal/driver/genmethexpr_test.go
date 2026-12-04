package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGenMethExprUnexported checks the method expression of a generic
// method that the loader cannot rewrite (its type names an unexported type
// of the defining package): the build fails with the reason at the
// expression, not with a panic of x/tools' SSA builder.
func TestGenMethExprUnexported(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/gme\n\ngo 1.27\n",
		"a/a.go": `package a

type hidden struct{ n int }

type S[A any] struct{ a A }

func (s S[A]) N[C any](h hidden, c C) int { return h.n }
`,
		"main.go": `package main

import "example.com/gme/a"

func g[A, C any]() {
	f := a.S[A].N[C]
	_ = f
}

func main() { g[int, string]() }
`,
	}
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	for _, release := range []bool{false, true} {
		cfg := Config{Root: root, Dir: dir, Output: filepath.Join(dir, "p"), OptLevel: "0", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true, Release: release}
		_, err := Build(cfg)
		if err == nil {
			t.Fatalf("release=%v: the build succeeded; want the method expression refused", release)
		}
		msg := err.Error()
		for _, want := range []string{"main.go:6:", "method expression a.S[A].N[C]", "example.com/gme/a.hidden, unexported in another package"} {
			if !strings.Contains(msg, want) {
				t.Errorf("release=%v: error has no %q:\n%s", release, want, msg)
			}
		}
		if strings.Contains(msg, "panic") {
			t.Errorf("release=%v: error is a panic:\n%s", release, msg)
		}
	}
}
