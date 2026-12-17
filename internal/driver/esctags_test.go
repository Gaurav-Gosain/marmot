package driver

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEscTagsTransitive builds a dev program twice. Package b passes its
// argument on to package c. In the first build c keeps it, so a []byte
// that main passes to b.Use escapes. In the second build c no longer keeps
// it: b's source and API are the same, but its escape tags must follow c's
// (tags are computed with the tags of the imports, and cached under them),
// so main's []byte does not escape. bytes.Index calls internal/bytealg:
// its tags must not say that it keeps its arguments.
func TestEscTagsTransitive(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program twice")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if r := os.Getenv("MARMOT_ROOT"); r != "" {
		root = r
	}
	marmot := filepath.Join(root, "build", "bin", "marmot")
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	src := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/esctags\n\ngo 1.24\n")
	write("b/b.go", "package b\n\nimport \"example.com/esctags/c\"\n\nfunc Use(p []byte) int { return c.Use(p) }\n")
	write("main.go", `package main

import (
	"bytes"
	"os"

	"example.com/esctags/b"
)

//go:noinline
func viaB() int { return b.Use([]byte("abc")) }

//go:noinline
func search(s []byte) int { return bytes.Index(s, []byte("*/")) }

func main() { println(viaB(), search([]byte(os.Args[0]))) }
`)
	keep := "package c\n\nvar Kept []byte\n\nfunc Use(p []byte) int { Kept = p; return len(p) }\n"
	noKeep := "package c\n\nvar Kept []byte\n\nfunc Use(p []byte) int { return len(p) }\n"
	dir := t.TempDir()
	// reasons builds and returns the allocation report's reason for the
	// conversion in each function of main, by name (the report names
	// them by package path: example.com/esctags.viaB).
	reasons := func(name string) map[string]string {
		t.Helper()
		report := filepath.Join(dir, name+".allocs")
		cmd := exec.Command(marmot, "build", "-o", filepath.Join(dir, name), ".")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "MARMOT_ALLOC_REPORT="+report, "MARMOT_TIER1=0", "MARMOT_STACKCONV=0")
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, msg)
		}
		data, err := os.ReadFile(report)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for line := range strings.Lines(string(data)) {
			var rec struct{ Fn, Kind, Reason string }
			if json.Unmarshal([]byte(line), &rec) == nil && rec.Kind == "convert" {
				if name, ok := strings.CutPrefix(rec.Fn, "example.com/esctags."); ok {
					out[name] = rec.Reason
				}
			}
		}
		return out
	}
	write("c/c.go", keep)
	first := reasons("keep")
	if r, ok := first["viaB"]; !ok || !strings.Contains(r, "b.Use") {
		t.Errorf("c keeps its argument: viaB's []byte reason = %q (recorded %v), want it passed to b.Use (report: %v)", r, ok, first)
	}
	if r, ok := first["search"]; !ok || strings.Contains(r, "bytes.Index") {
		t.Errorf("search: %q (recorded %v), but bytes.Index does not keep its arguments", r, ok)
	}
	write("c/c.go", noKeep)
	second := reasons("nokeep")
	if r, ok := second["viaB"]; !ok || strings.Contains(r, "b.Use") {
		t.Errorf("c no longer keeps its argument: viaB's []byte reason = %q (recorded %v): b's tags did not follow c's", r, ok)
	}
}

// TestEscTagsWarm builds a program cold and then warm, on a cache of its
// own. The warm build loads the packages it does not need from source from
// their export data and must find the escape tags the cold build cached
// for them. The tag key once took a package's imports from its types
// package, which lists fewer imports when it comes from export data: every
// warm build missed every package's tags and loaded them all from source
// again ("cached module missing: escape tags of ...").
func TestEscTagsWarm(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program twice")
	}
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(real, "build", "bin", "marmot")
	if _, err := os.Stat(filepath.Join(real, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	// A root of its own: links to everything of the real one except
	// build/cache, so that the first build is cold.
	root := t.TempDir()
	link := func(from, to string) {
		ents, err := os.ReadDir(from)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if e.Name() == "build" || (filepath.Base(from) == "build" && e.Name() == "cache") {
				continue
			}
			if err := os.Symlink(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	link(real, root)
	if err := os.MkdirAll(filepath.Join(root, "build", "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(real, "build"), filepath.Join(root, "build"))
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module example.com/warm\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc main() { fmt.Println(strings.Repeat(\"x\", 3)) }\n"
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func(name string) string {
		t.Helper()
		cmd := exec.Command(marmot, "build", "-v", "-o", filepath.Join(t.TempDir(), name), ".")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=0", "MARMOT_DAEMON=0")
		msg, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s build: %v\n%s", name, err, msg)
		}
		return string(msg)
	}
	build("cold")
	// The cached executable answers a build with the same inputs before
	// any package is loaded: drop it.
	exes, _ := filepath.Glob(filepath.Join(root, "build", "cache", "exe-*"))
	for _, p := range exes {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if out := build("warm"); strings.Contains(out, "escape tags of") {
		i := strings.Index(out, "escape tags of")
		t.Errorf("the warm build missed cached escape tags:\n%.300s", out[i:])
	}
}
