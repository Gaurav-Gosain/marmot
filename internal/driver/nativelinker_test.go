package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestNativeLinker: the linker is ld.lld when one is found, the one clang
// names (-print-prog-name=ld) when none is or MARMOT_LD=bfd, or the one
// MARMOT_LD picks.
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
	want := "clang's default"
	if runtime.GOOS != "darwin" {
		want = "clang's default: no ld.lld found"
		if !linkerFallback() {
			t.Error("linkerFallback() = false without an ld.lld")
		}
	}
	if p, from := NativeLinker(); p != ld || from != want {
		t.Errorf("NativeLinker() = %q, %q; want %q, %s", p, from, ld, want)
	}
	if runtime.GOOS == "darwin" {
		return // MARMOT_LD is for Linux links
	}
	noLLD := linkerStamp()
	lld := filepath.Join(dir, "ld.lld")
	if err := os.WriteFile(lld, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, from := NativeLinker(); p != lld || from != "the default" || linkerFallback() {
		t.Errorf("with ld.lld: NativeLinker() = %q, %q, fallback %v; want %q, the default, false", p, from, linkerFallback(), lld)
	}
	if linkerStamp() == noLLD {
		t.Errorf("linkerStamp() is %s with and without an ld.lld", noLLD)
	}
	t.Setenv("MARMOT_LD", "bfd")
	if p, from := NativeLinker(); p != ld || from != "clang's default" || linkerFallback() {
		t.Errorf("MARMOT_LD=bfd: NativeLinker() = %q, %q, fallback %v; want %q, clang's default, false", p, from, linkerFallback(), ld)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MARMOT_LD", "mold")
	if p, from := NativeLinker(); p != filepath.Join(dir, "mold") || from != "MARMOT_LD=mold" {
		t.Errorf("MARMOT_LD=mold: NativeLinker() = %q, %q; want %q, MARMOT_LD=mold", p, from, filepath.Join(dir, "mold"))
	}
}
