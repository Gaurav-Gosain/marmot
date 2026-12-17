// runtime/debug.SetGCPercent: -1 turns the GC off, so 256 MiB of garbage
// runs no collection; 100 turns it back on. The first old percent comes from
// GOGC (100 when unset): conform modes such as cards set GOGC.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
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
	want := 100
	if s := os.Getenv("GOGC"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			want = n
		}
	}
	old := debug.SetGCPercent(-1)
	fmt.Println("old percent is GOGC:", old == want)
	fmt.Println("collections with GOGC off:", churn())
	fmt.Println("percent while off:", debug.SetGCPercent(100))
	fmt.Println("collections with GOGC 100:", churn() > 0)
}
