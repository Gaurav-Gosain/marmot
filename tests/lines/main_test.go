package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLines(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "l.txt")
	os.WriteFile(p, []byte("# only a comment\n\n"), 0o644)
	if _, err := readLines(p); err == nil {
		t.Error("a list with no command has no error")
	}
	if _, err := readLines(filepath.Join(dir, "missing.txt")); err == nil {
		t.Error("a missing list has no error")
	}
	os.WriteFile(p, []byte("# c\ngo run ./a\n  go run ./b -x  \n"), 0o644)
	if ls, err := readLines(p); err != nil || len(ls) != 2 || ls[1] != "go run ./b -x" {
		t.Errorf("readLines = %q, %v", ls, err)
	}
}

// The lists in the tree have commands.
func TestListsHaveLines(t *testing.T) {
	for _, n := range []string{"nightly", "weekly"} {
		if ls, err := readLines(filepath.Join("..", n+".txt")); err != nil || len(ls) == 0 {
			t.Errorf("tests/%s.txt: %d lines, %v", n, len(ls), err)
		}
	}
}
