package driver

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// TestPartsFollowTags interrupts a build between a later part and the
// first part. The package key is the same in both builds, but the escape
// tags differ. The complete package of the first build must stay a hit
// with its own part, and the second build's part must not enter it.
func TestPartsFollowTags(t *testing.T) {
	for _, tc := range []struct{ name, first, second string }{
		{"keeps-then-not", "kept", "free"},
		{"not-then-keeps", "free", "kept"},
		{"same", "kept", "kept"},
		{"no-tags", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "build", "cache", "mlir"), 0o755); err != nil {
				t.Fatal(err)
			}
			writer := func(tags string) *build {
				b := &build{cfg: Config{Root: root, Emit: "exe"}, pins: rootdir.NewPins(root), work: t.TempDir(), tagKeys: []string{tags}}
				t.Cleanup(b.pins.End)
				return b
			}
			part := func(b *build, tags string) {
				t.Helper()
				var failed atomic.Bool
				m := codegen.Module{Text: new(codegen.Text)}
				m.Text.Prepend("module { llvm.func @part_" + tags + "() }\n")
				if err := b.spillPart(0, 1, &m, true, &failed, []string{"pkg"}, 1); err != nil || failed.Load() {
					t.Fatalf("part of %q: %v, failed %v", tags, err, failed.Load())
				}
			}
			a, b := writer(tc.first), writer(tc.second)
			part(a, tc.first)
			if a.saveModule("pkg", a.escSum(0), [][]byte{[]byte(partsHeader + "2\nmodule {}\n")}) == "" {
				t.Fatal("first part not saved")
			}
			part(b, tc.second) // and the build ends here
			paths, esc, _, ok := writer(tc.first).cachedParts("pkg")
			if !ok || len(paths) != 2 || esc != a.escSum(0) {
				t.Fatalf("cachedParts: %v, tags %q, hit %v", paths, esc, ok)
			}
			data, err := os.ReadFile(paths[1])
			if err != nil || !strings.Contains(string(data), "@part_"+tc.first+"()") {
				t.Errorf("the package of tags %q has the part %q (%v)", tc.first, data, err)
			}
		})
	}
}
