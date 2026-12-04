package driver

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestLinknameMismatch checks the //go:linkname check. A pull whose
// declaration does not have the lowered signature of the function that
// defines the symbol is a compile error naming both. A pull from outside the
// standard library of a runtime function with gc-compatible versions
// (runtime/gccompat.go) gets the one with its signature (ugorji's
// growslice) or fails; one that passes or returns a runtime struct the
// caller lays out as gc does fails (an iterator buffer), and so does
// runtime.getg. A pull with the target's layout in other Go types
// (unsafe.Pointer for *T) still builds. A variable pull must have the
// defining variable's memory layout.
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
	// reflect is in every case's program: the method cases pull its *rtype methods.
	const head = "package main\n\nimport (\n\t_ \"reflect\"\n\t\"unsafe\"\n)\n\ntype slice struct {\n\tp    unsafe.Pointer\n\tl, c int\n}\n\n"
	cases := []struct {
		name, decl, call string
		want             []string // in the error; none: the build succeeds
	}{
		// ugorji/go/codec's declaration: gc's order, sent to runtime.growslice@gccompat.
		{"ugorji growslice", "//go:linkname rtgrowslice runtime.growslice\nfunc rtgrowslice(oldPtr unsafe.Pointer, newLen, oldCap, num int, typ unsafe.Pointer) slice\n",
			"_ = rtgrowslice", nil},
		// marmot's own order from outside the standard library: no gc-compatible version has it.
		{"marmot growslice order", "//go:linkname rtgrowslice runtime.growslice\nfunc rtgrowslice(et, oldPtr unsafe.Pointer, oldLen, oldCap, newLen int) slice\n",
			"_ = rtgrowslice", []string{"//go:linkname rtgrowslice runtime.growslice: the declaration rtgrowslice(et unsafe.Pointer, oldPtr unsafe.Pointer, oldLen int, oldCap int, newLen int) slice",
				"matches none of marmot's gc-compatible runtime.growslice: (oldPtr unsafe.Pointer, newLen int, oldCap int, num int, et *_type) slice"}},
		{"result count", "//go:linkname maplen reflect.maplen\nfunc maplen(m unsafe.Pointer) (int, bool)\n",
			"_, _ = maplen(nil)", []string{"//go:linkname maplen reflect.maplen", "does not match the definition reflect_maplen(m *hmap) int"}},
		// A buffer in the caller's (gc's) layout: the signature matches, the memory does not.
		{"iterator buffer", "//go:linkname iterstart runtime.mapiterstart\nfunc iterstart(t, m, it unsafe.Pointer)\n",
			"_ = iterstart", []string{"//go:linkname iterstart runtime.mapiterstart: the caller passes a *hiter in gc's layout"}},
		{"getg", "//go:linkname getg runtime.getg\nfunc getg() unsafe.Pointer\n",
			"_ = getg", []string{"//go:linkname getg runtime.getg: marmot's g is not gc's g"}},
		// gomonkey's: a target marmot does not define, refused with the
		// reason instead of an undefined symbol at the link.
		{"text offset", "//go:linkname resolveTextOff reflect.resolveTextOff\nfunc resolveTextOff(rtype unsafe.Pointer, off int32) unsafe.Pointer\n",
			"_ = resolveTextOff", []string{"//go:linkname resolveTextOff reflect.resolveTextOff: it resolves a method's code offset in gc's type descriptors"}},
		// A method target (goccy/go-json pulls reflect.(*rtype).Kind): its
		// definition is found, so the signature is checked.
		{"method", "//go:linkname kind reflect.(*rtype).Kind\nfunc kind(t unsafe.Pointer) uint\n",
			"_ = kind", nil},
		{"method result", "//go:linkname kind reflect.(*rtype).Kind\nfunc kind(t unsafe.Pointer) (uint, bool)\n",
			"_ = kind", []string{"//go:linkname kind reflect.(*rtype).Kind: the declaration kind(t unsafe.Pointer) (uint, bool)", "does not match the definition Kind"}},
		// A variable pull is checked as a function pull is: its memory
		// layout against the variable that defines the symbol.
		{"variable", "//go:linkname slots reflect.tlSlots\nvar slots []uint32\n",
			"_ = slots", nil},
		{"variable type", "//go:linkname slots reflect.tlSlots\nvar slots [5]string\n",
			"_ = slots", []string{"//go:linkname slots reflect.tlSlots: the variable slots [5]string", "does not match the definition tlSlots []uint32"}},
		// The target's layout in other Go types (unsafe.Pointer for *_type).
		{"same layout", "//go:linkname clr runtime.typedmemclr\nfunc clr(t, p unsafe.Pointer)\n",
			"_ = clr", nil},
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
