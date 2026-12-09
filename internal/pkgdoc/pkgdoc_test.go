package pkgdoc

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// genDemo writes the site of testdata/demo to a temporary directory.
func genDemo(t *testing.T) string {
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
	if err := Generate(pkgs, Options{Out: out, Title: "example.com/demo"}); err != nil {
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
