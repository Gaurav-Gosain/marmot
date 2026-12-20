package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Inputs that made determinism build each program once, or trim nothing, and report "the same"
// are errors now.
func TestCheckAxes(t *testing.T) {
	for _, c := range []struct {
		axes, modes []string
		seeds       int
	}{
		{[]string{"seeds"}, []string{"dev"}, 3},
		{[]string{"cachee"}, []string{"dev"}, 3},
		{[]string{"seed"}, []string{"dev"}, 0},
		{[]string{"tier"}, []string{"release"}, 3},
		{[]string{"tier"}, []string{"dev", "O2"}, 3},
	} {
		if err := checkAxes(c.axes, c.modes, c.seeds); err == nil {
			t.Errorf("checkAxes(%q, %q, %d) has no error", c.axes, c.modes, c.seeds)
		}
	}
	if err := checkAxes([]string{"jobs", "seed", "cache", "tier"}, []string{"dev", "release"}, 3); err != nil {
		t.Errorf("the default axes: %v", err)
	}
	if err := checkAxes([]string{"tier"}, []string{"dev"}, 0); err != nil {
		t.Errorf("tier in dev: %v", err)
	}
}

func TestTrimHalfNothing(t *testing.T) {
	dir := t.TempDir()
	if err := trimHalf(filepath.Join(dir, "missing")); err == nil {
		t.Error("trimHalf of a missing cache has no error")
	}
	if err := trimHalf(dir); err == nil {
		t.Error("trimHalf of an empty cache has no error")
	}
	for _, n := range []string{"a", "b", "c", "d"} {
		os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644)
	}
	if err := trimHalf(dir); err != nil {
		t.Errorf("trimHalf of 4 files: %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("trimHalf left %d of 4 files, want 2", len(ents))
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
