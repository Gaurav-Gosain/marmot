package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/binsize"
)

// A function whose constant-false branch names a string is as importable as an empty one. An
// allocation of a -release build called runtime.checkAllocSize, which is empty on this target, for
// the string in its dead throw. Bug class: the import plan drops a small callee for what only its
// dead code names.
//
// The lookup in main.get guards the other side: with cheaper callees the inliner filled
// runtime.mapaccess2 with the allocation of zeroFor, and then each map lookup of a program was a
// call of it. Bug class: a rare path in a small runtime function makes its callers too large.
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

//go:noinline
func get(m map[string]int, k string) int {
	v, ok := m[k]
	if !ok {
		return -1
	}
	return v
}

func main() {
	for i := range len(os.Args) + 2 {
		push(i)
	}
	println(list.v, list.next.v, get(map[string]int{os.Args[0]: 7}, os.Args[0]))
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
	if got, err := exec.Command(out).CombinedOutput(); err != nil || string(got) != "2 1 7\n" {
		t.Fatalf("the program printed %q (%v)", got, err)
	}
	b, err := binsize.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0 // main.push and main.get
	callers := b.Callers()
	for i, f := range b.Funcs {
		if f.Name == "main.push" || f.Name == "main.get" {
			seen++
		}
		switch f.Name {
		case "runtime.checkAllocSize", "runtime.mapaccess1", "runtime.mapaccess2":
			for _, c := range callers[i] {
				if n := b.Funcs[c].Name; !strings.HasPrefix(n, "runtime.") {
					t.Errorf("%s calls %s: the call is not inlined", n, f.Name)
				}
			}
		}
	}
	if seen != 2 {
		t.Error("the binary lacks main.push or main.get: the test checks nothing")
	}
}
