package driver

import (
	"bytes"
	"os"
	"os/exec"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"golang.org/x/mod/semver"
	"golang.org/x/tools/go/packages"
)

// The default GODEBUG of a program, as the go command sets it
// (cmd/go/internal/load, defaultGODEBUG): from the go line of the main
// module, the godebug lines of its go.mod and the //go:debug lines of the
// main package. A setting that changed after the module's go version keeps
// its old value (panicnil=1 under go < 1.21, httpmuxgo121=1 under go < 1.22,
// ...). go list computes it (DefaultGODEBUG), with the go command's own
// table of settings, so marmot follows it exactly. It runs only when the
// value can be non-empty: a module on the current go version, with no
// godebug line in go.mod and no //go:debug line, has the empty default.

// defaultGODEBUG returns the default GODEBUG of the program's main package,
// or "" (also when go list fails: a warning goes to the build log).
//
// A test binary gets the default of its generated main package (pkg.test),
// as go test sets it: from the module of the package under test.
func (b *build) defaultGODEBUG(lp *loader.Program) string {
	if len(lp.Packages) != 1 || (lp.Packages[0].Name != "main" && !b.cfg.Test) {
		return ""
	}
	root := lp.Packages[0]
	if !mayHaveGODEBUG(root, goVersion(lp.GOROOT)) {
		return ""
	}
	modFile := loader.HostModFlag(loader.Config{Dir: b.cfg.Dir, Root: b.cfg.Root, HostPackages: b.hostPackages()})
	cmd := godebugList(b.cfg.Dir, b.cfg.Test, b.loaderTags(), modFile, b.cfg.Patterns)
	cmd.Env = append(os.Environ(), "GOOS="+b.srcGOOS(), "GOARCH="+b.goarch, "GOFLAGS="+os.Getenv("GOFLAGS"))
	out, err := cmd.Output()
	if err != nil {
		b.logf("default GODEBUG: go list: %v", err)
		return ""
	}
	if b.cfg.Test {
		for l := range strings.SplitSeq(string(out), "\n") {
			if path, v, ok := strings.Cut(l, "\t"); ok && strings.HasSuffix(path, ".test") {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return v
}

// godebugList is the go list command that prints the default GODEBUG (with the import
// path first for a test). -buildvcs=false: the default GODEBUG does not depend on version
// control, and in a git checkout go list otherwise runs git for the main package's VCS
// stamp (several git processes on every build that asks for the default), and fails where
// git cannot read the repository.
func godebugList(dir string, test bool, tags []string, modFile string, patterns []string) *exec.Cmd {
	args := []string{"list", "-e", "-buildvcs=false", "-f", "{{.DefaultGODEBUG}}"}
	if test {
		args = []string{"list", "-e", "-buildvcs=false", "-test", "-f", "{{.ImportPath}}\t{{.DefaultGODEBUG}}"}
	}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	if modFile != "" {
		args = append(args, "-modfile="+modFile)
	}
	cmd := exec.Command("go", append(args, patterns...)...)
	cmd.Dir = dir
	return cmd
}

// mayHaveGODEBUG reports whether the default GODEBUG of main package p can
// be non-empty: its module's go version is older than the toolchain's
// (goVer, as "go1.27.4"), its go.mod has a godebug line, or one of its files
// has a //go:debug line. A package outside a module (GOPATH mode, a file
// list) is asked as well.
func mayHaveGODEBUG(p *packages.Package, goVer string) bool {
	m := p.Module
	if m == nil {
		return true
	}
	cur := semver.MajorMinor("v" + strings.TrimPrefix(goVer, "go"))
	if m.GoVersion == "" || cur == "" || semver.Compare(semver.MajorMinor("v"+m.GoVersion), cur) < 0 {
		return true
	}
	if m.GoMod != "" {
		if data, err := os.ReadFile(m.GoMod); err != nil || bytes.Contains(data, []byte("godebug")) {
			return true
		}
	}
	for _, f := range append(append([]string{}, p.GoFiles...), p.IgnoredFiles...) {
		if data, err := os.ReadFile(f); err == nil && bytes.Contains(data, []byte("//go:debug")) {
			return true
		}
	}
	return false
}
