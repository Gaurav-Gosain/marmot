package diag

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFixAttributes(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.go")
	writeFixInput(t, a, fixInput)
	if err := syscall.Setxattr(a, "user.test", []byte("keep"), 0); err != nil {
		t.Skip(err)
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(a, 5, 10, "name"))}, NewSources(), Options{})
	if _, err := ApplyFixes(ds, nil, false); err != nil {
		t.Fatal(err)
	}
	var buf [4]byte
	if _, err := syscall.Getxattr(a, "user.test", buf[:]); err != nil || string(buf[:]) != "keep" {
		t.Fatalf("lost attribute: %q, %v", buf, err)
	}
}

func TestFixRestoreHardLink(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFixInput(t, a, fixInput)
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	original := overwrite
	defer func() { overwrite = original }()
	overwrite = func(path string, data []byte) error {
		overwrite = original
		if err := original(path, data[:5]); err != nil {
			t.Fatal(err)
		}
		return syscall.ENOSPC
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(a, 5, 10, "name"))}, NewSources(), Options{})
	if done, err := ApplyFixes(ds, nil, false); err == nil || len(done) != 0 {
		t.Fatalf("%v, %v", done, err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput})
}
