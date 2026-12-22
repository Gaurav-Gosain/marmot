package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCgoCacheTrim builds a cgo program, changes a plain Go file and
// builds it again with the cache trimmed to 1 MB between the lookup of the
// C objects and their use (MARMOT_TEST_CACHE_CHAOS=trim): another build's
// trim can run there, as when tests/conform builds a test in dev and in
// release mode at once on one cache. The C code is in a package of its
// own (example.com/cgotrim/c), which the change leaves alone, so its
// objects and the runtime bitcode are hits from the first build, older
// than the second build's start, which is what a trim keeps. Each mode
// runs on a root of its own, so its trim removes only what its own build
// did not use. The second build must succeed and print the new output.
// Before, a cache hit of a C object was not marked as used, the trim
// removed it, and the link failed: "clang: error: no such file or
// directory: .../cgo-obj/....o" (world/sqlite@release while @dev built in
// the same tree). The same held for cgo's generated files of the package
// (build/cache/cgo/KEY), which the load looks up and the C compile reads:
// the trim removed them, "no such file or directory: .../c.cgo2.c".
// trimmed matches the -v line of a cache chaos trim: bytes before and after.
var trimmed = regexp.MustCompile(`cache chaos: trim (\d+) -> (\d+) bytes`)

func TestCgoCacheTrim(t *testing.T) {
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
	mainGo := func(word string) string {
		return "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/cgotrim/c\"\n)\n\nconst word = \"" + word + "\"\n\nfunc main() { fmt.Println(c.Twice(21), word) }\n"
	}
	for _, mode := range []string{"dev", "release"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			link(real, root)
			if err := os.MkdirAll(filepath.Join(root, "build", "cache"), 0o755); err != nil {
				t.Fatal(err)
			}
			link(filepath.Join(real, "build"), filepath.Join(root, "build"))
			src := t.TempDir()
			files := map[string]string{
				"go.mod":    "module example.com/cgotrim\n\ngo 1.24\n",
				"main.go":   mainGo("one"),
				"c/c.go":    "package c\n\n/*\nint twice(int x);\n*/\nimport \"C\"\n\n// Twice doubles x in C.\nfunc Twice(x int) int { return int(C.twice(C.int(x))) }\n",
				"c/twice.c": "int twice(int x) { return 2 * x; }\n",
			}
			for name, text := range files {
				p := filepath.Join(src, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out := t.TempDir()
			build := func(name, want string, env ...string) string {
				t.Helper()
				args := []string{"build", "-v", "-o", filepath.Join(out, name)}
				if mode == "release" {
					args = append(args, "-release")
				}
				cmd := exec.Command(marmot, append(args, ".")...)
				cmd.Dir = src
				cmd.Env = append(os.Environ(), append([]string{"MARMOT_ROOT=" + root, "MARMOT_TIER1=0", "MARMOT_DAEMON=0", "CGO_ENABLED=1"}, env...)...)
				msg, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", name, err, msg)
				}
				got, err := exec.Command(filepath.Join(out, name)).CombinedOutput()
				if err != nil || strings.TrimSpace(string(got)) != want {
					t.Fatalf("%s: run: %v: %q, want %q\n%s", name, err, got, want, msg)
				}
				return string(msg)
			}
			build("first", "42 one") // the cache entries: C objects or bitcode, the runtime bitcode
			if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(mainGo("two")), 0o644); err != nil {
				t.Fatal(err)
			}
			msg := build("second", "42 two", "MARMOT_CACHE_MAX_MB=1", "MARMOT_TEST_CACHE_CHAOS=trim")
			m := trimmed.FindStringSubmatch(msg)
			if m == nil {
				t.Fatalf("no cache chaos trim in the -v output:\n%s", msg)
			}
			t.Log(m[0])
			if m[1] == m[2] {
				t.Errorf("the cache chaos trim removed nothing:\n%s", msg)
			}
		})
	}
}
