package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// sourceKeyRoot returns a private root and a function that writes a file
// with a time in the past, for builds whose modules are keyed by source.
func sourceKeyRoot(t *testing.T) (root, r string, write func(file, text string)) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds programs")
	}
	if root = os.Getenv("MARMOT_ROOT"); root == "" {
		var err error
		if root, err = filepath.Abs("../.."); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_INCREMENTAL", "0")
	t.Setenv("TMPDIR", t.TempDir())
	r = filepath.Join(t.TempDir(), "root")
	privateRoot(t, root, r)
	stamp := time.Now().Add(-time.Hour)
	return root, r, func(file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		stamp = stamp.Add(time.Minute)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
}

func buildAndRun(t *testing.T, cfg Config) (out, log string) {
	t.Helper()
	var buf bytes.Buffer
	cfg.Stderr, cfg.Verbose = &buf, true
	cfg.Emit, cfg.GC, cfg.OptLevel, cfg.Patterns = "exe", "precise", "2", []string{"."}
	if _, err := Build(cfg); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
	got, err := exec.Command(cfg.Output).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, got, buf.String())
	}
	return strings.TrimSpace(string(got)), buf.String()
}

// TestHostPackageEdit changes a host package between two builds. The first
// load of a program that imports one has no host packages, and its source
// keys must not stay for the second load.
func TestHostPackageEdit(t *testing.T) {
	root, r, write := sourceKeyRoot(t)
	for _, d := range []string{"web", "workers", "internal"} {
		if err := os.Symlink(filepath.Join(root, d), filepath.Join(r, d)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(r, "vec"), os.DirFS(filepath.Join(root, "vec"))); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	write(filepath.Join(src, "go.mod"), "module example.com/hostedit\n\ngo 1.24\n")
	write(filepath.Join(src, "main.go"), "package main\n\nimport \"github.com/Gaurav-Gosain/marmot/vec\"\n\nfunc main() { println(vec.EditedByTest) }\n")
	for _, v := range []string{"1", "2"} {
		write(filepath.Join(r, "vec", "edited.go"), "package vec\n\nconst EditedByTest = "+v+"\n")
		// Work: the executable cache does not answer.
		if got, log := buildAndRun(t, Config{Root: r, Dir: src, Output: filepath.Join(t.TempDir(), "out"), Work: true}); got != v {
			t.Errorf("the program printed %q, want %s\n%s", got, v, log)
		}
	}
}

// TestGoasmSwapBuild builds a program with a package whose assembly the
// importer takes in place of its Go fallback. The parser then reads another
// text than the file has, which is not an edit during the build.
func TestGoasmSwapBuild(t *testing.T) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("the assembly importer runs on linux/amd64 and linux/arm64")
	}
	_, r, write := sourceKeyRoot(t)
	t.Setenv("MARMOT_GOASM", "1")
	src := t.TempDir()
	write(filepath.Join(src, "go.mod"), "module sv\n\ngo 1.24\n")
	write(filepath.Join(src, "main.go"), "package main\n\nimport \"sv/p\"\n\nfunc main() { println(p.Add(2, 3), p.K()) }\n")
	write(filepath.Join(src, "q/q.go"), "package q\n\nfunc Three() int { return 3 }\n")
	write(filepath.Join(src, "p/p_generic.go"), "//go:build purego || !(amd64 || arm64)\n\npackage p\n\nfunc Add(a, b int64) int64 { return a + b }\n\nfunc K() int { return 3 }\n")
	write(filepath.Join(src, "p/p_asm.go"), "//go:build !purego && (amd64 || arm64)\n\npackage p\n\nimport \"sv/q\"\n\n//go:noescape\nfunc Add(a, b int64) int64\n\nfunc K() int { return q.Three() }\n")
	write(filepath.Join(src, "p/add_amd64.s"), "//go:build !purego\n\n#include \"textflag.h\"\n\nTEXT ·Add(SB), NOSPLIT, $0-24\n\tMOVQ a+0(FP), AX\n\tADDQ b+8(FP), AX\n\tMOVQ AX, ret+16(FP)\n\tRET\n")
	write(filepath.Join(src, "p/add_arm64.s"), "//go:build !purego\n\n#include \"textflag.h\"\n\nTEXT ·Add(SB), NOSPLIT, $0-24\n\tMOVD a+0(FP), R0\n\tMOVD b+8(FP), R1\n\tADD R1, R0\n\tMOVD R0, ret+16(FP)\n\tRET\n")
	cfg := Config{Root: r, Dir: src, Output: filepath.Join(t.TempDir(), "out")}
	for i := range 2 {
		got, log := buildAndRun(t, cfg)
		if got != "5 3" {
			t.Errorf("build %d: the program printed %q, want 5 3\n%s", i+1, got, log)
		}
		if i == 1 && !strings.Contains(log, "up to date (") {
			t.Errorf("the unchanged program was built again\n%s", log)
		}
	}
}
