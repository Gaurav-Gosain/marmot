package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestLinkDropsProgram: right before the link, the loader program, its SSA
// program and the codegen program are unreachable, in a dev build and a
// -release build. (The module texts are dropped when each module is
// written: spill.) The link
// tools run while the driver waits; what the driver still holds adds to
// their peak (a tuios learn build for -target web ran out of memory in its
// link step, 12-09). Bug class: whole-program state kept alive past its
// last use. A mutant that keeps the codegen program fails it.
func TestLinkDropsProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program twice")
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
	if err := os.MkdirAll(filepath.Join(src, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":   "module example.com/m\n\ngo 1.24\n",
		"main.go":  "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/m/lib\"\n)\n\nfunc main() { fmt.Println(lib.Msg(), lib.Sum([]int{1, 2})) }\n",
		"lib/a.go": "package lib\n\nfunc Msg() string { return \"a\" }\n\nfunc Sum[T int | float64](xs []T) (s T) {\n\tfor _, x := range xs {\n\t\ts += x\n\t}\n\treturn s\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	for _, c := range []struct {
		name    string
		release bool
	}{{"dev", false}, {"release", true}} {
		calls, watched := 0, 0
		var reachable []string
		linkDropCheck = func(n int, live []string) { calls++; watched = n; reachable = live }
		var log bytes.Buffer
		out := filepath.Join(dir, "out")
		cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Release: c.release, NoCache: true, Patterns: []string{"."}, Stderr: &log, Verbose: true}
		_, err := Build(cfg)
		linkDropCheck = nil
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, log.String())
		}
		if got, err := exec.Command(out).CombinedOutput(); err != nil || string(got) != "a 3\n" {
			t.Fatalf("%s: the program printed %q (%v)", c.name, got, err)
		}
		if calls != 1 || watched != 3 {
			t.Fatalf("%s: the check ran %d times and watched %d parts, want once and 3", c.name, calls, watched)
		}
		if len(reachable) > 0 {
			t.Errorf("%s: still reachable at the link: %v", c.name, reachable)
		}
	}
}
