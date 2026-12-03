package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// coverProg is a module with two packages: branches, a loop, a switch, a
// closure, a function never called, and a main that ends with os.Exit(3),
// so the counters come from the exit hook. Package variables of lib and
// main call instrumented code while their package initializes: those counts
// need the package's meta-data registered first. Each package has a test.
var coverProg = map[string]string{
	"go.mod": "module example.com/cov\n\ngo 1.24\n",
	"lib/lib.go": `package lib

func Classify(n int) string {
	switch {
	case n < 0:
		return "neg"
	case n == 0:
		return "zero"
	}
	s := 0
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			s += i
		}
	}
	f := func(x int) int { return x * 2 }
	if f(s) > 10 {
		return "big"
	}
	return "small"
}

func Never() int { return 42 }

// Table is set while the package initializes.
var Table = NewTable(4)

func NewTable(n int) []string {
	t := make([]string, n)
	for i := range t {
		t[i] = Classify(i - 1)
	}
	return t
}
`,
	"main.go": `package main

import (
	"fmt"
	"os"

	"example.com/cov/lib"
)

func main() {
	for _, n := range []int{-1, 0, 3, 9} {
		fmt.Println(lib.Classify(n))
	}
	if len(os.Args) > 5 {
		fmt.Println("unreached")
	}
	fmt.Println(banner)
	os.Exit(3)
}

// banner is set while main initializes, after lib: its counts need main's
// meta-data registered first.
var banner = makeBanner(3)

func makeBanner(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		s += "="
	}
	return s
}
`,
	"lib/lib_test.go": `package lib

import "testing"

func TestClassify(t *testing.T) {
	for _, n := range []int{-1, 3, 9} {
		if Classify(n) == "" {
			t.Fatal(n)
		}
	}
}
`,
	"main_test.go": `package main

import (
	"testing"

	"example.com/cov/lib"
)

func TestLib(t *testing.T) {
	if lib.Classify(0) != "zero" {
		t.Fatal("zero")
	}
}
`,
}

// TestCoverMatchesGC builds the program with go build -cover and marmot
// build -cover in each mode, runs both with GOCOVERDIR, and compares the
// profiles go tool covdata textfmt writes: the same blocks and counts.
func TestCoverMatchesGC(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds a program 6 times: set MARMOT_TEST_SLOW=1 to run it")
	}
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(real, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	src := t.TempDir()
	for name, text := range coverProg {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	profile := func(t *testing.T, tool []string, mode string) string {
		t.Helper()
		dir := t.TempDir()
		exe, cov := filepath.Join(dir, "p"), filepath.Join(dir, "cov")
		if err := os.Mkdir(cov, 0o755); err != nil {
			t.Fatal(err)
		}
		args := append(append([]string{}, tool[1:]...), "-covermode", mode, "-coverpkg", "./...", "-o", exe, ".")
		cmd := exec.Command(tool[0], args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "MARMOT_TIER1=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", strings.Join(tool, " "), err, out)
		}
		run := exec.Command(exe)
		run.Env = append(os.Environ(), "GOCOVERDIR="+cov)
		out, err := run.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
			t.Fatalf("%s program: exit %v, want 3\n%s", tool[0], err, out)
		}
		// cfile reports counters written before their package registered.
		if strings.Contains(string(out), "bad pkgID") {
			t.Errorf("%s program: counters without a package id:\n%s", tool[0], out)
		}
		txt := filepath.Join(dir, "cov.txt")
		if out, err := exec.Command("go", "tool", "covdata", "textfmt", "-i="+cov, "-o="+txt).CombinedOutput(); err != nil {
			t.Fatalf("covdata of %s: %v\n%s", tool[0], err, out)
		}
		data, err := os.ReadFile(txt)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		sort.Strings(lines[1:]) // after the mode line
		return strings.Join(lines, "\n")
	}
	for _, mode := range []string{"set", "count", "atomic"} {
		t.Run(mode, func(t *testing.T) {
			want := profile(t, []string{"go", "build"}, mode)
			got := profile(t, []string{marmot, "build"}, mode)
			if got != want {
				t.Errorf("marmot's profile differs from gc's:\n--- marmot\n%s\n--- gc\n%s", got, want)
			}
			if !strings.Contains(want, "lib.go") || len(strings.Split(want, "\n")) < 5 {
				t.Errorf("gc's profile is too small to compare:\n%s", want)
			}
			fmt.Fprintln(os.Stderr, mode, "profile lines:", len(strings.Split(got, "\n")))
		})
	}
}

// TestCoverTestMatchesGC runs go test and marmot test with -coverprofile in
// each mode, for a package alone (-cover) and for a main package with
// -coverpkg over the module, and compares the profiles (sorted) and the
// coverage percentage line.
func TestCoverTestMatchesGC(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("runs 12 tests with coverage: set MARMOT_TEST_SLOW=1 to run it")
	}
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(real, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	src := t.TempDir()
	for name, text := range coverProg {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pct := regexp.MustCompile(`coverage: [0-9.]+% of statements[^\n]*`)
	run := func(t *testing.T, tool string, args []string) (profile, line string) {
		t.Helper()
		prof := filepath.Join(t.TempDir(), "cover.out")
		args = append([]string{"test", "-count=1", "-coverprofile", prof}, args...)
		cmd := exec.Command(tool, args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "MARMOT_TIER1=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", tool, strings.Join(args, " "), err, out)
		}
		data, err := os.ReadFile(prof)
		if err != nil {
			t.Fatalf("%s: %v\n%s", tool, err, out)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		sort.Strings(lines[1:]) // after the mode line
		return strings.Join(lines, "\n"), strings.TrimSpace(pct.FindString(string(out)))
	}
	for _, mode := range []string{"set", "count", "atomic"} {
		for _, c := range []struct {
			name string
			args []string
		}{
			{"pkg", []string{"-covermode", mode, "./lib"}},
			{"coverpkg", []string{"-covermode", mode, "-coverpkg", "./...", "."}},
		} {
			t.Run(mode+"/"+c.name, func(t *testing.T) {
				want, wantLine := run(t, "go", c.args)
				got, gotLine := run(t, marmot, c.args)
				if got != want {
					t.Errorf("marmot's profile differs from gc's:\n--- marmot\n%s\n--- gc\n%s", got, want)
				}
				if gotLine != wantLine || wantLine == "" {
					t.Errorf("coverage line: marmot %q, gc %q", gotLine, wantLine)
				}
				if !strings.Contains(want, "lib.go") || len(strings.Split(want, "\n")) < 5 {
					t.Errorf("gc's profile is too small to compare:\n%s", want)
				}
				fmt.Fprintf(os.Stderr, "%s/%s: %d profile lines, %s\n", mode, c.name, len(strings.Split(got, "\n")), gotLine)
			})
		}
	}
}
