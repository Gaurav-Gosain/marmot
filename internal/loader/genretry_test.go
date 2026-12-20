package loader

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestForcedGenericNoRetry: a package loaded from source only for its
// generic bodies (s, whose module is cached) needs from source only the
// packages its generic bodies instantiate. Its non-generic code instantiates
// a.Get, but that code is not compiled again, so a stays on export data and
// one type check pass is enough. The load once asked NeedSource about s
// with the package's meta key instead of its module key; no module is
// cached under that, so s counted as compiled again, it asked for a's
// generic bodies too, and every rebuild ran a second pass (tuios: sync,
// for internal/sync and internal/synctest, 3 to 4 s per rebuild).
func TestForcedGenericNoRetry(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("needs the repository")
	}
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module gr\n\ngo 1.24\n")
	write("a/a.go", "package a\n\nfunc Get[T any](x T) T { return x }\n")
	write("s/s.go", "package s\n\nimport \"gr/a\"\n\nfunc Plain() int { return a.Get(1) }\n\nfunc Wrap[T any](x T) T { return x }\n")
	write("main.go", "package main\n\nimport \"gr/s\"\n\nfunc main() { println(s.Wrap(1)) }\n")
	cache := t.TempDir()
	// The modules of the first load are cached, as the driver's
	// moduleCached has it: NeedSource is true for a module key not seen.
	var mu sync.Mutex
	cached := map[string]bool{}
	load := func() (passes int, lp *Program) {
		t.Helper()
		lp, err := Load(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
			Patterns: []string{"."}, Incremental: true, CacheDir: cache,
			Log: func(format string, args ...any) {
				if strings.HasPrefix(format, "types:") {
					mu.Lock()
					passes++
					mu.Unlock()
				}
			},
			NeedSource: func(p *packages.Package, base string) bool {
				mu.Lock()
				defer mu.Unlock()
				return p.Name == "main" || !cached[p.PkgPath+" "+base]
			}})
		if err != nil {
			t.Fatal(err)
		}
		return passes, lp
	}
	_, lp := load()
	for path, ip := range lp.Incremental {
		cached[path+" "+ip.ModBase] = true
	}
	passes, lp := load()
	if !lp.Incremental["gr/s"].FromSource {
		t.Fatalf("s: loaded from export data, want from source for Wrap's body")
	}
	if lp.Incremental["gr/a"].FromSource {
		t.Errorf("a: loaded from source, want export data: only s's non-generic code instantiates it")
	}
	if passes != 1 {
		t.Errorf("second load: %d type check passes, want 1", passes)
	}
}
