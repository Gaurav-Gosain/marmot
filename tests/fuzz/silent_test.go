package main

import (
	"os"
	"path/filepath"
	"testing"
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
