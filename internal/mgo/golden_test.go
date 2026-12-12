package mgo

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// testdata is tests/mgo at the repository root.
var testdata = filepath.Join("..", "..", "tests", "mgo")

// goEnv is the environment of the go command in tests.
func goEnv() []string { return append(os.Environ(), "GOFLAGS=", "GOWORK=off") }

// genDir lowers the .mgo files of one test program, with the type pass.
func genDir(t *testing.T, dir string) ([]File, []Output, error) {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	names, _ := filepath.Glob(filepath.Join(abs, "*"+Ext))
	var files []File
	for _, n := range names {
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, File{Name: n, Src: src})
	}
	if len(files) == 0 {
		t.Fatalf("%s: no .mgo files", dir)
	}
	outs, err := Gen(files, PackagesArity(abs, goEnv(), files))
	return files, outs, err
}

// TestGolden lowers each program in tests/mgo/run and compares the output
// with NAME.go.golden. Then it builds the outputs with the stock go
// command and compares what the program prints with out.golden: the
// lowering is plain Go that gc builds.
func TestGolden(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join(testdata, "run", "*"))
	if len(dirs) == 0 {
		t.Fatal("no programs in tests/mgo/run")
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			files, outs, err := genDir(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			for i, o := range outs {
				checkMap(t, files[i].Src, o)
				golden := strings.TrimSuffix(o.Name, ".go") + ".go.golden"
				golden = filepath.Join(dir, filepath.Base(golden))
				check(t, golden, o.Src)
			}
			if testing.Short() {
				return
			}
			tmp := t.TempDir()
			copyGoFiles(t, dir, tmp)
			for _, o := range outs {
				os.WriteFile(filepath.Join(tmp, filepath.Base(o.Name)), o.Src, 0o644)
			}
			cmd := exec.Command("go", goRunArgs(t, tmp, outs)...)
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

// TestErrors lowers each file in tests/mgo/errors and compares the errors
// with NAME.err.golden: each error points into the .mgo file.
func TestErrors(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join(testdata, "errors", "*"))
	if len(dirs) == 0 {
		t.Fatal("no files in tests/mgo/errors")
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			_, _, err := genDir(t, dir)
			if err == nil {
				t.Fatal("no error")
			}
			abs, _ := filepath.Abs(dir)
			var b strings.Builder
			if el, ok := err.(ErrorList); ok {
				for _, e := range el {
					rel, _ := filepath.Rel(abs, e.File)
					b.WriteString(rel + ":" + itoa(e.Line) + ":" + itoa(e.Col) + ": [" + e.Code + "] " + e.Msg + "\n")
				}
			} else {
				b.WriteString(strings.ReplaceAll(err.Error(), abs+string(filepath.Separator), "") + "\n")
			}
			check(t, filepath.Join(dir, "err.golden"), []byte(b.String()))
		})
	}
}

// TestArrayUndefined lowers a file with an undefined name under an array
// operator: gen reports no error of its own (no M0424), and the build of
// the output reports the undefined name, as for any Go file.
func TestArrayUndefined(t *testing.T) {
	_, outs, err := genDir(t, filepath.Join(testdata, "undef"))
	if err != nil {
		t.Fatalf("gen: %v", err)
	}
	if len(outs) != 1 || !bytes.Contains(outs[0].Src, []byte("undefinedX")) {
		t.Fatalf("output lost the undefined name:\n%s", outs[0].Src)
	}
	if testing.Short() {
		return
	}
	tmp := t.TempDir()
	copyGoFiles(t, filepath.Join(testdata, "undef"), tmp)
	os.WriteFile(filepath.Join(tmp, "main.go"), outs[0].Src, 0o644)
	// Build it the way TestGolden runs its programs, with vet for run.
	args := goRunArgs(t, tmp, outs)
	args[0] = "vet"
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = tmp, goEnv()
	got, _ := cmd.CombinedOutput()
	if !bytes.Contains(got, []byte("undefined: undefinedX")) {
		t.Fatalf("build output does not name the undefined name:\n%s", got)
	}
}

// checkMap checks the source map of an output: every byte outside an
// edit maps to the same byte of the output, and back.
func checkMap(t *testing.T, src []byte, o Output) {
	t.Helper()
	in := func(off int) bool {
		for _, s := range o.Map.Spans {
			if off >= s.O0 && off < s.O1 {
				return true
			}
		}
		return false
	}
	for off := range src {
		if in(off) {
			continue
		}
		g := o.Map.ToGo(off)
		if g >= len(o.Src) || o.Src[g] != src[off] {
			t.Fatalf("%s: offset %d maps to %d, a different byte", o.Name, off, g)
		}
		if back := o.Map.ToMgo(g); back != off {
			t.Fatalf("%s: offset %d maps to %d and back to %d", o.Name, off, g, back)
		}
	}
}

func itoa(i int) string {
	var b [20]byte
	n := len(b)
	for {
		n--
		b[n] = byte('0' + i%10)
		if i /= 10; i == 0 {
			return string(b[n:])
		}
	}
}

// goRunArgs is the go command line that runs the program in dir. When an
// output imports the support package, the go command finds it in the host
// module of this marmot tree.
func goRunArgs(t *testing.T, dir string, outs []Output) []string {
	t.Helper()
	for _, o := range outs {
		if bytes.Contains(o.Src, []byte(strconv.Quote(SupportPath))) || bytes.Contains(o.Src, []byte(strconv.Quote(GPUPath))) {
			root, err := filepath.Abs(filepath.Join("..", ".."))
			if err != nil {
				t.Fatal(err)
			}
			mf, err := hostmod.ModFile(dir, root, "")
			if err != nil || mf == "" {
				t.Fatalf("host module: %q, %v", mf, err)
			}
			return []string{"run", "-modfile=" + mf, "."}
		}
	}
	return []string{"run", "."}
}

func copyGoFiles(t *testing.T, from, to string) {
	t.Helper()
	ents, _ := os.ReadDir(from)
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".go") || n == "go.mod" {
			b, _ := os.ReadFile(filepath.Join(from, n))
			os.WriteFile(filepath.Join(to, n), b, 0o644)
		}
	}
	if _, err := os.Stat(filepath.Join(to, "go.mod")); err != nil {
		mod := "module example.com/mgotest\n\ngo 1.24\n"
		if usesVec(t, from) {
			// Package vec, as a module of its own next to the program, so
			// that the stock go command builds the program offline.
			copyVec(t, filepath.Join(to, "vec"))
			mod += "\nrequire " + vecPath + " v0.0.0\n\nreplace " + vecPath + " => ./vec\n"
		}
		os.WriteFile(filepath.Join(to, "go.mod"), []byte(mod), 0o644)
	}
}

// usesVec reports whether a .mgo or .go file in dir imports package vec.
func usesVec(t *testing.T, dir string) bool {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if strings.Contains(string(b), strconv.Quote(vecPath)) {
			return true
		}
	}
	return false
}

func copyVec(t *testing.T, to string) {
	t.Helper()
	from := filepath.Join("..", "..", "vec")
	ents, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(to, 0o755)
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			b, _ := os.ReadFile(filepath.Join(from, n))
			os.WriteFile(filepath.Join(to, n), b, 0o644)
		}
	}
	os.WriteFile(filepath.Join(to, "go.mod"), []byte("module "+vecPath+"\n\ngo 1.24\n"), 0o644)
}

func check(t *testing.T, golden string, got []byte) {
	t.Helper()
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", golden, got, want)
	}
}
