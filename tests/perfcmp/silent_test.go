package main

import (
	"strings"
	"testing"
)

// A try that timed a program with too few runs for a noise line, or ran with the LLC check
// off although the header said on, gives no verdict.
func TestTryBlindNotConclusive(t *testing.T) {
	base := try{n: 1, gw: 1, gc: 1, gr: 1, ew: 1.005, ec: 1.005}
	if !base.conclusive(8) {
		t.Fatal("a quiet try is not conclusive")
	}
	b := base
	b.blind = []string{"fib"}
	if b.conclusive(8) || !strings.Contains(b.result(8, false), "too few runs: fib") {
		t.Errorf("a try with too few runs: conclusive %v, %q", b.conclusive(8), b.result(8, false))
	}
	l := base
	l.lost = 3
	if l.conclusive(8) || !strings.Contains(l.result(8, false), "LLC check off for 3 runs") {
		t.Errorf("a try that lost the counters: conclusive %v, %q", l.conclusive(8), l.result(8, false))
	}
}

// Without a tuios tree, the default program set reports sketch and tuios as missing, so the
// verdict is FAILED. A -programs list that leaves them out does not.
func TestProgramsNoTuiosTree(t *testing.T) {
	oldT, oldP, oldM := *flTuios, *flProgs, missingProgs
	defer func() { *flTuios, *flProgs, missingProgs = oldT, oldP, oldM }()
	*flTuios, *flProgs, missingProgs = t.TempDir(), "", nil
	programs("../..")
	if len(missingProgs) != 2 || !strings.HasPrefix(missingProgs[0], "sketch") || !strings.HasPrefix(missingProgs[1], "tuios") {
		t.Errorf("missing = %q, want sketch and tuios", missingProgs)
	}
	*flProgs, missingProgs = "hello", nil
	if ps := programs("../.."); len(ps) != 1 || len(missingProgs) != 0 {
		t.Errorf("-programs hello: %d programs, missing %q", len(ps), missingProgs)
	}
}
