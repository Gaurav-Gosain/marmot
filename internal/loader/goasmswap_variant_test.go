package loader

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestGoasmSwapTestVariant: with MARMOT_GOASM=1 a package whose assembly
// side imports a package its pure Go fallback does not (huff0 and
// internal/cpuinfo, blake2b and x/sys/cpu) loads under marmot test: the
// import gets its package and edge before the type check, in both variants
// of the package, and it is no root (no test main of its own).
func TestGoasmSwapTestVariant(t *testing.T) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("the assembly importer runs on linux/amd64 and linux/arm64")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	t.Setenv("MARMOT_GOASM", "1")
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module sv\n\ngo 1.24\n")
	write("q/q.go", "package q\n\nfunc Three() int { return 3 }\n")
	write("p/p_generic.go", "//go:build purego || !(amd64 || arm64)\n\npackage p\n\nfunc Add(a, b int64) int64 { return a + b }\n\nfunc K() int { return 3 }\n")
	write("p/p_asm.go", "//go:build !purego && (amd64 || arm64)\n\npackage p\n\nimport \"sv/q\"\n\n//go:noescape\nfunc Add(a, b int64) int64\n\nfunc K() int { return q.Three() }\n")
	write("p/add_amd64.s", "//go:build !purego\n\n#include \"textflag.h\"\n\nTEXT ·Add(SB), NOSPLIT, $0-24\n\tMOVQ a+0(FP), AX\n\tADDQ b+8(FP), AX\n\tMOVQ AX, ret+16(FP)\n\tRET\n")
	write("p/add_arm64.s", "//go:build !purego\n\n#include \"textflag.h\"\n\nTEXT ·Add(SB), NOSPLIT, $0-24\n\tMOVD a+0(FP), R0\n\tMOVD b+8(FP), R1\n\tADD R1, R0\n\tMOVD R0, ret+16(FP)\n\tRET\n")
	write("p/p_test.go", "package p\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 || K() != 3 {\n\t\tt.Fatal(Add(2, 3), K())\n\t}\n}\n")
	for _, incr := range []bool{true, false} {
		lp, err := Load(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"./p"}, Tests: true,
			Incremental: incr, CacheDir: t.TempDir()})
		if err != nil {
			t.Fatalf("incremental %v: %v", incr, err)
		}
		var ids []string
		for _, p := range lp.Packages {
			ids = append(ids, p.ID)
			if strings.HasPrefix(p.ID, "sv/q") {
				t.Errorf("incremental %v: %s is a root", incr, p.ID)
			}
		}
		variants := 0
		listed := false
		for _, p := range lp.All {
			if p.ID == "sv/q" {
				listed = true
			}
			if p.PkgPath == "sv/p" {
				variants++
				if p.Imports["sv/q"] == nil {
					t.Errorf("incremental %v: %s has no edge to sv/q", incr, p.ID)
				}
			}
		}
		if !listed || variants == 0 {
			t.Errorf("incremental %v: sv/q listed %v, %d variants of sv/p (roots %v)", incr, listed, variants, ids)
		}
		if len(lp.GoAsm["sv/p"]) == 0 {
			t.Errorf("incremental %v: no assembler text for sv/p", incr)
		}
	}
}
