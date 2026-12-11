package pkgdoc

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// genDemo writes the site of testdata/demo to a temporary directory.
func genDemo(t *testing.T) string {
	t.Helper()
	return genSite(t, "example.com/demo")
}

// genSite writes the site of testdata/demo, with the title title, to a
// temporary directory.
func genSite(t *testing.T, title string) string {
	t.Helper()
	dir, err := filepath.Abs("testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./..."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("loaded %d packages, want 2", len(pkgs))
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out, Title: title}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGolden compares the generated files of testdata/demo with the
// golden files in testdata/golden. Run go test -update to rewrite them.
func TestGolden(t *testing.T) {
	out := genDemo(t)
	for _, name := range []string{
		"llms.txt",
		"example.com/demo/llms.txt",
		"index.json",
		"example.com/demo/pkg.md",
		"example.com/demo/index.html",
		"example.com/demo/sub/pkg.md",
		"example.com/demo/src/demo.go.html",
	} {
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		golden := filepath.Join("testdata", "golden", strings.ReplaceAll(name, "/", "_"))
		if *update {
			if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(golden, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from %s; run go test -update and review the diff", name, golden)
		}
	}
}

// TestLinks checks that every relative link and anchor of the demo site
// resolves.
func TestLinks(t *testing.T) {
	out := genDemo(t)
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error("broken link:", b)
	}
}

// TestCheckLinksFindsBroken makes sure the checker reports a missing page
// and a missing anchor.
func TestCheckLinksFindsBroken(t *testing.T) {
	dir := t.TempDir()
	page := `<a href="b.html#x">b</a> <a href="#here">here</a> <a href="#gone">gone</a> <span id="here"></span>`
	os.WriteFile(filepath.Join(dir, "a.html"), []byte(page), 0o644)
	os.WriteFile(filepath.Join(dir, "c.html"), []byte(`<a href="a.html#here">a</a>`), 0o644)
	bad, err := CheckLinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := "a.html: #gone|a.html: b.html#x"
	if got := strings.Join(bad, "|"); got != want {
		t.Errorf("broken links = %q, want %q", got, want)
	}
}

// TestBuiltinAnchors checks that package builtin documents its lower case
// names, which every signature of a site links to.
func TestBuiltinAnchors(t *testing.T) {
	pkgs, err := Load(LoadConfig{Patterns: []string{"builtin"}})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "builtin/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"append", "int", "error", "nil", "true"} {
		if !strings.Contains(string(b), `id="`+id+`"`) {
			t.Errorf("builtin page has no anchor %q", id)
		}
	}
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error("broken link:", b)
	}
}

// TestRunExamples builds the demo examples with a stand-in builder and
// checks the Run buttons, the modules, the reasons for examples that do
// not run, and the cache.
func TestRunExamples(t *testing.T) {
	dir, _ := filepath.Abs("testdata/demo")
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32 // the builder runs on several goroutines
	build := func(_ context.Context, d string) ([]byte, error) {
		calls.Add(1)
		src, err := os.ReadFile(filepath.Join(d, "main.go"))
		if err != nil {
			return nil, err
		}
		mod, _ := os.ReadFile(filepath.Join(d, "go.mod"))
		if !strings.Contains(string(mod), "\texample.com/demo => "+dir+"\n") {
			t.Errorf("go.mod of an example lacks the replace directive:\n%s", mod)
		}
		if strings.Contains(string(src), "Millimetre") {
			return nil, errors.New("demo.Millimetre: not supported here\nmore detail")
		}
		return append([]byte("\x00asm"), src[:8]...), nil
	}
	out, cache := t.TempDir(), t.TempDir()
	run := fstest.MapFS{
		"run-worker.js": {Data: []byte("import { runWasi } from './wasi.js';\n")},
		"wasi.js":       {Data: []byte("export async function runWasi() {\n  const { MemFS } = await import('./memfs.js');\n}\n")},
		"memfs.js":      {Data: []byte("export class MemFS {}\n")},
		"build.js":      {Data: []byte("// not imported by the worker\n")},
	}
	opt := Options{Out: out, Build: build, Run: run, BuildID: "test", CacheDir: cache}
	if err := Generate(pkgs, opt); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 4 {
		t.Errorf("builder called %d times, want 4", n)
	}
	page, _ := os.ReadFile(filepath.Join(out, "example.com/demo/index.html"))
	for _, want := range []string{
		`data-wasm="_ex/example-package.wasm"`,
		`data-wasm="_ex/example-Square_Scale.wasm" data-testpkg="demo_test"`,
		"does not build for WebAssembly: demo.Millimetre: not supported here</p>",
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %s", want)
		}
	}
	for _, f := range []string{"example.com/demo/_ex/example-package.wasm", "_static/run/run-worker.js", "_static/run/wasi.js", "_static/run/memfs.js"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "_static/run/build.js")); err == nil {
		t.Error("build.js copied, but the worker does not import it")
	}
	// A module that imports a missing module is an error, not a broken page.
	bad := fstest.MapFS{"run-worker.js": {Data: []byte("import { x } from './gone.js';\n")}}
	if err := Generate(pkgs, Options{Out: t.TempDir(), Build: build, Run: bad, BuildID: "test", CacheDir: cache}); err == nil || !strings.Contains(err.Error(), "gone.js") {
		t.Errorf("Generate with a missing import: %v, want an error naming gone.js", err)
	}
	// A second run takes every result from the cache.
	if err := Generate(pkgs, Options{Out: t.TempDir(), Build: build, Run: run, BuildID: "test", CacheDir: cache}); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 4 {
		t.Errorf("builder called %d times after a cached run, want 4", n)
	}
}

