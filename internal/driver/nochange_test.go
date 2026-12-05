package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A -release build reads its input files from the go list cache of incremental loads, as a dev
// build does, so a no-change -release build runs no go list. The cache must still see a new file:
// an unchanged rebuild is up to date, and a file added to a package (it sets the message in an
// init function) makes the next build compile again and print the new message. Bug class: a
// stamp whose input list comes from a cache that misses a change.
func TestReleaseNoChangeStamp(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program 3 times with -release")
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
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { println(lib.Msg()) }\n")
	write("lib/a.go", "package lib\n\nvar msg = \"a\"\n\nfunc Msg() string { return msg }\n")
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	out := filepath.Join(dir, "out")
	build := func(want string) string {
		t.Helper()
		var log bytes.Buffer
		cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Release: true, Patterns: []string{"."}, Stderr: &log, Verbose: true}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		got, err := exec.Command(out).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("the program printed %q (%v), want %q\n%s", got, err, want, log.String())
		}
		return log.String()
	}
	build("a\n")
	if log := build("a\n"); !strings.Contains(log, "up to date") {
		t.Errorf("an unchanged -release rebuild was not up to date:\n%s", log)
	}
	write("lib/b.go", "package lib\n\nfunc init() { msg = \"b\" }\n")
	if log := build("b\n"); strings.Contains(log, "up to date") {
		t.Errorf("a -release build after a new file was up to date:\n%s", log)
	}
}
