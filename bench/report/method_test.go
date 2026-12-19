package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMethodNotes: the report takes the peak RSS method from the results file, it lists the rows
// whose warm build gave another binary than the cold build, and it names the repeats, the seed
// and the rows whose repeats disagree.
func TestMethodNotes(t *testing.T) {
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
	data := `{"meta": {"date": "2026-12-19", "label": "t", "os": "linux", "arch": "amd64", "versions": {}, "flags": {},
 "rss_method": "rusage maxrss through rsswrap (fork from a small helper), median of 3 untimed runs", "repeats": 3, "seed": 7},
"results": [
 {"program": "fib", "tier": "small", "toolchain": "go", "status": "ok", "run_ms": {"median": 10}, "peak_rss_bytes": 1000},
 {"program": "fib", "tier": "small", "toolchain": "marmot-release-spec", "status": "ok", "run_ms": {"median": 9}, "peak_rss_bytes": 1000, "warm_differs": true, "run_spread": 0.12, "run_fresh_ms": {"median": 30}}]}`
	if err := os.WriteFile(res, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	*nopng = true
	generate([]string{res})
	b, err := os.ReadFile(filepath.Join(root, "bench", "REPORT.md"))
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	for _, want := range []string{
		"- Peak RSS: rusage maxrss through rsswrap (fork from a small helper), median of 3 untimed runs.",
		"another binary than the cold build: fib (marmot-release-spec)",
		"- Repeats: 3. Each repeat shuffles the programs (seed 7)",
		"differ by more than 5%: fib (marmot-release-spec) 12%.",
		"- Fresh run time: each run starts a new copy of the program",
		"## Fresh run time against Go",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("REPORT.md has no %q", want)
		}
	}
	if strings.Contains(md, "/usr/bin/time -l") {
		t.Error("REPORT.md still names /usr/bin/time -l for a Linux results file")
	}
}
