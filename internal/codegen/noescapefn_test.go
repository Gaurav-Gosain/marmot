package codegen

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const noEscapeFnSrc = `package abi

import "unsafe"

func NoEscape(p unsafe.Pointer) unsafe.Pointer {
	x := uintptr(p)
	return unsafe.Pointer(x ^ 0)
}

var hash func(unsafe.Pointer) uintptr

// sync.Map's Load: the key's address is hidden from escape analysis
// before it goes to a hash function value.
func load(key any) uintptr { return hash(NoEscape(unsafe.Pointer(&key))) }

// The same without NoEscape.
func loadPlain(key any) uintptr { return hash(unsafe.Pointer(&key)) }
`

const userNoEscapeSrc = `package user

import "unsafe"

//go:linkname NoEscape internal/abi.NoEscape
func NoEscape(p unsafe.Pointer) unsafe.Pointer
`

// TestNoEscapeFunc checks MARMOT_NOESCAPEFN: a variable whose address goes
// only through internal/abi.NoEscape stays in the frame, as for gc
// (sync.Map.Load's key cost one allocation per call: protobuf's
// extensionMap through reflect.NewAt's pointer type cache). Without
// NoEscape, or without the switch, it escapes.
func TestNoEscapeFunc(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "abi.go", noEscapeFnSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := buildPackageNoPanic(&types.Config{Importer: importer.Default(), Error: func(error) {}}, fset,
		types.NewPackage("internal/abi", "abi"), []*ast.File{f}, loaderMode)
	if err != nil {
		t.Fatal(err)
	}
	if !isNoEscapeFunc(pkg.Func("NoEscape")) {
		t.Fatal("internal/abi.NoEscape is not recognized")
	}
	// A user package's pull of internal/abi.NoEscape by linkname declares a
	// function of its own package: the trust does not extend to it.
	user, err := rvBuild(fset, importer.Default(), "user.go", userNoEscapeSrc)
	if err != nil {
		t.Fatal(err)
	}
	if isNoEscapeFunc(user.Func("NoEscape")) {
		t.Error("a user package's NoEscape (a linkname pull) is trusted")
	}
	save := optNoEscapeFn
	defer func() { optNoEscapeFn = save }()
	keyAlloc := func(name string) ssa.Value {
		fn := pkg.Func(name)
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if a, ok := in.(*ssa.Alloc); ok && a.Heap {
					return a
				}
			}
		}
		t.Fatalf("%s: no heap Alloc for the key", name)
		return nil
	}
	for _, c := range []struct {
		fn      string
		on, off bool // the key escapes with and without the switch
	}{
		{"load", false, true},
		{"loadPlain", true, true},
	} {
		for _, on := range []bool{true, false} {
			optNoEscapeFn = on
			p := rvProgram(pkg)
			want := c.off
			if on {
				want = c.on
			}
			if got := p.escapes(keyAlloc(c.fn), map[ssa.Value]bool{}, false); got != want {
				t.Errorf("noescapefn=%v: %s's key escapes = %v, want %v", on, c.fn, got, want)
			}
		}
	}
}

// The trust in internal/abi.NoEscape rests on its callers: the pointer does
// not outlive the call. The callers in GOROOT keep that promise for gc.
// These are the callers in marmot's own library, each read for it. A new
// one needs the same reading before it goes into this list.
var noEscapeCallers = map[string]int{
	// typehash and typeequal read the memory and keep no pointer to it.
	"hash/maphash/maphash_marmot.go":      3,
	"internal/sync/hashtriemap_marmot.go": 11,
	"unique/canonmap_marmot.go":           2,
	"internal/abi/escape_marmot.go":       1, // Escape's twin copies the value out
}

func TestNoEscapeCallers(t *testing.T) {
	got := map[string]int{}
	root := filepath.Join("..", "..", "lib", "src")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		n := bytes.Count(src, []byte("NoEscape(")) - bytes.Count(src, []byte("func NoEscape("))
		if n > 0 {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			got[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, noEscapeCallers) {
		t.Errorf("callers of internal/abi.NoEscape in lib/src: %v, the list has %v", got, noEscapeCallers)
	}
}
