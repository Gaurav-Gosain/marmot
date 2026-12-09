package loader

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestJSFileName checks the file names of std files under the js target:
// js files are left out, wasip1 files get a name that GOOS=js selects.
func TestJSFileName(t *testing.T) {
	for _, c := range []struct {
		in, out string
		keep    bool
	}{
		{"zgoos_wasip1.go", "zgoos_wasip1_js.go", true},
		{"fs_wasip1_wasm.go", "fs_wasip1_js_wasm.go", true},
		{"x_wasip1_test.go", "x_wasip1_js_test.go", true},
		{"x_wasip1_wasm_test.go", "x_wasip1_js_wasm_test.go", true},
		{"fs_js.go", "", false},
		{"js_wasm.go", "js_wasm.go", true}, // the element before the first _ is no suffix: GOARCH wasm alone
		{"x_js_wasm.go", "", false},
		{"x_js_test.go", "", false},
		{"js.go", "js.go", true},
		{"wasip1.go", "wasip1.go", true},
		{"x_linux.go", "x_linux.go", true},
		{"x_wasm.go", "x_wasm.go", true},
		{"wasip1_x.go", "wasip1_x.go", true},
		{"README", "README", true},
	} {
		out, keep := jsFileName(c.in)
		if keep != c.keep || (keep && out != c.out) {
			t.Errorf("jsFileName(%q) = %q, %v; want %q, %v", c.in, out, keep, c.out, c.keep)
		}
	}
}

// TestJSSource checks the source rewrite: build lines swap js and wasip1,
// one-line GOOS comparisons swap the two strings, and nothing else changes,
// line numbers included.
func TestJSSource(t *testing.T) {
	src := "// Copyright\n\n//go:build wasip1 || (js && !wasip1) || marmot_js || jsx\n// +build wasip1\n\npackage p\n\n// wasip1 and js in a comment stay.\nvar s = \"wasip1\"\n\nfunc f() bool { return runtime.GOOS == \"wasip1\" || runtime.GOOS != \"js\" || GOOS==\"linux\" }\n"
	want := "// Copyright\n\n//go:build js || (wasip1 && !js) || marmot_js || jsx\n// +build js\n\npackage p\n\n// wasip1 and js in a comment stay.\nvar s = \"wasip1\"\n\nfunc f() bool { return runtime.GOOS == \"js\" || runtime.GOOS != \"wasip1\" || GOOS==\"linux\" }\n"
	out, changed := jsSource([]byte(src))
	if !changed || string(out) != want {
		t.Errorf("jsSource:\n%s\nwant:\n%s", out, want)
	}
	if _, changed := jsSource([]byte("//go:build linux\n\npackage p\n")); changed {
		t.Error("a file without js or wasip1 changed")
	}
	// A build line after the package clause is not a constraint.
	if _, changed := jsSource([]byte("package p\n\n//go:build wasip1\n")); changed {
		t.Error("a //go:build line after the package clause changed")
	}
}

// TestJSRootMatchesWasip1 checks the rule of the js target on the real
// GOROOT and lib/src: go list with GOOS=js over the js tree selects, for every
// std package, the files that go list with GOOS=wasip1 selects over the
// common tree, and finds no error that wasip1 does not. This is the class
// in which std got both zgoos_js.go and zgoos_wasip1.go (GOOS redeclared).
// internal/goos is the exception: it keeps GOOS js.
func TestJSRootMatchesWasip1(t *testing.T) {
	if testing.Short() {
		t.Skip("lists std twice")
	}
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("no go command")
	}
	real := strings.TrimSpace(string(out))
	libSrc, err := filepath.Abs(filepath.Join("..", "..", "lib", "src"))
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	jsRoot, err := MergedGOROOTFor(real, libSrc, cache, "js")
	if err != nil {
		t.Fatal(err)
	}
	wRoot, err := MergedGOROOTFor(real, libSrc, cache, "wasip1")
	if err != nil {
		t.Fatal(err)
	}
	if jsRoot == wRoot {
		t.Fatalf("one tree for js and wasip1: %s", jsRoot)
	}
	again, err := MergedGOROOTFor(real, libSrc, cache, "js")
	if err != nil || again != jsRoot {
		t.Fatalf("second js tree %s, %v; want %s", again, err, jsRoot)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list := func(goroot, goos string, pkgs ...string) map[string]string {
		t.Helper()
		cmd := exec.Command("go", append([]string{"list", "-e", "-f", "{{.ImportPath}}\t{{join .GoFiles \" \"}}\t{{if .Error}}{{.Error}}{{end}}"}, pkgs...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOROOT="+goroot, "GOOS="+goos, "GOARCH=wasm", "CGO_ENABLED=0", "GOTOOLCHAIN=local",
			"GOFLAGS=-tags=marmot,purego,noasm,math_big_pure_go", "GOCACHE="+GoCache(filepath.Join("..", "..")))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list GOOS=%s: %v", goos, err)
		}
		m := map[string]string{}
		for line := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
			f := strings.Split(line, "\t")
			if len(f) != 3 {
				t.Fatalf("go list line %q", line)
			}
			files := strings.Fields(strings.ReplaceAll(f[1], "_wasip1_js", "_wasip1"))
			slices.Sort(files)
			m[f[0]] = strings.Join(files, " ")
			if f[2] != "" {
				m[f[0]] += " ERROR " + f[2]
			}
		}
		return m
	}
	// The package list: std of the toolchain for wasip1.
	stock := list(real, "wasip1", "std")
	var pkgs []string
	for p := range stock {
		if !strings.HasPrefix(p, "cmd/") {
			pkgs = append(pkgs, p)
		}
	}
	slices.Sort(pkgs)
	js, w := list(jsRoot, "js", pkgs...), list(wRoot, "wasip1", pkgs...)
	for _, p := range pkgs {
		jf, wf := js[p], w[p]
		if p == "internal/goos" {
			if !strings.Contains(jf, "zgoos_js.go") || strings.Contains(jf, "zgoos_wasip1") {
				t.Errorf("internal/goos under js: %s; want zgoos_js.go only", jf)
			}
			continue
		}
		if strings.Contains(jf, " ERROR ") && strings.Contains(wf, " ERROR ") {
			continue // broken for wasip1 too (packages for other systems)
		}
		if jf != wf {
			t.Errorf("%s:\n  js:     %s\n  wasip1: %s", p, jf, wf)
		}
	}
	if len(pkgs) < 200 {
		t.Errorf("only %d std packages listed", len(pkgs))
	}
}
