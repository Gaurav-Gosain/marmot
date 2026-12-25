package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/driver"
)

// The second install-std program takes a package only when no package in
// its import closure has a reflect fact, and a package without facts
// counts as having them.
func TestPlainStd(t *testing.T) {
	facts := map[string]driver.StdFact{
		"fmt":           {Imports: []string{"reflect", "strconv"}},
		"reflect":       {Imports: []string{"strconv"}},
		"strconv":       {},
		"text/template": {Imports: []string{"fmt", "reflect"}, MethodLookup: true, ReflectCall: true},
		"html/template": {Imports: []string{"text/template"}},
		"net/rpc":       {Imports: []string{"fmt"}, MethodLookup: true},
		"encoding/gob":  {Imports: []string{"reflect"}, ReflectCall: true},
		"mixed":         {Imports: []string{"strconv", "nofacts"}},
	}
	got := plainStd([]string{"fmt", "reflect", "strconv", "text/template", "html/template", "net/rpc", "encoding/gob", "mixed", "absent"}, facts)
	if want := []string{"fmt", "reflect", "strconv"}; !slices.Equal(got, want) {
		t.Errorf("plainStd = %v, want %v", got, want)
	}
	// The third program: the same, without package reflect in the closure.
	got = noReflectStd([]string{"fmt", "reflect", "strconv", "text/template", "mixed", "absent"}, facts)
	if want := []string{"strconv"}; !slices.Equal(got, want) {
		t.Errorf("noReflectStd = %v, want %v", got, want)
	}
}

