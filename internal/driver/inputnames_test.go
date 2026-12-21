package driver

import (
	"os"
	"path/filepath"
	"testing"
)

// TestInputNames: the backend's time limit line names the module and its
// size instead of the input file; other lines and unknown paths stay.
func TestInputNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ab12.mlir")
	if err := os.WriteFile(p, make([]byte, 3<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	out := "marmot-backend: time limit exceeded: 340 s of user CPU > 327 s while compiling " + p + "\n" +
		"marmot-backend: set MARMOT_MAX_SECONDS to raise the limit (now 327 s, scaled by the input size), or to 0 to remove it.\n" +
		"marmot-backend: time limit exceeded: 9 s of user CPU > 8 s while compiling /other.mlir"
	got := inputNames(out, map[string]string{p: "example.com/app"})
	want := "marmot-backend: time limit exceeded: 340 s of user CPU > 327 s while compiling example.com/app (3 MiB)\n" +
		"marmot-backend: set MARMOT_MAX_SECONDS to raise the limit (now 327 s, scaled by the input size), or to 0 to remove it.\n" +
		"marmot-backend: time limit exceeded: 9 s of user CPU > 8 s while compiling /other.mlir"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	small := filepath.Join(t.TempDir(), "cd34.mlir")
	if err := os.WriteFile(small, make([]byte, 5000), 0o644); err != nil {
		t.Fatal(err)
	}
	line := "marmot-backend: time limit exceeded: 1.2 s of user CPU > 1 s while compiling " + small
	if got := inputNames(line, map[string]string{small: "marmot:main"}); got != "marmot-backend: time limit exceeded: 1.2 s of user CPU > 1 s while compiling marmot:main (5 KiB)" {
		t.Errorf("small module: got %q", got)
	}
	if s := "no limit here " + p; inputNames(s, map[string]string{p: "x"}) != s {
		t.Error("a line without the time limit changed")
	}
}
