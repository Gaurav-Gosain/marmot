package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixScopeProtectedRoots(t *testing.T) {
	dir := physicalDir(t.TempDir())
	s := &FixScope{modules: map[string]bool{dir: true}, cache: filepath.Join(dir, "cache"), root: filepath.Join(dir, "root")}
	for sub, reason := range map[string]string{"cache": "module cache", "root": "GOROOT"} {
		path := filepath.Join(dir, sub, "a.go")
		if err := os.Mkdir(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		writeFixInput(t, path, fixInput)
		link := filepath.Join(dir, sub+".go")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{path, link} {
			d := fixDiagnostic(fixEdit(name, 5, 10, "name"))
			if !s.Skip(&d) || len(d.Fixes) != 0 || !strings.Contains(strings.Join(d.Notes, " "), reason) {
				t.Errorf("%s: missing reason %q in %v", name, reason, d.Notes)
			}
		}
	}
}

func TestFixLinkedModule(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	root, alias := filepath.Join(dir, "m"), filepath.Join(dir, "alias")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	writeFixInput(t, filepath.Join(root, "go.mod"), "module example.org/m\n")
	writeFixInput(t, filepath.Join(root, "a.go"), fixInput)
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{root, alias} {
		s, err := NewFixScope(cwd)
		if err != nil {
			t.Fatal(err)
		}
		d := fixDiagnostic(fixEdit(filepath.Join(alias, "a.go"), 5, 10, "name"))
		if s.Skip(&d) {
			t.Errorf("skipped linked module in %s: %v", cwd, d.Notes)
		}
	}
}
