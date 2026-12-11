package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// TestClangFreeJobs: for the link argument sets marmot uses, marmot-backend's in-process
// clang driver (MARMOT_LINK_TOOLS) prints the jobs the clang program prints, byte for byte,
// and answers the -print queries the same. Skipped without a root whose marmot-backend has
// the driver.
func TestClangFreeJobs(t *testing.T) {
	root, err := rootdir.Find()
	if err != nil {
		t.Skip("no marmot root")
	}
	backend := filepath.Join(root, "build", "bin", "marmot-backend")
	clang := llvmTool("clang")
	// A backend without the link tools also exits 0 here: it takes --version as its own flag
	// and prints LLVM's version, without "clang version".
	if v, err := exec.Command(backend, "clang", clang, "--version").CombinedOutput(); err != nil || !strings.Contains(string(v), "clang version") {
		t.Skip("marmot-backend has no in-process clang driver: build it with -DMARMOT_LINK_TOOLS=ON")
	}
	dir := t.TempDir()
	obj := filepath.Join(dir, "m.o")
	lib := filepath.Join(dir, "lib.a")
	for _, f := range []string{obj, lib} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	sets := [][]string{
		{"-o", out, obj, lib, "-lpthread", "-Wl,--gc-sections", "-Wl,-z,start-stop-gc", "-Wl,-u,rt_gc_parallel_enable"},
		{"-o", out, obj, lib, "-lpthread", "-s"},
		{"-pie", "-o", out, obj, lib, "-lpthread"},
		{"-shared", "-o", out + ".so", obj},
		{"-static", "-o", out, obj, lib},
		{"-fuse-ld=lld", "-o", out, obj},
		{"-c", filepath.Join(dir, "a.s"), "-o", obj},
		{"-print-file-name=libc.so.6"},
		{"-print-prog-name=ld"},
		{"-print-resource-dir"},
	}
	if runtime.GOOS == "linux" {
		sets = append(sets,
			[]string{"--target=aarch64-unknown-linux-gnu", "-o", out, obj},
			[]string{"--target=x86_64-unknown-linux-musl", "-static", "-o", out, obj})
	}
	for _, args := range sets {
		want, _ := exec.Command(clang, append([]string{"-###"}, args...)...).CombinedOutput()
		got, _ := exec.Command(backend, append([]string{"clang", clang, "-###"}, args...)...).CombinedOutput()
		if string(got) != string(want) {
			t.Errorf("clang -### %s:\nclang program:\n%s\nin-process:\n%s", strings.Join(args, " "), want, got)
		}
	}
}
