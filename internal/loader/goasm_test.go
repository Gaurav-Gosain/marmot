package loader

import (
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestGoasmDarwinFallback: on a target without an importer, MARMOT_GOASM=1
// leaves the package as it is today (no edits, no assembler text) and says
// why, instead of a link error later.
func TestGoasmDarwinFallback(t *testing.T) {
	t.Setenv("MARMOT_GOASM", "1")
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	s := filepath.Join(dir, "f_arm64.s")
	if err := os.WriteFile(s, []byte("#include \"textflag.h\"\nTEXT ·f(SB), NOSPLIT, $0-8\n\tRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setGoasmTarget(strings.TrimSpace(string(out)), "darwin", "arm64")
	tpkg := types.NewPackage("example.com/darwinasm", "darwinasm")
	p := &packages.Package{PkgPath: tpkg.Path(), OtherFiles: []string{s}, Module: &packages.Module{Path: tpkg.Path()}}
	u := goasmFor(p, tpkg)
	if u == nil || u.err == nil || !strings.Contains(u.err.Error(), "darwin/arm64 has no assembly importer") {
		t.Fatalf("darwin/arm64: %+v", u)
	}
	if goasmHas(p, tpkg) {
		t.Error("goasmHas on darwin")
	}
	if got := goasmTexts([]*packages.Package{{PkgPath: p.PkgPath, OtherFiles: p.OtherFiles, Module: p.Module, Types: tpkg}}); len(got) != 0 {
		t.Errorf("assembler text on darwin: %d packages", len(got))
	}
}
