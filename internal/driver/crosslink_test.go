package driver

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// -static builds use the musl triple, the musl sysroot and runtime, and
// gcc's files from the glibc sysroot.
func TestStaticTargets(t *testing.T) {
	root := t.TempDir()
	mk := func(p string) {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk("build/cache/sysroot/linux-arm64/usr/lib/gcc/aarch64-linux-gnu/12")
	mk("build/cache/sysroot/linux-arm64-musl")
	if err := os.WriteFile(filepath.Join(root, "build/cache/sysroot/linux-arm64-musl/manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &build{cfg: Config{Root: root, Static: true}, goos: "linux", goarch: "arm64"}
	if got := b.cTriple(); got != "aarch64-linux-musl" {
		t.Errorf("cTriple = %s", got)
	}
	if got, want := b.rtLib("librtcore.a"), filepath.Join(root, "build/lib/linux-arm64-musl/librtcore.a"); got != want {
		t.Errorf("rtLib = %s, want %s", got, want)
	}
	sr := b.crossSysroot()
	if want := filepath.Join(root, "build/cache/sysroot/linux-arm64-musl"); sr != want {
		t.Errorf("crossSysroot = %s, want %s", sr, want)
	}
	if got, want := b.gccDir(sr), filepath.Join(root, "build/cache/sysroot/linux-arm64/usr/lib/gcc/aarch64-linux-gnu/12"); got != want {
		t.Errorf("gccDir = %s, want %s", got, want)
	}
	b.cfg.Static = false
	if got := b.cTriple(); got != "aarch64-linux-gnu" {
		t.Errorf("cTriple without -static = %s", got)
	}
	if sr := b.crossSysroot(); sr != "" {
		t.Errorf("crossSysroot without the glibc sysroot's manifest = %s", sr)
	}
}

func TestStaticNeedsLinux(t *testing.T) {
	_, err := Build(Config{Root: t.TempDir(), Static: true, Target: "darwin/arm64", Patterns: []string{"."}})
	if err == nil || !strings.Contains(err.Error(), "-static links Linux executables") {
		t.Fatalf("-static for darwin: %v", err)
	}
}

// A build with no runtime core library for its target fails before the
// compile and names the make command for that target.
func TestRuntimeMissing(t *testing.T) {
	root := t.TempDir()
	host := runtime.GOOS + "/" + runtime.GOARCH
	other := "linux/arm64"
	if host == other {
		other = "linux/amd64"
	}
	oos, oarch, _ := strings.Cut(other, "/")
	for _, c := range []struct {
		target string
		static bool
		want   string
	}{
		{"linux/arm64", true, "make -C runtime/core GOOS=linux GOARCH=arm64 LIBC=musl"},
		{"linux/amd64", true, "make -C runtime/core GOOS=linux GOARCH=amd64 LIBC=musl"},
		{other, false, "make -C runtime/core GOOS=" + oos + " GOARCH=" + oarch},
		{"wasip1/wasm", false, "make -C runtime/core GOOS=wasip1 GOARCH=wasm"},
		{host, false, "make rtcore"},
	} {
		// Dir has no Go package: an error from a later step would be another one.
		_, err := Build(Config{Root: root, Dir: t.TempDir(), Static: c.static, Target: c.target, Emit: "exe", Patterns: []string{"."}, Stderr: io.Discard})
		if err == nil || !strings.Contains(err.Error(), "librtcore.a is missing; run \""+c.want+"\" in "+root) {
			t.Errorf("%s static=%v: got %v, want the command %q", c.target, c.static, err, c.want)
		}
	}
	b := &build{cfg: Config{Root: root, Emit: "obj"}, goos: "linux", goarch: "arm64"}
	if err := b.checkRuntime(); err != nil {
		t.Errorf("-emit obj needs no runtime: %v", err)
	}
	mk := filepath.Join(root, "build/lib/linux-arm64-musl")
	if err := os.MkdirAll(mk, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mk, "librtcore.a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	b = &build{cfg: Config{Root: root, Emit: "exe", Static: true}, goos: "linux", goarch: "arm64"}
	if err := b.checkRuntime(); err != nil {
		t.Errorf("with the library: %v", err)
	}
}
