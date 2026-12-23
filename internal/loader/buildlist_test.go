package loader

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// buildList must list what go list lists: the same packages, files and imports, for the
// host and for wasip1/wasm. GOFLAGS is the loader's own (goFlags), and main has a file for one
// of its tags: a lister that misreads GOFLAGS drops that file.
func TestBuildListMatchesGoList(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	goroot, err := goEnv("GOROOT")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module play\n\ngo 1.24\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nimport (\n\t\"fmt\"\n\t\"sync\"\n\t\"time\"\n\t\"play/sub\"\n)\n\nfunc main() { var wg sync.WaitGroup; wg.Wait(); fmt.Println(time.Second, sub.X) }\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "tagged.go"), []byte("//go:build marmot_web\n\npackage main\n\nvar tagged = 1\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "sub", "sub.go"), []byte("package sub\n\nimport \"strings\"\n\nvar X = strings.Repeat(\"a\", 2)\n"), 0o644))
	for _, target := range [][2]string{{"wasip1", "wasm"}, {"linux", "amd64"}, {"darwin", "arm64"}} {
		env := append(os.Environ(), "GOROOT="+goroot, "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED=0",
			"GOFLAGS="+goFlags([]string{"marmot", "purego", "noasm", "math_big_pure_go", "marmot_web"}, ""), "GOTOOLCHAIN=local", "GOWORK=off")
		cfg := &packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedImports | packages.NeedDeps, Dir: dir, Env: env}
		want, err := packages.Load(cfg, ".", "runtime")
		must(t, err)
		got, err := buildList(cfg, []string{".", "runtime"})
		must(t, err)
		w, g := flat(want), flat(got)
		if m := g["play"]; m == nil || !slices.ContainsFunc(m.CompiledGoFiles, func(f string) bool { return filepath.Base(f) == "tagged.go" }) {
			t.Errorf("%s: gobuild did not list tagged.go (//go:build marmot_web) in package main", target)
		}
		for path, wp := range w {
			gp := g[path]
			if gp == nil {
				t.Errorf("%s: %s missing", target, path)
				continue
			}
			if !slices.Equal(wp.CompiledGoFiles, gp.CompiledGoFiles) {
				t.Errorf("%s: %s files\n go list %v\n gobuild %v", target, path, wp.CompiledGoFiles, gp.CompiledGoFiles)
			}
			for imp, d := range wp.Imports {
				if gp.Imports[imp] == nil || gp.Imports[imp].PkgPath != d.PkgPath {
					t.Errorf("%s: %s import %s: want %s", target, path, imp, d.PkgPath)
				}
			}
		}
		for path := range g {
			if w[path] == nil {
				t.Errorf("%s: %s extra", target, path)
			}
		}
	}
}

// A module that the main go.mod replaces with a directory, relative or absolute, is listed
// from that directory as go list lists it (files, module version, go version and replace); a
// replace to a missing directory, or to one without a go.mod, is an error that names it.
func TestBuildListReplace(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	goroot, err := goEnv("GOROOT")
	if err != nil {
		t.Skip(err)
	}
	base := t.TempDir()
	dir := filepath.Join(base, "main")
	rel := filepath.Join(base, "rel")
	abs := filepath.Join(base, "abs")
	for _, d := range []string{dir, filepath.Join(rel, "sub"), abs} {
		must(t, os.MkdirAll(d, 0o755))
	}
	must(t, os.WriteFile(filepath.Join(rel, "go.mod"), []byte("module example.com/rel\n\ngo 1.22\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(rel, "sub", "sub.go"), []byte("package sub\n\nimport \"example.com/abs\"\n\nvar X = abs.Y + 1\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(abs, "go.mod"), []byte("module example.com/abs\n\ngo 1.23\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(abs, "abs.go"), []byte("package abs\n\nimport \"strings\"\n\nvar Y = len(strings.Repeat(\"a\", 2))\n"), 0o644))
	gomod := "module play\n\ngo 1.24\n\nrequire (\n\texample.com/rel v0.0.0\n\texample.com/abs v0.0.0\n)\n\nreplace example.com/rel => ../rel\n\nreplace example.com/abs => " + abs + "\n"
	must(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nimport \"example.com/rel/sub\"\n\nfunc main() { println(sub.X) }\n"), 0o644))
	env := append(os.Environ(), "GOROOT="+goroot, "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0",
		"GOFLAGS=-tags=marmot,purego,noasm,math_big_pure_go -mod=mod", "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off")
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
		packages.NeedImports | packages.NeedDeps | packages.NeedModule, Dir: dir, Env: env}
	want, err := packages.Load(cfg, ".")
	must(t, err)
	got, err := buildList(cfg, []string{"."})
	must(t, err)
	w, g := flat(want), flat(got)
	for _, path := range []string{"example.com/rel/sub", "example.com/abs"} {
		wp, gp := w[path], g[path]
		if wp == nil || gp == nil {
			t.Fatalf("%s: go list %v, gobuild %v", path, wp != nil, gp != nil)
		}
		if len(gp.Errors) > 0 {
			t.Errorf("%s: errors %v", path, gp.Errors)
		}
		if !slices.Equal(wp.CompiledGoFiles, gp.CompiledGoFiles) {
			t.Errorf("%s files\n go list %v\n gobuild %v", path, wp.CompiledGoFiles, gp.CompiledGoFiles)
		}
		if gp.Module == nil || wp.Module == nil || gp.Module.Path != wp.Module.Path || gp.Module.GoVersion != wp.Module.GoVersion ||
			gp.Module.Version != wp.Module.Version || gp.Module.Dir != wp.Module.Dir {
			t.Fatalf("%s module: go list %+v, gobuild %+v", path, wp.Module, gp.Module)
		}
		if wr, gr := wp.Module.Replace, gp.Module.Replace; wr == nil || gr == nil || wr.Path != gr.Path || wr.Dir != gr.Dir {
			t.Errorf("%s replace: go list %+v, gobuild %+v", path, wr, gr)
		}
	}
	// a replace to a directory that is not there, and to one without a go.mod
	nomod := filepath.Join(base, "nomod")
	must(t, os.MkdirAll(nomod, 0o755))
	must(t, os.WriteFile(filepath.Join(nomod, "abs.go"), []byte("package abs\n\nvar Y = 1\n"), 0o644))
	for _, to := range []string{filepath.Join(base, "gone"), nomod} {
		must(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(strings.Replace(gomod, abs, to, 1)), 0o644))
		got, err = buildList(cfg, []string{"."})
		must(t, err)
		gp := flat(got)["example.com/abs"]
		if gp == nil || len(gp.Errors) == 0 || !strings.Contains(gp.Errors[0].Msg, to) {
			t.Errorf("a replace to %s: want an error naming it, got %+v", to, gp)
		}
	}
}

