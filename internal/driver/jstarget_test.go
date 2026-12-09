package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// TestJSTargetConfig checks the plumbing of -target js/wasm: the wasip1/wasm
// code and link, a reactor, the tag marmot_js, and sources chosen for js.
func TestJSTargetConfig(t *testing.T) {
	for _, tg := range []string{"js/wasm", "js"} {
		if !isJSTarget(tg) {
			t.Errorf("isJSTarget(%q) = false", tg)
		}
	}
	if isJSTarget("wasip1/wasm") || isJSTarget("web") {
		t.Error("isJSTarget of wasip1/wasm or web")
	}
	b := &build{goos: "wasip1", goarch: "wasm", cfg: Config{BuildMode: jsBuildMode}}
	if g := b.srcGOOS(); g != "js" {
		t.Errorf("srcGOOS = %q, want js", g)
	}
	if !slices.Contains(b.loaderTags(), "marmot_js") {
		t.Errorf("loaderTags = %v, want marmot_js", b.loaderTags())
	}
	if b.jsTestCallers() {
		t.Error("a js program that is not a test links the host's stack imports")
	}
	if tb := (&build{cfg: Config{BuildMode: jsBuildMode, Test: true}}); !tb.jsTestCallers() {
		t.Error("a js test binary does not link the host's stack imports")
	}
	if !reactorMode(jsBuildMode) {
		t.Error("the js target is not a reactor")
	}
	if err := checkBuildMode(jsBuildMode, "wasip1/wasm"); err != nil {
		t.Error(err)
	}
	w := &build{goos: "wasip1", goarch: "wasm"}
	if g := w.srcGOOS(); g != "wasip1" || slices.Contains(w.loaderTags(), "marmot_js") {
		t.Errorf("wasip1/wasm: srcGOOS %q, tags %v", g, w.loaderTags())
	}
}

// TestEnvTarget checks that GOOS and GOARCH in the environment select the
// target as for the go command, the js target included.
func TestEnvTarget(t *testing.T) {
	for _, c := range []struct{ goos, goarch, want string }{
		{"", "", ""},
		{runtime.GOOS, runtime.GOARCH, ""},
		{runtime.GOOS, "", ""},
		{"js", "wasm", "js/wasm"},
		{"wasip1", "wasm", "wasip1/wasm"},
	} {
		t.Setenv("GOOS", c.goos)
		t.Setenv("GOARCH", c.goarch)
		if got := envTarget(); got != c.want {
			t.Errorf("GOOS=%q GOARCH=%q: envTarget %q, want %q", c.goos, c.goarch, got, c.want)
		}
	}
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	if !isJSTarget(envTarget()) {
		t.Error("GOOS=js GOARCH=wasm is not the js target")
	}
	t.Setenv("GOOS", "plan9")
	t.Setenv("GOARCH", "")
	if _, _, err := parseTarget(envTarget()); err == nil || !strings.Contains(err.Error(), "from GOOS and GOARCH") {
		t.Errorf("GOOS=plan9: %v", err)
	}
}

// TestJSBuildTest builds a test binary with GOOS=js GOARCH=wasm in the
// environment: marmot test builds it as a js/wasm module.
func TestJSBuildTest(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary")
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
		"go.mod":     "module example.com/jstest\n\ngo 1.24\n",
		"p.go":       "package p\n\nfunc Which() string { return which }\n",
		"p_js.go":    "package p\n\nconst which = \"js\"\n",
		"p_other.go": "//go:build !js\n\npackage p\n\nconst which = \"other\"\n",
		"p_test.go":  "package p\n\nimport \"testing\"\n\nfunc TestWhich(t *testing.T) {\n\tif Which() != \"js\" {\n\t\tt.Fatal(Which())\n\t}\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	out := filepath.Join(dir, "p.test")
	exe, _, err := BuildTest(Config{Root: root, Dir: dir, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "\x00asm") {
		t.Fatalf("%s is not a wasm module", exe)
	}
	mods, err := wasmfile.ImportModules(data)
	if err != nil || !slices.Contains(mods, "wasi_snapshot_preview1") || !slices.Contains(mods, "marmot") {
		t.Errorf("import modules %v, %v: want wasi_snapshot_preview1 and marmot (the stack for package testing)", mods, err)
	}
}

// TestJSTargetFiles builds a program with a js file, a wasip1 file and a
// file for neither under -target js/wasm. The program must take the js file
// only, see runtime.GOOS "js", and get std's wasip1 system layer (fmt
// writes through WASI fd_write). Before the js target, -tags js gave std
// both zgoos_js.go and zgoos_wasip1.go, and -target wasip1/wasm took the
// wasip1 file.
func TestJSTargetFiles(t *testing.T) {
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
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/jsfiles\n\ngo 1.24\n",
		"main.go": `package main

import (
	"fmt"
	"runtime"
)

func main() {
	fmt.Println("goos=" + runtime.GOOS)
	fmt.Println(which, tagged)
}
`,
		"main_js.go":     "package main\n\nconst which = \"marker-js-file\"\n",
		"main_wasip1.go": "package main\n\nconst which = \"marker-wasip1-file\"\n",
		"main_other.go":  "//go:build !js && !wasip1\n\npackage main\n\nconst which = \"marker-other-file\"\n",
		"tag_js.go":      "//go:build marmot_js && js && !wasip1\n\npackage main\n\nconst tagged = \"marker-tag-file\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	// GOOS and GOARCH select the target, as go build reads them.
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	// The markers, from the module of package main: a js program links as a
	// reactor, and until the start export exists nothing calls main.
	mod := filepath.Join(dir, "main.mlir")
	if _, err := Build(Config{Root: root, Dir: dir, Output: mod, OptLevel: "0", Emit: "mlir", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{"marker-js-file", "marker-tag-file", "goos=js"} {
		if !strings.Contains(s, want) {
			t.Errorf("the module has no %q", want)
		}
	}
	for _, bad := range []string{"marker-wasip1-file", "marker-other-file", "goos=wasip1"} {
		if strings.Contains(s, bad) {
			t.Errorf("the module has %q", bad)
		}
	}
	// The linked module: std's wasip1 layer imports WASI, not gc's gojs.
	out := filepath.Join(dir, "prog.wasm")
	if _, err := Build(Config{Root: root, Dir: dir, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
		t.Fatal(err)
	}
	wasm, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	mods, err := wasmfile.ImportModules(wasm)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(mods, "wasi_snapshot_preview1") || slices.Contains(mods, "gojs") {
		t.Errorf("import modules %v: want wasi_snapshot_preview1 (std's wasip1 layer), not gojs", mods)
	}
	exports, err := linkedExports(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("imports %v, exports %v", mods, exports)
}
