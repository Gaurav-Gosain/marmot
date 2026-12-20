package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lines and reports that floors cannot check are errors. Before, a ceiling
// on a count it never measured read 0 and passed forever.
func TestReadLinesRejects(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ text, want string }{
		{"p release heap_site <= 9\n", "does not measure heap_site"},
		{"p O2 escape >= 5\n", "mode O2"},
		{"p release escape = 5\n", "want PROGRAM"},
	} {
		f := filepath.Join(dir, "floors.txt")
		os.WriteFile(f, []byte(c.text), 0o644)
		if _, err := readLines(f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("readLines(%q): err = %v, want %q", c.text, err, c.want)
		}
	}
	f := filepath.Join(dir, "floors.txt")
	os.WriteFile(f, []byte("# c\np release escape >= 5\np release heap_sites <= 0\np release bytes <= 9\n"), 0o644)
	if ls, err := readLines(f); err != nil || len(ls) != 3 {
		t.Errorf("readLines of good lines = %d lines, %v", len(ls), err)
	}
}

func TestAllocCountsNoWhere(t *testing.T) {
	f := filepath.Join(t.TempDir(), "allocs")
	os.WriteFile(f, []byte("{\"fn\":\"main.f\",\"place\":\"heap\"}\n"), 0o644)
	if err := allocCounts(f, map[string]int64{}); err == nil {
		t.Error("allocCounts of a record without where has no error")
	}
	os.WriteFile(f, []byte("{\"fn\":\"main.f\",\"where\":\"heap\"}\n"), 0o644)
	c := map[string]int64{}
	if err := allocCounts(f, c); err != nil || c["heap_sites"] != 1 {
		t.Errorf("allocCounts = %v, %v; want heap_sites 1", c, err)
	}
}

func TestProgramsAllEmpty(t *testing.T) {
	old, oldSet := *flPrograms, *flSet
	defer func() { *flPrograms, *flSet = old, oldSet }()
	*flPrograms, *flSet = t.TempDir(), "all"
	if ps, err := programs(); err == nil {
		t.Errorf("programs() over an empty dir = %q, want an error", ps)
	}
}
