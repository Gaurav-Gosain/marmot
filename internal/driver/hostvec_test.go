package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A native program in a module that does not require marmot imports the
// host package vec, from a .go file and from a .mgo file whose * is the
// matrix product: the load and the .mgo type pass both find vec through
// the root's host module. Bug class: host packages that resolve only for
// one target (before, only wasip1 builds loaded them).
func TestHostPackagesNative(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_MGO", "1")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/hostvec\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport (\n\t\"fmt\"\n\n\t\"github.com/Gaurav-Gosain/marmot/vec\"\n)\n\n"+
		"func main() {\n\tm := vec.Mat4Scale(vec.Vec3{2, 2, 2})\n\tfmt.Println(m.MulVec(vec.Vec4{1, 2, 3, 1}), moved(m))\n}\n")
	write("moved.mgo", "package main\n\nimport \"github.com/Gaurav-Gosain/marmot/vec\"\n\n"+
		"func moved(m vec.Mat4) vec.Vec4 {\n\tt := vec.Mat4Translate(vec.Vec3{1, 0, 0})\n\treturn (t*m*vec.Vec4{1, 1, 1, 1}).xyzw + 1\n}\n")
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	// The host module links the root's host package directories.
	for _, d := range []string{"vec", "web", "workers", "internal"} {
		if err := os.Symlink(filepath.Join(root, d), filepath.Join(r, d)); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	var log bytes.Buffer
	cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Patterns: []string{"."}, Stderr: &log, Verbose: true}
	if _, err := Build(cfg); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	got, err := exec.Command(out).CombinedOutput()
	if want := "[2 4 6 1] [4 3 3 2]\n"; err != nil || string(got) != want {
		t.Fatalf("the program printed %q (%v), want %q\n%s", got, err, want, log.String())
	}
}
