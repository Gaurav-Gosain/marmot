package codegen

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/Gaurav-Gosain/marmot/internal/target"
)

// The wasm32 frame count matches what the frames take: every slot rounded
// up to 16 bytes, and the return slots of calls with aggregate results, one
// per call site, except results over 256 bytes, which share one slot per
// type (the backend passes it, sretBigResults). conform -target wasip1
// checks the linked frames themselves (tests/wasm/frames); before this
// count, eq_matrix took 7344 bytes from 6957 bytes of objects, and
// overlap_copy 18304 bytes, 11664 of them return slots.
func TestFrameCountWasm(t *testing.T) {
	for size, want := range map[int64]int64{1: 16, 16: 16, 17: 32, 257: 272, 512: 512} {
		if got := frameSlot(size); got != want {
			t.Errorf("frameSlot(%d) = %d, want %d", size, got, want)
		}
	}
	const src = `package p

func fill() (x, y [256]byte) { return }
func str() string           { return "" }
func one() int              { return 1 }
func two() (int, error)     { return 0, nil }
func big() [300]byte        { var a [300]byte; return a }

func strs(a, b string, r rune) string { return a + b + string(r) }

func use() int {
	a, b := fill()
	c, d := fill()
	s := str()
	s2 := str()
	e := big()
	n, _ := two()
	return n + int(a[0]+b[0]+c[0]+d[0]+e[0]) + len(s) + len(s2) + one()
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{Importer: importer.Default()}, fset, types.NewPackage("p", "p"), []*ast.File{f}, loaderMode)
	if err != nil {
		t.Fatal(err)
	}
	use := pkg.Members["use"].(*ssa.Function)
	// fill: 512 bytes once for both calls. str: 16 bytes per call. one: a
	// register. big: a big value, returned as a pointer. two: 16 bytes
	// (unnamed results, which share the name "").
	for arch, want := range map[string]int64{"wasm": 512 + 2*16 + 16, "amd64": 0} {
		p := &Program{opts: Options{GOARCH: arch, Sizes: target.Sizes(arch)}}
		g := &funcGen{m: &moduleGen{p: p}, tm: newTypeMapper(p.opts.Sizes)}
		if got := g.callResultSlots(use); got != want {
			t.Errorf("%s: call result slots %d, want %d", arch, got, want)
		}
		// strs: two concatenations (concatstring2) and a conversion
		// (intstring), 16 bytes each: runtime calls with string results.
		if got, want := g.callResultSlots(pkg.Members["strs"].(*ssa.Function)), map[string]int64{"wasm": 3 * 16, "amd64": 0}[arch]; got != want {
			t.Errorf("%s: strs: result slots %d, want %d", arch, got, want)
		}
	}
}
