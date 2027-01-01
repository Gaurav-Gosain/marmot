package codegen

import (
	"fmt"
	"go/types"
	"strings"
	"testing"
)

// TestLargeTypeReference: an address of a field of a large struct names the
// type by reference, and String gives the whole type back. A string literal
// that looks like a reference stays as it is.
func TestLargeTypeReference(t *testing.T) {
	var src strings.Builder
	src.WriteString("package p\n\ntype Big struct {\n")
	for i := range 60 {
		fmt.Fprintf(&src, "\tF%d struct { P *int; S string }\n", i)
	}
	src.WriteString("}\n\nfunc Get(b *Big) string { return b.F41.S }\n\nfunc Like() string { return \"!llvm.struct<@00000000>\" }\n")
	prog, pkgs, files, infos := buildTestProg(t, []testSrc{{"runtime", "package runtime\n\nfunc panicnil() {}\n"}, {"p", src.String()}})
	p, err := NewProgram(prog, pkgs, files, Options{GOOS: "linux", GOARCH: "amd64", Separate: true, TypesInfo: infos})
	if err != nil {
		t.Fatal(err)
	}
	pkg := pkgs[1]
	m, err := p.Generate(pkg)
	if err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	for _, s := range m.Text.Segments() {
		raw.Write(s)
	}
	big := newTypeMapper(types.SizesFor("gc", "amd64")).memType(pkg.Type("Big").Type())
	if len(big) < bigTypeMin {
		t.Fatalf("the type has %d bytes, too few for this test", len(big))
	}
	ref := newTypeMapper(types.SizesFor("gc", "amd64")).typeRef(big)
	if _, ok := BigType([]byte(ref[:len(ref)-1] + "x")); ok {
		t.Error("accepted a reference without a closing bracket")
	}
	got, ok := BigType([]byte(ref))
	if !ok || got != big {
		t.Fatalf("BigType(%s) is %.40q, %v", ref, got, ok)
	}
	if !strings.Contains(raw.String(), "-> !llvm.ptr, "+ref) {
		t.Errorf("the field address does not use the reference %s", ref)
	}
	text := m.Text.String()
	if !strings.Contains(text, "-> !llvm.ptr, "+big) {
		t.Error("String does not give the type of the field address")
	}
	if n := strings.Count(text, "<@"); n != 1 {
		t.Errorf("the text holds %d references, want only the string literal", n)
	}
}
