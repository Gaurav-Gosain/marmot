package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// A clang found on PATH of another LLVM major than the backend stops the build with a message
// that names LLVM_BIN; the same major, or a version that cannot be read, does not. Fake clangs
// print the --version lines of a distribution clang 18 and of LLVM 22.
func TestLLVMMismatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake clangs are shell scripts")
	}
	dir := t.TempDir()
	fake := func(name, out string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho '"+out+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := fake("clang18", "Ubuntu clang version 18.1.3 (1ubuntu1)")
	cur := fake("clang22", "clang version 22.1.8 (https://github.com/llvm/llvm-project)")
	odd := fake("clangx", "not a clang")
	if v := clangVersionOf(old); v != "18.1.3" {
		t.Errorf("clangVersionOf(clang 18) = %q", v)
	}
	err := llvmMismatch(old, clangVersionOf(old), "22.1.8")
	if err == nil || !strings.Contains(err.Error(), "LLVM_BIN") || !strings.Contains(err.Error(), "clang 18.1.3") || !strings.Contains(err.Error(), "LLVM 22") {
		t.Errorf("clang 18 with a backend of LLVM 22: %v", err)
	}
	if err := llvmMismatch(cur, clangVersionOf(cur), "22.1.8"); err != nil {
		t.Errorf("clang 22 with a backend of LLVM 22: %v", err)
	}
	if err := llvmMismatch(odd, clangVersionOf(odd), "22.1.8"); err != nil {
		t.Errorf("a clang without a version: %v", err)
	}
	// The cached answer follows the clang: a new clang at the same path is read again.
	b := &build{cfg: Config{Root: t.TempDir()}}
	if v := b.clangVersion(old); v != "18.1.3" {
		t.Errorf("clangVersion = %q", v)
	}
	if v := b.clangVersion(old); v != "18.1.3" {
		t.Errorf("clangVersion from the cache = %q", v)
	}
}
