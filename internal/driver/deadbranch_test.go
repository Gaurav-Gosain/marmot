package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/binsize"
)

// A function whose constant-false branch names a string is as importable as an empty one. An
// allocation of a -release build called runtime.checkAllocSize, which is empty on this target, for
// the string in its dead throw. Bug class: the import plan drops a small callee for what only its
// dead code names.
func TestReleaseImportsPastDeadBranches(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program with -release")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("binsize reads calls of amd64 and arm64")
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
	t.Setenv("MARMOT_TIER1", "0")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.24\n",
		"main.go": `package main

import "os"

type node struct {
	next *node
	v    int
}

var list *node

//go:noinline
func push(v int) { list = &node{list, v} }

func main() {
	for i := range len(os.Args) + 2 {
		push(i)
	}
	println(list.v, list.next.v)
}
`,
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	out := filepath.Join(dir, "out")
	var log bytes.Buffer
	cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Release: true, Patterns: []string{"."}, Stderr: &log}
	if _, err := Build(cfg); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if got, err := exec.Command(out).CombinedOutput(); err != nil || string(got) != "2 1\n" {
		t.Fatalf("the program printed %q (%v)", got, err)
	}
	b, err := binsize.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	callers := b.Callers()
	for i, f := range b.Funcs {
		seen = seen || f.Name == "main.push"
		if f.Name == "runtime.checkAllocSize" {
			for _, c := range callers[i] {
				t.Errorf("%s calls %s: the call is not inlined", b.Funcs[c].Name, f.Name)
			}
		}
	}
	if !seen {
		t.Error("the binary has no main.push: the test checks nothing")
	}
}
