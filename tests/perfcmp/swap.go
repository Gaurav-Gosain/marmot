package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Swap before the timed phase. Pages swapped in while perfcmp times slow the runs that
// touch them, and kswapd takes CPU beside them. In 48 hours of perfcmp logs, kswapd was
// above 5% of a CPU in 44 of 168 outside-load reports, and 19 M pages were swapped in
// during those windows. So before it times, perfcmp waits until the swap-in rate stays
// under swapRate pages a second over swapWindow, at most swapMax, and then logs the rate
// it starts with. Without /proc/vmstat (not Linux) it does not wait.
var (
	swapRate   = 100.0
	swapWindow = 10 * time.Second
	swapMax    = 15 * time.Minute
	swapSleep  = time.Sleep // tests
	swapNow    = time.Now   // tests
)

// swapIn returns the pages swapped in since boot (pswpin in /proc/vmstat).
func swapIn() (uint64, bool) {
	b, err := os.ReadFile(filepath.Join(procRoot, "vmstat"))
	if err != nil {
		return 0, false
	}
	for l := range strings.SplitSeq(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == "pswpin" {
			v, err := strconv.ParseUint(f[1], 10, 64)
			return v, err == nil
		}
	}
	return 0, false
}

// waitSwap waits until the swap-in rate over swapWindow is under swapRate pages a
// second, at most swapMax, and writes what it saw to w. It returns the last rate, or -1
// when the rate cannot be read.
func waitSwap(w io.Writer) float64 {
	t0 := swapNow()
	said := false
	for {
		a, ok := swapIn()
		if !ok {
			return -1
		}
		swapSleep(swapWindow)
		b, ok := swapIn()
		if !ok || b < a {
			return -1
		}
		rate := float64(b-a) / swapWindow.Seconds()
		switch {
		case rate < swapRate:
			fmt.Fprintf(w, "swap: %.0f pages/s swapped in over the last %.0f s; the timing starts\n", rate, swapWindow.Seconds())
			return rate
		case swapNow().Sub(t0) >= swapMax:
			fmt.Fprintf(w, "swap: still %.0f pages/s swapped in after %.0f min; the timing starts anyway, and swap may slow runs\n", rate, swapMax.Minutes())
			return rate
		case !said:
			fmt.Fprintf(w, "swap: %.0f pages/s swapped in; perfcmp waits until it is under %.0f pages/s (at most %.0f min)\n", rate, swapRate, swapMax.Minutes())
			said = true
		}
	}
}
