package diag

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixNoProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	writeFixInput(t, path, fixInput)
	before, _ := os.Stat(path)
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(path, 5, 10, "café"))}, NewSources(), Options{})
	done, err := ApplyFixes(ds, nil, false)
	after, _ := os.Stat(path)
	if err != nil || len(done) != 0 || !os.SameFile(before, after) {
		t.Fatalf("no-op applied: %v, %v", done, err)
	}
}