// TestLoadCgo loads standard packages with cgo files. The go command
// hands their syntax over as cgo output whose names do not end in .go;
// the documentation must come from the source files.
func TestLoadCgo(t *testing.T) {
	cc, _ := exec.Command("go", "env", "CC").Output()
	if _, err := exec.LookPath(strings.TrimSpace(string(cc))); err != nil {
		t.Skip("no C compiler")
	}
	env := append(os.Environ(), "CGO_ENABLED=1")
	pkgs, err := Load(LoadConfig{Patterns: []string{"runtime/cgo", "os/user"}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("loaded %d packages, want 2", len(pkgs))
	}
	for _, p := range pkgs {
		for _, f := range p.syntax {
			if name := p.Fset.File(f.Pos()).Name(); !strings.HasSuffix(name, ".go") || !strings.HasPrefix(name, p.Dir) {
				t.Errorf("%s: syntax from %s, want a source file of the package", p.Path, name)
			}
		}
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out}); err != nil {
		t.Fatal(err)
	}
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// TestMgoExamples loads a package whose examples are written in .mgo:
// each example keeps its .mgo text beside the Go it lowers to, the first
// package example is the usage block, and the markdown page has both.
func TestMgoExamples(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.24\n",
		"m.go":   "// Package m has examples in .mgo.\npackage m\n\n// Twice returns 2*x.\nfunc Twice(x int) int { return 2 * x }\n",
		"m_test.mgo": `package m_test

import (
	"fmt"

	"example.com/m"
)

enum Dir { Up, Down }

func Example() {
	d := Up
	match d {
	case Up:
		fmt.Println(m.Twice(1))
	case Down:
		fmt.Println(0)
	}
	// Output: 2
}

func ExampleTwice() {
	fmt.Println(m.Twice(1))
	// Output: 2
}
`,
		// An output of marmot gen on disk is read from its .mgo file.
		"m.mgo_test.go": "package m_test\n\nfunc ExampleStale() {}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"."}, Env: env, Log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out, PlayURL: "/play", PlayFor: func(*Package) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(out, "example.com/m/index.html"))
	md, _ := os.ReadFile(filepath.Join(out, "example.com/m/pkg.md"))
	for _, want := range []string{
		`<div class="usage" id="example-package"><h3>Usage</h3>`,
		`role="tab" id="example-package-tab-mgo"`,
		`<span class="k">match</span> d {`,
		`id="example-Twice-mgo"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %s", want)
		}
	}
	for _, bad := range []string{"ExampleStale", "Stale", "line m_test.mgo"} {
		if strings.Contains(string(page), bad) || strings.Contains(string(md), bad) {
			t.Errorf("output has %q", bad)
		}
	}
	wantMgo := "d := Up\nmatch d {\ncase Up:\n\tfmt.Println(m.Twice(1))\ncase Down:\n\tfmt.Println(0)\n}\n"
	if !strings.Contains(string(md), "\x60\x60\x60mgo\n"+wantMgo+"\x60\x60\x60") {
		t.Errorf("pkg.md lacks the .mgo text of Example:\n%s", md)
	}
	if !strings.Contains(string(md), "switch d {") {
		t.Errorf("pkg.md lacks the lowered Go of Example:\n%s", md)
	}
	if i, j := strings.Index(string(md), "\x60\x60\x60mgo"), strings.Index(string(md), "Package m has examples"); i < 0 || j < 0 || i > j {
		t.Errorf("the usage block does not come before the overview in pkg.md")
	}
	// The Examples section comes before the Index. Twice links to its example there.
	if i, j := strings.Index(string(page), `id="pkg-examples"`), strings.Index(string(page), `id="pkg-index"`); i < 0 || j < 0 || i > j {
		t.Errorf("the Examples section does not come before the Index")
	}
	if !strings.Contains(string(page), `<p class="ex-links">Example: <a href="#example-Twice">Twice</a></p>`) {
		t.Errorf("Twice does not link to its example")
	}
	// Each example opens in the playground as the Go program it is.
	links := map[string]string{}
	for _, m := range regexp.MustCompile(`id="(example-[^"]*)"[^\x00]*?<a class="btn play" href="/play#src=([^"]*)"`).FindAllStringSubmatch(string(page), -1) {
		links[m[1]] = m[2]
	}
	for id, want := range map[string]string{
		"example-package": "type Dir int",
		"example-Twice":   "func main() {\n\tfmt.Println(m.Twice(1))\n}\n",
	} {
		b, err := base64.RawURLEncoding.DecodeString(links[id])
		if err != nil {
			t.Errorf("%s: link %q: %v", id, links[id], err)
			continue
		}
		src, err := io.ReadAll(flate.NewReader(bytes.NewReader(b)))
		if err != nil || !strings.Contains(string(src), want) || !strings.HasPrefix(string(src), "package main\n") {
			t.Errorf("%s: the playground program lacks %q: %v\n%s", id, want, err, src)
		}
	}
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// TestMissingDocLinks: a doc link to a symbol that its package does not
// declare links the package page, or nothing within the package itself,
// so no link is broken.
func TestMissingDocLinks(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.24\n",
		"m.go":       "// Package m links [example.com/m/sub.Here], [example.com/m/sub.Gone] and [example.com/m/sub.T.Gone].\npackage m\n",
		"sub/sub.go": "// Package sub is linked.\npackage sub\n\n// Here is here.\nfunc Here() {}\n\n// T is a type.\ntype T int\n",
	}
	for name, src := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./..."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out}); err != nil {
		t.Fatal(err)
	}
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
	page, _ := os.ReadFile(filepath.Join(out, "example.com/m/index.html"))
	for _, want := range []string{
		`<a href="../../example.com/m/sub/index.html#Here">example.com/m/sub.Here</a>`,
		`<a href="../../example.com/m/sub/index.html">example.com/m/sub.Gone</a>`,
		`<a href="../../example.com/m/sub/index.html">example.com/m/sub.T.Gone</a>`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

// TestLoadUnsafe: package unsafe, which go/packages gives no syntax for,
// has a page with its declarations.
func TestLoadUnsafe(t *testing.T) {
	pkgs, err := Load(LoadConfig{Patterns: []string{"unsafe"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("loaded %d packages, want 1", len(pkgs))
	}
	for _, name := range []string{"Pointer", "Sizeof", "String"} {
		if !pkgs[0].anchors()[name] {
			t.Errorf("unsafe has no %s", name)
		}
	}
}

// TestUsedBy: each symbol lists the packages of the site that use it,
// on its card, in pkg.md and in index.json. Uses inside the package itself
// do not count.
func TestUsedBy(t *testing.T) {
	dir, _ := filepath.Abs("testdata/demo")
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./..."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	u := uses(pkgs)
	want := map[string]map[string]int{
		"example.com/demo Area":  {"example.com/demo/sub": 1},
		"example.com/demo Shape": {"example.com/demo/sub": 1},
		"example.com/demo Metre": {"example.com/demo/sub": 1},
	}
	for k, w := range want {
		if fmt.Sprint(u[k]) != fmt.Sprint(w) {
			t.Errorf("%s used by %v, want %v", k, u[k], w)
		}
	}
	// Square.Area is used inside demo only (by Area); Area is not a use of
	// itself.
	if got := u["example.com/demo Square.Area"]; got != nil {
		t.Errorf("Square.Area used by %v, want none", got)
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out}); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(out, "example.com/demo/index.html"))
	if !strings.Contains(string(page), `<summary>Used by 1 package</summary>`) || !strings.Contains(string(page), `<a href="../../example.com/demo/sub/index.html">example.com/demo/sub</a>`) {
		t.Errorf("the demo page lacks its used-by list")
	}
	idx, _ := os.ReadFile(filepath.Join(out, "index.json"))
	var ji struct {
		Packages []struct {
			Path    string
			Symbols []struct {
				Name   string
				UsedBy []string
			}
		}
	}
	if err := json.Unmarshal(idx, &ji); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range ji.Packages {
		for _, s := range p.Symbols {
			if p.Path == "example.com/demo" && s.Name == "Area" {
				found = fmt.Sprint(s.UsedBy) == "[example.com/demo/sub]"
			}
		}
	}
	if !found {
		t.Errorf("index.json lacks usedBy of demo.Area")
	}
}

// TestExamplesFor: only the packages that -examples=PATTERNS selects
// have their examples built.
func TestExamplesFor(t *testing.T) {
	dir, _ := filepath.Abs("testdata/demo")
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./..."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	build := func(context.Context, string) ([]byte, error) { calls.Add(1); return []byte("\x00asm"), nil }
	run := fstest.MapFS{"run-worker.js": {Data: []byte("//\n")}}
	for _, c := range []struct {
		patterns []string
		want     int32
	}{
		{[]string{"./sub/..."}, 0},
		{[]string{"example.com/demo/sub", "./sub"}, 0},
		{[]string{"./..."}, 4},
		{[]string{"example.com/demo"}, 4},
		{[]string{"example.com/..."}, 4},
		{[]string{"std/..."}, 0},
	} {
		calls.Store(0)
		opt := Options{Out: t.TempDir(), Build: build, Run: run, ExamplesFor: MatchPackages(dir, c.patterns)}
		if err := Generate(pkgs, opt); err != nil {
			t.Fatal(err)
		}
		if n := calls.Load(); n != c.want {
			t.Errorf("%v: built %d examples, want %d", c.patterns, n, c.want)
		}
	}
}

// TestIndexSignatures: in the index, each name of a constant or variable
// group has its own short signature, not the whole group, so the index
// grows with the number of names and not with its square.
func TestIndexSignatures(t *testing.T) {
	pkgs, err := Load(LoadConfig{Patterns: []string{"syscall"}})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(out, "index.json"))
	var ji jsonIndex
	if err := json.Unmarshal(b, &ji); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range ji.Packages {
		for _, s := range p.Symbols {
			if s.Kind != "const" && s.Kind != "var" {
				continue
			}
			n++
			if !strings.HasPrefix(s.Signature, s.Kind+" "+s.Name) || len(s.Signature) > 200 {
				t.Errorf("%s: signature %.80q", s.Name, s.Signature)
				break
			}
		}
	}
	if n < 1000 {
		t.Errorf("syscall has %d constants and variables, want more than 1000", n)
	}
	t.Logf("index.json: %d bytes for %d constants and variables", len(b), n)
}

