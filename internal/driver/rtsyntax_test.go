//go:build unix

package driver

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRuntimeSyntax runs make check-syntax in runtime/core: every C source
// compiled to /dev/null for each runtime target (linux amd64 and
// arm64, wasip1 with Asyncify and JSPI, darwin when a macOS SDK is found),
// with and without the trace and race hooks. A preprocessor guard that
// leaves a call without its definition on one target (sched.c called
// dit_switch, defined only for threaded systems, so the wasip1 runtime did
// not build) fails here in seconds instead of in a full runtime build, and
// so does code the target's backend rejects (rt_alloc_slow called
// __builtin_return_address, which wasm has not, and -fsyntax-only passed it).
func TestRuntimeSyntax(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("no make")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("make", "-s", "check-syntax")
	cmd.Dir = filepath.Join(root, "runtime", "core")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "clang: No such file") || strings.Contains(string(out), "clang: not found") {
			t.Skip("no clang")
		}
		t.Fatalf("make check-syntax: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
