package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestNativeLinker: the linker is the one clang names (-print-prog-name=ld),
// or the one MARMOT_LD picks.
func TestNativeLinker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts as tools")
	}
	dir := t.TempDir()
	ld := filepath.Join(dir, "ld.fake")
	for name, text := range map[string]string{
		"clang":   "#!/bin/sh\nfor a; do case $a in -print-prog-name=ld) echo " + ld + "; exit 0;; esac; done\nexit 1\n",
		"ld.fake": "#!/bin/sh\n",
		"mold":    "#!/bin/sh\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LLVM_BIN", dir)
	t.Setenv("MARMOT_LD", "")
	t.Setenv("MARMOT_CLANG_FREE", "") // the fake clang answers the query
	if p, from := NativeLinker(); p != ld || from != "clang's default" {
		t.Errorf("NativeLinker() = %q, %q; want %q, clang's default", p, from, ld)
	}
	if runtime.GOOS == "darwin" {
		return // MARMOT_LD is for Linux links
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MARMOT_LD", "mold")
	if p, from := NativeLinker(); p != filepath.Join(dir, "mold") || from != "MARMOT_LD=mold" {
		t.Errorf("MARMOT_LD=mold: NativeLinker() = %q, %q; want %q, MARMOT_LD=mold", p, from, filepath.Join(dir, "mold"))
	}
}
