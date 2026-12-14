package driver

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAllocReasons checks that every heap record of the allocation report
// (marmot build -allocs) says why the value is on the heap, and that no
// conversion is marked as one the back end may still move. A conversion
// whose frame buffer was refused for a reason other than escape (the
// switch off, a size) once printed no reason at all: escape analysis had
// said it does not escape.
func TestAllocReasons(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	const src = `package main

import (
	"bytes"
	"os"
)

var sink []byte

//go:noinline
func blockEnd(src []byte) int { return bytes.Index(src, []byte("*/")) }

//go:noinline
func small(n int) int {
	s := make([]int64, n)
	return len(s)
}

//go:noinline
func str(b []byte) bool { return string(b) == "x" }

//go:noinline
func big() int {
	var a [1 << 20]byte
	a[len(os.Args)] = 1
	return int(a[1])
}

func main() {
	sink = []byte(os.Args[0])
	println(blockEnd([]byte("a */")), small(len(os.Args)), str(sink), big())
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/allocwhy\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	for _, c := range []struct {
		name    string
		dialect string
		release bool
	}{{"dev", "llvm", false}, {"release", "go", true}} {
		t.Run(c.name, func(t *testing.T) {
			var report bytes.Buffer
			cfg := Config{Root: root, Dir: dir, Output: filepath.Join(dir, c.name+".mlir"), OptLevel: "2", Emit: "mlir", GC: "precise",
				Dialect: c.dialect, Release: c.release, Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true, AllocReport: &report}
			if _, err := Build(cfg); err != nil {
				t.Fatal(err)
			}
			heap, mine, stored := 0, 0, false
			for line := range strings.Lines(report.String()) {
				var rec struct {
					Fn, Pos, Kind, Where, Reason string
					Final                        bool
				}
				if err := json.Unmarshal([]byte(line), &rec); err != nil {
					t.Fatalf("%v: %s", err, line)
				}
				if rec.Kind == "convert" && !rec.Final {
					t.Errorf("%s convert at %s: not final, but the back end never moves a conversion", rec.Fn, rec.Pos)
				}
				if rec.Where != "heap" {
					continue
				}
				heap++
				if rec.Reason == "" {
					t.Errorf("%s %s at %s: a heap record with no reason", rec.Fn, rec.Kind, rec.Pos)
				}
				// The report names a function of package main by its import path.
				if strings.HasPrefix(rec.Fn, "example.com/allocwhy.") {
					mine++
					t.Logf("%s %s: %s", rec.Fn, rec.Kind, rec.Reason)
					// sink = []byte(os.Args[0]) escapes: the report names
					// the store, not a frame buffer refusal.
					if rec.Fn == "example.com/allocwhy.main" && rec.Kind == "convert" && strings.Contains(rec.Reason, "stored in a global variable") {
						stored = true
					}
				}
			}
			if heap == 0 || mine == 0 {
				t.Fatalf("%d heap records, %d of package main: the report is empty", heap, mine)
			}
			if !stored {
				t.Errorf("no convert of main gives the store into sink as its reason")
			}
		})
	}
}
