package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A broken interpreter fails the run: runInterp marks a load error, which the
// main loop counts as a failure, never as "interp only".
func TestRunInterpLoadError(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "interp")
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'interp: cannot load runtime' >&2\nexit 2\n"), 0o755)
	rn := &runner{interp: fake, std: dir}
	r := rn.runInterp(dir, filepath.Join(dir, "p.go"), outcome{code: 0, ok: true})
	if !r.load || r.why == "" {
		t.Errorf("runInterp with a broken interpreter = %+v, want a load error", r)
	}
	// A program that panics exits 2 too: that is a difference, not a load error.
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'panic: x' >&2\nexit 2\n"), 0o755)
	if r := rn.runInterp(dir, filepath.Join(dir, "p.go"), outcome{code: 0, ok: true}); r.load {
		t.Errorf("runInterp with a panic = %+v, want no load error", r)
	}
}

// A program whose stock Go run times out was not compared: checkLog3 counts it in refFails,
// and the run fails.
func TestRefTimeoutCounted(t *testing.T) {
	root, _ := filepath.Abs("../..")
	rn := &runner{root: root, work: t.TempDir()}
	// select {} would end at once: the runtime reports the deadlock.
	why, _, _, _ := rn.checkLog3("package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(time.Hour) }\n", nil, false)
	if why != "" || rn.refFails != 1 || rn.goFails != 0 {
		t.Errorf("checkLog3 of a program that never ends: why %q, refFails %d, goFails %d; want refFails 1", why, rn.refFails, rn.goFails)
	}
}

// An empty -file is still the requested program. Check the copy saved
// before the build, even when no compiler is available.
func TestEmptyFile(t *testing.T) {
	if os.Getenv("FUZZ_EMPTY_FILE_CHILD") == "1" {
		os.Args = []string{"fuzz", "-file", "empty.go", "-keep", "-seed", "7"}
		main()
		return
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "build", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"empty.go", "build/bin/marmot"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestEmptyFile$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "FUZZ_EMPTY_FILE_CHILD=1", "PATH="+dir)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Fatalf("empty file: %v, want exit 1: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".work", "fuzz", "seed7.go"))
	if err != nil || len(b) != 0 {
		t.Fatalf("saved input: %d bytes, %v, want the empty file", len(b), err)
	}
}

// A missing compiler makes every rerun fail before code generation.
func TestCauseNoPassingSwitch(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rn := runner{root: root, work: dir, marmot: filepath.Join(dir, "missing")}
	got := rn.cause("package main\nfunc main() {}\n", mode{})
	if got != "No single switch made the program pass." {
		t.Errorf("unexpected verdict for failed reruns: %q", got)
	}
}

func TestInterpUnavailable(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "interp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, bin, reason string
		timeout           time.Duration
	}{
		{"launch", filepath.Join(dir, "absent-interp"), "absent-interp", 0},
		{"timeout", fake, "timeout", 20 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rn := runner{root: root, work: dir, interp: tc.bin, interpTimeout: tc.timeout, marmot: filepath.Join(dir, "absent-marmot")}
			why, detail, _, ir := rn.checkLog3("package main\nfunc main() {}\n", []mode{{}}, true)
			if ir.ran || ir.load || ir.why != "" || !strings.Contains(ir.unavailable, tc.reason) || !strings.Contains(detail, tc.reason) {
				t.Errorf("missing comparison reported as %+v, log %q", ir, detail)
			}
			if !strings.HasPrefix(why, "compile error: ") || sameSide("ssa or front end: failure")(why) || sameSide("lowering: failure")(why) {
				t.Errorf("expected an unclassified compiler failure, got %q", why)
			}
		})
	}
}
