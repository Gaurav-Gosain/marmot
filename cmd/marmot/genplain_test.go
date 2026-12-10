package main

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/deploy/play/playfs"
	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
)

// TestMgoPlainModule copies each .mgo example of the repository into a
// module that does not require marmot, outside the repository, and lowers
// and builds it through every path a user has: marmot gen and then gc
// (go build) and marmot build or run of the output, marmot build or run
// with MARMOT_MGO=1 from the .mgo file, and marmot play -json. A program
// for this machine must print its out.golden on every path. A web program
// (//go:build marmot_web) builds with -target web. Bug class: a path that
// leaves a .mgo file out of the lowering, so that its operators and
// swizzles reach the compiler as written (the type pass loaded web
// programs for the host, and play -json sent .mgo files as Go).
func TestMgoPlainModule(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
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
	backend := true
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		backend = false
	}
	progs, _ := filepath.Glob(filepath.Join(root, "examples", "mgo", "*", "main.mgo"))
	webs, _ := filepath.Glob(filepath.Join(root, "web", "examples", "*", "main.mgo"))
	if len(progs) == 0 || len(webs) == 0 {
		t.Fatalf("found %d .mgo examples and %d .mgo web examples, want some of each", len(progs), len(webs))
	}
	for _, f := range append(progs, webs...) {
		name := filepath.Base(filepath.Dir(f))
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			web := bytes.Contains(src, []byte("//go:build marmot_web"))
			// A C import (cgo): /play has no cgo, and a build reads the
			// cgo file from disk (marmot gen writes it), not the lowering
			// in memory.
			cgo := bytes.Contains(src, []byte(`"c:`))
			var golden []byte
			if !web {
				if golden, err = os.ReadFile(filepath.Join(filepath.Dir(f), "out.golden")); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(t.TempDir(), name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			write := func(n string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", []byte("module play\n\ngo 1.24\n"))
			write("main.mgo", src)
			env := append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=0", "GOFLAGS=-mod=readonly", "MARMOT_MGO=")
			// run returns what the command printed, stdout and stderr in
			// the order it wrote them (the gpu examples name the device on
			// stderr, and out.golden has that line too).
			run := func(what string, env []string, name string, args ...string) []byte {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir, cmd.Env = dir, env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", what, err, out)
				}
				return out
			}
			same := func(what string, got []byte) {
				t.Helper()
				if !web && !bytes.Equal(got, golden) {
					t.Errorf("%s printed\n%s\nwant (out.golden)\n%s", what, got, golden)
				}
			}

			// marmot gen, then gc.
			run("marmot gen", env, bin, "gen", "main.mgo")
			gocmd := append([]string{}, env...)
			if web {
				gocmd = append(gocmd, "GOOS=wasip1", "GOARCH=wasm")
			}
			mf, err := hostmod.ModFile(dir, root, "")
			if err != nil || mf == "" {
				t.Fatalf("no host module file for %s: %v", dir, err)
			}
			gcArgs := []string{"build", "-modfile=" + mf, "-o", filepath.Join(dir, "gc.out")}
			if web {
				gcArgs = append(gcArgs, "-tags=marmot_web")
			}
			run("go build of the marmot gen output", gocmd, "go", append(gcArgs, ".")...)
			if !web {
				same("the gc build of the marmot gen output", run("the gc build", env, filepath.Join(dir, "gc.out")))
			}

			// marmot play -json, from the .mgo file, when /play offers its
			// imports.
			if p := notOffered(t, root, src, web); p != "" || cgo {
				t.Logf("marmot play -json: skipped, /play does not offer %s (or cgo)", p)
			} else {
				playJSONOK(t, bin, dir, env, web)
			}

			if !backend {
				return
			}
			// marmot build or run of the marmot gen output, then from the
			// .mgo file with MARMOT_MGO=1.
			for _, mgoOn := range []bool{false, true} {
				what, e := "marmot of the marmot gen output", env
				if mgoOn {
					what, e = "marmot with MARMOT_MGO=1", append(append([]string{}, env...), "MARMOT_MGO=1")
					if err := os.Remove(filepath.Join(dir, "main.mgo.go")); !cgo && err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					if cgo {
						run("marmot gen for the cgo file on disk", env, bin, "gen", "main.mgo")
					}
				}
				if web {
					out := filepath.Join(dir, "web")
					run(what+" (build -target web)", e, bin, "build", "-target", "web", "-o", out, ".")
					if _, err := os.Stat(filepath.Join(out, "app.wasm")); err != nil {
						t.Errorf("%s: no app.wasm: %v", what, err)
					}
					continue
				}
				same(what, run(what+" (run)", e, bin, "run", "."))
			}
		})
	}
}

// notOffered returns an import of src that /play does not offer, or "".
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

// playJSONOK runs marmot play -json on main.mgo in dir and fails t unless
// the program builds.
func playJSONOK(t *testing.T, bin, dir string, env []string, web bool) {
	t.Helper()
	args := []string{"play", "-json", "-mode", "dev"}
	if web {
		args = append(args, "-target", "web")
	}
	cmd := exec.Command(bin, append(args, "main.mgo")...)
	cmd.Dir, cmd.Env = dir, env
	out, _ := cmd.Output()
	var res struct {
		OK    bool   `json:"ok"`
		Human string `json:"human"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(out, &res); err != nil || !res.OK {
		t.Errorf("marmot play -json main.mgo: ok=%v %v %s\n%s", res.OK, err, res.Error, res.Human)
	}
}
