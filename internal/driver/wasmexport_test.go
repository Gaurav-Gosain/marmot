package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// TestWasmBuildMode checks -buildmode c-shared: a wasip1 reactor only.
func TestWasmBuildMode(t *testing.T) {
	if err := checkBuildMode("c-shared", "wasip1/wasm"); err != nil {
		t.Errorf("c-shared on wasip1/wasm: %v", err)
	}
	for _, target := range []string{"", "linux/amd64", "darwin/arm64"} {
		if err := checkBuildMode("c-shared", target); err == nil {
			t.Errorf("c-shared on %q: no error", target)
		}
	}
	if err := checkBuildMode("plugin", "wasip1/wasm"); err == nil {
		t.Error("plugin: no error")
	}
}

// TestWasmExportsKept checks the exports that stay in a linked module and
// the Asyncify flags of a module the host enters through exports.
func TestWasmExportsKept(t *testing.T) {
	if got := wasmKeep(false, nil); !slices.Equal(got, []string{"_start", "memory"}) {
		t.Errorf("exe: %v", got)
	}
	if got := wasmKeep(true, []string{"add", "run"}); !slices.Equal(got, []string{"_initialize", "memory", "add", "run"}) {
		t.Errorf("reactor: %v", got)
	}
	if got := asyncifyFlagsFor(false); !slices.Equal(got, asyncifyFlags) {
		t.Errorf("no exports: %v", got)
	}
	got := asyncifyFlagsFor(true)
	if last := got[len(got)-1]; last != "--pass-arg=asyncify-removelist@ctx_run,ctx_run_host" {
		t.Errorf("exports: %s", last)
	}
	if strings.Contains(asyncifyFlags[len(asyncifyFlags)-1], "ctx_run_host") {
		t.Error("asyncifyFlagsFor changed asyncifyFlags")
	}
}

// TestLinkedExports: the export list comes from the linked module (it also
// holds exports of packages taken from the cache), without the entry and
// non-function exports.
func TestLinkedExports(t *testing.T) {
	name := func(s string) []byte { return append([]byte{byte(len(s))}, s...) }
	var sec []byte
	sec = append(sec, 4)
	for _, e := range []struct {
		n    string
		kind byte
	}{{"memory", 2}, {"_initialize", 0}, {"zeta", 0}, {"alpha", 0}} {
		sec = append(append(sec, name(e.n)...), e.kind, 0)
	}
	mod := append([]byte{0, 'a', 's', 'm', 1, 0, 0, 0, 7, byte(len(sec))}, sec...)
	p := filepath.Join(t.TempDir(), "m.wasm")
	if err := os.WriteFile(p, mod, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := linkedExports(p)
	if err != nil || !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Errorf("linkedExports = %v, %v", got, err)
	}
}

