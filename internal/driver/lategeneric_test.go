package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestLateGenericInstance: code generation builds some generic instances
// late, from the generic package's type checker records: the methods of an
// instance type that only an interface conversion or reflection reaches
// (the itab and the method table, through MethodValue). The program reaches
// methods of g.Box[int] and *g.Box[string] that way. Their bodies use every
// kind of record the SSA builder reads (types, uses, defs, selections,
// instances, the implicit objects of a type switch, scopes) and a local type
// of a generic method, whose name localTypeArgs takes from the records.
// When the driver cuts the records of a package with generics down to its
// generic declarations, these builds must still find all they read.
func TestLateGenericInstance(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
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
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/lg\n\ngo 1.24\n")
	write("g/g.go", `package g

import "fmt"

type Box[T any] struct {
	v T
	n int
}

func (b Box[T]) Get() T { return b.v }

func (b *Box[T]) Describe() string {
	type pair struct {
		a T
		k int
	}
	p := pair{b.v, b.n}
	var x any = p.a
	s := ""
	switch y := x.(type) {
	case int:
		s = fmt.Sprint("int ", y+1)
	case string:
		s = "string " + y
	default:
		s = "other"
	}
	return fmt.Sprintf("%s %T %d", s, p, p.k)
}

func Make[T any](v T) *Box[T] { return &Box[T]{v: v, n: 3} }

func Plain() int {
	s := 0
	for i := range 10 {
		s += i
	}
	return s
}
`)
	write("main.go", `package main

import (
	"fmt"
	"reflect"

	"example.com/lg/g"
)

type getter interface{ Get() int }

type describer interface{ Describe() string }

func main() {
	var x any = g.Box[int]{}
	fmt.Println(x.(getter).Get())
	var d any = g.Make("hi")
	fmt.Println(d.(describer).Describe())
	m := reflect.ValueOf(g.Make(41)).MethodByName("Describe")
	fmt.Println(m.Call(nil)[0].String())
	fmt.Println(g.Plain())
}
`)
	t.Setenv("TMPDIR", t.TempDir())
	const want = "0\nstring hi g.pair[string] 3\nint 42 g.pair[int] 3\n45"
	for _, release := range []bool{false, true} {
		out := filepath.Join(dir, "lg")
		if _, err := Build(Config{Root: root, Dir: dir, Output: out, OptLevel: "2", Emit: "exe", GC: "precise",
			Dialect: "llvm", Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true, Release: release}); err != nil {
			t.Fatalf("release=%v: %v", release, err)
		}
		msg, err := exec.Command(out).CombinedOutput()
		if err != nil {
			t.Fatalf("release=%v: %v\n%s", release, err, msg)
		}
		if got := strings.TrimSpace(string(msg)); got != want {
			t.Errorf("release=%v: the program prints\n%s\nwant\n%s", release, got, want)
		}
	}
}
