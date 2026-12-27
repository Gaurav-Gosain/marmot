package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

func TestAliasTypes(t *testing.T) {
	s := "!llvm.struct<(ptr, i64)>"
	n := "!llvm.struct<(i64, !llvm.struct<(ptr, ptr)>)>"
	in := "module {\n" +
		strings.Repeat("  %a = llvm.call @f() : () -> "+s+"\n", 4) +
		strings.Repeat("  %b = llvm.call @g() : () -> "+n+"\n", 4) +
		"  %c = llvm.call @h() : () -> !llvm.struct<(f64)>\n" +
		"  llvm.mlir.global internal @s(\"!llvm.struct<(ptr, i64)>\") : !llvm.array<24 x i8>\n" +
		"}\n"
	out := aliasTypes(in)
	if !strings.HasPrefix(out, "!mt0 = "+n+"\n!mt1 = "+s+"\n") {
		t.Fatalf("aliases not defined first:\n%s", out)
	}
	if got := strings.Count(out, "-> !mt1\n"); got != 4 {
		t.Errorf("uses of !mt1: %d, want 4", got)
	}
	if got := strings.Count(out, "-> !mt0\n"); got != 4 {
		t.Errorf("uses of !mt0 (nested struct as one type): %d, want 4", got)
	}
	if !strings.Contains(out, "!llvm.struct<(f64)>") {
		t.Errorf("a type used once was aliased")
	}
	if !strings.Contains(out, `@s("!llvm.struct<(ptr, i64)>")`) {
		t.Errorf("text inside a string literal changed")
	}
	if aliasTypes("module {\n}\n") != "module {\n}\n" {
		t.Errorf("text without repeated types changed")
	}
}

func TestModuleWriterReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "module.mlir")
	for _, body := range []string{strings.Repeat("x", 1<<20), "short", ""} {
		check, err := writeModuleFileChecked(path, []byte("head"), [][]byte{[]byte(body)})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "head"+body {
			t.Fatalf("wrong module content for %d bytes", len(body))
		}
		want, err := rootdir.FileCheck(path)
		if err != nil {
			t.Fatal(err)
		}
		if check != want {
			t.Fatalf("module check %q, want %q", check, want)
		}
	}
}
