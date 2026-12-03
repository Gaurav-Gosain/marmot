package driver

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The models in verify/model transcribe runtime functions, and verify/model/pins.txt pins each
// one by a hash of its text. Every land runs this package's tests, so a change to a pinned
// function fails here until its model is read again and the pin updated (verify/model
// TestPins prints the new line). Before, only a run of verify/model caught it, and no land gate
// ran that.
func TestModelPins(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go on PATH")
	}
	root, _ := filepath.Abs("../..")
	cmd := exec.Command(gobin, "test", "-count=1", "-run", "^(TestPins|TestPinsCover)$", "./verify/model")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verify/model pins: %v\n%s", err, out)
	}
}
