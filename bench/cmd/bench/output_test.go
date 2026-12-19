package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestTimedRunsCheckOutput: a program whose output changes after its first run fails the timed
// runs with a mismatch, and a program with steady output passes.
func TestTimedRunsCheckOutput(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	flaky := func() *exec.Cmd {
		return exec.Command("sh", "-c", "if [ -e "+mark+" ]; then echo wrong; else : > "+mark+"; echo right; fi")
	}
	want := "right\n"
	_, _, err := timeRuns(flaky, "", 3, 1, os.Environ(), time.Minute, false, &want)
	var oe *outputError
	if !errors.As(err, &oe) {
		t.Fatalf("timeRuns err = %v, want an outputError", err)
	}
	if oe.run != 2 || oe.got != "wrong\n" {
		t.Errorf("outputError run %d got %q, want run 2 got %q", oe.run, oe.got, "wrong\n")
	}
	if s := runStatus(err); s != "mismatch" {
		t.Errorf("runStatus = %q, want mismatch", s)
	}
	steady := func() *exec.Cmd { return exec.Command("sh", "-c", "echo right; echo err >&2") }
	want = "right\nerr\n"
	st, _, err := timeRuns(steady, "", 3, 1, os.Environ(), time.Minute, false, &want)
	if err != nil {
		t.Fatalf("steady program: %v", err)
	}
	if st.Runs != 3 {
		t.Errorf("Runs = %d, want 3", st.Runs)
	}
}

func TestExpectedGo(t *testing.T) {
	dir := t.TempDir()
	if _, warn := expectedGo(dir, "go1.27.4"); warn == "" {
		t.Error("no warning without a VERSION file")
	}
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte("go1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec, warn := expectedGo(dir, "go1.27.4"); rec != "go1.27.4" || warn != "" {
		t.Errorf("same version: rec %q warn %q", rec, warn)
	}
	if _, warn := expectedGo(dir, "go1.28.0"); warn == "" {
		t.Error("no warning for another Go version")
	}
}
