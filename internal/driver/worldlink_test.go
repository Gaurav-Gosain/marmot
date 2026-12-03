package driver

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestWorldLinknames checks how marmot serves every standard library symbol
// the world corpus pulls with //go:linkname (tests/world/linknames.txt,
// written by tests/gen/linkscan). A missing one failed only at link time,
// one project at a time (reflect2's reflect.mapiterinit in the Prometheus
// client). A probe program blank-imports the targets' packages and pulls
// each target twice, with two signatures no definition has, so the
// linkname check reports every target, and the report says which way it
// is served:
//
//	native    marmot's function of that name (signature checked at each pull)
//	gccompat  a gc-compatible version (runtime/gccompat.go)
//	layout    refused: a runtime struct in gc's layout, or runtime.getg
//	missing   no report: marmot does not define it (an undefined target is
//	          not an error), or its package is not in the program
//
// tests/world/linknames_status.txt holds the reviewed statuses; the test
// fails on any difference (a target newly served natively must be looked
// at: the rule cannot see a buffer typed unsafe.Pointer).
// MARMOT_UPDATE_GOLDEN=1 rewrites the file.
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
	world := filepath.Join("..", "..", "tests", "world")
	data, err := os.ReadFile(filepath.Join(world, "linknames.txt"))
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sym, mods, _ := strings.Cut(line, " ")
		targets[sym] = mods
	}
	syms := slices.Sorted(maps.Keys(targets))
	imports := map[string]bool{}
	for _, s := range syms {
		// The package: up to the first dot after the last slash (a method
		// symbol, reflect.(*rtype).ptrTo, names package reflect).
		slash := strings.LastIndex(s, "/")
		pkg := s[:slash+1+strings.Index(s[slash+1:], ".")]
		if !strings.Contains(pkg, "internal") && !strings.HasPrefix(pkg, "vendor/") && pkg != "main" {
			imports[pkg] = true
		}
	}
	status := map[string]string{}
	re := regexp.MustCompile(`//go:linkname f\d+ (\S+): (.*)`)
	for i, sig := range []string{"()", "(a, b, c, d, e, f, g, h, i, j, k [3]complex128) [5]string"} {
		var b strings.Builder
		b.WriteString("package main\n\nimport (\n\t_ \"unsafe\"\n")
		for _, p := range slices.Sorted(maps.Keys(imports)) {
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
		for _, m := range re.FindAllStringSubmatch(err.Error(), -1) {
			var st string
			switch msg := m[2]; {
			case strings.Contains(msg, "gc-compatible") && strings.Contains(msg, "matches none"):
				st = "gccompat"
			case strings.Contains(msg, "in gc's layout") || strings.Contains(msg, "is not gc's g"):
				st = "layout"
			case strings.Contains(msg, "does not match the definition"):
				st = "native"
			default:
				continue
			}
			if old, ok := status[m[1]]; !ok || old == "native" {
				status[m[1]] = st
			}
		}
	}
	var b strings.Builder
	b.WriteString("# How marmot serves each target of tests/world/linknames.txt (TestWorldLinknames): symbol, status, modules.\n")
	for _, s := range syms {
		st := status[s]
		if st == "" {
			st = "missing"
		}
		fmt.Fprintf(&b, "%s %s %s\n", s, st, targets[s])
	}
	path := filepath.Join(world, "linknames_status.txt")
	if os.Getenv("MARMOT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for _, l := range gl {
			if !slices.Contains(wl, l) {
				t.Errorf("now:  %s", l)
			}
		}
		for _, l := range wl {
			if !slices.Contains(gl, l) {
				t.Errorf("was:  %s", l)
			}
		}
		t.Errorf("tests/world/linknames_status.txt differs; review, then rewrite it with MARMOT_UPDATE_GOLDEN=1")
	}
}
