//go:build linux || darwin

package diag

import (
	"os"
	"path/filepath"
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
	if done, err := ApplyFixes(ds, nil, false); err != nil || len(done) != 1 {
		t.Fatalf("%v, %v", done, err)
	}
	const want = "package p\nvar x = 1\n"
	checkFixFiles(t, dir, map[string]string{"a.go": want, "b.go": want})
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
