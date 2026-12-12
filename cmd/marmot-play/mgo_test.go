package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/deploy/play/playfs"
	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestMgoPageSame lowers each .mgo example of the repository as /play does in the page and as
// marmot gen does on the host. The page's side is marmot-play.wasm (MARMOT_PLAY_WASM) under
// node, with the playground's file system (MARMOT_PLAY_FS: the tar of deploy/play/bundle), in
// a new workspace each time, as after the page loads. The Go of the page's "go" stage must be
// the Go of marmot gen without its //line comments, byte for byte. Bug class: two lowering
// paths that disagree. The page's type pass loaded the imports before the compile wrote the
// go.mod that maps the host packages, so vec did not load. Without its types the lowering left
// the operators as written, and the compile failed on them ("operator + not defined on
// vec.Vec4").
func TestMgoPageSame(t *testing.T) {
	wasm, fsTar := os.Getenv("MARMOT_PLAY_WASM"), os.Getenv("MARMOT_PLAY_FS")
	if wasm == "" || fsTar == "" {
		t.Skip("needs MARMOT_PLAY_WASM (marmot-play.wasm) and MARMOT_PLAY_FS (the bundle's tar)")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("needs node")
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
	fs := t.TempDir()
	untar(t, fsTar, fs)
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
			if bytes.Contains(src, []byte(`"c:`)) {
				t.Skip("a C import: /play has no cgo")
			}
			web := bytes.Contains(src, []byte("//go:build marmot_web"))
			if p := notOffered(t, root, src, web); p != "" {
				t.Skipf("/play does not offer %s", p)
			}
			host := hostGen(t, bin, root, src)

			// The page: a new workspace, as after the page loads.
			for _, d := range []string{"tmp", "play"} {
				if err := os.RemoveAll(filepath.Join(fs, d)); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(fs, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(fs, "play", "main.mgo"), src, 0o644); err != nil {
				t.Fatal(err)
			}
			args := []string{"--no-warnings", filepath.Join(root, "tests", "wasm", "run.mjs"), "--dir", fs + ":/", wasm, "-lang", "mgo", "-stages", "ssa"}
			if web {
				args = append(args, "-target", "web")
			}
			cmd := exec.Command("node", append(args, "/play/main.mgo")...)
			cmd.Env = []string{"HOME=/tmp", "PWD=/play", "TMPDIR=/tmp", "MARMOT_ROOT=/root", "MARMOT_MERGED_GOROOT=/goroot", "PATH=" + os.Getenv("PATH")}
			// The reply goes to a file, not a pipe: node's WASI host can find a pipe
			// non-blocking, and a large reply was cut when the reader was slow.
			reply := filepath.Join(t.TempDir(), "reply.json")
			rf, err := os.Create(reply)
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = rf, &stderr
			runErr := cmd.Run()
			rf.Close()
			out, err := os.ReadFile(reply)
			if err != nil {
				t.Fatal(err)
			}
			if runErr != nil {
				t.Logf("node: %v\n%s", runErr, stderr.Bytes())
			}
			var res struct {
				OK          bool
				Stages      map[string]struct{ Text string }
				Diagnostics []struct {
					Code, Message string
					Line          int
				}
			}
			if err := json.Unmarshal(lastLine(out), &res); err != nil {
				t.Fatalf("marmot-play.wasm: %v\n%s", err, out)
			}
			page, ok := res.Stages["go"]
			if !ok {
				t.Fatalf("marmot-play.wasm has no go stage (ok %v): %+v", res.OK, res.Diagnostics)
			}
			if !bytes.Equal(host, []byte(page.Text)) {
				t.Errorf("the page lowers the program to other Go than marmot gen:\n%s", firstDiff(host, []byte(page.Text)))
			}
		})
	}
}

// notOffered is the first host package that src imports and /play does not offer to a
// program for the console (web: for a web page), or "".
func notOffered(t *testing.T, root string, src []byte, web bool) string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "main.mgo", src, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	host, err := playfs.HostPackages(root, web)
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, p := range host {
		offered[hostmod.Module+"/"+p] = true
	}
	for _, is := range f.Imports {
		p, _ := strconv.Unquote(is.Path.Value)
		if strings.HasPrefix(p, hostmod.Module+"/") && !offered[p] {
			return p
		}
	}
	return ""
}

var lineComment = regexp.MustCompile(`(?m)^//line [^\n]*\n|/\*line [^*]*\*/`)

// hostGen is the output of marmot gen for src as main.mgo in a module that does not require
// marmot, without its //line comments: the Go of the page's go stage.
func hostGen(t *testing.T, bin, root string, src []byte) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module play\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.mgo"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "gen", "main.mgo")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=0", "MARMOT_MGO=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("marmot gen: %v\n%s", err, out)
	}
	out, err := os.ReadFile(filepath.Join(dir, mgo.OutputName("main.mgo")))
	if err != nil {
		t.Fatal(err)
	}
	out = bytes.ReplaceAll(out, []byte(dir+string(filepath.Separator)), nil)
	return lineComment.ReplaceAll(out, nil)
}

func untar(t *testing.T, name, dst string) {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dst, filepath.FromSlash(strings.TrimPrefix(h.Name, "/")))
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(p, 0o755)
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
				var b []byte
				if b, err = io.ReadAll(tr); err == nil {
					err = os.WriteFile(p, b, 0o644)
				}
				if err == nil {
					err = os.Chtimes(p, h.ModTime, h.ModTime)
				}
			}
		case tar.TypeSymlink:
			err = os.Symlink(h.Linkname, p)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func lastLine(b []byte) []byte {
	ls := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	return ls[len(ls)-1]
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
			return "line " + strconv.Itoa(i+1) + ":\n  marmot gen: " + x + "\n  the page:   " + y
		}
	}
	return "(no line differs)"
}
