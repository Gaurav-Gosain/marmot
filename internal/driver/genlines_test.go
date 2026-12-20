package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGenericLinesRebuild: an instance of a generic function carries the
// file and line of the generic body (pcln, runtime.Caller, panics), and
// the dependent's module holds the instance. Three edits of the generic
// package move those lines without a change to the generic code: a line
// added to a non-generic body above the generic function, a line break
// inside the generic body, the generic function moved to another file, and
// the files renamed (the same number of files, so only the name tells).
// After each, the incremental rebuild must print what a fresh-cache build
// prints. A generic key that ignored positions kept the dependent's module
// and its stale line.
func TestGenericLinesRebuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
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
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const pad = "func pad() int { return 1 }\n\n"
	const where = "func Where[T any](x T) string {\n\t_, f, l, _ := runtime.Caller(0)\n\treturn fmt.Sprint(filepath.Base(f), \":\", l)\n}\n"
	const head = "package g\n\nimport (\n\t\"fmt\"\n\t\"path/filepath\"\n\t\"runtime\"\n)\n\n"
	write("go.mod", "module example.com/gl\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport \"example.com/gl/g\"\n\nfunc main() { println(g.Where(1)) }\n")
	write("g/g.go", head+pad+where)
	t.Setenv("TMPDIR", t.TempDir())
	run := func(name string, fresh bool) string {
		t.Helper()
		out := filepath.Join(dir, name)
		if _, err := Build(Config{Root: root, Dir: dir, Output: out, OptLevel: "2", Emit: "exe", GC: "precise",
			Dialect: "llvm", Patterns: []string{"."}, Stderr: os.Stderr, NoCache: fresh}); err != nil {
			t.Fatal(err)
		}
		msg, err := exec.Command(out).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, msg)
		}
		return strings.TrimSpace(string(msg))
	}
	if got := run("base", false); got != "g.go:12" {
		t.Fatalf("base: %q, want g.go:12", got)
	}
	for _, c := range []struct{ name, g, w string }{
		{"line above", head + "func pad() int {\n\treturn 1\n}\n\n" + where, ""},
		{"line break in body", head + pad + strings.Replace(where, "_, f, l, _ :=", "_, f, l, _ :=\n\t\t", 1), ""},
		{"moved file", "package g\n\nfunc pad() int { return 1 }\n", head + "\n\n" + where},
		// The same files under other names: only the file name moves.
		{"renamed file", "", ""},
	} {
		if c.name == "renamed file" {
			for _, n := range []string{"g.go", "w.go"} {
				if err := os.Rename(filepath.Join(dir, "g", n), filepath.Join(dir, "g", "x"+n)); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			write("g/g.go", c.g)
			os.Remove(filepath.Join(dir, "g", "w.go"))
			if c.w != "" {
				write("g/w.go", c.w)
			}
		}
		inc, fresh := run("inc", false), run("fresh", true)
		if inc != fresh {
			t.Errorf("%s: incremental rebuild prints %q, a fresh-cache build %q", c.name, inc, fresh)
		}
	}
}
