package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// waitSwap waits while the swap-in rate is high, starts when it drops, gives up after
// swapMax, and does not wait without /proc/vmstat.
func TestWaitSwap(t *testing.T) {
	dir := t.TempDir()
	defer func(r string) { procRoot = r }(procRoot)
	procRoot = dir
	defer func(s func(time.Duration), n func() time.Time, m time.Duration) {
		swapSleep, swapNow, swapMax = s, n, m
	}(swapSleep, swapNow, swapMax)
	now := time.Unix(0, 0)
	swapNow = func() time.Time { return now }
	// Each read gives the next pswpin value; each sleep moves the clock.
	var vals []uint64
	write := func() {
		v := vals[0]
		if len(vals) > 1 {
			vals = vals[1:]
		}
		if err := os.WriteFile(filepath.Join(dir, "vmstat"), fmt.Appendf(nil, "pgpgin 1\npswpin %d\npswpout 0\n", v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	swapSleep = func(d time.Duration) { now = now.Add(d); write() }
	run := func(v []uint64) (float64, string, time.Duration) {
		vals, now = v, time.Unix(0, 0)
		write()
		var b bytes.Buffer
		r := waitSwap(&b)
		return r, b.String(), now.Sub(time.Unix(0, 0))
	}
	// Quiet at once: one window, no wait line.
	if r, out, d := run([]uint64{1000, 1100}); r != 10 || d != swapWindow || strings.Contains(out, "waits") || !strings.Contains(out, "the timing starts") {
		t.Errorf("quiet: rate %v after %v:\n%s", r, d, out)
	}
	// Busy for two windows (5000 pages/s), then quiet.
	if r, out, d := run([]uint64{0, 50000, 100000, 100500}); r != 50 || d != 3*swapWindow || !strings.Contains(out, "5000 pages/s swapped in; perfcmp waits") {
		t.Errorf("busy then quiet: rate %v after %v:\n%s", r, d, out)
	}
	// Busy for good: it gives up after swapMax.
	swapMax = time.Minute
	busy := []uint64{}
	for i := range 40 {
		busy = append(busy, uint64(i)*20000)
	}
	if _, out, d := run(busy); d < swapMax || d > swapMax+2*swapWindow || !strings.Contains(out, "the timing starts anyway") {
		t.Errorf("busy: after %v:\n%s", d, out)
	}
	// No vmstat: no wait.
	if err := os.Remove(filepath.Join(dir, "vmstat")); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if r := waitSwap(&b); r != -1 || b.Len() != 0 {
		t.Errorf("no vmstat: %v %q", r, b.String())
	}
}
