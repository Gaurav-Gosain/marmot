package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// TestWasmReleaseNames builds a program for wasip1 and js, dev and
// -release, and reads the name section of each final module. -release
// drops the data segment names (subsection 9), which only the link reads,
// and keeps the function names (1) for the engine's trap messages and
// profilers and the global names (7) for wasmfile.Frames. dev keeps all
// three. The layout record shows that the link read the segment names
// before they were dropped.
func TestWasmReleaseNames(t *testing.T) {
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
		"go.mod":  "module example.com/names\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"names\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	for _, c := range []struct {
		name, target string
		release      bool
		want         []byte
	}{
		{"wasip1", "wasip1/wasm", false, []byte{1, 7, 9}},
		{"wasip1-release", "wasip1/wasm", true, []byte{1, 7}},
		{"js-release", "js/wasm", true, []byte{1, 7}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(dir, c.name+".wasm")
			if _, err := Build(Config{Root: root, Dir: dir, Output: out, Target: c.target, OptLevel: "2", Release: c.release,
				Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			ss, err := wasmfile.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			var ids []byte
			for _, s := range ss {
				if s.Name() == "name" {
					if ids, err = wasmfile.NameSubsections(s.Data); err != nil {
						t.Fatal(err)
					}
				}
			}
			var got []byte
			for _, id := range ids {
				if id == 1 || id == 7 || id == 9 {
					got = append(got, id)
				}
			}
			if !bytes.Equal(got, c.want) {
				t.Errorf("name subsections %v (of %v), want %v", got, ids, c.want)
			}
			if _, _, found, err := wasmfile.LayoutRecord(data); err != nil || !found {
				t.Errorf("no layout record: %v", err)
			}
		})
	}
}
