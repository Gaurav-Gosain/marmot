package driver

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLLVMBinEnv: LLVM_BIN comes first, and the tools are found in it.
func TestLLVMBinEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LLVM_BIN", dir)
	if d, from := LLVMBin(); d != dir || from != "LLVM_BIN" {
		t.Errorf("LLVMBin() = %q, %q; want %q, LLVM_BIN", d, from, dir)
	}
	if got := LLVMTool("clang"); got != filepath.Join(dir, "clang") {
		t.Errorf("LLVMTool(clang) = %q", got)
	}
}

func TestLLVMRecordRelative(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "llvm", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "clang"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rec := range []string{"llvm/bin\n", bin + "\n"} {
		if err := os.WriteFile(filepath.Join(root, LLVMRecord), []byte(rec), 0o644); err != nil {
			t.Fatal(err)
		}
		if dir, _ := readLLVMRecord(root); dir != bin {
			t.Errorf("record %q: dir %q, want %q", rec, dir, bin)
		}
	}
	if err := os.WriteFile(filepath.Join(root, LLVMRecord), []byte("missing/bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, _ := readLLVMRecord(root); dir != "" {
		t.Errorf("record of a directory without clang: dir %q, want none", dir)
	}
}