// TestExampleModuleComplete: the go.mod of an example program passes the
// go command's check with -mod=readonly, its default, also when the
// documented module has requirements of its own. The marmot module has
// many, and vec and linalg are documented with runnable examples.
func TestExampleModuleComplete(t *testing.T) {
	root, _ := filepath.Abs("../..")
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: root, Patterns: []string{"./vec", "./linalg"}, Env: env})
	if err != nil || len(pkgs) == 0 {
		t.Fatal(err, len(pkgs))
	}
	gomod, gosum := exampleModule(pkgs[0])
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644)
	os.WriteFile(filepath.Join(dir, "go.sum"), []byte(gosum), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nimport (\n\t_ \"github.com/Gaurav-Gosain/marmot/linalg\"\n\t_ \"github.com/Gaurav-Gosain/marmot/vec\"\n)\n\nfunc main() {}\n"), 0o644)
	cmd := exec.Command("go", "list", "-deps", ".")
	cmd.Dir, cmd.Env = dir, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go list in the example module: %v\n%s\ngo.mod:\n%s", err, out, gomod)
	}
}

// TestDeclLinks checks the links in signatures: to the package's own
// types, to other packages and to builtins.
func TestDeclLinks(t *testing.T) {
	out := genDemo(t)
	b, err := os.ReadFile(filepath.Join(out, "example.com/demo/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{
		`<span class="d">NewSquare</span>(side <a href="https://pkg.go.dev/builtin#float64">`,
		`<a href="#Square">Square</a>`,
		`<a href="https://pkg.go.dev/io#Writer">Writer</a>`,
		`id="Square.Scale"`,
		`id="example-Square_Scale"`,
		`<span class="tag warn">Deprecated</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("demo page lacks %s", want)
		}
	}
}
