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
	err := checkEmptyGoldens("..", func(p string) {
		t.Errorf("%s is empty and has no .err or .exit: write a real .out, or add \"// conform: empty output\" to the source", p)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkEmptyGoldens(root string, report func(string)) error {
	for _, tree := range []string{"run", "world"} {
		base := filepath.Join(root, tree)
		err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if tree == "world" && p != base && filepath.Dir(p) != base {
					return filepath.SkipDir // dependencies inside a world module
				}
				return nil
			}
			// Split NAME.out[.GOARCH] without splitting dots in NAME.
			out, arch := p, ""
			if filepath.Ext(p) != ".out" {
				arch = filepath.Ext(p)
				out = strings.TrimSuffix(p, arch)
			}
			if filepath.Ext(out) != ".out" || tree == "world" && filepath.Base(out) != "golden.out" {
				return nil
			}
			st, err := os.Stat(p)
			if err != nil || st.Size() > 0 {
				return err
			}
			b := strings.TrimSuffix(out, ".out")
			for _, ext := range []string{".err", ".exit"} {
				if fileExists(b+ext+arch) || fileExists(b+ext) {
					return nil
				}
			}
			source := b + ".go"
			if tree == "world" {
				source = filepath.Join(filepath.Dir(p), "main.go")
			}
			if src, err := os.ReadFile(source); err == nil && strings.Contains(string(src), "// conform: empty output") {
				return nil
			}
			report(p)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func TestEmptyGoldenVariants(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"run/core/x.go": "package main", "run/core/x.out": "ok", "run/core/x.out.wasm": "",
		"world/w/main.go": "package main", "world/w/golden.out": "",
		"world/marked/main.go": "package main\n// conform: empty output", "world/marked/golden.out": "",
		"run/core/y.out.arm64": "", "run/core/y.err.arm64": "error",
		"world/z/golden.out.wasm": "", "world/z/golden.exit": "2",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	if err := checkEmptyGoldens(root, func(p string) {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.ToSlash(rel))
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "run/core/x.out.wasm,world/w/golden.out" {
		t.Errorf("unexpected empty goldens %v", got)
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
	// A regular file in place of the directory fails ReadDir even as root.
	world := filepath.Join(dir, "world")
	if err := os.WriteFile(world, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := discover(dir, "", nil); err == nil || !strings.Contains(err.Error(), "world") {
		t.Errorf("discover with unreadable world: err = %v, want an error naming world", err)
	}
	if err := os.Remove(world); err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(world, "w")
	if err := os.MkdirAll(w, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(w, "requires"), []byte("# a requirement that is never met\nfalse\n"), 0o644)
	out, skips, err := discover(dir, "", nil)
	if err != nil || len(out) != 0 || len(skips) != 1 || !strings.HasPrefix(skips[0], "world/w: needs ") {
		t.Errorf("discover with a requirement that is not met = %q, skips %q, %v; want no test and one skip", out, skips, err)
	}
}
