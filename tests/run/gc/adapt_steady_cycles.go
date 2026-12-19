// A steady live heap and a stream of garbage: the collector should not run
// many more cycles than GOGC=100 gives. Under MARMOT_GC_CONC the pacer's
// adapt rule halves GOGC whenever cycles come close together and Ps are
// idle, which doubles the cycles of a steady heap (bench bintrees: 147
// against 77 at GOGC=100, gc 70) and lowers its peak by a fifth. The rule
// stays for the memory: the concurrent modes list this test as known.
// Counts, not timings. The default collector passes.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
)

const (
	live  = 16 << 20  // bytes kept for the whole run
	chunk = 64 << 10  // bytes per garbage allocation
	total = 800 << 20 // garbage bytes
)

var keep [][]byte
var sink []byte

func main() {
	// The count assumes GOGC=100: conform's cards modes run with GOGC=10.
	debug.SetGCPercent(100)
	for i := 0; i < live/chunk; i++ {
		keep = append(keep, make([]byte, chunk))
	}
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for i := 0; i < total/chunk; i++ {
		sink = make([]byte, chunk)
		sink[0] = byte(i)
	}
	runtime.ReadMemStats(&b)
	n := b.NumGC - a.NumGC
	if os.Getenv("MARMOT_GCSTRESS") == "1" {
		n = 50 // gcstress collects on purpose at many allocations: no pacing to check
	}
	// GOGC=100 on a 16 MiB live heap: a cycle per 16 MiB of garbage, 50
	// cycles. Halving GOGC gives about 100.
	fmt.Println("cycles in range:", n >= 20 && n <= 70, len(keep))
	if n < 20 || n > 70 {
		fmt.Println("cycles:", n)
	}
}
