package play

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const hoverSrc = `package main

import "strings"

// grid is a board of cells.
type grid struct {
	w, h  int
	alive []bool
}

// count returns the live cells.
func (g *grid) count() int {
	n := 0
	for _, a := range g.alive {
		if a {
			n++
		}
	}
	return n
}

func main() {
	g := &grid{w: 2, h: 2, alive: make([]bool, 4)}
	println(g.count(), strings.ToUpper("x"))
	g.
}
`

// check type checks src as main.go with the source importer, errors and all.
func check(t *testing.T, src string) (*token.FileSet, *ast.File, *types.Info, *types.Package) {
	t.Helper()
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "main.go", src, parser.ParseComments|parser.AllErrors)
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Scopes: map[ast.Node]*types.Scope{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil), Error: func(error) {}}
	pkg, _ := conf.Check("play", fset, []*ast.File{f}, info)
	return fset, f, info, pkg
}

func TestHoverInfo(t *testing.T) {
	src := strings.Replace(hoverSrc, "\tg.\n", "", 1)
	fset, f, info, pkg := check(t, src)
	h := hoverInfo(fset, f, info, pkg)
	at := func(line, col int) string {
		for _, s := range h.Spans {
			if s[0] == line && s[1] <= col && col < s[2] {
				return h.Texts[s[3]]
			}
		}
		return ""
	}
	for _, c := range []struct {
		line, col int
		want      string
	}{
		{24, 12, "func (*grid).count() int\n\ncount returns the live cells."},
		{24, 30, "func strings.ToUpper(s string) string"},
		{24, 23, "package strings (\"strings\")"},
		{23, 2, "var (local) g *grid"},
		{23, 13, "field w int"},
		{6, 6, "type grid struct{w int; h int; alive []bool}\n\ngrid is a board of cells."},
	} {
		if got := at(c.line, c.col); got != c.want {
			t.Errorf("%d:%d: %q, want %q", c.line, c.col, got, c.want)
		}
	}
	// a text is stored once however often it is used
	n := 0
	for _, s := range h.Texts {
		if strings.HasPrefix(s, "var (local) g ") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the hover of g is stored %d times", n)
	}
}

func TestCompleteAt(t *testing.T) {
	fset, f, info, pkg := check(t, hoverSrc)
	labels := func(src string, off int) string {
		var out []string
		for _, c := range completeAt(fset, f, info, pkg, []byte(src), off) {
			out = append(out, c.Label+":"+c.Kind)
		}
		return strings.Join(out, " ")
	}
	// after "g." on its own line: the methods and fields of *grid
	off := strings.Index(hoverSrc, "\tg.\n") + 3
	if got := labels(hoverSrc, off); got != "alive:field count:method h:field w:field" {
		t.Errorf("g.: %s", got)
	}
	// after "strings.To": exported names of strings that start with To
	off = strings.Index(hoverSrc, "ToUpper") + 2
	got := labels(hoverSrc, off)
	if !strings.Contains(got, "ToUpper:func") || !strings.Contains(got, "ToLower:func") || strings.Contains(got, "Builder") {
		t.Errorf("strings.To: %s", got)
	}
	// a plain word: names in scope (g is declared above the cursor) and keywords
	off = strings.Index(hoverSrc, "println(g.count") + 1
	got = labels(hoverSrc, off)
	if !strings.Contains(got, "println:func") || strings.Contains(got, "grid") {
		t.Errorf("p: %s", got)
	}
	off = strings.Index(hoverSrc, "\tg :=") + 1
	if got := " " + labels(hoverSrc, off); strings.Contains(got, " g:var") {
		t.Errorf("g is offered before its declaration: %s", got)
	}
}

// The loader's packages have Syntax but no CompiledGoFiles (it does not ask for them):
// fileNamed finds main.go by the file set's name, as the ssa stage and Complete need.
func TestFileNamed(t *testing.T) {
	fset := token.NewFileSet()
	dir := t.TempDir()
	var files []*ast.File
	for _, n := range []string{"util.go", "main.go"} {
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), "package main\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	p := &packages.Package{Fset: fset, Syntax: files}
	if f := fileNamed(p, "main.go"); f != files[1] {
		t.Errorf("fileNamed(main.go) = %v, want the second file", f)
	}
	if f := fileNamed(p, "other.go"); f != nil {
		t.Errorf("fileNamed(other.go) = %v, want nil", f)
	}
}

func TestOffsetOf(t *testing.T) {
	src := "ab\ncde\n"
	for _, c := range []struct{ line, col, off int }{{1, 1, 0}, {1, 3, 2}, {2, 2, 4}, {3, 1, 7}} {
		if got, ok := offsetOf(src, c.line, c.col); !ok || got != c.off {
			t.Errorf("%d:%d = %d %v, want %d", c.line, c.col, got, ok, c.off)
		}
	}
	if _, ok := offsetOf(src, 5, 1); ok {
		t.Error("line 5 of a 2-line file was accepted")
	}
}
