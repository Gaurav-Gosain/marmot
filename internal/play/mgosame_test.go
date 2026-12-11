package play

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestMgoHostServiceSame lowers each .mgo example of the repository on the host, as marmot
// gen does, and as the compile service of /play does. The Go must be the same, byte for byte.
// Bug class: two lowering paths that disagree. cmd/marmot-play's TestMgoPageSame checks the
// page's path (marmot-play.wasm).
func TestMgoHostServiceSame(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages and runs marmot gen")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	bin := os.Getenv("MARMOT_BIN")
	if bin == "" {
		bin = filepath.Join(root, "build", "bin", "marmot")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("no marmot binary (build/bin/marmot or MARMOT_BIN)")
	}
	progs, _ := filepath.Glob(filepath.Join(root, "examples", "mgo", "*", "main.mgo"))
	webs, _ := filepath.Glob(filepath.Join(root, "web", "examples", "*", "main.mgo"))
	if len(progs) == 0 || len(webs) == 0 {
		t.Fatalf("found %d .mgo examples and %d .mgo web examples, want some of each", len(progs), len(webs))
	}
	for _, f := range append(progs, webs...) {
		t.Run(filepath.Base(filepath.Dir(f)), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(src, []byte("import \"C\"")) {
				t.Skip("cgo: /play has no cgo")
			}
			web := bytes.Contains(src, []byte("//go:build marmot_web"))

			// The host: marmot gen in a module that does not require marmot.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module play\n\ngo 1.24\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, mgoName), src, 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "gen", mgoName)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=0", "MARMOT_MGO=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("marmot gen: %v\n%s", err, out)
			}
			host, err := os.ReadFile(filepath.Join(dir, mgo.OutputName(mgoName)))
			if err != nil {
				t.Fatal(err)
			}
			host = bytes.ReplaceAll(host, []byte(dir+string(filepath.Separator)), nil)

			outs, err := mgo.Gen([]mgo.File{{Name: mgoName, Src: src}}, typesArity(root, src, false, web, ""))
			if err != nil || len(outs) != 1 {
				t.Fatalf("the compile service: lowering failed: %v", err)
			}
			// marmot gen writes the header line: compare what follows it.
			h := []byte(mgo.Header(mgoName))
			service := bytes.TrimPrefix(outs[0].Src, h)
			if host := bytes.TrimPrefix(host, h); !bytes.Equal(host, service) {
				t.Errorf("the compile service lowers the program to other Go than marmot gen:\n%s", firstDiff(host, service))
			}
		})
	}
}

// firstDiff shows the first line where a and b differ.
func firstDiff(a, b []byte) string {
	al, bl := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := range max(len(al), len(bl)) {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return "line " + strconv.Itoa(i+1) + ":\n  marmot gen: " + x + "\n  /play:      " + y
		}
	}
	return "(no line differs)"
}
