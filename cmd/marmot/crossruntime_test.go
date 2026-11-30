package main

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// A static linux/arm64 build after the one setup step, marmot sysroot add
// -libc musl linux/arm64, with no make by hand: sysroot add builds the
// target's runtime too. Before, the build stopped on the missing
// build/lib/linux-arm64-musl/librtcore.a. Needs the network (Debian and
// musl), make and clang; builds marmot from this tree into a private root
// with the backend of MARMOT_ROOT (default: this checkout).
func TestCrossStaticNoMake(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("fetches a sysroot and builds musl and the runtime (2 to 5 min): set MARMOT_TEST_SLOW=1 to run it")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("cross target linux/arm64 from linux/amd64 only")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "root")
	bin := filepath.Join(p, "build", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Join(root, "build", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() != "marmot" {
			if err := os.Symlink(filepath.Join(root, "build", "bin", e.Name()), filepath.Join(bin, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, l := range []string{"lib", "runtime"} {
		if err := os.Symlink(filepath.Join(root, l), filepath.Join(p, l)); err != nil {
			t.Fatal(err)
		}
	}
	// A copy: the runtime goes into build/lib.
	if out, err := exec.Command("cp", "-a", filepath.Join(root, "build", "lib"), filepath.Join(p, "build", "lib")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v\n%s", err, out)
	}
	_ = os.RemoveAll(filepath.Join(p, "build", "lib", "linux-arm64-musl"))
	marmot := filepath.Join(bin, "marmot")
	if out, err := exec.Command("go", "build", "-o", marmot, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := func(d string, args ...string) {
		t.Helper()
		c := exec.Command(marmot, args...)
		c.Dir, c.Env = d, append(os.Environ(), "MARMOT_ROOT="+p, "MARMOT_DAEMON=0", "MARMOT_TIER1=0")
		out, err := c.CombinedOutput()
		t.Logf("marmot %v:\n%s", args, out)
		if err != nil {
			t.Fatalf("marmot %v: %v", args, err)
		}
	}
	run(dir, "sysroot", "add", "-libc", "musl", "linux/arm64")
	src := filepath.Join(dir, "hello")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module example.com/hello\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"hello\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "hello-arm64")
	run(src, "build", "-static", "-target", "linux/arm64", "-o", exe, ".")
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }() // read only
	if f.Machine != elf.EM_AARCH64 {
		t.Errorf("machine %v, want EM_AARCH64", f.Machine)
	}
	for _, prog := range f.Progs {
		if prog.Type == elf.PT_INTERP {
			t.Errorf("a PT_INTERP header: not a static executable")
		}
	}
}
