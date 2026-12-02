package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Host memory holds. When the host runs low on memory, the remote.sh queue holds the marmot
// slices at their current memory (MemoryHigh): the kernel throttles every job in them, a
// timed bench too, until memory recovers. It writes "TIME hold: ..." and "TIME release: ..."
// lines to locks/pressure.log, and locks/pressure exists while a hold lasts. A try that
// overlaps a hold timed throttled runs, so it carries no verdict, as a loaded or noisy try.

// pressureLog is the queue's hold log (PERFCMP_PRESSURE_LOG for tests and other setups).
var pressureLog = func() string {
	if p := os.Getenv("PERFCMP_PRESSURE_LOG"); p != "" {
		return p
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".cache/marmot/locks/pressure.log")
}()

// heldDuring describes the holds that overlap [from, to], or "" when there were none or the
// log cannot be read. A hold with no release yet lasts until to.
func heldDuring(from, to time.Time) string {
	if pressureLog == "" {
		return ""
	}
	data, err := os.ReadFile(pressureLog)
	if err != nil {
		return ""
	}
	var spans []string
	var open time.Time
	add := func(s, e time.Time) {
		if s.Before(to) && e.After(from) {
			spans = append(spans, s.Format("15:04:05")+" to "+e.Format("15:04:05"))
		}
	}
	for l := range strings.SplitSeq(string(data), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		sec, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil {
			continue
		}
		t := time.Unix(sec, 0)
		switch f[1] {
		case "hold:":
			if open.IsZero() {
				open = t
			}
		case "release:":
			if !open.IsZero() {
				add(open, t)
				open = time.Time{}
			}
		}
	}
	if !open.IsZero() {
		add(open, to)
	}
	if len(spans) == 0 {
		return ""
	}
	return fmt.Sprintf("the queue held the marmot jobs' memory (host memory low) %s", strings.Join(spans, ", "))
}
