package csize

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// On wasm, codegen does not check that rt_alloc's size (argument 0) and
// element size (argument 3) fit in 32 bits (internal/codegen allocSizeArg).
// checkAllocSize stops a size of 1<<32 or more before every call, and the
// element size must be 0 or at most the size. allocCalls lists every Go call
// of the runtime's allocators with that proof. A call that is not listed,
// or a listed call whose proof is gone from its function, fails the test.

// allocCall is one call: callee(args) in function fn of file. proof is text
// the function must hold that makes size >= elemsize: a size computed as at
// least one element of the type passed. why says it for the reader.
type allocCall struct {
	file, fn, callee, args string
	proof, why             string
}

var allocCalls = []allocCall{
	// The four functions that call C. Each one calls checkAllocSize first.
	{"prim_marmot.go", "mallocgc", "rt_alloc", "size, rtAllocNoscan, nil, 0", "checkAllocSize(size)", "element size 0"},
	{"prim_marmot.go", "mallocgc", "rt_alloc", "size, rtAllocConservative, nil, 0", "checkAllocSize(size)", "element size 0"},
	{"prim_marmot.go", "mallocgc", "rt_alloc", "size, rtAllocPrecise, unsafe.Pointer(typ.gcdata), typ.size", "checkAllocSize(size)", "every mallocgc call below passes a size of at least one typ"},
	{"prim_marmot.go", "mallocPrecise", "rt_alloc", "size, rtAllocPrecise, unsafe.Pointer(bits), elemsize", "checkAllocSize(size)", "every mallocPrecise call below passes a size of at least one elemsize"},
	{"prim_marmot.go", "mallocNoZero", "rt_alloc_nozero", "size", "checkAllocSize(size)", "no element size"},
	{"prim_marmot.go", "mallocConservative", "rt_alloc", "size, rtAllocConservative, nil, 0", "checkAllocSize(size)", "element size 0"},

	// mallocgc with a type: the size is at least one element, or 0, which
	// mallocgc returns as zerobase before rt_alloc.
	{"iface.go", "convT", "mallocgc", "t.size, t", "", "one element"},
	{"map.go", "newElem", "mallocgc", "m.elem.size, m.elem", "", "one element"},
	{"map.go", "zeroFor", "mallocgc", "t.size, t", "", "one element"},
	{"map_dir.go", "newElem", "mallocgc", "m.elem.size, m.elem", "", "one element"},
	{"map_dir.go", "zeroFor", "mallocgc", "t.size, t", "", "one element"},
	{"proc.go", "newobject", "mallocgc", "t.size, t", "", "one element"},
	{"proc.go", "newarray", "mallocgc", "t.size, t", "", "one element"},
	{"proc.go", "newarray", "mallocgc", "mem, t", "mem, overflow := mulUintptr(t.size, uintptr(n))", "n elements, n >= 0"},
	{"chan.go", "makechan", "mallocgc", "mem, elem", "mem, overflow := mulUintptr(elem.size, uintptr(size))", "size elements, size >= 0"},
	{"slice.go", "makeslice", "mallocgc", "mem, et", "mem, overflow := mulUintptr(et.size, uintptr(cap))", "cap elements, cap >= 0"},
	{"slice.go", "growslice", "mallocgc", "capmem, et", "capmem = roundupsize(capmem, noscan)", "newcap elements rounded up, newcap >= newLen > 0"},
	{"gccompat.go", "gccompat_mallocgc", "mallocgc", "size, typ", "if typ != nil && typ.size > size {", "a smaller size takes mallocConservative"},

	// mallocPrecise: n map groups of m.groupSize bytes each.
	{"map.go", "resize", "mallocPrecise", "size, m.gcbits, m.groupSize", "size := n * m.groupSize", "n groups, n >= 0"},
	{"map_dir.go", "allocGroups", "mallocPrecise", "size, m.gcbits, m.groupSize", "size := n * m.groupSize", "n groups, n >= 0"},
}

// allocCallees are the functions whose calls allocCalls must cover.
var allocCallees = map[string]bool{"rt_alloc": true, "rt_alloc_nozero": true, "mallocgc": true, "mallocPrecise": true}

// checkAllocCalls returns one line for each call in the Go files of dir
// that allocCalls does not list or whose proof is gone, and for each listed
// call that is not in dir. A call with a nil type (mallocgc(size, nil)) has
// element size 0 and needs no entry.
func checkAllocCalls(dir string) ([]string, error) {
	fset := token.NewFileSet()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	type key struct{ file, fn, callee, args string }
	found := map[key]int{}
	bodies := map[key]string{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(path)
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			body := string(src[fset.Position(fd.Body.Pos()).Offset:fset.Position(fd.Body.End()).Offset])
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				id, ok := c.Fun.(*ast.Ident)
				if !ok || !allocCallees[id.Name] {
					return true
				}
				as := make([]string, len(c.Args))
				for i, a := range c.Args {
					as[i] = types.ExprString(a)
				}
				if id.Name == "mallocgc" && len(as) == 2 && as[1] == "nil" {
					return true
				}
				k := key{base, fd.Name.Name, id.Name, strings.Join(as, ", ")}
				found[k]++
				bodies[k] = body
				return true
			})
		}
	}
	var bad []string
	listed := map[key]bool{}
	for _, c := range allocCalls {
		k := key{c.file, c.fn, c.callee, c.args}
		listed[k] = true
		if found[k] == 0 {
			bad = append(bad, "missing: "+c.file+": "+c.fn+": "+c.callee+"("+c.args+")")
			continue
		}
		if c.proof != "" && !strings.Contains(bodies[k], c.proof) {
			bad = append(bad, "proof gone: "+c.file+": "+c.fn+": "+c.callee+"("+c.args+") needs "+c.proof)
		}
	}
	for k := range found {
		if !listed[k] {
			bad = append(bad, "not listed: "+k.file+": "+k.fn+": "+k.callee+"("+k.args+")")
		}
	}
	sort.Strings(bad)
	return bad, nil
}

// TestAllocCalls checks lib/src/runtime against allocCalls, and that no
// other package under lib/src calls the C allocators or links to them.
func TestAllocCalls(t *testing.T) {
	bad, err := checkAllocCalls("../../lib/src/runtime")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
	err = filepath.WalkDir("../../lib/src", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || filepath.Dir(path) == filepath.Clean("../../lib/src/runtime") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, w := range []string{"rt_alloc", "runtime.mallocgc", "runtime.mallocPrecise"} {
			if strings.Contains(string(src), w) {
				t.Errorf("%s: names %s: only lib/src/runtime may call the C allocators (see allocCalls)", path, w)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAllocCallsRejects checks that checkAllocCalls finds an unlisted call,
// a lost proof and a missing call.
func TestAllocCallsRejects(t *testing.T) {
	dir := t.TempDir()
	src := `package runtime

func newobject(t *_type) unsafe.Pointer {
	return mallocgc(t.size/2, t)
}

func makeslice(et *_type, len, cap int) unsafe.Pointer {
	mem := et.size
	return mallocgc(mem, et)
}
`
	if err := os.WriteFile(filepath.Join(dir, "slice.go"), []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	bad, err := checkAllocCalls(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"not listed: slice.go: newobject: mallocgc(t.size / 2, t)",
		"proof gone: slice.go: makeslice: mallocgc(mem, et) needs mem, overflow := mulUintptr(et.size, uintptr(cap))",
		"missing: proc.go: newobject: mallocgc(t.size, t)",
	}
	got := strings.Join(bad, "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("checkAllocCalls did not report %q; got:\n%s", w, got)
		}
	}
}
