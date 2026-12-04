package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestIncrementalMissSameExe: when a cached module is gone during a build
// (another build or a trim removed it), build1 tries again, and the last
// try loads every package from source. Each try must give the executable
// of a plain build. The last try was a whole program build
// (MARMOT_INCREMENTAL=0), which drops functions that separate compilation
// keeps: the same command gave another executable when a cache entry was
// removed (this program: 5072408 against 6432952 bytes).
// MARMOT_TEST_INCREMENTAL_MISS=n fails the first n tries.
func TestIncrementalMissSameExe(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds a program 3 times: set MARMOT_TEST_SLOW=1 to run it")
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
	// build/cache.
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
	files := map[string]string{
		"go.mod":  "module example.com/miss\n\ngo 1.24\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"net/http\"\n)\n\nfunc main() { fmt.Println(http.StatusText(404)) }\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	build := func(out string, env ...string) string {
		t.Helper()
		// A cached executable (exe-STAMP) would skip the build.
		exes, _ := filepath.Glob(filepath.Join(root, "build", "cache", "exe-*"))
		for _, p := range exes {
			os.Remove(p)
		}
		cmd := exec.Command(marmot, "build", "-v", "-trimpath", "-o", out, ".")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), append([]string{"MARMOT_ROOT=" + root, "MARMOT_TIER1=0", "MARMOT_TEST_INCREMENTAL_MISS="}, env...)...)
		msg, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(out), err, msg)
		}
		return string(msg)
	}
	dir := t.TempDir()
	build(filepath.Join(dir, "plain"))
	want, err := os.ReadFile(filepath.Join(dir, "plain"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ n, log string }{{"1", "building again"}, {"2", "loading every package from source"}} {
		out := filepath.Join(dir, "miss"+c.n)
		msg := build(out, "MARMOT_TEST_INCREMENTAL_MISS="+c.n)
		if !strings.Contains(msg, c.log) {
			t.Errorf("MARMOT_TEST_INCREMENTAL_MISS=%s: the build did not say %q:\n%s", c.n, c.log, msg)
		}
		got, err := os.ReadFile(out)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("MARMOT_TEST_INCREMENTAL_MISS=%s: the executable (%d bytes) differs from the plain build's (%d bytes) (%v)", c.n, len(got), len(want), err)
		}
	}
}
