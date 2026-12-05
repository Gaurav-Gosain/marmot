//go:build unix

package driver

import (
	"os"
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
	// The clang the driver uses ($LLVM_BIN, the install record, Homebrew,
	// PATH), not the Makefile's default.
	clang := LLVMTool("clang")
	if _, err := os.Stat(clang); err != nil {
		t.Skipf("no clang: %v", err)
	}
	// A clang of another LLVM than the backend (from PATH) fails every wasm source on a flag;
	// say so instead.
	b := &build{cfg: Config{Root: root}}
	if err := llvmMismatch(clang, clangVersionOf(clang), b.backendLLVMVersion()); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("make", "-s", "check-syntax", "CC="+clang)
	cmd.Dir = filepath.Join(root, "runtime", "core")
	out, err := cmd.CombinedOutput()
	if err != nil {
		// Each failing source prints "check-syntax: FILE fails: " and the
		// first error line of its compile (or its first line).
		var why []string
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "== ") && strings.HasSuffix(l, ": FAIL") || strings.HasPrefix(l, "check-syntax: ") {
				why = append(why, l)
			}
		}
		t.Fatalf("make check-syntax CC=%s: %v\n%s\n\nwhole output:\n%s", clang, err, strings.Join(why, "\n"), out)
	}
	t.Logf("%s", out)
}
