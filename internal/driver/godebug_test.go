package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"golang.org/x/tools/go/packages"
)

// The default GODEBUG follows the go command: the module's go line, the
// godebug lines of go.mod and the //go:debug lines of the main package. A
// module on the current go version with neither has the empty default, and
// go list does not run for it.
func TestDefaultGODEBUG(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	goroot := t.TempDir() // goVersion reads the toolchain version from here
	if err := os.MkdirAll(filepath.Join(goroot, "src", "runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goroot, "src", "runtime", "extern.go"), []byte("package runtime\n\nvar buildVersion = \"go1.27.4\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, goLine, modExtra, directive string
		want                              string // "" or a setting the default must hold
		mayHave                           bool
	}{
		{"current", "1.27", "", "", "", false},
		{"old go line", "1.20", "", "", "panicnil=1", true},
		{"go.mod godebug", "1.27", "\ngodebug panicnil=1\n", "", "panicnil=1", true},
		{"go:debug", "1.27", "", "//go:debug panicnil=1\n\n", "panicnil=1", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			gomod := filepath.Join(dir, "go.mod")
			if err := os.WriteFile(gomod, []byte("module example.com/gd\n\ngo "+c.goLine+"\n"+c.modExtra), 0o644); err != nil {
				t.Fatal(err)
			}
			main := filepath.Join(dir, "main.go")
			if err := os.WriteFile(main, []byte(c.directive+"package main\n\nfunc main() {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			p := &packages.Package{Name: "main", PkgPath: "example.com/gd", GoFiles: []string{main},
				Module: &packages.Module{Path: "example.com/gd", Main: true, Dir: dir, GoMod: gomod, GoVersion: c.goLine}}
			if got := mayHaveGODEBUG(p, "go1.27.4"); got != c.mayHave {
				t.Errorf("mayHaveGODEBUG = %v, want %v", got, c.mayHave)
			}
			b := &build{cfg: Config{Dir: dir, Patterns: []string{"."}, Emit: "exe"}, goos: runtime.GOOS, goarch: runtime.GOARCH}
			got := b.defaultGODEBUG(&loader.Program{Packages: []*packages.Package{p}, GOROOT: goroot})
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(","+got+",", ","+c.want+",") {
				t.Errorf("defaultGODEBUG = %q, want %q", got, c.want)
			}
			// The build info names it where the go command does: after -trimpath, before CGO_ENABLED.
			b.godebugDefault = got
			text := b.buildInfoText(&loader.Program{Packages: []*packages.Package{p}, All: []*packages.Package{p}, GOROOT: goroot})
			i, j := strings.Index(text, "build\tDefaultGODEBUG="), strings.Index(text, "build\tCGO_ENABLED=")
			switch {
			case got == "" && i >= 0:
				t.Errorf("build info has DefaultGODEBUG for an empty default:\n%s", text)
			case got != "" && (i < 0 || j < i):
				t.Errorf("build info: DefaultGODEBUG missing or after CGO_ENABLED:\n%s", text)
			}
		})
	}
}

// A test binary gets the default of its generated main package, as go test
// sets it: an old go line gives panicnil=1 to the tests of a library
// (testify's go.mod says go 1.17, and its TestDidPanic needs the old
// recover(nil) behavior).
func TestDefaultGODEBUGTest(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	goroot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(goroot, "src", "runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goroot, "src", "runtime", "extern.go"), []byte("package runtime\n\nvar buildVersion = \"go1.27.4\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gomod := filepath.Join(dir, "go.mod")
	files := map[string]string{
		gomod:                             "module example.com/lib\n\ngo 1.17\n",
		filepath.Join(dir, "lib.go"):      "package lib\n\nfunc F() {}\n",
		filepath.Join(dir, "lib_test.go"): "package lib\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F() }\n",
	}
	for f, s := range files {
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := &packages.Package{Name: "lib", PkgPath: "example.com/lib", GoFiles: []string{filepath.Join(dir, "lib.go")},
		Module: &packages.Module{Path: "example.com/lib", Main: true, Dir: dir, GoMod: gomod, GoVersion: "1.17"}}
	b := &build{cfg: Config{Dir: dir, Patterns: []string{"."}, Emit: "exe", Test: true}, goos: runtime.GOOS, goarch: runtime.GOARCH}
	got := b.defaultGODEBUG(&loader.Program{Packages: []*packages.Package{p}, GOROOT: goroot})
	if !strings.Contains(","+got+",", ",panicnil=1,") {
		t.Errorf("defaultGODEBUG of the test binary = %q, want panicnil=1 in it", got)
	}
	// The test binary carries it in its build info, where the runtime reads
	// it, as go test writes it: path pkg.test, the module of the package
	// under test, no vcs settings. Before, test binaries had no build info,
	// so the default never reached the runtime.
	b.godebugDefault = got
	testmain := &packages.Package{Name: "main", PkgPath: "example.com/lib.test"}
	text := b.buildInfoText(&loader.Program{Packages: []*packages.Package{testmain}, All: []*packages.Package{testmain, p}, GOROOT: goroot})
	for _, want := range []string{"\npath\texample.com/lib.test\n", "\nmod\texample.com/lib\t(devel)", "\nbuild\tDefaultGODEBUG=", ",panicnil=1"} {
		if !strings.Contains(text, want) {
			t.Errorf("build info of the test binary has no %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\nbuild\tvcs") {
		t.Errorf("build info of the test binary has vcs settings:\n%s", text)
	}
	b.cfg.Test = false
	if got := b.defaultGODEBUG(&loader.Program{Packages: []*packages.Package{p}, GOROOT: goroot}); got != "" {
		t.Errorf("defaultGODEBUG of a library build = %q, want \"\"", got)
	}
}

// The go list that prints the default GODEBUG must not run git: the value does not depend on
// version control, and in a git checkout go list stamped the main package's VCS state, which
// started several git processes on every build that asked for it. A git on PATH
// that leaves a mark and fails stands in for the real one, in a module inside a hand-made .git
// layout (no commit, no identity).
func TestDefaultGODEBUGNoGit(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a shell script")
	}
	bin, mark := t.TempDir(), filepath.Join(t.TempDir(), "git-ran")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ntouch "+mark+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	goroot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(goroot, "src", "runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goroot, "src", "runtime", "extern.go"), []byte("package runtime\n\nvar buildVersion = \"go1.27.4\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	for _, d := range []string{".git/objects", ".git/refs/heads"} {
		if err := os.MkdirAll(filepath.Join(repo, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(repo, "gd")
	gomod := filepath.Join(dir, "go.mod")
	main := filepath.Join(dir, "main.go")
	files := map[string]string{
		filepath.Join(repo, ".git", "HEAD"): "ref: refs/heads/main\n",
		gomod:                               "module example.com/gd\n\ngo 1.20\n",
		main:                                "package main\n\nfunc main() {}\n",
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for f, s := range files {
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := &packages.Package{Name: "main", PkgPath: "example.com/gd", GoFiles: []string{main},
		Module: &packages.Module{Path: "example.com/gd", Main: true, Dir: dir, GoMod: gomod, GoVersion: "1.20"}}
	b := &build{cfg: Config{Dir: dir, Patterns: []string{"."}, Emit: "exe"}, goos: runtime.GOOS, goarch: runtime.GOARCH}
	got := b.defaultGODEBUG(&loader.Program{Packages: []*packages.Package{p}, GOROOT: goroot})
	if _, err := os.Stat(mark); err == nil {
		t.Error("the default GODEBUG lookup ran git")
	}
	if !strings.Contains(","+got+",", ",panicnil=1,") {
		t.Errorf("defaultGODEBUG in a git checkout = %q, want panicnil=1 in it", got)
	}
}
