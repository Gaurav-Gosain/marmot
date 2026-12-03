package codegen

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLocFileStockCopy: a lib/src file marked as a stock copy reports the
// stock file's path, so a program built with it is the same as one built
// with the stock file; other overlay files keep their lib/src path.
func TestLocFileStockCopy(t *testing.T) {
	d := t.TempDir()
	real, lib, merged := filepath.Join(d, "goroot"), filepath.Join(d, "lib", "src"), filepath.Join(d, "merged")
	for _, dir := range []string{filepath.Join(real, "src", "p"), filepath.Join(lib, "p"), filepath.Join(merged, "src", "p")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(real, "VERSION"), "go1")
	write(filepath.Join(real, "src", "p", "a.go"), "//go:build !x\n\npackage p\n")
	write(filepath.Join(lib, "p", "a.go"), "// header\n"+stockCopyMark+"\n//go:build !x && !y\n\npackage p\n")
	write(filepath.Join(lib, "p", "b_marmot.go"), "package p\n")
	link := func(target, at string) {
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(real, "VERSION"), filepath.Join(merged, "VERSION"))
	link(filepath.Join(lib, "p", "a.go"), filepath.Join(merged, "src", "p", "a.go"))
	link(filepath.Join(lib, "p", "b_marmot.go"), filepath.Join(merged, "src", "p", "b_marmot.go"))
	p := &Program{opts: Options{MergedGOROOT: merged}}
	realAbs, _ := filepath.EvalSymlinks(real)
	libAbs, _ := filepath.EvalSymlinks(lib)
	if got, want := p.locFile(filepath.Join(merged, "src", "p", "a.go")), filepath.Join(realAbs, "src", "p", "a.go"); got != want {
		t.Errorf("stock copy: %s, want %s", got, want)
	}
	if got, want := p.locFile(filepath.Join(merged, "src", "p", "b_marmot.go")), filepath.Join(libAbs, "p", "b_marmot.go"); got != want {
		t.Errorf("overlay file: %s, want %s", got, want)
	}
}
