package hoststub

import (
	"strings"
	"testing"
)

const src = `//go:build web

package p

import "errors"

// Open opens a thing.
//
//go:noinline
func Open(name string) (*Thing, error) { return nil, errors.New("x") }

func (t Thing) Size() (n Size, ok bool) { return 0, false }
func (t *Thing) Close()                 {}
func (t Thing) Info() Info              { return Info{} }
func (t Thing) Kind() Kind              { return 0 }
func (t Thing) Pair() (Info, Kind, error) { return Info{}, 0, nil }
func (t thing) Hidden() int             { return 0 }
func helper() int                       { return 0 }

//go:wasmimport m f
func imported(x int32) int32
`

const types = `package p

type Thing struct{ h int32 }
type thing struct{}
type Size uint64
type Info struct{ A int }
type Kind Size
`

func TestGenerate(t *testing.T) {
	out, err := Generate([]byte(src), [][]byte{[]byte(types)}, Config{
		Package: "p", Constraint: "!web", From: "p_web.go",
		Err: "errNo", Panic: "p: needs marmot build -target web", ErrDecl: `var errNo = errors.New("no")`, ErrImports: []string{"errors"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"//go:build !web\n",
		"import (\n\t\"errors\"\n)",
		"var errNo = errors.New(\"no\")",
		"// Open opens a thing.\nfunc Open(name string) (*Thing, error) { return nil, errNo }",
		"func (t Thing) Size() (n Size, ok bool) { panic(\"p: needs marmot build -target web\") }",
		"func (t *Thing) Close() { panic(\"p: needs marmot build -target web\") }",
		"func (t Thing) Info() Info { panic(\"p: needs marmot build -target web\") }",
		"func (t Thing) Pair() (Info, Kind, error) { return Info{}, 0, errNo }",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if err := Verify(out, "errNo"); err != nil {
		t.Error(err)
	}
	for _, not := range []string{"Hidden", "helper", "imported", "noinline"} {
		if strings.Contains(s, not) {
			t.Errorf("%s is in the output:\n%s", not, s)
		}
	}
}

func TestExportedDecl(t *testing.T) {
	_, err := Generate([]byte("package p\n\nvar Exported = 1\n"), nil, Config{Package: "p", Panic: "p"})
	if err == nil || !strings.Contains(err.Error(), "Exported") {
		t.Fatalf("err = %v, want an error that names Exported", err)
	}
}

func TestVerify(t *testing.T) {
	bad := "package p\n\nfunc A() int { return 0 }\nfunc B() error { return nil }\nfunc C() { panic(\"x\") }\nfunc D() (int, error) { return 0, errNo }\n"
	err := Verify([]byte(bad), "errNo")
	if err == nil || !strings.Contains(err.Error(), "A, B") {
		t.Fatalf("err = %v, want an error that names A and B", err)
	}
}
