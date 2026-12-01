package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The link order check (MARMOT_CHECK_LINKS) passes objects in which every
// copy of a recorded symbol has its own record, and names the object whose
// copy has none: the linker could keep that copy and drop the record
// (protobuf-go -release: a whole-program import copied a type descriptor
// without its type link entry).
func TestLinkOrderRecords(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ELF objects")
	}
	clang := llvmTool("clang")
	if _, err := exec.LookPath(clang); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	withEntry := "@\"type:T\" = linkonce_odr constant i64 7\n" +
		"@e = internal constant ptr @\"type:T\", section \"marmot_tlinks\", !associated !0\n" +
		"@llvm.compiler.used = appending global [1 x ptr] [ptr @e], section \"llvm.metadata\"\n" +
		"define ptr @NAME() { ret ptr @\"type:T\" }\n!0 = !{ptr @\"type:T\"}\n"
	without := "@\"type:T\" = linkonce_odr constant i64 7\ndefine ptr @NAME() { ret ptr @\"type:T\" }\n"
	obj := func(name, src string) string {
		ll := filepath.Join(dir, name+".ll")
		o := filepath.Join(dir, name+".o")
		if err := os.WriteFile(ll, []byte(strings.ReplaceAll(src, "NAME", name)), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(clang, "-c", "-target", "x86_64-linux-gnu", ll, "-o", o).CombinedOutput(); err != nil {
			t.Fatalf("clang: %v\n%s", err, out)
		}
		return o
	}
	a, b, c := obj("a", withEntry), obj("b", withEntry), obj("c", without)
	if err := checkLinkOrderRecords([]string{a, b}); err != nil {
		t.Errorf("every copy has its record: %v", err)
	}
	err := checkLinkOrderRecords([]string{a, c})
	if err == nil || !strings.Contains(err.Error(), "c.o defines type:T without the record") {
		t.Errorf("a copy without a record: got %v", err)
	}
	// A symbol no record names is not checked.
	if err := checkLinkOrderRecords([]string{c, obj("d", without)}); err != nil {
		t.Errorf("no records: %v", err)
	}
}
