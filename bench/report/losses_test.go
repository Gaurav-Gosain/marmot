package main

import (
	"strings"
	"testing"
)

// TestLossTable checks the Losses section of TARGETS: the same loss rules as bench (run time,
// run peak RSS and build peak RSS more than 2 percent above go; noisy, failed, unmeasured and
// not marmot rows skipped) and the table it writes.
func TestLossTable(t *testing.T) {
	const M = 1 << 20
	st := func(ms float64) *Stat { return &Stat{Median: ms} }
	rs := []Result{
		{Program: "a", Toolchain: "go", Status: "ok", Run: st(100), RSS: 100 * M, BuildPeakRSS: 200 * M},
		{Program: "a", Toolchain: "marmot-release", Status: "ok", Run: st(102), RSS: 103 * M, BuildPeakRSS: 300 * M},
		{Program: "a", Toolchain: "tinygo-O2", Status: "ok", Run: st(900), RSS: 900 * M},
		{Program: "b", Toolchain: "go", Status: "ok", Run: st(10), RSS: 10 * M},
		{Program: "b", Toolchain: "marmot-dev", Status: "ok", Run: st(20), Noisy: true, RSS: 10 * M},
		{Program: "b", Toolchain: "marmot-release", Status: "mismatch", Run: st(20), RSS: 90 * M},
		{Program: "c", Toolchain: "go", Status: "ok", Run: st(10)},
		{Program: "c", Toolchain: "marmot-dev", Status: "ok", Run: st(15), RSS: 5 * M},
	}
	got := lossTable(losses(rs))
	want := []string{
		"| c | marmot-dev | run time | ",
		"| a | marmot-release | run peak RSS | ",
		"| a | marmot-release | build peak RSS | ",
	}
	last := -1
	for _, w := range want {
		i := strings.Index(got, w)
		if i < 0 || i < last {
			t.Fatalf("table lacks %q in order:\n%s", w, got)
		}
		last = i
	}
	if n := strings.Count(got, "\n| "); n != 4 { // the header and three rows
		t.Errorf("table has %d rows, want 4:\n%s", n, got)
	}
	if !strings.Contains(got, "+50.0%") || !strings.Contains(got, "+3.0%") {
		t.Errorf("percentages:\n%s", got)
	}
	if none := lossTable(losses(rs[:1])); !strings.HasPrefix(none, "None.") {
		t.Errorf("no losses: %q", none)
	}
}
