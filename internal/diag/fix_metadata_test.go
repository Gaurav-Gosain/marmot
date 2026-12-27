//go:build linux || darwin

package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixHardLinks(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFixInput(t, a, fixInput)
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(a, 5, 10, "x"))}, NewSources(), Options{})
	const reason = "The file has several hard links."
	if done, err := ApplyFixes(ds, nil, false); err == nil || !strings.Contains(err.Error(), reason) || len(done) != 0 {
		t.Errorf("unexpected result %v, %v", done, err)
	}
	scope := &FixScope{modules: map[string]bool{physicalDir(dir): true}}
	if !scope.Skip(&ds[0]) || !strings.Contains(strings.Join(ds[0].Notes, " "), reason) {
		t.Errorf("missing skip reason %v", ds[0].Notes)
	}
	if err := WriteFiles([]FileChange{{Path: a, Before: []byte(fixInput), After: []byte("changed")}}); err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("writer accepted a linked file: %v", err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput})
}

func TestFixLateHardLink(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFixInput(t, a, fixInput)
	f := &fileFix{source: NewSources().file(a), edits: []replacement{{0, 0, "// edit\n"}}}
	defer f.cleanup()
	if err := f.stage(false); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	if err := installFixes([]*fileFix{f}); err == nil {
		t.Fatal("accepted a new link after staging")
	}
	f.cleanup()
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput})
}
