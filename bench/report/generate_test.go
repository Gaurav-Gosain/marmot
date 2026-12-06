package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGenerateFreshRoot runs the report in a root that has only bench/classes.json and one
// results file, as a fresh checkout or git archive has: no bench/assets, no .work.
func TestGenerateFreshRoot(t *testing.T) {
	cl, err := os.ReadFile("../classes.json")
	if err != nil {
		t.Fatal(err)
	}
	old := root
	t.Cleanup(func() { root = old })
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bench"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bench", "classes.json"), cl, 0o644); err != nil {
		t.Fatal(err)
	}
	res := filepath.Join(root, "r.json")
	data := `{"meta": {"date": "2026-12-06", "label": "t", "os": "linux", "arch": "amd64", "versions": {}, "flags": {}},
"results": [
 {"program": "fib", "tier": "small", "toolchain": "go", "status": "ok", "run_ms": {"median": 10}, "peak_rss_bytes": 1000},
 {"program": "fib", "tier": "small", "toolchain": "marmot-dev", "status": "ok", "run_ms": {"median": 20}, "peak_rss_bytes": 1000}]}`
	if err := os.WriteFile(res, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	*nopng = true
	generate([]string{res})
	for _, f := range []string{"assets/runtime.svg", "REPORT.md", "TARGETS.md"} {
		if _, err := os.Stat(filepath.Join(root, "bench", f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
