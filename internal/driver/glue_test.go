package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGlueOutput checks that the workers and web glue that a build writes
// carry the output module (glue/output.mjs) in place of its import, and
// that the result is valid JavaScript when Node is on PATH.
func TestGlueOutput(t *testing.T) {
	node, _ := exec.LookPath("node")
	for name, src := range map[string][]byte{"worker.mjs": workerMJS, "app.mjs": webAppMJS} {
		s := string(src)
		if !strings.Contains(s, "function outputLines(emit)") || strings.Contains(s, "marmot:output") || strings.Contains(s, "../glue/output.mjs") || strings.Contains(s, "export function outputLines") {
			t.Errorf("%s: no output module in place of its import", name)
		}
		if node == "" {
			continue
		}
		f := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(f, src, 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(node, "--check", f).CombinedOutput(); err != nil {
			t.Errorf("node --check %s: %v\n%s", name, err, out)
		}
	}
}
