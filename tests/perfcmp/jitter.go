package main

import (
	"fmt"
	"io"
	"math"
	"math/rand"
	"slices"
	"time"
)

// -layout-jitter N: placement as a measured spread. A program can run much
// slower with the same code when its hot functions start at another offset
// (iface -release: 1.41x from 1056 bytes of runtime code before main, the
// same instructions and branches). Each side is built at N pads before the
// program's text (MARMOT_LAYOUT_PAD), and a program's ratio is the geomean
// of its ratios at the pads, so one unlucky layout does not decide.

// layoutPads returns 0 and n-1 distinct multiples of 16 from 16 to 4096,
// drawn with seed, in drawing order after the 0. Effects come from within a
// cache line (16 to 48 bytes) up to 4 KB (the decoded-uop cache and the
// branch predictor alias at 4 KB).
func layoutPads(n int, seed int64) []int {
	n = min(n, 257)
	r := rand.New(rand.NewSource(seed))
	pads, seen := []int{0}, map[int]bool{0: true}
	for len(pads) < n {
		p := 16 * (1 + r.Intn(256))
		if !seen[p] {
			seen[p] = true
			pads = append(pads, p)
		}
	}
	return pads
}

// jitterProgs makes a copy of each program per pad, named "prog@pad".
func jitterProgs(progs []program, pads []int) []program {
	var out []program
	for _, p := range progs {
		for _, pad := range pads {
			q := p
			q.args = slices.Clone(p.args)
			q.base, q.pad = p.name, pad
			q.name = fmt.Sprintf("%s@%d", p.name, pad)
			out = append(out, q)
		}
	}
	return out
}

// jitterRuns splits a program's runs over the pads, with at least 4 a pad:
// the noise line needs two halves of at least two runs.
func jitterRuns(runs, pads int) int {
	return max(4, (runs+pads-1)/pads)
}

type padResult struct {
	prog string
	pad  int
	a, b time.Duration // medians at this pad
	rw   float64       // wall B/A at this pad
}

// printLayout writes the layout block of a mode: per program the spread of
// A's and B's medians over the pads, the ratio at pad 0 (what perfcmp gives
// without jitter) and the geomean over the pads. PLACEMENT: WORSE at pad 0,
// not over the pads, and within A's own spread.
func printLayout(w io.Writer, rs []padResult) {
	fmt.Fprintf(w, "layout       %8s %8s %8s %8s\n", "spread A", "spread B", "B/A pad0", "B/A all")
	var order []string
	by := map[string][]padResult{}
	for _, r := range rs {
		if _, ok := by[r.prog]; !ok {
			order = append(order, r.prog)
		}
		by[r.prog] = append(by[r.prog], r)
	}
	for _, name := range order {
		l := layoutLine(by[name])
		fmt.Fprintf(w, "%-12s %8.3f %8.3f %8.3f %8.3f %s\n", name, l.spreadA, l.spreadB, l.r0, l.all, l.mark)
	}
}

type layoutStat struct {
	spreadA, spreadB, r0, all float64
	mark                      string
}

func layoutLine(rs []padResult) layoutStat {
	var s layoutStat
	minA, maxA, minB, maxB := math.Inf(1), 0.0, math.Inf(1), 0.0
	var logs float64
	s.r0 = math.NaN()
	for _, r := range rs {
		a, b := float64(r.a), float64(r.b)
		minA, maxA, minB, maxB = math.Min(minA, a), math.Max(maxA, a), math.Min(minB, b), math.Max(maxB, b)
		logs += math.Log(r.rw)
		if r.pad == 0 {
			s.r0 = r.rw
		}
	}
	s.spreadA, s.spreadB = maxA/math.Max(minA, 1), maxB/math.Max(minB, 1)
	s.all = math.Exp(logs / float64(len(rs)))
	if s.r0 > 1.02 && s.all <= 1.02 && s.r0 <= s.spreadA {
		s.mark = "PLACEMENT"
	} else if s.all > 1.02 {
		s.mark = "WORSE"
	} else if s.all < 0.98 {
		s.mark = "better"
	}
	return s
}
