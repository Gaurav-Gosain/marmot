package loader

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteAtomicCloseError: when closing the temporary file fails, the
// data may be short. writeAtomic returns the error, does not rename the
// file over path and removes it.
func TestWriteAtomicCloseError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "entry")
	if err := writeAtomic(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("close failed")
	save := closeFile
	defer func() { closeFile = save }()
	closeFile = func(f *os.File) error {
		f.Close()
		return failed
	}
	if err := writeAtomic(path, []byte("new")); !errors.Is(err, failed) {
		t.Errorf("writeAtomic returned %v, want the close error", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
		t.Errorf("after a failed close, %s holds %q (%v), want the old contents", path, data, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
