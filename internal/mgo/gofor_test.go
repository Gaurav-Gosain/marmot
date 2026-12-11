package mgo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoForRace builds the gc lowering of programs with the race detector.
// The iterations of a go for are goroutines under gc, and package gpu runs
// every thread of a kernel on a goroutine of its own in a -race build, so
// the race detector checks that they are independent: it must report the
// seeded races (sum: go for iterations; kernelblock: threads of one block;
// kernelgrid: blocks) at their lines, and nothing in the clean kernel
// examples.
func TestGoForRace(t *testing.T) {
	if testing.Short() {
		t.Skip("builds with -race")
	}
	for _, c := range []struct{ dir, at string }{
		{filepath.Join(testdata, "race", "sum"), "main.mgo:10"},
		{filepath.Join(testdata, "race", "kernelblock"), "main.mgo:14"},
		{filepath.Join(testdata, "race", "kernelgrid"), "main.mgo:14"},
		{filepath.Join("..", "..", "examples", "mgo", "kernel"), ""},
		{filepath.Join("..", "..", "examples", "mgo", "gpumatmul"), ""},
	} {
		t.Run(filepath.Base(c.dir), func(t *testing.T) {
			got := raceRun(t, c.dir)
			race := strings.Contains(got, "WARNING: DATA RACE")
			switch {
			case c.at == "" && race:
				t.Fatalf("the race detector reported a race in a clean program:\n%s", got)
			case c.at != "" && (!race || !strings.Contains(got, c.at)):
				t.Fatalf("the race detector did not report the race at %s:\n%s", c.at, got)
			}
		})
	}
}

// raceRun lowers the program in dir, runs it with go run -race and returns
// what it printed. It skips the test where the race detector is missing.
func raceRun(t *testing.T, dir string) string {
	t.Helper()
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
	return string(got)
}
