package driver

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// TestWasmLayoutRecord builds a program for wasip1 (-O 2 and -release), js
// and web: each final module must carry the bounds of .rodata in the
// runtime's layout record (os_wasi.c rt_wasmlayout), written after the
// link. Without them the collector scans constant data for heap addresses.
func TestWasmLayoutRecord(t *testing.T) {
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
	for name, text := range map[string]string{
		"go.mod":  "module example.com/layout\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"layout\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	for _, c := range []struct {
		name, target string
		release      bool
	}{
		{"wasip1", "wasip1/wasm", false},
		{"wasip1-release", "wasip1/wasm", true},
		{"js", "js/wasm", false},
		{"web", "web", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(dir, c.name+".wasm")
			mod := out
			if c.target == "web" {
				out = filepath.Join(dir, c.name)
				mod = filepath.Join(out, "app.wasm")
			}
			if _, err := Build(Config{Root: root, Dir: dir, Output: out, Target: c.target, OptLevel: "2", Release: c.release,
				Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(mod)
			if err != nil {
				t.Fatal(err)
			}
			lo, hi, found, err := wasmfile.LayoutRecord(data)
			if err != nil || !found {
				t.Fatalf("no layout record: %v", err)
			}
			if lo < 1024 || hi <= lo {
				t.Errorf("layout record [%#x, %#x): want the bounds of .rodata, written after the link", lo, hi)
			}
		})
	}
}
