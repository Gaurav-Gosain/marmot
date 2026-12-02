package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestWorldLinknames checks that marmot defines every standard library
// symbol the world corpus pulls with //go:linkname (tests/world/linknames.txt,
// written by tests/gen/linkscan). A missing one failed only at link time, one
// project at a time (reflect2's reflect.mapiterinit in the Prometheus client).
// A probe program blank-imports the targets' packages and pulls each target
// twice, with two signatures no definition has: the linkname check reports a
// defined target as a mismatch and an undefined one as such. Targets marmot
// does not define yet are listed in tests/world/linknames_missing.txt: the
// test fails on an undefined target not in that list, on a listed target that
// is now defined, and on a target the probe could not check.
func TestWorldLinknames(t *testing.T) {
	if testing.Short() {
		t.Skip("loads a program")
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
	read := func(name string) map[string]string {
		data, err := os.ReadFile(filepath.Join("..", "..", "tests", "world", name))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for line := range strings.Lines(string(data)) {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			sym, mods, _ := strings.Cut(line, " ")
			out[sym] = mods
		}
		return out
	}
	targets, missing := read("linknames.txt"), read("linknames_missing.txt")
	syms := make([]string, 0, len(targets))
	for s := range targets {
		syms = append(syms, s)
	}
	slices.Sort(syms)
	imports := map[string]bool{}
	for _, s := range syms {
		pkg := s[:strings.LastIndex(s, ".")]
		if !strings.Contains(pkg, "internal") && !strings.HasPrefix(pkg, "vendor/") && pkg != "main" {
			imports[pkg] = true
		}
	}
	defined, undefined := map[string]bool{}, map[string]bool{}
	for i, sig := range []string{"()", "(a, b, c, d, e, f, g, h, i, j, k [3]complex128) [5]string"} {
		var b strings.Builder
		b.WriteString("package main\n\nimport (\n\t_ \"unsafe\"\n")
		for _, p := range slices.Sorted(func(yield func(string) bool) {
			for p := range imports {
				if !yield(p) {
					return
				}
			}
		}) {
			fmt.Fprintf(&b, "\t_ %q\n", p)
		}
		b.WriteString(")\n\n")
		for j, s := range syms {
			fmt.Fprintf(&b, "//go:linkname f%d %s\nfunc f%d%s\n\n", j, s, j, sig)
		}
		b.WriteString("var keep = []any{")
		for j := range syms {
			fmt.Fprintf(&b, "f%d, ", j)
		}
		b.WriteString("}\n\nfunc main() { println(len(keep)) }\n")
		src := t.TempDir()
		files := map[string]string{"go.mod": "module example.com/linkprobe\n\ngo 1.24\n", "main.go": b.String()}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("TMPDIR", t.TempDir())
		cfg := Config{Root: root, Dir: src, Output: filepath.Join(src, "p"), OptLevel: "0", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}
		_, err := Build(cfg)
		if err == nil {
			t.Fatalf("probe %d built; every pull should be reported", i)
		}
		re := regexp.MustCompile(`//go:linkname f(\d+) (\S+): (the declaration|marmot's package)`)
		for _, m := range re.FindAllStringSubmatch(err.Error(), -1) {
			if m[3] == "the declaration" {
				defined[m[2]] = true
			} else {
				undefined[m[2]] = true
			}
		}
	}
	for _, s := range syms {
		_, listed := missing[s]
		switch {
		case defined[s] && listed:
			t.Errorf("%s is defined now: remove it from tests/world/linknames_missing.txt", s)
		case defined[s]:
		case undefined[s] && !listed:
			t.Errorf("%s (pulled by %s) is not defined by marmot", s, targets[s])
		case undefined[s]:
		default:
			t.Errorf("%s (pulled by %s): the probe did not check it (its package is not in the program)", s, targets[s])
		}
	}
	for s := range missing {
		if _, ok := targets[s]; !ok {
			t.Errorf("%s is listed in tests/world/linknames_missing.txt but the corpus does not pull it", s)
		}
	}
}
