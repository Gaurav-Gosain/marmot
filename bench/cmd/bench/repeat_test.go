package main

import (
	"math"
	"slices"
	"testing"
)

// TestSchedule: every repeat measures every program and toolchain once, each toolchain goes
// first in turn, the program order changes between repeats, and the same seed gives the same
// order again.
func TestSchedule(t *testing.T) {
	const np, nt, reps = 12, 4, 4
	var orders [][]int
	firsts := map[int]bool{}
	for rep := range reps {
		p, tc := schedule(np, nt, rep, 42)
		if s := slices.Sorted(slices.Values(p)); !slices.Equal(s, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}) {
			t.Errorf("repeat %d: program order %v is not a permutation", rep, p)
		}
		if s := slices.Sorted(slices.Values(tc)); !slices.Equal(s, []int{0, 1, 2, 3}) {
			t.Errorf("repeat %d: toolchain order %v is not a permutation", rep, tc)
		}
		firsts[tc[0]] = true
		orders = append(orders, p)
		again, _ := schedule(np, nt, rep, 42)
		if !slices.Equal(again, p) {
			t.Errorf("repeat %d: the same seed gave %v, then %v", rep, p, again)
		}
	}
	if len(firsts) != nt {
		t.Errorf("in %d repeats only toolchains %v went first", reps, firsts)
	}
	same := 0
	for _, o := range orders[1:] {
		if slices.Equal(o, orders[0]) {
			same++
		}
	}
	if same == len(orders)-1 {
		t.Errorf("all repeats measure the programs in the same order %v", orders[0])
	}
	other, _ := schedule(np, nt, 0, 43)
	if slices.Equal(other, orders[0]) {
		t.Errorf("seeds 42 and 43 give the same order %v", other)
	}
}

// TestMergeRepeat: the run time of a row is the median of the repeat medians, the spread is the
// range over that median, the peak RSS is the largest, and a failed repeat fails the row.
func TestMergeRepeat(t *testing.T) {
	row := func(med, cpu float64, rss int64) Result {
		return Result{Status: "ok", Run: &Stat{Min: med - 1, Median: med, Runs: 10, CPU: cpu}, RSS: rss}
	}
	acc := row(10, 9, 100)
	acc.RunRepeats = []*Stat{acc.Run}
	mergeRepeat(&acc, row(14, 13, 300))
	mergeRepeat(&acc, row(11, 10, 200))
	if acc.Run.Median != 11 {
		t.Errorf("Median = %v, want 11 (the median of 10, 14, 11)", acc.Run.Median)
	}
	if acc.Run.Min != 9 || acc.Run.Runs != 30 || acc.Run.CPU != 10 {
		t.Errorf("Min, Runs, CPU = %v, %v, %v, want 9, 30, 10", acc.Run.Min, acc.Run.Runs, acc.Run.CPU)
	}
	if want := 4.0 / 11; math.Abs(acc.RunSpread-want) > 1e-9 {
		t.Errorf("RunSpread = %v, want %v", acc.RunSpread, want)
	}
	if acc.RSS != 300 {
		t.Errorf("RSS = %d, want 300", acc.RSS)
	}
	if len(acc.RunRepeats) != 3 {
		t.Errorf("%d repeats recorded, want 3", len(acc.RunRepeats))
	}
	bad := Result{Status: "mismatch", Error: "got 1"}
	mergeRepeat(&acc, bad)
	if acc.Status != "mismatch" || acc.Error != "repeat 4: got 1" {
		t.Errorf("after a failed repeat: Status %q, Error %q", acc.Status, acc.Error)
	}
	mergeRepeat(&acc, row(1, 1, 1))
	if acc.Status != "mismatch" || acc.Run.Median != 11 {
		t.Errorf("a repeat after a failure changed the row: %q, median %v", acc.Status, acc.Run.Median)
	}
}
