package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSketchInputSelection(t *testing.T) {
	tu, work := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(tu, "sketch", "cmd", "sketch"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldT, oldP := *flTuios, *flProgs
	defer func() { *flTuios, *flProgs = oldT, oldP }()
	*flTuios, *flProgs = tu, "hello"
	if err := sketchInput(programs("../.."), tu, work); err != nil {
		t.Errorf("hello alone needs no diagrams: %v", err)
	}
	*flProgs = "sketch"
	ps := programs("../..")
	for _, selected := range [][]program{ps, jitterProgs(ps, []int{0, 16})} {
		if err := sketchInput(selected, tu, work); err == nil {
			t.Errorf("accepted missing diagrams for %v", selected)
		}
	}
}
