package cgo

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestFileSigFormat pins the FileSig text: cgo and the driver hash it into
// cache keys, so a changed format would miss every cached entry.
func TestFileSigFormat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if got, want := FileSig(p), p+" missing"; got != want {
		t.Fatalf("FileSig(missing) = %q, want %q", got, want)
	}
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := FileSig(p), fmt.Sprintf("%s 3 %d", p, st.ModTime().UnixNano()); got != want {
		t.Fatalf("FileSig = %q, want %q", got, want)
	}
}
