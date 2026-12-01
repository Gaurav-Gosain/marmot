package loader

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// MARMOT_FASTSTART=1: go env runs once per variable and environment;
// without the switch, every call runs go env. A fake go on PATH counts.
func TestGoEnvMemo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	fake := "#!/bin/sh\necho x >> " + count + "\necho /fake/goroot\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	runs := func() int {
		data, _ := os.ReadFile(count)
		return strings.Count(string(data), "x")
	}
	for _, c := range []struct {
		fast string
		want int
	}{{"", 3}, {"1", 1}} {
		os.Remove(count)
		t.Setenv("MARMOT_FASTSTART", c.fast)
		goEnvMemo.Clear()
		for range 3 {
			if v, err := goEnv("GOROOT"); err != nil || v != "/fake/goroot" {
				t.Fatalf("goEnv = %q, %v", v, err)
			}
		}
		if got := runs(); got != c.want {
			t.Errorf("MARMOT_FASTSTART=%q: go env ran %d times, want %d", c.fast, got, c.want)
		}
	}
	// Another environment asks again.
	os.Remove(count)
	t.Setenv("MARMOT_FASTSTART", "1")
	goEnvMemo.Clear()
	t.Setenv("GOTOOLCHAIN", "marmot-test-a") // the job may export GOTOOLCHAIN=local already
	goEnv("GOROOT")
	t.Setenv("GOTOOLCHAIN", "marmot-test-b")
	goEnv("GOROOT")
	if got := runs(); got != 2 {
		t.Errorf("a changed GOTOOLCHAIN: go env ran %d times, want 2", got)
	}
}
