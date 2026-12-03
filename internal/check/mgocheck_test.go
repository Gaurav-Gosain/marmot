package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestRunMgo checks .mgo files without gopls: a match that misses a
// variant (M0401), a redundant ? (M0402), a library file without its
// output (M0405) and a checked in output that is stale (M0416). A file
// with a gen error, a program file without its output and a module
// without .mgo files get no M0405. Warnings alone do not fail the check.
func TestRunMgo(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("a.mgo", "package m\n\nenum Shape {\n\tCircle{R float64}\n\tEmpty\n}\n\nfunc f(s Shape) int {\n\tmatch s {\n\tcase Circle:\n\t\treturn 1\n\t}\n\treturn 0\n}\n")
	write("b.mgo", "package m\n\nfunc g() int { return 1 }\n")
	write("b.mgo.go", "package m\n\nfunc g() int { return 2 }\n")
	write("c.mgo.go", "x")
	write("c.mgo", "package m\n\nimport \"os\"\n\nfunc h(p string) ([]byte, error) {\n\treturn os.ReadFile(p)?\n}\n")
	os.Mkdir(filepath.Join(dir, "cmd"), 0o755)
	write("cmd/main.mgo", "package main\n\nfunc main() {}\n")
	r, err := Run(Options{Dir: dir, Only: []string{"mgo"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range r.Checks {
		for _, d := range c.Findings {
			got = append(got, c.Name+" "+d.Code+" "+filepath.Base(d.Span.File))
		}
		if c.Name == "mgo" && c.Status != Failed {
			t.Errorf("mgo status %s, want failed", c.Status)
		}
	}
	if want := []string{"mgo M0401 a.mgo", "mgo M0416 b.mgo", "mgo M0416 c.mgo", "mgo M0402 c.mgo"}; !slices.Equal(got, want) {
		t.Errorf("findings %v, want %v", got, want)
	}

	// Warnings alone (M0402, M0405) show, and the check does not fail.
	warn := t.TempDir()
	os.WriteFile(filepath.Join(warn, "go.mod"), []byte("module example.com/w\n\ngo 1.24\n"), 0o644)
	os.WriteFile(filepath.Join(warn, "w.mgo"), []byte("package w\n\nimport \"os\"\n\nfunc h(p string) ([]byte, error) {\n\treturn os.ReadFile(p)?\n}\n"), 0o644)
	r, err = Run(Options{Dir: warn, Only: []string{"mgo"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Checks {
		var codes []string
		for _, d := range c.Findings {
			codes = append(codes, d.Code)
		}
		if c.Name == "mgo" && (c.Status != Findings || !slices.Equal(codes, []string{"M0405", "M0402"})) {
			t.Errorf("warnings only: status %s, codes %v; want findings, [M0405 M0402]", c.Status, codes)
		}
	}

	// A run on a directory without .mgo files has no mgo check, even when
	// the module has .mgo files elsewhere.
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	write("sub/s.go", "package sub\n")
	r, err = Run(Options{Dir: filepath.Join(dir, "sub"), Only: []string{"mgo"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Checks) != 0 {
		t.Errorf("a run on sub has checks %v", r.Checks[0].Name)
	}

	// In -changed mode a .mgo file is checked when it changed or its
	// output did (a hand edit of b.mgo.go).
	sc := &scope{dir: dir, changed: map[string]bool{filepath.Join(dir, "b.mgo.go"): true}}
	if !sc.mgoInScope(filepath.Join(dir, "b.mgo")) || sc.mgoInScope(filepath.Join(dir, "a.mgo")) {
		t.Error("-changed: b.mgo (changed output) must be in scope and a.mgo not")
	}

	plain := t.TempDir()
	os.WriteFile(filepath.Join(plain, "go.mod"), []byte("module example.com/p\n\ngo 1.24\n"), 0o644)
	os.WriteFile(filepath.Join(plain, "p.go"), []byte("package p\n"), 0o644)
	r, err = Run(Options{Dir: plain, Only: []string{"mgo"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Checks) != 0 {
		t.Errorf("a module without .mgo files has checks %v", r.Checks[0].Name)
	}
}
