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
