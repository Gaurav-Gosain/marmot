// GOGC scales the smallest heap goal, as gc's heapMinimum (4 MiB x
// GOGC/100). With a small live heap the goal is that floor, so the number of
// collections over the same garbage drops as GOGC grows. The runtime once
// kept a fixed 4 MiB floor: GOGC=400 ran as many collections as GOGC=100.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

var sink []byte

// cycles allocates 64 MiB of garbage in 1 KiB objects at GOGC=pct and
// returns the collections that ran.
func cycles(pct int) uint32 {
	debug.SetGCPercent(pct)
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	n0 := ms.NumGC
	for range 64 << 10 {
		sink = make([]byte, 1024)
	}
	runtime.ReadMemStats(&ms)
	return ms.NumGC - n0
}

func main() {
	n50, n100, n400 := cycles(50), cycles(100), cycles(400)
	debug.SetGCPercent(100)
	fmt.Println("GOGC=400 collects less than GOGC=100:", 2*n400 <= n100)
	fmt.Println("GOGC=50 collects more than GOGC=100:", 2*n50 >= 3*n100)
}
