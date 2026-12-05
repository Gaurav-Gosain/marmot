package play

import (
	"os/exec"
	"testing"
)

// TestWasiHost runs static/run/wasi_test.mjs: the playground's WASI host has every call of
// preview 1, none answers ENOSYS, and a program gets an in-memory file system by default.
func TestWasiHost(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	out, err := exec.Command(node, "static/run/wasi_test.mjs").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
