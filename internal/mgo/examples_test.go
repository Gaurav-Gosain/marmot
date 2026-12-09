package mgo

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestExamples lowers each program in examples/mgo, builds the outputs
// with the stock go command and compares what the program prints with
// out.golden. An example with a plain directory also has a hand-written
// Go twin, which must print the same out.golden.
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
			golden := filepath.Join(dir, "out.golden")
			var srcs [][]byte
			var names []string
			for _, o := range outs {
				names, srcs = append(names, filepath.Base(o.Name)), append(srcs, o.Src)
			}
			check(t, golden, runModule(t, dir, names, srcs))
			plain := filepath.Join(dir, "plain", "main.go")
			if src, err := os.ReadFile(plain); err == nil {
				t.Run("plain", func(t *testing.T) {
					check(t, golden, runModule(t, filepath.Dir(plain), []string{"main.go"}, [][]byte{src}))
				})
			}
		})
	}
}

// runModule writes the files into a new module and returns what go run
// prints. A program that imports package vec gets a copy of it as its own
// module.
func runModule(t *testing.T, from string, names []string, srcs [][]byte) []byte {
	t.Helper()
	tmp := t.TempDir()
	mod := "module example.com/x\n\ngo 1.24\n"
	if usesVec(t, from) {
		copyVec(t, filepath.Join(tmp, "vec"))
		mod += "\nrequire " + vecPath + " v0.0.0\n\nreplace " + vecPath + " => ./vec\n"
	}
	os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(mod), 0o644)
	var outs []Output
	for i, n := range names {
		os.WriteFile(filepath.Join(tmp, n), srcs[i], 0o644)
		outs = append(outs, Output{Name: n, Src: srcs[i]})
	}
	cmd := exec.Command("go", goRunArgs(t, tmp, outs)...)
	cmd.Dir, cmd.Env = tmp, goEnv()
	got, err := cmd.CombinedOutput()
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	return got
}

// TestVecExample lowers the .mgo examples of package vec and runs them
// with go test, so their Output comments hold under gc.
func TestVecExample(t *testing.T) {
	_, outs, err := genDir(t, filepath.Join("..", "..", "vec"))
	if err != nil {
		t.Fatal(err)
	}
	if testing.Short() {
		return
	}
	tmp := t.TempDir()
	copyVec(t, tmp)
	for _, o := range outs {
		os.WriteFile(filepath.Join(tmp, filepath.Base(o.Name)), o.Src, 0o644)
	}
	cmd := exec.Command("go", "test", "-count=1", "-run", "^Example", ".")
	cmd.Dir, cmd.Env = tmp, goEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
