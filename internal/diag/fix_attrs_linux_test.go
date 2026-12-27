package diag

import (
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

func TestFixRestoreInPlace(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.go")
	writeFixInput(t, a, fixInput)
	f := &fileFix{source: NewSources().file(a), data: []byte("edited")}
	if err := f.stage(true); err != nil {
		t.Fatal(err)
	}
	f.inPlace = true
	original := overwrite
	defer func() { overwrite = original }()
	overwrite = func(path string, data []byte) error {
		overwrite = original
		if err := original(path, data[:5]); err != nil {
			t.Fatal(err)
		}
		return syscall.ENOSPC
	}
	if err := installFixes([]*fileFix{f}); err == nil {
		t.Fatal("expected a write error")
	}
	f.cleanup()
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput})
}
