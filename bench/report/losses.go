package main

import (
	"fmt"
	"sort"
	"strings"
)

// lossSlackPct is how far, in percent, a marmot value may be above go before the row is a loss.
// The rule is that run time and memory are equal or lower than go everywhere. bench/cmd/bench
// prints the same list at the end of each run.
const lossSlackPct = 2

// The kinds of loss, in the order the list shows them.
const (
	lossRunTime = "run time"       // run_ms median
	lossRunRSS  = "run peak RSS"   // peak_rss_bytes
	lossBuild   = "build peak RSS" // build_peak_rss_bytes
)

// loss is one marmot row whose value is more than lossSlackPct percent above the go row of the
// same program.
type loss struct {
	Program, Toolchain, Kind string
	Marmot, Go               float64
}

// losses compares every ok marmot row with the ok go row of its program: the median run time
// (rows measured on a noisy machine are skipped), the run peak RSS and the build peak RSS. A
// value of 0 is not measured and is skipped. The list goes by kind, then worst ratio first.
func losses(rs []Result) []loss {
	goRow := map[string]Result{}
	for _, r := range rs {
		if r.Toolchain == "go" && r.Status == "ok" {
			goRow[r.Program] = r
		}
	}
	var out []loss
	for _, r := range rs {
		if !strings.HasPrefix(r.Toolchain, "marmot") || r.Status != "ok" {
			continue
		}
		g, ok := goRow[r.Program]
		if !ok {
			continue
		}
		add := func(kind string, m, gv float64) {
			if m > 0 && gv > 0 && m*100 > gv*(100+lossSlackPct) {
				out = append(out, loss{r.Program, r.Toolchain, kind, m, gv})
			}
		}
		if r.Run != nil && g.Run != nil && !r.Noisy && !g.Noisy {
			add(lossRunTime, r.Run.Median, g.Run.Median)
		}
		add(lossRunRSS, float64(r.RSS), float64(g.RSS))
		add(lossBuild, float64(r.BuildPeakRSS), float64(g.BuildPeakRSS))
	}
	order := map[string]int{lossRunTime: 0, lossRunRSS: 1, lossBuild: 2}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return order[a.Kind] < order[b.Kind]
		}
		return a.Marmot/a.Go > b.Marmot/b.Go
	})
	return out
}

// lossTable is the Markdown table of the losses for TARGETS, or a line that says there are none.
func lossTable(ls []loss) string {
	if len(ls) == 0 {
		return fmt.Sprintf("None. No marmot run time or peak RSS is more than %d%% above Go.\n", lossSlackPct)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Each row is a marmot result whose run time or peak RSS is more than %d%% above Go. The target is none.\n\n", lossSlackPct)
	b.WriteString("| Program | Toolchain | Measure | marmot | Go | Above Go |\n|---|---|---|---|---|---|\n")
	for _, l := range ls {
		f := fmtBytes
		if l.Kind == lossRunTime {
			f = fmtMS
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | +%.1f%% |\n", l.Program, l.Toolchain, l.Kind, f(l.Marmot), f(l.Go), (l.Marmot/l.Go-1)*100)
	}
	return b.String()
}
