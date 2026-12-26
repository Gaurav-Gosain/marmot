package check

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzerWriter(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("original"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	files := []*fileState{
		{path: a, old: []byte("original"), new: []byte("edited")},
		{path: b, old: []byte("stale"), new: []byte("edited")},
	}
	res := &FixResult{}
	res.writeFiles(files, true)
	for _, path := range []string{a, b} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
			t.Errorf("partial batch at %s: %q, %v", path, data, err)
		}
	}
}

func TestAnalyzerWriteCount(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can stage files in a read-only directory")
	}
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.org/f\n\ngo 1.26\n", "a.go": "package p\nvar   X=3\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0755)
	r, err := Fix(FixOptions{Dir: dir, Only: []string{"fmt"}, CacheDir: t.TempDir()})
	if err == nil || r == nil || len(r.Applied) != 0 {
		t.Fatalf("unexpected result: %+v %v", r, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(data) != "package p\nvar   X=3\n" {
		t.Fatalf("source changed: %q", data)
	}
}
