package pkgdoc

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/play"
)

// TestRunAssetsComplete copies the real run assets of internal/play and
// checks that every module the copied files name is in the site.
func TestRunAssetsComplete(t *testing.T) {
	out := t.TempDir()
	s := &site{opt: Options{Out: out, Run: play.RunAssets()}}
	if err := s.runFiles("run-worker.js", map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(out, "_static", "run")
	copied := os.DirFS(dir)
	names, _ := fs.Glob(copied, "*.js")
	if len(names) < 3 {
		t.Errorf("copied %v, want run-worker.js, wasi.js and memfs.js at least", names)
	}
	for _, n := range names {
		b, _ := fs.ReadFile(copied, n)
		for _, m := range relImport.FindAllSubmatch(b, -1) {
			if _, err := os.Stat(filepath.Join(dir, string(m[1]))); err != nil {
				t.Errorf("%s names %s, which is not in the site", n, m[1])
			}
		}
	}
}
