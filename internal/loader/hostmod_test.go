package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestHostPackages loads programs of a module named play, in a temporary
// directory, that import marmot's host packages: package web with WebGPU
// (-target web) and package workers (-target workers). Offline (GOPROXY=off)
// and with -mod=readonly: the packages come from the root (hostmod.go), and
// the module's go.mod stays as it is and gets no go.sum. Without
// HostPackages the imports do not resolve.
func TestHostPackages(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	progs := []struct {
		name, tag, src string
		want           []string
	}{
		{"web", "marmot_web", `package main

import (
	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

func main() {
	_ = wgpu.CreateInstance(nil)
	web.OnFrame(func(float64) {})
}
`, []string{MarmotModule + "/web", MarmotModule + "/web/wgpu", MarmotModule + "/internal/hostcall"}},
		{"workers", "marmot_workers", `package main

import "github.com/Gaurav-Gosain/marmot/workers"

var _ = workers.Serve

func main() {}
`, []string{MarmotModule + "/workers"}},
	}
	for _, pr := range progs {
		dir := t.TempDir()
		mod := "module play\n\ngo 1.24\n"
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(pr.src), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, host := range []bool{true, false} {
			cfg := Config{Dir: dir, Root: root, GOOS: "wasip1", GOARCH: "wasm", Patterns: []string{"."},
				Tags: []string{pr.tag}, ModFlag: "readonly", TypesOnly: true, HostPackages: host}
			lp, err := Load(cfg)
			var errs []string
			byPath := map[string]bool{}
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				packages.Visit(lp.Packages, nil, func(p *packages.Package) {
					byPath[p.PkgPath] = true
					for _, e := range p.Errors {
						errs = append(errs, e.Msg)
					}
				})
			}
			if !host {
				if len(errs) == 0 {
					t.Errorf("%s without HostPackages: loaded with no error", pr.name)
				}
				continue
			}
			if len(errs) > 0 {
				t.Fatalf("%s: %s", pr.name, strings.Join(errs, "; "))
			}
			for _, w := range pr.want {
				if !byPath[w] {
					t.Errorf("%s: %s not loaded", pr.name, w)
				}
			}
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "go.mod")); string(b) != mod {
			t.Errorf("%s: go.mod changed:\n%s", pr.name, b)
		}
		if _, err := os.Stat(filepath.Join(dir, "go.sum")); err == nil {
			t.Errorf("%s: a go.sum was written", pr.name)
		}
	}
}

// TestHostModSkips: no other go.mod for marmot's own module, a module that
// requires marmot, or a build without HostPackages.
func TestHostModSkips(t *testing.T) {
	root, _ := filepath.Abs("../..")
	for _, mod := range []string{
		"module github.com/Gaurav-Gosain/marmot\n\ngo 1.27\n",
		"module play\n\ngo 1.24\n\nrequire github.com/Gaurav-Gosain/marmot v0.1.0\n",
		"module play\n\ngo 1.24\n\nreplace github.com/Gaurav-Gosain/marmot => ../m\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
		if f := hostModFlag(Config{Dir: dir, Root: root, HostPackages: true}); f != "" {
			t.Errorf("%q: -modfile=%s", mod, f)
		}
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module play\n\ngo 1.24\n"), 0o644)
	if f := hostModFlag(Config{Dir: dir, Root: root}); f != "" {
		t.Errorf("without HostPackages: -modfile=%s", f)
	}
}
