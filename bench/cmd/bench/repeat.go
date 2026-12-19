package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

// schedule returns the measuring order of repeat rep. The programs are shuffled by a generator
// seeded with seed and rep, so -seed gives the same order again. The toolchains are rotated by
// rep, so each toolchain goes first in turn and no toolchain always runs on a warm or a hot
// machine.
func schedule(nprog, ntc, rep int, seed int64) (progs, tcs []int) {
	rng := rand.New(rand.NewPCG(uint64(seed), uint64(rep)))
	progs = rng.Perm(nprog)
	tcs = make([]int, ntc)
	for i := range tcs {
		tcs[i] = (i + rep) % ntc
	}
	return progs, tcs
}

// mergeRepeat adds the row r of a later repeat to acc, the row of the same program and
// toolchain from the first repeat. The builds, the size and the hash stay those of the first
// repeat: a later repeat only times the runs again. A failure in any repeat fails the row.
func mergeRepeat(acc *Result, r Result) {
	acc.Load = max(acc.Load, r.Load)
	acc.LoadEnd = max(acc.LoadEnd, r.LoadEnd)
	acc.Noisy = acc.Noisy || r.Noisy
	if acc.Status != "ok" {
		return
	}
	if r.Status != "ok" {
		acc.Status, acc.Error = r.Status, fmt.Sprintf("repeat %d: %s", len(acc.RunRepeats)+1, r.Error)
		return
	}
	if r.Run == nil {
		return
	}
	acc.RunRepeats = append(acc.RunRepeats, r.Run)
	acc.Run, acc.RunSpread = combineRepeats(acc.RunRepeats)
	// The largest peak RSS of the repeats: one repeat over the limit is a loss.
	acc.RSS = max(acc.RSS, r.RSS)
}

// combineRepeats gives the run time of a row from the summaries of its repeats. Median is the
// median of the repeat medians, Min the smallest run, Runs all runs. Mean and Stddev are taken
// over the repeat medians, so Stddev measures how much the repeats disagree. spread is the
// range of the repeat medians over their median.
func combineRepeats(reps []*Stat) (*Stat, float64) {
	if len(reps) == 1 {
		return reps[0], 0
	}
	meds := make([]float64, len(reps))
	cpus := make([]float64, 0, len(reps))
	s := &Stat{Min: math.Inf(1)}
	for i, r := range reps {
		meds[i] = r.Median
		s.Min = min(s.Min, r.Min)
		s.Runs += r.Runs
		if r.CPU > 0 {
			cpus = append(cpus, r.CPU)
		}
	}
	s.Median = median(meds)
	for _, m := range meds {
		s.Mean += m
	}
	s.Mean /= float64(len(meds))
	for _, m := range meds {
		s.Stddev += (m - s.Mean) * (m - s.Mean)
	}
	s.Stddev = math.Sqrt(s.Stddev / float64(len(meds)))
	if len(cpus) > 0 {
		s.CPU = median(cpus)
	}
	spread := 0.0
	if s.Median > 0 {
		spread = (slices.Max(meds) - slices.Min(meds)) / s.Median
	}
	return s, spread
}
