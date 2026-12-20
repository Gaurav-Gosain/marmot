package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A mode, a -bflags entry or a .exit golden that conform does not understand is an error. Before,
// each was dropped or read as 0, and the run passed without testing what it was asked to.
func TestBuildConfigsRejects(t *testing.T) {
	for _, c := range []struct{ modes, bflags string }{
		{"relase", ""},
		{"dev,relase", ""},
		{"Ox", ""},
		{"", "lto:-flto"},
		{"", "=-flto"},
	} {
		matrix := c.modes == ""
		if cs, err := buildConfigs(c.modes, matrix, c.bflags, ""); err == nil {
			t.Errorf("buildConfigs(%q, -bflags %q) = %d configs, want an error", c.modes, c.bflags, len(cs))
		}
	}
	cs, err := buildConfigs("dev,release,O2", false, "", "")
	if err != nil || len(cs) != 3 {
		t.Errorf("buildConfigs(dev,release,O2) = %d configs, %v; want 3", len(cs), err)
	}
	if cs, err := buildConfigs("", true, "lto=-flto", ""); err != nil || len(cs) != 4 {
		t.Errorf("buildConfigs(-matrix -bflags lto=-flto) = %d configs, %v; want 4", len(cs), err)
	}
}

func TestParseExit(t *testing.T) {
	if n, err := parseExit([]byte("2\n")); err != nil || n != 2 {
		t.Errorf("parseExit(2) = %d, %v", n, err)
	}
	for _, s := range []string{"", "exit 2", "two"} {
		if _, err := parseExit([]byte(s)); err == nil {
			t.Errorf("parseExit(%q) has no error", s)
		}
	}
}

// A test outside tests/goroot with an empty .out and no .err or .exit checks only that the
// program exits 0. It needs a real .out, or a line "// conform: empty output" in its source
// that says the empty output is the check. (goroot tests panic when they fail.)
func TestEmptyGoldens(t *testing.T) {
	err := filepath.WalkDir("../run", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".out") {
			return err
		}
		b := strings.TrimSuffix(p, ".out")
		if st, _ := os.Stat(p); st.Size() > 0 {
			return nil
		}
		for _, ext := range []string{".err", ".exit"} {
			if _, err := os.Stat(b + ext); err == nil {
				return nil
			}
		}
		if src, err := os.ReadFile(b + ".go"); err == nil && strings.Contains(string(src), "// conform: empty output") {
			return nil
		}
		t.Errorf("%s is empty and has no .err or .exit: write a real .out, or add \"// conform: empty output\" to the source", p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// discover fails on a tree it cannot read, and reports a world test it skips, so the caller can
// count it (-max-skips).
func TestDiscoverErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "run"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := discover(dir, "", nil); err == nil || !strings.Contains(err.Error(), "goroot") {
		t.Errorf("discover without tests/goroot: err = %v, want an error naming goroot", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "goroot"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(dir, "world", "w")
	if err := os.MkdirAll(w, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(w, "go.mod"), []byte("module w\n\ngo 1.24\n\nrequire example.invalid/none v1.0.0\n"), 0o644)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	out, skips, err := discover(dir, "", nil)
	if err != nil || len(out) != 0 || len(skips) != 1 || !strings.HasPrefix(skips[0], "world/w: ") {
		t.Errorf("discover with an unavailable world module = %q, skips %q, %v; want no test and one skip", out, skips, err)
	}
}
