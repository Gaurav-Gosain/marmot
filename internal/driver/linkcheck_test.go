package driver

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestLinknameMismatch checks that a //go:linkname pull whose declaration
// does not have the lowered signature of the function that defines the
// symbol is a compile error naming both. ugorji/go/codec pulls
// runtime.growslice with gc's parameter order; marmot's runtime has another,
// and the call read its arguments in the wrong places. A pull of a name
// that the target package does not define is an error too (it failed at
// link time with only the symbol). A pull with the target's layout in other
// Go types (unsafe.Pointer for *T) still builds.
func TestLinknameMismatch(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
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
	const head = "package main\n\nimport \"unsafe\"\n\ntype slice struct {\n\tp    unsafe.Pointer\n\tl, c int\n}\n\n"
	cases := []struct {
		name, decl, call string
		want             []string // in the error; none: the build succeeds
	}{
		{"ugorji growslice", "//go:linkname rtgrowslice runtime.growslice\nfunc rtgrowslice(oldPtr unsafe.Pointer, newLen, oldCap, num int, typ unsafe.Pointer) slice\n",
			"_ = rtgrowslice(nil, 1, 0, 1, nil)",
			[]string{"//go:linkname rtgrowslice runtime.growslice", "rtgrowslice(oldPtr unsafe.Pointer, newLen int, oldCap int, num int, typ unsafe.Pointer) slice",
				"does not match the definition growslice(et *_type, oldPtr unsafe.Pointer, oldLen int, oldCap int, newLen int) slice", "slice.go"}},
		{"result count", "//go:linkname maplen reflect.maplen\nfunc maplen(m unsafe.Pointer) (int, bool)\n",
			"_, _ = maplen(nil)", []string{"//go:linkname maplen reflect.maplen", "does not match the definition reflect_maplen(m *hmap) int"}},
		{"undefined", "//go:linkname nothere runtime.noSuchFunction\nfunc nothere()\n",
			"nothere()", []string{"//go:linkname nothere runtime.noSuchFunction: marmot's package runtime does not define noSuchFunction"}},
		{"same layout", "//go:linkname rtgrowslice runtime.growslice\nfunc rtgrowslice(et, oldPtr unsafe.Pointer, oldLen, oldCap, newLen int) slice\n",
			"_ = rtgrowslice", nil},
	}
	for _, c := range cases {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			src := t.TempDir()
			files := map[string]string{
				"go.mod":  "module example.com/linkcheck\n\ngo 1.24\n",
				"main.go": head + c.decl + "\nfunc main() {\n\t" + c.call + "\n}\n",
			}
			for name, text := range files {
				if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("TMPDIR", t.TempDir())
			cfg := Config{Root: root, Dir: src, Output: filepath.Join(src, "p"), OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
				Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}
			_, err := Build(cfg)
			if c.want == nil {
				if err != nil {
					t.Fatalf("build: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("the build succeeded; want an error with %q", c.want)
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

// TestUnusedPushesDropped checks that a whole-program build emits runtime's
// compatibility shims (runtime/linkname_reflect.go) only when the program
// pulls them: unused, they are roots that change inlining and data in every
// binary.
func TestUnusedPushesDropped(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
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
	// A definition, not the declaration a pull emits: its line opens the body.
	def := regexp.MustCompile(`(?m)^  llvm\.func (\w+ )?@"?reflect\.mapiterinit"?\(.*\{$`)
	for _, c := range []struct {
		name, src string
		want      bool
	}{
		{"no pull", "package main\n\nimport _ \"reflect\"\n\nfunc main() { println(1) }\n", false},
		{"pull", "package main\n\nimport (\n\t_ \"reflect\"\n\t\"unsafe\"\n)\n\n//go:linkname mapiterinit reflect.mapiterinit\nfunc mapiterinit(t, m unsafe.Pointer, it *[12]unsafe.Pointer)\n\nfunc main() { println(mapiterinit != nil) }\n", true},
	} {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			src := t.TempDir()
			files := map[string]string{"go.mod": "module example.com/pushdrop\n\ngo 1.24\n", "main.go": c.src}
			for name, text := range files {
				if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			tmp := t.TempDir() // the work directory goes here (-work keeps it)
			t.Setenv("TMPDIR", tmp)
			cfg := Config{Root: root, Dir: src, Output: filepath.Join(src, "p"), OptLevel: "3", Emit: "exe", GC: "precise", Dialect: "go", Release: true,
				Patterns: []string{"."}, Stderr: os.Stderr, Work: true, NoCache: true}
			if _, err := Build(cfg); err != nil {
				t.Fatal(err)
			}
			mods, _ := filepath.Glob(filepath.Join(tmp, "marmot-*", "m*.mlir"))
			if len(mods) == 0 {
				t.Fatal("no module files in the work directory")
			}
			got := false
			for _, m := range mods {
				data, err := os.ReadFile(m)
				if err != nil {
					t.Fatal(err)
				}
				got = got || def.Match(data)
			}
			if got != c.want {
				t.Errorf("reflect.mapiterinit defined: %v, want %v", got, c.want)
			}
		})
	}
}