// After install-std, a dev build of a program without reflect lookups (the
// program flags ke=false rc=false) takes its std modules from the cache.
// Before the second install-std program, every one of its std modules
// missed: the all-std program has ke=true rc=true, and the program flags are
// in every module key. Builds marmot from this tree into a private root
// with the backend and runtime of MARMOT_ROOT (default: this checkout).
func TestInstallStdHits(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("runs install-std (2 to 4 min): set MARMOT_TEST_SLOW=1 to run it")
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
	for _, l := range []string{"lib", filepath.Join("build", "lib")} {
		if err := os.Symlink(filepath.Join(root, l), filepath.Join(p, l)); err != nil {
			t.Fatal(err)
		}
	}
	marmot := filepath.Join(bin, "marmot")
	if out, err := exec.Command("go", "build", "-o", marmot, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	env := append(os.Environ(), "MARMOT_ROOT="+p)
	run := func(d string, extra []string, args ...string) string {
		c := exec.Command(marmot, args...)
		c.Dir, c.Env = d, append(env, extra...)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("marmot %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	src := filepath.Join(dir, "prog")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/plain\n\ngo 1.27\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"strings\"\n)\n\nfunc main() { fmt.Fprintln(os.Stdout, strings.ToUpper(\"ok\")) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A build with tier 1 off caches the std packages of this program at tier 0.
	// install-std must compile them at -O 2 all the same: once it skipped each
	// package that was in the cache, and the program kept the tier 0 objects.
	// Another program with the same imports: a second build of the same source
	// is up to date and prints no backend line.
	src0 := filepath.Join(dir, "before")
	if err := os.MkdirAll(src0, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/before\n\ngo 1.27\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"strings\"\n)\n\nfunc main() { fmt.Fprintln(os.Stdout, strings.ToLower(\"OK\")) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src0, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(src0, []string{"MARMOT_TIER1=0"}, "build", "-o", filepath.Join(dir, "before0"), ".")
	out := run(dir, nil, "install-std")
	t.Logf("install-std:\n%s", out)
	// Tier 1 first: the build links the -O 2 std objects of install-std
	// (the backend's "N tier 1 objects"). sync waits for the runner, which
	// compiles the main package, so nothing runs on after the test.
	out = run(src, []string{"MARMOT_TIER1=sync"}, "build", "-v", "-o", filepath.Join(dir, "plain1"), ".")
	t1 := regexp.MustCompile(`tier0: .* (\d+) tier 1 objects`).FindStringSubmatch(out)
	m := backendLine.FindStringSubmatch(out)
	if t1 == nil || m == nil {
		t.Fatalf("no tier0 or backend cache line with MARMOT_TIER1=sync:\n%s", out)
	}
	if !strings.Contains(out, "program flags ke=false rc=false") {
		t.Errorf("the program flags are not ke=false rc=false:\n%s", out)
	}
	n1, _ := strconv.Atoi(t1[1])
	total, _ := strconv.Atoi(m[4])
	t.Logf("MARMOT_TIER1=sync: %s; %s tier 1 objects", m[0], t1[1])
	if total < 10 || n1 < total-2 {
		t.Errorf("MARMOT_TIER1=sync: %d tier 1 objects of %d after install-std, want all but the main package and the entry", n1, total)
	}
	// Tier 1 off: the dev (tier0) std objects of install-std.
	out = run(src, []string{"MARMOT_TIER1=0"}, "build", "-v", "-o", filepath.Join(dir, "plain0"), ".")
	if m = backendLine.FindStringSubmatch(out); m == nil {
		t.Fatalf("no backend cache line with MARMOT_TIER1=0:\n%s", out)
	}
	compiled, _ := strconv.Atoi(m[3])
	t.Logf("MARMOT_TIER1=0: %s", m[0])
	// Only the program's own package and the entry module may compile; the
	// sync build compiled them at tier0 already.
	if compiled > 2 {
		t.Errorf("MARMOT_TIER1=0: compiled %d of %s objects after install-std, want at most 2", compiled, m[4])
	}
	// A program with ke=true rc=true (text/template) links the tier 1 objects
	// of the all-std program.
	src2 := filepath.Join(dir, "tmpl")
	if err := os.MkdirAll(src2, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/tmpl\n\ngo 1.27\n",
		"main.go": "package main\n\nimport (\n\t\"os\"\n\t\"text/template\"\n)\n\nfunc main() { template.Must(template.New(\"t\").Parse(\"{{.}}\\n\")).Execute(os.Stdout, \"ok\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(src2, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n2, total2, out2 := tier1Objects(t, run, src2, filepath.Join(dir, "tmpl1"))
	if !strings.Contains(out2, "program flags ke=true rc=true") {
		t.Errorf("text/template program: the program flags are not ke=true rc=true:\n%s", out2)
	}
	t.Logf("text/template program, MARMOT_TIER1=sync: %d tier 1 objects of %d", n2, total2)
	if total2 < 10 || n2 < total2-2 {
		t.Errorf("text/template program: %d tier 1 objects of %d after install-std, want all but the main package and the entry", n2, total2)
	}
	// A program without package reflect (ke=false rc=false hr=false) links the
	// tier 1 objects of the third program. Without that program it linked none:
	// its runtime stayed at tier 0.
	src3 := filepath.Join(dir, "bare")
	if err := os.MkdirAll(src3, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/bare\n\ngo 1.27\n",
		"main.go": "package main\n\nfunc main() { println(len(map[string]int{\"ok\": 1})) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src3, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n3, total3, out3 := tier1Objects(t, run, src3, filepath.Join(dir, "bare1"))
	if !strings.Contains(out3, "program flags ke=false rc=false hr=false") {
		t.Errorf("program without imports: the program flags are not ke=false rc=false hr=false:\n%s", out3)
	}
	t.Logf("program without imports, MARMOT_TIER1=sync: %d tier 1 objects of %d", n3, total3)
	if total3 < 5 || n3 < total3-2 {
		t.Errorf("program without imports: %d tier 1 objects of %d after install-std, want all but the main package and the entry", n3, total3)
	}
}

// tier1Objects builds the program in src with MARMOT_TIER1=sync and -v and
// returns the backend's tier 1 object count, the object count and the output.
func tier1Objects(t *testing.T, run func(string, []string, ...string) string, src, out string) (int, int, string) {
	t.Helper()
	o := run(src, []string{"MARMOT_TIER1=sync"}, "build", "-v", "-o", out, ".")
	t1 := regexp.MustCompile(`tier0: .* (\d+) tier 1 objects`).FindStringSubmatch(o)
	m := backendLine.FindStringSubmatch(o)
	if t1 == nil || m == nil {
		t.Fatalf("no tier0 or backend cache line with MARMOT_TIER1=sync:\n%s", o)
	}
	n, _ := strconv.Atoi(t1[1])
	total, _ := strconv.Atoi(m[4])
	return n, total, o
}

var backendLine = regexp.MustCompile(`cache (\d+) hits (\d+) misses, compiled (\d+) of (\d+) objects`)
