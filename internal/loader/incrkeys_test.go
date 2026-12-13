package loader

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/packages"
)

func checkSrc(t *testing.T, src string) (*types.Package, *types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("example.com/p", fset, []*ast.File{f}, info)
	if err != nil {
		t.Fatal(err)
	}
	return pkg, info
}

// TestReflectUsesOwnInterface: a Method or MethodByName call through an
// interface of the package's own that reflect.Type or reflect.Value
// satisfies is a method lookup. One that returns a reflect.Value can call
// the method too. Mutation testing found no test of the Value case.
func TestReflectUsesOwnInterface(t *testing.T) {
	for _, c := range []struct {
		name, src  string
		call, look bool
	}{
		{"value", `package p

import "reflect"

type V interface{ Method(int) reflect.Value }

func F(v V) { v.Method(0) }
`, true, true},
		{"type", `package p

import "reflect"

type T interface{ Method(int) reflect.Method }

func F(t T) { t.Method(0) }
`, false, true},
		{"none", `package p

type N interface{ Method(int) int }

func F(n N) { n.Method(0) }
`, false, false},
	} {
		_, info := checkSrc(t, c.src)
		var f Facts
		reflectUses(&packages.Package{PkgPath: "example.com/p"}, info, &f)
		if f.ReflectCall != c.call || f.MethodLookup != c.look {
			t.Errorf("%s: ReflectCall %v, MethodLookup %v, want %v, %v", c.name, f.ReflectCall, f.MethodLookup, c.call, c.look)
		}
	}
}

// TestHasGenerics: a generic type makes a package generic, as a generic
// function does.
func TestHasGenerics(t *testing.T) {
	for _, c := range []struct {
		src  string
		want bool
	}{
		{"package p\n\ntype T[X any] struct{ x X }\n", true},
		{"package p\n\nfunc F[X any](x X) X { return x }\n", true},
		{"package p\n\ntype T struct{ x int }\n\nfunc F() {}\n", false},
	} {
		pkg, _ := checkSrc(t, c.src)
		if got := hasGenerics(pkg); got != c.want {
			t.Errorf("hasGenerics(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}

// TestGenKeyFollowsSource: the generic key of a package whose API exposes
// generic code changes with its source, so that importers that instantiate
// its bodies are compiled again. Other packages' generic keys do not.
func TestGenKeyFollowsSource(t *testing.T) {
	genKey := func(m *pkgMeta, src string) string {
		p := &packages.Package{PkgPath: "example.com/p"}
		st := &incrState{
			srcKeys: map[*packages.Package]string{p: src},
			apiKeys: map[*packages.Package]string{},
			genKeys: map[*packages.Package]string{},
		}
		st.apiKeyOf(p, m)
		return st.genKeys[p]
	}
	gen := &pkgMeta{APIHash: apiHashPrefix + "api", GenericAPI: true, Generic: true}
	if genKey(gen, "src1") == genKey(gen, "src2") {
		t.Errorf("generic API: the generic key does not follow the source")
	}
	old := &pkgMeta{ExportHash: "export", Generic: true}
	if genKey(old, "src1") == genKey(old, "src2") {
		t.Errorf("cache entry without an API hash, generic: the generic key does not follow the source")
	}
	plain := &pkgMeta{APIHash: apiHashPrefix + "api", Generic: true}
	if genKey(plain, "src1") != genKey(plain, "src2") {
		t.Errorf("generic code not in the API: the generic key follows the source")
	}
}
