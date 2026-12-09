package mgo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoForRace builds the gc lowering of a go for whose iterations write
// one variable with the race detector: it must report the race. The
// iterations of a go for are goroutines under gc, so the race detector
// checks that they are independent.
func TestGoForRace(t *testing.T) {
	if testing.Short() {
		t.Skip("builds with -race")
	}
	dir := filepath.Join(testdata, "race", "sum")
	_, outs, err := genDir(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	copyGoFiles(t, dir, tmp)
	for _, o := range outs {
		os.WriteFile(filepath.Join(tmp, filepath.Base(o.Name)), o.Src, 0o644)
	}
	args := goRunArgs(t, tmp, outs)
	args = append([]string{args[0], "-race"}, args[1:]...)
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = tmp, append(goEnv(), "CGO_ENABLED=1", "GOMAXPROCS=4")
	got, _ := cmd.CombinedOutput()
	if strings.Contains(string(got), "-race requires cgo") || strings.Contains(string(got), "C compiler") {
		t.Skipf("no race detector here: %s", got)
	}
	if !strings.Contains(string(got), "WARNING: DATA RACE") || !strings.Contains(string(got), "main.mgo:10") {
		t.Fatalf("the race detector did not report the race at main.mgo:10:\n%s", got)
	}
}
