//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestFreshCopy: a fresh copy has the same bytes as the program and none of its pages are in
// the page cache, while the program it was copied from is. A tmpfs keeps every page, so the
// test needs a disk file system.
func TestFreshCopy(t *testing.T) {
	dir := t.TempDir()
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		t.Fatal(err)
	}
	if st.Type == unix.TMPFS_MAGIC {
		t.Skip("the temp dir is a tmpfs: set TMPDIR to a disk directory")
	}
	bin := filepath.Join(dir, "prog")
	data := bytes.Repeat([]byte("marmot!\n"), 1<<17) // 1 MiB
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(bin); err != nil {
		t.Fatal(err)
	}
	if n, err := residentPages(bin); err != nil || n == 0 {
		t.Fatalf("the program has %d pages in the page cache (err %v), want some", n, err)
	}
	cp, err := freshCopy(bin, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := residentPages(cp); err != nil || n != 0 {
		t.Errorf("the fresh copy has %d pages in the page cache (err %v), want 0", n, err)
	}
	got, err := os.ReadFile(cp)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Error("the fresh copy has other bytes than the program")
	}
	if fi, err := os.Stat(cp); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("the fresh copy is not executable: %v %v", fi.Mode(), err)
	}
}
