package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// lossSlackPct is how far, in percent, a marmot value may be above go before the row is a loss.
// The rule is that run time and memory are equal or lower than go everywhere; the slack absorbs
// noise between runs.
const lossSlackPct = 2

// The kinds of loss, in the order the output lists them.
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

// writeLosses writes one line per loss, then a count line. The count line comes last so that a
// log tail (at.sh prints the last 40 lines) always shows it.
func writeLosses(w io.Writer, rs []Result) int {
	ls := losses(rs)
	for _, l := range ls {
		v := func(x float64) string { return fmt.Sprintf("%.1f MB", x/(1<<20)) }
		if l.Kind == lossRunTime {
			v = func(x float64) string { return fmt.Sprintf("%.1f ms", x) }
		}
		fmt.Fprintf(w, "loss: %s %s, %s %s, go %s (+%.1f%%)\n", l.Program, l.Toolchain, l.Kind, v(l.Marmot), v(l.Go), (l.Marmot/l.Go-1)*100)
	}
	if len(ls) == 0 {
		fmt.Fprintf(w, "losses against go: none (no marmot run time or peak RSS is more than %d%% above go)\n", lossSlackPct)
	} else {
		fmt.Fprintf(w, "losses against go: %d (marmot run time or peak RSS more than %d%% above go)\n", len(ls), lossSlackPct)
	}
	return len(ls)
}
