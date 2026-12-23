package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise coverage's output and exit status, including errors that call
// os.Exit. The stub changes only a program's bytes, never its symbols.
func TestCoverageRun(t *testing.T) {
	const sw = "MARMOT_GPU_METAL"
	if dir := os.Getenv("FUZZ_COVERAGE_TEST_DIR"); dir != "" {
		*flCovSw = sw
		if os.Getenv("FUZZ_COVERAGE_CASE") == "duplicate" {
			*flCovSw += "," + sw
		}
		rn := runner{root: dir, work: dir, marmot: filepath.Join(dir, "build.sh")}
		rn.coverage(1, 1, []mode{{}})
		return
	}
	if runtime.GOOS != "linux" {
		t.Skip("mainSig reads ELF symbols")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("tests/fuzz/coverage_allow.txt", sw+" test switch\n")
	write("main.go", "package main\nfunc main() {}\n")
	cmd := exec.Command("go", "build", "-o", "base", "main.go")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, out)
	}
	write("build.sh", `#!/bin/sh
set -eu
cp base "$3"
case "$3" in
 */covctl/cov-dev-s) test "$FUZZ_COVERAGE_CASE" != failed-control ;;
 */cov1/cov-dev-s) printf x >> "$3" ;;
esac
`)
	for _, tc := range []struct {
		name string
		exit int
		want string
	}{
		{"note", 0, "note coverage: " + sw + " changes 1 programs: remove its line"},
		{"failed-control", 2, sw + "=0: the control program does not build"},
		{"duplicate", 0, "coverage: dev " + sw + ": 1 of 1 programs change"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestCoverageRun$")
			cmd.Env = append(os.Environ(), "FUZZ_COVERAGE_TEST_DIR="+dir, "FUZZ_COVERAGE_CASE="+tc.name)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit || strings.Count(string(out), tc.want) != 1 ||
				tc.name == "duplicate" && strings.Count(string(out), "coverage: dev "+sw+":") != 1 {
				t.Fatalf("want exit %d and one %q, got %v\n%s", tc.exit, tc.want, err, out)
			}
		})
	}
}
