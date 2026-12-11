package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A marmot whose build help names -buildvcs gets -buildvcs=false; one
// without the flag gets nothing, so an old base tree still builds.
func TestNoVCSArgs(t *testing.T) {
	dir := t.TempDir()
	fake := func(name, help string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho '"+help+"' >&2\nexit 2\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	with := fake("with", "  -buildvcs string")
	without := fake("without", "  -trimpath")
	if got := noVCSArgs(with); !slices.Equal(got, []string{"-buildvcs=false"}) {
		t.Errorf("marmot with -buildvcs: args %q, want [-buildvcs=false]", got)
	}
	if got := noVCSArgs(without); len(got) != 0 {
		t.Errorf("marmot without -buildvcs: args %q, want none", got)
	}
}
