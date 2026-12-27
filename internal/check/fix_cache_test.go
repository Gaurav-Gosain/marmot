package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func putFixFile(t *testing.T, dir, name, src string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func fixText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFixStaleCache(t *testing.T) {
	for _, tc := range []struct{ check, old, next, want string }{
		{"fmt", "var   X=3", "var   X=9", "var X = 9"},
		{"modernize", "var X interface{}", "var X [10]float32", "var X [10]float32"},
	} {
		t.Run(tc.check, func(t *testing.T) {
			t.Setenv("GOWORK", "off")
			dir := t.TempDir()
			putFixFile(t, dir, "go.mod", "module example.org/p\n\ngo 1.26\n")
			path := putFixFile(t, dir, "a.go", "package p\n"+tc.old+"\n")
			st, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			opts := FixOptions{Dir: dir, Only: []string{tc.check}, CacheDir: t.TempDir(), Diff: true}
			preview, err := Fix(opts)
			if err != nil || preview.Diff == "" {
				t.Fatalf("preview: %+v %v", preview, err)
			}
			if len(tc.old) != len(tc.next) {
				t.Fatal("test inputs differ in size")
			}
			putFixFile(t, dir, "a.go", "package p\n"+tc.next+"\n")
			if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
				t.Fatal(err)
			}
			opts.Diff = false
			r, err := Fix(opts)
			if got := fixText(t, path); err != nil || !strings.Contains(got, tc.want) {
				t.Fatalf("result %+v, error %v, source %q", r, err, got)
			}
		})
	}
}