func flat(roots []*packages.Package) map[string]*packages.Package {
	m := map[string]*packages.Package{}
	packages.Visit(roots, nil, func(p *packages.Package) { m[p.PkgPath] = p })
	return m
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestDWARF5Off(t *testing.T) {
	for _, c := range []struct {
		version, env string
		off          bool
	}{
		{"go1.27.4", "", false},
		{"go1.27.4-X:nodwarf5", "", true},
		{"go1.27.4-X:nodwarf5", "dwarf5", false},
		{"go1.27.4", "nodwarf5", true},
		{"go1.27.4-X:loopvar,nodwarf5", "", true},
		{"go1.27.4", "loopvar", false},
	} {
		if got := dwarf5Off(c.version, c.env); got != c.off {
			t.Errorf("dwarf5Off(%q, %q) = %v, want %v", c.version, c.env, got, c.off)
		}
	}
	if slices.Contains(toolTags(nil, "linux", "amd64", true, "", ""), "goexperiment.dwarf5") {
		t.Error("toolTags with DWARF 5 off has goexperiment.dwarf5")
	}
	if !slices.Contains(toolTags(nil, "linux", "amd64", false, "", ""), "goexperiment.dwarf5") {
		t.Error("toolTags for linux has no goexperiment.dwarf5")
	}
	// The level tags follow GOARM64 and GOAMD64 (go list, MARMOT_GOLIST=gobuild): a file
	// for arm64.v8.2 builds with GOARM64=v8.2, and the host's level tags never reach the
	// target.
	tags := toolTags([]string{"amd64.v1", "amd64.v2"}, "linux", "arm64", false, "", "v8.2,crypto")
	if !slices.Contains(tags, "arm64.v8.2") || slices.Contains(tags, "arm64.v8.3") || slices.Contains(tags, "amd64.v1") {
		t.Errorf("toolTags for linux/arm64 GOARM64=v8.2,crypto on an amd64 host: %v", tags)
	}
	if tags := toolTags(nil, "linux", "amd64", false, "v3", ""); !slices.Contains(tags, "amd64.v3") {
		t.Errorf("toolTags for GOAMD64=v3: %v", tags)
	}
	ctxt := cgoMatchContext([]string{"GOOS=linux", "GOARCH=arm64", "GOARM64=v8.1"})
	if !slices.Contains(ctxt.ToolTags, "arm64.v8.1") || slices.Contains(ctxt.ToolTags, "amd64.v1") {
		t.Errorf("cgoMatchContext tool tags for linux/arm64 GOARM64=v8.1: %v", ctxt.ToolTags)
	}
}

// goFlagsTags reads back the tags of every GOFLAGS that goFlags writes.
func TestGoFlagsTags(t *testing.T) {
	for _, tags := range [][]string{nil, {"marmot_web"}, {"marmot", "purego", "race"}} {
		for _, mod := range []string{"", "mod", "readonly"} {
			if got := goFlagsTags(goFlags(tags, mod)); !slices.Equal(got, tags) {
				t.Errorf("goFlagsTags(%q) = %q, want %q", goFlags(tags, mod), got, tags)
			}
		}
	}
	if got := goFlagsTags("--tags=a,b -mod=mod"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("--tags: %q", got)
	}
}
