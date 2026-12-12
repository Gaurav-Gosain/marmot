package loader

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestOverlayModCache replaces a file of a module-cache dependency and adds
// two through Config.Overlay, as marmot test -coverpkg does for the
// packages it instruments. The go command refuses overlays beneath
// GOMODCACHE, so the loader applies them itself. One added file imports a
// package that nothing else in the build imports.
func TestOverlayModCache(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	out, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Skip(err)
	}
	const mod, ver = "github.com/rivo/uniseg", "v0.4.7"
	depDir := filepath.Join(strings.TrimSpace(string(out)), mod+"@"+ver)
	doc, err := os.ReadFile(filepath.Join(depDir, "doc.go"))
	if err != nil {
		t.Skip(mod + " " + ver + " is not in the module cache")
	}
	sums := goSumLines(t, filepath.Join(root, "go.sum"), mod+" "+ver)
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module ovmod\n\ngo 1.25.0\n\nrequire "+mod+" "+ver+"\n")
	write("go.sum", sums)
	write("main.go", "package main\n\nimport \""+mod+"\"\n\nfunc main() { println(uniseg.MarmotOverlayProbe()) }\n")
	over := map[string][]byte{
		filepath.Join(depDir, "doc.go"):             append(doc, "\nfunc MarmotOverlayProbe() int { return 7 }\n"...),
		filepath.Join(depDir, "0_marmot_added.go"):  []byte("package uniseg\n\nimport \"container/ring\"\n\nvar marmotAddedRing = ring.New(MarmotOverlayProbe())\n"),
		filepath.Join(depDir, "zz_marmot_added.go"): []byte("package uniseg\n\nfunc MarmotAddedProbe() int { return marmotAddedRing.Len() }\n"),
	}
	// The third load reads the go list cache the second wrote: its
	// packages have no Dir.
	cacheDir := t.TempDir()
	for _, incr := range []bool{false, true, true} {
		cfg := Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"."}, Overlay: over}
		if incr {
			cfg.Incremental, cfg.CacheDir = true, cacheDir
			cfg.NeedSource = func(p *packages.Package, key string) bool { return true }
		}
		lp, err := Load(cfg)
		if err != nil {
			t.Fatalf("incremental=%v: %v", incr, err)
		}
		var dep *packages.Package
		for _, p := range lp.All {
			if p.PkgPath == mod {
				dep = p
			}
		}
		if dep == nil {
			t.Fatalf("incremental=%v: %s not loaded", incr, mod)
		}
		if dep.Types.Scope().Lookup("MarmotOverlayProbe") == nil {
			t.Errorf("incremental=%v: the overlay of doc.go did not reach the type checker", incr)
		}
		if dep.Types.Scope().Lookup("MarmotAddedProbe") == nil {
			t.Errorf("incremental=%v: the added files did not reach the type checker", incr)
		}
		// go list's order: the added files sort among the package's own.
		var names []string
		for _, f := range dep.CompiledGoFiles {
			names = append(names, filepath.Base(f))
		}
		if !slices.IsSorted(names) || names[0] != "0_marmot_added.go" || names[len(names)-1] != "zz_marmot_added.go" {
			t.Errorf("incremental=%v: files %v, want them sorted with the added ones first and last", incr, names)
		}
		if dep.Imports["container/ring"] == nil {
			t.Errorf("incremental=%v: the import of an added file is not linked", incr)
		}
	}
}

// goSumLines returns the lines of the go.sum file name that start with prefix.
func goSumLines(t *testing.T, name, prefix string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, prefix) {
			b.WriteString(line)
		}
	}
	if b.Len() == 0 {
		t.Skip(prefix + " is not in go.sum")
	}
	return b.String()
}

func TestSplitOverlay(t *testing.T) {
	mc := t.TempDir()
	old := filepath.Join(mc, "example.com", "m@v1.0.0", "a.go")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("package m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	added := filepath.Join(mc, "example.com", "m@v1.0.0", "b.go")
	local := filepath.Join(t.TempDir(), "main.go")
	over := map[string][]byte{old: []byte("package m // edited\n"), added: []byte("package m\n"), local: []byte("package main\n")}
	over[added] = []byte("package m\n\nimport (\n\t_ \"runtime/coverage\"\n\t\"unsafe\"\n)\n")
	goOver, mod, err := splitOverlay(over, mc+string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mod.files, []string{old, added}) || !slices.Equal(mod.imports, []string{"runtime/coverage", "unsafe"}) {
		t.Errorf("beneath GOMODCACHE: files %v, imports %v", mod.files, mod.imports)
	}
	if len(goOver) != 1 || goOver[local] == nil {
		t.Errorf("goOver keys = %v, want %s", slices.Sorted(maps.Keys(goOver)), local)
	}
	if len(over) != 3 {
		t.Errorf("splitOverlay changed its argument: %d entries", len(over))
	}
	if g, m, err := splitOverlay(map[string][]byte{local: nil}, mc); err != nil || len(m.files) != 0 || len(g) != 1 {
		t.Errorf("no entry beneath GOMODCACHE: files %v, goOver %v, %v", m.files, g, err)
	}
	for _, c := range []struct {
		files []string
		name  string
		want  []string
	}{
		{[]string{"/d/a.go", "/d/c.go"}, "/d/b.go", []string{"/d/a.go", "/d/b.go", "/d/c.go"}},
		{[]string{"/d/a.go"}, "/d/0.go", []string{"/d/0.go", "/d/a.go"}},
		{[]string{"/d/a.go", "/cache/x.go"}, "/d/zz.go", []string{"/d/a.go", "/d/zz.go", "/cache/x.go"}},
	} {
		if got := insertFile(slices.Clone(c.files), "/d", c.name); !slices.Equal(got, c.want) {
			t.Errorf("insertFile(%v, %s) = %v, want %v", c.files, c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		name, dir string
		want      bool
	}{
		{"/a/b/c.go", "/a/b", true},
		{"/a/b/c.go", "/a/b/", true},
		{"/a/bc/c.go", "/a/b", false},
		{"/a/b", "/a/b", true},
		{"/a/b.go", "", false},
	} {
		if got := underDir(c.name, c.dir); got != c.want {
			t.Errorf("underDir(%q, %q) = %v, want %v", c.name, c.dir, got, c.want)
		}
	}
}
