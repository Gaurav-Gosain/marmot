package play

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A console program that imports the playground's host packages (vec, linalg, cpu) compiles
// through the service: checkImports allows them and the build finds them in the root. The
// playground once listed them in the bundle but rejected them here. Needs a built marmot
// (build/bin/marmot of the repository).
func TestCompileHostPackages(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(root, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	s := New(Options{Marmot: marmot, Root: root})
	src := `package main

import (
	"fmt"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/cpu"
	"github.com/Gaurav-Gosain/marmot/linalg"
	"github.com/Gaurav-Gosain/marmot/vec"
)

func main() {
	a := vec.Vec3{1, 2, 3}
	x := []float32{1, 2, 3}
	cpu.Prefetch(uintptr(unsafe.Pointer(&x[0])), cpu.Read, 3)
	fmt.Println(a.Dot(a), linalg.Sdot(x, x))
}
`
	res, err := s.Compile(context.Background(), &Request{Txtar: "-- main.go --\n" + src, Mode: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK {
		t.Fatalf("the program does not compile: %+v\n%s\n%s", res.Diagnostics, res.Human, res.Error)
	}
}
