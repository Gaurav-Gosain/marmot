package driver

import (
	"bytes"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLayoutPadValue(t *testing.T) {
	for v, want := range map[string]int{"": 0, "0": 0, "16": 16, "4096": 4096} {
		t.Setenv("MARMOT_LAYOUT_PAD", v)
		if n, err := layoutPad(); err != nil || n != want {
			t.Errorf("MARMOT_LAYOUT_PAD=%q: %d, %v; want %d", v, n, err, want)
		}
	}
	for _, v := range []string{"8", "-16", "4112", "x"} {
		t.Setenv("MARMOT_LAYOUT_PAD", v)
		if _, err := layoutPad(); err == nil {
			t.Errorf("MARMOT_LAYOUT_PAD=%q: no error", v)
		}
	}
	for _, c := range []struct{ goos, goarch, want string }{
		{"linux", "amd64", ".fill 32, 1, 0xcc"},
		{"linux", "arm64", ".fill 8, 4, 0xd4200000"},
		{"darwin", "arm64", ".no_dead_strip _marmot_layout_pad"},
	} {
		if s := layoutPadText(c.goos, c.goarch, 32); !strings.Contains(s, c.want) {
			t.Errorf("%s/%s pad text lacks %q:\n%s", c.goos, c.goarch, c.want, s)
		}
	}
}

// Two pads give two executables with a warm cache (the stamp, the link's key,
// has the pad), main.main moves by the pad, the program prints the same, and
// a second build at the same pad is up to date.
func TestLayoutPadBuild(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" || runtime.GOOS != "linux" {
		t.Skip("builds a program 3 times (Linux, ELF symbols): set MARMOT_TEST_SLOW=1 to run it")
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
	t.Setenv("MARMOT_DAEMON", "0")
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_KEEP_SYMBOLS", "1")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "go.mod"), []byte("module example.com/pad\n\ngo 1.24\n"), 0o644)
	os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"pad\", 6*7) }\n"), 0o644)
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	build := func(pad, out string) (string, []byte) {
		t.Helper()
		t.Setenv("MARMOT_LAYOUT_PAD", pad)
		var log bytes.Buffer
		cfg := Config{Root: r, Dir: src, Output: filepath.Join(dir, out), Emit: "exe", GC: "precise", OptLevel: "2", Patterns: []string{"."}, Stderr: &log, Verbose: true}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("pad %s: %v\n%s", pad, err, log.String())
		}
		data, err := os.ReadFile(cfg.Output)
		if err != nil {
			t.Fatal(err)
		}
		return log.String(), data
	}
	mainAddr := func(path string) uint64 {
		t.Helper()
		f, err := elf.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		syms, _ := f.Symbols()
		for _, s := range syms {
			if s.Name == "main.main" {
				return s.Value
			}
		}
		t.Fatalf("%s: no main.main", path)
		return 0
	}
	_, b0 := build("", "out")
	_, b16 := build("16", "out") // same output path, warm cache: must link again
	if bytes.Equal(b0, b16) {
		t.Fatal("pad 16 gave the same executable as no pad: the stamp does not have the pad")
	}
	os.WriteFile(filepath.Join(dir, "b0"), b0, 0o755)
	if d := mainAddr(filepath.Join(dir, "out")) - mainAddr(filepath.Join(dir, "b0")); d != 16 {
		t.Errorf("main.main moved by %d bytes with pad 16, want 16", d)
	}
	for _, p := range []string{filepath.Join(dir, "b0"), filepath.Join(dir, "out")} {
		if out, err := exec.Command(p).CombinedOutput(); err != nil || string(out) != "pad 42\n" {
			t.Errorf("%s: %q, %v", p, out, err)
		}
	}
	if log, _ := build("16", "out"); !strings.Contains(log, "up to date") {
		t.Errorf("a second build at pad 16 was not up to date:\n%s", log)
	}
}
