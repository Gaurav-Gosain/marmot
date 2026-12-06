package main

import (
	"strings"
	"testing"
)

// TestLosses checks the loss list of a bench run: a marmot row whose median run time, run peak
// RSS or build peak RSS is more than 2 percent above go is a loss. Equal, lower and exactly 2
// percent above are not, and neither are unmeasured values (0), noisy timings, failed rows,
// toolchains that are not marmot and programs without an ok go row.
func TestLosses(t *testing.T) {
	const M = 1 << 20
	st := func(ms float64) *Stat { return &Stat{Median: ms} }
	rs := []Result{
		{Program: "a", Toolchain: "go", Status: "ok", Run: st(100), RSS: 100 * M, BuildPeakRSS: 200 * M},
		{Program: "a", Toolchain: "marmot-dev", Status: "ok", Run: st(103), RSS: 103 * M, BuildPeakRSS: 200 * M},     // run time and run RSS losses
		{Program: "a", Toolchain: "marmot-release", Status: "ok", Run: st(102), RSS: 102 * M, BuildPeakRSS: 300 * M}, // build loss; run time and RSS exactly 2% above
		{Program: "a", Toolchain: "go-strip", Status: "ok", Run: st(900), RSS: 500 * M},                              // not marmot
		{Program: "b", Toolchain: "go", Status: "ok", Run: st(10), RSS: 10 * M},
		{Program: "b", Toolchain: "marmot-dev", Status: "ok", Run: st(50), Noisy: true, RSS: 9 * M, BuildPeakRSS: 900 * M}, // noisy timing; build unmeasured on go
		{Program: "b", Toolchain: "marmot-release", Status: "run_failed", RSS: 50 * M},
		{Program: "c", Toolchain: "go", Status: "build_failed"},
		{Program: "c", Toolchain: "marmot-dev", Status: "ok", Run: st(50), RSS: 50 * M},
		{Program: "d", Toolchain: "go", Status: "ok", Run: st(10), RSS: 10 * M},
		{Program: "d", Toolchain: "marmot-dev", Status: "ok", Run: st(30), RSS: 20 * M}, // worse ratios than a
	}
	got := losses(rs)
	want := []loss{
		{"d", "marmot-dev", lossRunTime, 30, 10},
		{"a", "marmot-dev", lossRunTime, 103, 100},
		{"d", "marmot-dev", lossRunRSS, 20 * M, 10 * M},
		{"a", "marmot-dev", lossRunRSS, 103 * M, 100 * M},
		{"a", "marmot-release", lossBuild, 300 * M, 200 * M},
	}
	if len(got) != len(want) {
		t.Fatalf("losses = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("loss %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	var b strings.Builder
	if n := writeLosses(&b, rs); n != 5 {
		t.Errorf("writeLosses = %d, want 5", n)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	wantLines := map[int]string{
		0: "loss: d marmot-dev, run time 30.0 ms, go 10.0 ms (+200.0%)",
		2: "loss: d marmot-dev, run peak RSS 20.0 MB, go 10.0 MB (+100.0%)",
		5: "losses against go: 5 (marmot run time or peak RSS more than 2% above go)",
	}
	if len(lines) != 6 {
		t.Fatalf("output:\n%s", b.String())
	}
	for i, w := range wantLines {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}
	b.Reset()
	if n := writeLosses(&b, rs[:1]); n != 0 || !strings.HasPrefix(b.String(), "losses against go: none") {
		t.Errorf("no losses: %d %q", n, b.String())
	}
}
