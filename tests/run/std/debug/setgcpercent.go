// runtime/debug.SetGCPercent: -1 turns the GC off, so 256 MiB of garbage
// runs no collection; 100 turns it back on.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

var sink []byte

func churn() uint32 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	start := ms.NumGC
	for i := 0; i < 256; i++ {
		sink = make([]byte, 1<<20)
	}
	runtime.ReadMemStats(&ms)
	return ms.NumGC - start
}

func main() {
	fmt.Println("old percent:", debug.SetGCPercent(-1))
	fmt.Println("collections with GOGC off:", churn())
	fmt.Println("percent while off:", debug.SetGCPercent(100))
	fmt.Println("collections with GOGC 100:", churn() > 0)
}
