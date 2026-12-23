package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestPclnHomePC runs testdata/pclnhome against the runtime's pc table reader: a program with the
// 257 files that the test needs would not fix their numbers, a table made by hand does.
func TestPclnHomePC(t *testing.T) {
	dir := t.TempDir()
	files, err := filepath.Glob("testdata/pclnhome/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test files (%v)", err)
	}
	for _, src := range append(files, "../../lib/src/runtime/pcln.go") {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(src)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/runtime\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
