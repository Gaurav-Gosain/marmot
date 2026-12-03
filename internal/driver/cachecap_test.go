package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// TestCacheCapBuilds builds programs of different std packages one after
// another on one cache with a small MARMOT_CACHE_MAX_MB, with background
// tier 1 in sync mode (its -O 2 objects go into the cache too), and checks
// after each build, when no build or runner is left, that the cache is
// within the cap. The builds start 31 s apart: a build trims at its end,
// at most once in 30 s (rootdir trimInterval). Before, a trim kept every
// file used in the last 10 minutes, so builds in quick succession grew the
// cache without bound (golars: 12 GB under a 4 GB cap in 6 test builds).
func TestCacheCapBuilds(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds 4 programs with tier 1, 31 s apart (3 to 6 min): set MARMOT_TEST_SLOW=1 to run it")
	}
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(real, "build", "bin", "marmot")
	for _, p := range []string{marmot, filepath.Join(real, "build", "bin", "marmot-backend")} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("no %s", p)
		}
	}
	root := t.TempDir()
	privateRoot(t, real, root)
	const capMB = 24
	progs := [][]string{
		{"fmt"},
		{"encoding/json", "fmt"},
		{"net/url", "text/template"},
		{"compress/gzip", "crypto/sha256", "encoding/hex"},
	}
	for i, imports := range progs {
		if i > 0 {
			time.Sleep(31 * time.Second)
		}
		src := t.TempDir()
		var b strings.Builder
		fmt.Fprintf(&b, "package main\n\nimport (\n")
		for _, p := range imports {
			fmt.Fprintf(&b, "\t_ %q\n", p)
		}
		b.WriteString(")\n\nfunc main() { println(\"cap\") }\n")
		if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module example.com/cap\n\ngo 1.24\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(marmot, "build", "-o", filepath.Join(src, "p"), ".")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, fmt.Sprintf("MARMOT_CACHE_MAX_MB=%d", capMB), "MARMOT_TIER1=sync", "MARMOT_STD_AUTO=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %d: %v\n%s", i, err, out)
		}
		size, files := rootdir.CacheSize(root)
		t.Logf("after build %d (%s): %.1f MB in %d files", i, strings.Join(imports, " "), float64(size)/(1<<20), files)
		if size > capMB<<20 {
			t.Errorf("after build %d the cache has %.1f MB, over the %d MB cap: %s", i, float64(size)/(1<<20), capMB, cacheKinds(root))
		}
	}
}

// cacheKinds is the size of each top directory of the cache, largest first.
func cacheKinds(root string) string {
	dir := rootdir.CacheDir(root)
	sizes := map[string]int64{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		top, _, _ := strings.Cut(rel, string(filepath.Separator))
		if info, err := d.Info(); err == nil {
			sizes[top] += info.Size()
		}
		return nil
	})
	var names []string
	for n := range sizes {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return sizes[names[i]] > sizes[names[j]] })
	var parts []string
	for _, n := range names {
		parts = append(parts, fmt.Sprintf("%s %.1f MB", n, float64(sizes[n])/(1<<20)))
	}
	return strings.Join(parts, ", ")
}
