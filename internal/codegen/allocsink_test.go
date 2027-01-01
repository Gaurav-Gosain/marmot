package codegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa/ssautil"
)

func TestAllocSinkBeforeFork(t *testing.T) {
	const src = `package syscall
func runtime_BeforeFork()
func use(*int)
func fork(child bool) {
	x := new(int)
	runtime_BeforeFork()
	if child { use(x) }
}
func ordinary(child bool) {
	x := new(int)
	if child { use(x) }
}
`
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "fork.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, _, err := ssautil.BuildPackage(&types.Config{}, fs, types.NewPackage("syscall", "syscall"), []*ast.File{file}, loaderMode)
	if err != nil {
		t.Fatal(err)
	}
	old := optAllocSink
	optAllocSink = true
	defer func() { optAllocSink = old }()
	for name, want := range map[string]int{"fork": 0, "ordinary": 1} {
		f := &funcGen{fn: pkg.Func(name)}
		f.sinkAllocs()
		if got := len(f.sunk); got != want {
			t.Errorf("%s moved %d allocations, want %d", name, got, want)
		}
	}
}
