package driver

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The Node tests of the JavaScript hosts that marmot writes or ships:
// app.mjs and worker.mjs (what they report for fds 0 to 2) and
// lib/wasm/wasm_exec.js (the js/wasm host: frames, values, timers, exits,
// nested calls). They need node and no compiler.
func TestJSHostsNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	for _, f := range []string{"tests/wasm/web/fdstat.test.mjs", "tests/wasm/js/host.test.mjs"} {
		t.Run(filepath.Base(f), func(t *testing.T) {
			out, err := exec.Command(node, "--test", filepath.Join("..", "..", f)).CombinedOutput()
			if err != nil {
				t.Errorf("node --test %s: %v\n%s", f, err, out)
			}
		})
	}
}
