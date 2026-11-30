package loader

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/packages"
)

// A body-less function implemented by a TEXT symbol of a .s file is an
// AsmFunc; one with a Go body, a jump stub or a //go:linkname is not.
func TestAsmFuncs(t *testing.T) {
	dir := t.TempDir()
	s := filepath.Join(dir, "indexbyte2_arm64.s")
	err := os.WriteFile(s, []byte("#include \"textflag.h\"\n\nTEXT ·IndexByteTwo(SB),NOSPLIT,$0-40\n\tRET\n\nTEXT ·hidden<ABIInternal>(SB),NOSPLIT,$0\n\tRET\n\nTEXT ·Jump(SB),NOSPLIT,$0-16\n\tJMP\t·Double(SB)\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	src := "package algo\n\nimport _ \"unsafe\"\n\nfunc IndexByteTwo(s []byte, b1, b2 byte) int\n\nfunc hidden()\n\nfunc Jump(x int) int\n\nfunc Double(x int) int { return 2 * x }\n\n//go:linkname nanotime runtime.nanotime\nfunc nanotime() int64\n\nfunc NoAsm()\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(dir, "algo.go"), src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	p := &packages.Package{PkgPath: "example.com/fzf/algo", Fset: fset, Syntax: []*ast.File{f},
		OtherFiles: []string{s}, Module: &packages.Module{Path: "example.com/fzf"}}
	got := AsmFuncs([]*packages.Package{p})
	want := map[string]bool{"IndexByteTwo": true, "hidden": true}
	if len(got) != len(want) {
		t.Fatalf("AsmFuncs = %v, want %v", got, want)
	}
	for _, a := range got {
		if !want[a.Name] || a.Pkg != "example.com/fzf/algo" || a.File != s {
			t.Errorf("unexpected %+v", a)
		}
	}
	// The standard library is left out.
	p.Module = nil
	if got := AsmFuncs([]*packages.Package{p}); len(got) != 0 {
		t.Errorf("standard library package: %v", got)
	}
}
