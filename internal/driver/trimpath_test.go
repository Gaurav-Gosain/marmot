package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestTrimName(t *testing.T) {
	src := filepath.FromSlash("/m/goroot/src/")
	main := &packages.Package{PkgPath: "example.com/app/cmd/app", Module: &packages.Module{Path: "example.com/app", Dir: filepath.FromSlash("/home/u/app")}}
	dep := &packages.Package{PkgPath: "golang.org/x/text/width", Module: &packages.Module{Path: "golang.org/x/text", Version: "v0.20.0", Dir: filepath.FromSlash("/home/u/go/pkg/mod/golang.org/x/text@v0.20.0")}}
	std := &packages.Package{PkgPath: "runtime"}
	inTree := &packages.Package{PkgPath: "example.com/marmot/bench/cgocall", Dir: filepath.FromSlash("/home/u/marmot/bench/cgocall"), Module: &packages.Module{Path: "example.com/marmot", Dir: filepath.FromSlash("/home/u/marmot")}}
	for _, c := range []struct {
		p    *packages.Package
		file string
		want string
	}{
		{std, "/m/goroot/src/runtime/proc.go", "runtime/proc.go"},
		{main, "/home/u/app/cmd/app/main.go", "example.com/app/cmd/app/main.go"},
		{dep, "/home/u/go/pkg/mod/golang.org/x/text@v0.20.0/width/kind.go", "golang.org/x/text@v0.20.0/width/kind.go"},
		// a file outside its module (generated in a cache): package path and name
		{main, "/home/u/.cache/marmot/cgo/abc/_cgo_gotypes.go", "example.com/app/cmd/app/_cgo_gotypes.go"},
		// cgo's cache in the module of the program (a program in marmot's
		// own tree): not under the module path either
		{inTree, "/home/u/marmot/build/cache/cgo/abc/main.cgo1.go", "example.com/marmot/bench/cgocall/main.cgo1.go"},
		{inTree, "/home/u/marmot/bench/cgocall/main.go", "example.com/marmot/bench/cgocall/main.go"},
	} {
		if got := trimName(src, c.p, filepath.FromSlash(c.file)); got != c.want {
			t.Errorf("trimName(%s) = %s, want %s", c.file, got, c.want)
		}
	}
	// The //line comments of cgo's x.cgo1.go name x.go in the package
	// directory: trimNames names that file too.
	inTree.GoFiles = []string{filepath.FromSlash("/home/u/marmot/build/cache/cgo/abc/main.cgo1.go")}
	names := trimNames("", []*packages.Package{inTree})
	if got, want := names[filepath.FromSlash("/home/u/marmot/bench/cgocall/main.go")], "example.com/marmot/bench/cgocall/main.go"; got != want {
		t.Errorf("trimNames: the source of main.cgo1.go is named %q, want %q", got, want)
	}
}

// A -trimpath build of a program that panics holds no directory of this
// machine (also for a file that only a relative //line comment names):
// not the checkout, the home directory, the program's directory,
// the merged or the real GOROOT, in any mode, for the host, wasip1/wasm and
// a Linux cross build (when ld.lld is there).
func TestTrimPathBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds nine programs")
	}
	root := os.Getenv("MARMOT_ROOT") // a checkout with an installed build (a worktree has none)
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
	dir := t.TempDir()
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	src := filepath.Join(dir, "prog")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/trim\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() {\n\txs := []int{1, 2}\n\tfor i := 0; i <= len(xs); i++ {\n\t\tfmt.Println(at(xs, i))\n\t}\n}\n",
		// generated code whose //line comment names a relative file (as
		// marmot gen names main.mgo): go/scanner makes the name absolute,
		// so without the fix the pc table names the program's directory
		"gen.go": "package main\n\n//go:noinline\nfunc at(xs []int, i int) int {\n//line main.mgo:5\n\treturn xs[i]\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	private := []string{root, src, dir}
	if h, err := os.UserHomeDir(); err == nil && h != "" && h != "/" {
		private = append(private, h)
	}
	if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
		if g := strings.TrimSpace(string(out)); g != "" {
			private = append(private, g)
			if r, err := filepath.EvalSymlinks(g); err == nil {
				private = append(private, r)
			}
		}
	}
	targets := []string{"", "wasip1/wasm"}
	if ldLLD() != "" {
		targets = append(targets, "linux/amd64")
	}
	for _, target := range targets {
		for _, mode := range []string{"dev", "O2", "release"} {
			name := strings.ReplaceAll(target, "/", "-") + "-" + mode
			if target == "" {
				name = runtime.GOOS + "-" + runtime.GOARCH + "-" + mode
			}
			t.Run(name, func(t *testing.T) {
				out := filepath.Join(dir, name)
				cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
					Target: target, Patterns: []string{"."}, Stderr: os.Stderr, TrimPath: true}
				switch mode {
				case "O2":
					cfg.OptSet = true
				case "release":
					cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
				}
				if target == "wasip1/wasm" {
					// A wasm module has no pc table and, by default, no DWARF:
					// keep the DWARF, the part that names files, so that the
					// checks below see every file name the build records.
					t.Setenv("MARMOT_WASM_DWARF", "1")
				}
				if _, err := Build(cfg); err != nil {
					t.Fatal(err)
				}
				// a cross build without the target's sysroot writes a directory to link on
				// the target (objects, the runtime library, link.sh): check all of it
				var data []byte
				err := filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, err := os.ReadFile(p)
					data = append(data, b...)
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range private {
					if i := bytes.Index(data, []byte(p)); i >= 0 {
						end := min(len(data), i+len(p)+40)
						t.Errorf("output holds %s: %q", p, data[i:end])
					}
				}
				if !bytes.Contains(data, []byte("example.com/trim")) {
					t.Errorf("no example.com/trim in the output: the pc table names the program's file by its module path")
				}
				// the pc table keeps a file's directory and name apart; a
				// wasm -release build can inline at (wasm-opt does not keep
				// go:noinline), and then no position names main.mgo
				if !(target == "wasip1/wasm" && mode == "release") && !bytes.Contains(data, []byte("main.mgo")) {
					t.Errorf("no main.mgo in the output: the pc table does not name the //line file")
				}
				if target != "" {
					return
				}
				// the traceback names the file as -trimpath recorded it
				cmd := exec.Command(out)
				cmd.Env = append(os.Environ(), "MARMOT_OUTPUT=plain")
				msg, _ := cmd.CombinedOutput()
				for _, want := range []string{"\texample.com/trim/main.mgo:5", "\texample.com/trim/main.go:"} {
					if !bytes.Contains(msg, []byte(want)) {
						t.Errorf("traceback does not name %s:\n%s", strings.TrimSpace(want), msg)
					}
				}
			})
		}
	}
}

