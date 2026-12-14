package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestFindLibdevice: the first root with libdevice wins; roots without one,
// and a directory in its place, are skipped.
func TestFindLibdevice(t *testing.T) {
	dir := t.TempDir()
	none := filepath.Join(dir, "none")
	bad := filepath.Join(dir, "bad")
	if err := os.MkdirAll(filepath.Join(bad, libdeviceRel), 0o755); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, n := range []string{"a", "b"} {
		p := filepath.Join(dir, n, libdeviceRel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("BC"), 0o644); err != nil {
			t.Fatal(err)
		}
		want = append(want, p)
	}
	if got := findLibdevice([]string{none, bad, filepath.Join(dir, "a"), filepath.Join(dir, "b")}); got != want[0] {
		t.Errorf("findLibdevice = %q, want %q", got, want[0])
	}
	if got := findLibdevice([]string{none, bad}); got != "" {
		t.Errorf("findLibdevice without a toolkit = %q, want \"\"", got)
	}
}

// TestGPUFastWithoutToolkit: a -gpu=fast build without a toolkit goes on
// with Go's math code and says so; a strict one fails.
func TestGPUFastWithoutToolkit(t *testing.T) {
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	t.Setenv("CUDA_PATH", empty)
	t.Setenv("CUDA_HOME", "")
	if findLibdevice(cudaRoots()) != "" {
		t.Skip("a CUDA toolkit is installed in a usual directory")
	}
	var out bytes.Buffer
	b := &build{cfg: Config{GPU: "sm_75", GPUFast: true, Stderr: &out}}
	if err := b.checkGPUFast(); err != nil || b.gpuLibdevice() != "" {
		t.Fatalf("checkGPUFast = %v, libdevice %q; want nil and \"\"", err, b.gpuLibdevice())
	}
	if out.String() == "" {
		t.Error("no message about the missing toolkit")
	}
	b = &build{cfg: Config{GPU: "sm_75", GPUFast: true, GPUStrict: true, Stderr: &out}}
	if err := b.checkGPUFast(); err == nil {
		t.Error("strict -gpu=fast without a toolkit: no error")
	}
}
