package mgo

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestExamples lowers each program in examples/mgo, builds the outputs
// with the stock go command and compares what the program prints with
// out.golden.
func TestExamples(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join("..", "..", "examples", "mgo", "*", "main.mgo"))
	if len(dirs) == 0 {
		t.Fatal("no programs in examples/mgo")
	}
	for _, f := range dirs {
		dir := filepath.Dir(f)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			_, outs, err := genDir(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			if testing.Short() {
				return
			}
			tmp := t.TempDir()
			os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/x\n\ngo 1.24\n"), 0o644)
			for _, o := range outs {
				os.WriteFile(filepath.Join(tmp, filepath.Base(o.Name)), o.Src, 0o644)
			}
			cmd := exec.Command("go", "run", ".")
			cmd.Dir, cmd.Env = tmp, goEnv()
			got, err := cmd.CombinedOutput()
			if err != nil {
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatal(err)
				}
			}
			check(t, filepath.Join(dir, "out.golden"), got)
		})
	}
}
