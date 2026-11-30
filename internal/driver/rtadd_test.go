//go:build unix

package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// runtimeRoot is a marmot root with the sysroot manifests of linux/arm64
// (glibc and musl).
func runtimeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"build/cache/sysroot/linux-arm64", "build/cache/sysroot/linux-arm64-musl"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, d, "manifest.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// The make arguments of each target: the target's GOOS, GOARCH and LIBC,
// and its sysroot; an error that names the sysroot command when it is missing.
func TestRuntimeMakeArgs(t *testing.T) {
	root := runtimeRoot(t)
	sr := filepath.Join(root, "build/cache/sysroot")
	for _, c := range []struct {
		target string
		musl   bool
		want   []string // in the arguments
		err    string
	}{
		{"linux/arm64", false, []string{"GOOS=linux", "GOARCH=arm64", "SYSROOT_DIR=" + filepath.Join(sr, "linux-arm64")}, ""},
		{"linux/arm64", true, []string{"GOOS=linux", "GOARCH=arm64", "LIBC=musl", "SYSROOT_DIR=" + filepath.Join(sr, "linux-arm64-musl")}, ""},
		{"wasip1/wasm", false, []string{"GOOS=wasip1", "GOARCH=wasm"}, ""},
		{"linux/amd64", true, nil, "marmot sysroot add -libc musl linux/amd64"},
		{"wasip1/wasm", true, nil, "-libc musl is for Linux targets"},
		{"darwin/arm64", false, nil, "no runtime build for darwin/arm64"},
	} {
		goos, goarch, _ := strings.Cut(c.target, "/")
		if goos == runtime.GOOS && goarch == runtime.GOARCH {
			continue // the host builds without GOOS and GOARCH
		}
		if c.target == "linux/amd64" && !c.musl {
			continue
		}
		args, err := runtimeMakeArgs(root, goos, goarch, c.musl, "/llvm", "/out", "/obj", 4)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s musl=%v: got %v, want an error with %q", c.target, c.musl, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s musl=%v: %v", c.target, c.musl, err)
			continue
		}
		for _, w := range append(c.want, "OUT=/out", "OBJ=/obj", "LLVM=/llvm") {
			if !slices.Contains(args, w) {
				t.Errorf("%s musl=%v: no %q in %v", c.target, c.musl, w, args)
			}
		}
	}
	// The host: the Makefile's default target, so no GOOS or GOARCH.
	args, err := runtimeMakeArgs(root, runtime.GOOS, runtime.GOARCH, false, "/llvm", "/out", "/obj", 4)
	if err != nil || slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "GOOS=") }) {
		t.Errorf("host: %v %v", args, err)
	}
}

// RuntimeAdd runs make (a stub here) into a temporary directory, moves the
// library to the target's directory, replaces an older one, and runs one
// at a time.
func TestRuntimeAddStubMake(t *testing.T) {
	root := runtimeRoot(t)
	bin := t.TempDir()
	logf := filepath.Join(bin, "calls")
	stub := `#!/bin/sh
out=
for a in "$@"; do case $a in OUT=*) out=${a#OUT=} ;; esac; done
[ -e "$STUB_DIR/running" ] && echo overlap >> "$STUB_DIR/calls"
touch "$STUB_DIR/running"
sleep 0.2
mkdir -p "$out" && echo "$STUB_N" > "$out/librtcore.a" && touch "$out/rtcore.bc"
echo "$@" >> "$STUB_DIR/calls"
rm -f "$STUB_DIR/running"
`
	if err := os.WriteFile(filepath.Join(bin, "make"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("STUB_DIR", bin)
	t.Setenv("LLVM_BIN", filepath.Join(bin, "llvm", "bin"))
	t.Setenv("STUB_N", "1")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { _, errs[i] = RuntimeAdd(root, "linux", "arm64", true, func(string) {}) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	calls, _ := os.ReadFile(logf)
	if strings.Contains(string(calls), "overlap") {
		t.Errorf("two runtime builds ran at once:\n%s", calls)
	}
	if !strings.Contains(string(calls), "LIBC=musl") || !strings.Contains(string(calls), "CC="+filepath.Join(bin, "llvm", "bin", "clang")) {
		t.Errorf("make arguments:\n%s", calls)
	}
	dir := RuntimeDir(root, "linux", "arm64", true)
	if !RuntimeInstalled(root, "linux", "arm64", true) {
		t.Fatalf("no librtcore.a in %s", dir)
	}
	t.Setenv("STUB_N", "2")
	if _, err := RuntimeAdd(root, "linux", "arm64", true, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "librtcore.a")); strings.TrimSpace(string(b)) != "2" {
		t.Errorf("the second run did not replace the library: %q", b)
	}
	if ents, _ := filepath.Glob(filepath.Join(root, "build/lib/.runtime-*")); len(ents) != 0 {
		t.Errorf("temporary directories left: %v", ents)
	}
}
