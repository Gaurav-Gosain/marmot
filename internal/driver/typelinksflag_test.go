package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestTypelinksProgFlag builds, in one root, a program without reflect and
// then one whose reflect.MapOf(string, int) must be the static
// map[string]int. Modules list their type descriptors in the type link table
// only in a program with reflect, so the second build must not reuse a
// module the first cached (the program flags in the module keys name it:
// hr). conform's println smoke test seeded such modules, and
// run/std/reflect/type_identity@dev failed in the runs that followed.
func TestTypelinksProgFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs")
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
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	build := func(name, text, want string) {
		t.Helper()
		src := filepath.Join(dir, name)
		os.MkdirAll(src, 0o755)
		if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module example.com/"+name+"\n\ngo 1.24\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, name+".exe")
		var log bytes.Buffer
		cfg := Config{Root: r, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: &log, Verbose: true}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, log.String())
		}
		got, err := exec.Command(out).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("%s printed %q (%v), want %q\n%s", name, got, err, want, log.String())
		}
	}
	build("hello", "package main\n\nfunc main() { println(\"hello\") }\n", "hello\n")
	build("mapof", "package main\n\nimport (\n\t\"fmt\"\n\t\"reflect\"\n)\n\nfunc main() {\n\tm := reflect.MapOf(reflect.TypeOf(\"\"), reflect.TypeOf(0))\n\tfmt.Println(m == reflect.TypeOf(map[string]int{}))\n}\n", "true\n")
}