// TestWranglerConfig: the config goes beside the output directory and names
// worker.mjs relative to itself, and an existing config is kept.
func TestWranglerConfig(t *testing.T) {
	root := t.TempDir()
	dist := filepath.Join(root, "out", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWranglerConfig(dist, "/src/My App"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "out", "wrangler.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	want := "// Written by marmot build -target workers. marmot does not change it again.\n{\n" +
		"  \"name\": \"my-app\",\n" +
		"  \"main\": \"dist/worker.mjs\",\n" +
		"  \"compatibility_date\": \"" + workersCompatDate + "\",\n" +
		"  \"compatibility_flags\": [\"enable_request_signal\"]\n}\n"
	if string(b) != want {
		t.Errorf("wrangler.jsonc:\n%s\nwant:\n%s", b, want)
	}
	os.WriteFile(filepath.Join(root, "out", "wrangler.jsonc"), []byte("{}"), 0o644)
	if err := writeWranglerConfig(dist, "x"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "out", "wrangler.jsonc")); string(b) != "{}" {
		t.Errorf("existing config replaced: %s", b)
	}
}

// TestWasmWhole: MARMOT_WASM_WHOLE=1 turns the incremental front end off
// for wasm builds only.
func TestWasmWhole(t *testing.T) {
	for _, c := range []struct {
		goarch, env string
		want        bool
	}{
		{"wasm", "1", true},
		{"wasm", "", false},
		{"wasm", "0", false},
		{"amd64", "1", false},
		{"arm64", "1", false},
	} {
		t.Setenv("MARMOT_WASM_WHOLE", c.env)
		if got := wasmWhole(c.goarch); got != c.want {
			t.Errorf("wasmWhole(%q) with MARMOT_WASM_WHOLE=%q = %v, want %v", c.goarch, c.env, got, c.want)
		}
		if c.want {
			b := &build{goos: "wasip1", goarch: c.goarch, cfg: Config{Emit: "exe", Dialect: "llvm"}}
			if b.incremental() {
				t.Errorf("incremental() for wasm with MARMOT_WASM_WHOLE=1 = true, want false")
			}
		}
	}
}

// TestWasmStripDWARF: every wasm module drops its DWARF, as gc writes none;
// MARMOT_WASM_DWARF=1 keeps it, except in a Worker or a page.
func TestWasmStripDWARF(t *testing.T) {
	for _, c := range []struct {
		mode string
		env  string
		want bool
	}{
		{"exe", "", true},
		{"c-shared", "", true},
		{"exe", "0", true},
		{"exe", "1", false},
		{"c-shared", "1", false},
		{"workers", "", true},
		{"workers", "1", true},
		{"web", "1", true},
	} {
		t.Setenv("MARMOT_WASM_DWARF", c.env)
		if got := wasmStripDWARF(c.mode); got != c.want {
			t.Errorf("wasmStripDWARF(%q) with MARMOT_WASM_DWARF=%q = %v, want %v", c.mode, c.env, got, c.want)
		}
	}
}

// TestWasmSmallTag: MARMOT_WASM_SMALL=1 adds the build tag marmot_small to
// wasm builds only, and a build without it has no such tag.
func TestWasmSmallTag(t *testing.T) {
	for _, c := range []struct {
		goarch, env string
		want        bool
	}{
		{"wasm", "", false},
		{"wasm", "0", false},
		{"wasm", "1", true},
		{"amd64", "1", false},
		{"arm64", "1", false},
	} {
		t.Setenv("MARMOT_WASM_SMALL", c.env)
		b := &build{cfg: Config{Root: t.TempDir()}, goos: "wasip1", goarch: c.goarch}
		if got := slices.Contains(b.loaderTags(), "marmot_small"); got != c.want {
			t.Errorf("%s with MARMOT_WASM_SMALL=%q: tag marmot_small %v, want %v", c.goarch, c.env, got, c.want)
		}
	}
}

// TestTypeLinkSyms keeps the entries of the objects whose descriptors are
// live in the link map (names with spaces too), and none when rt_typelinks
// is not live.
func TestTypeLinkSyms(t *testing.T) {
	m := `    Addr      Off     Size Out     In      Symbol
       -     2180    ae251 CODE
       -     2186        4         /w/m000.o:(rt_typelinks)
       -     2186        4                 rt_typelinks
   14273    b464e        1         /w/m007.o:(.rodata.type:map[string]int.gcdata)
   14273    b464e        1                 type:map[string]int.gcdata
   14290    b466b       38         /w/m007.o:(.rodata.type:map[string]int)
   14290    b466b       38                 type:map[string]int
   1f6f0    bfacb       38                 type:[]int
   1f730    bfb0b       38                 type:func(int) string
`
	dir := t.TempDir()
	p := filepath.Join(dir, "link.map")
	if err := os.WriteFile(p, []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	var objs []string
	for i, syms := range [][]string{
		{"type:map[string]int", "type:[]int", "type:[]string"}, // []string is dead
		{"type:func(int) string", "type:[]int"},
	} {
		o := filepath.Join(dir, fmt.Sprintf("m%d.o", i))
		if err := os.WriteFile(o, wasmfile.TypeLinkObject(syms), 0o644); err != nil {
			t.Fatal(err)
		}
		objs = append(objs, o)
	}
	syms, err := typeLinkSyms(p, objs)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"type:[]int", "type:func(int) string", "type:map[string]int"}
	if !slices.Equal(syms, want) {
		t.Errorf("typeLinkSyms = %q, want %q", syms, want)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(m, "rt_typelinks", "rt_other")), 0o644); err != nil {
		t.Fatal(err)
	}
	if syms, _ := typeLinkSyms(p, objs); syms != nil {
		t.Errorf("entries %q without rt_typelinks", syms)
	}
}