// A -trimpath build of a cgo program holds no directory of this machine
// and does not depend on where the program is: the same program in two
// directories gives the same executable. cgo's //line comments name the
// source file by its absolute path, cgo's files are in build/cache/cgo,
// whose key changes with each marmot build, and C's __FILE__ named the
// whole path (go build -trimpath gives where.c).
func TestTrimPathCgo(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a cgo program twice")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command (cgo)")
	}
	// Tier 1 replaces dev objects with -O 2 ones in the background, so two dev builds a few
	// seconds apart can link different objects (1233864 against 1039632 bytes with it on):
	// the comparison is of where the program is, not of when it was built.
	t.Setenv("MARMOT_TIER1", "0")
	dir := t.TempDir()
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	files := map[string]string{
		"go.mod":  "module example.com/trimcgo\n\ngo 1.24\n",
		"main.go": "package main\n\n/*\n#include \"where.h\"\n*/\nimport \"C\"\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(C.GoString(C.where()), int(C.add(2, 3)))\n\tvar m map[string]int\n\tm[\"x\"] = 1\n}\n",
		"where.h": "const char *where(void);\nint add(int, int);\n",
		"where.c": "#include \"where.h\"\nconst char *where(void) { return __FILE__; }\nint add(int a, int b) { return a + b; }\n",
	}
	private := []string{root, dir, "build/cache"}
	if h, err := os.UserHomeDir(); err == nil && h != "" && h != "/" {
		private = append(private, h)
	}
	exes := map[string][][]byte{}
	for _, name := range []string{"one", "two"} {
		src := filepath.Join(dir, name, "app")
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		for f, text := range files {
			if err := os.WriteFile(filepath.Join(src, f), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, mode := range []string{"dev", "release"} {
			out := filepath.Join(dir, name+"-"+mode)
			cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
				Patterns: []string{"."}, Stderr: os.Stderr, TrimPath: true}
			if mode == "release" {
				// A -release build links cgo's C as bitcode with the program.
				cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
			}
			if _, err := Build(cfg); err != nil {
				t.Fatalf("%s %s: %v", name, mode, err)
			}
			checkTrimCgo(t, name+" "+mode, out, private)
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			exes[mode] = append(exes[mode], data)
		}
	}
	for mode, e := range exes {
		if !bytes.Equal(e[0], e[1]) {
			t.Errorf("%s: the program in two directories gives two executables (%d and %d bytes)", mode, len(e[0]), len(e[1]))
		}
	}
}

// checkTrimCgo checks the executable out of TestTrimPathCgo: no private
// path, __FILE__ as go build -trimpath gives it, and the traceback's name
// of main.go.
func checkTrimCgo(t *testing.T, name, out string, private []string) {
	t.Helper()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range private {
		if i := bytes.Index(data, []byte(p)); i >= 0 {
			t.Errorf("%s: output holds %s: %q", name, p, data[max(0, i-40):min(len(data), i+len(p)+40)])
		}
	}
	cmd := exec.Command(out)
	cmd.Env = append(os.Environ(), "MARMOT_OUTPUT=plain")
	msg, _ := cmd.CombinedOutput()
	if !bytes.HasPrefix(msg, []byte("where.c 5\n")) {
		t.Errorf("%s: __FILE__ is not where.c (as go build -trimpath gives):\n%s", name, msg)
	}
	if !bytes.Contains(msg, []byte("\texample.com/trimcgo/main.go:")) {
		t.Errorf("%s: traceback does not name example.com/trimcgo/main.go:\n%s", name, msg)
	}
}
