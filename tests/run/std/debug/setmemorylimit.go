// runtime/debug.SetMemoryLimit and GOMEMLIMIT: with GOGC=off, the GC runs
// when the heap nears the limit, so a program that makes 1 GiB of garbage
// stays near a 64 MiB limit. Before, marmot kept the value and never read
// it: with GOGC=off no collection ran and the heap grew to 1 GiB.
package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
)

var sink []byte

func churn() (gcs uint32, peak uint64) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	start := ms.NumGC
	for i := 0; i < 1024; i++ {
		sink = make([]byte, 1<<20)
		if i%32 == 0 {
			runtime.ReadMemStats(&ms)
			if ms.HeapAlloc > peak {
				peak = ms.HeapAlloc
			}
		}
	}
	runtime.ReadMemStats(&ms)
	return ms.NumGC - start, peak
}

func main() {
	if os.Getenv("MEMLIMIT_CHILD") == "1" {
		fmt.Println("limit from GOMEMLIMIT:", debug.SetMemoryLimit(-1))
		gcs, peak := churn()
		fmt.Println("collected:", gcs > 0, "heap under 256 MiB:", peak < 256<<20)
		return
	}
	old := debug.SetMemoryLimit(64 << 20)
	fmt.Println("old limit is MaxInt64:", old == math.MaxInt64)
	debug.SetGCPercent(-1)
	gcs, peak := churn()
	fmt.Println("collected:", gcs > 0, "heap under 256 MiB:", peak < 256<<20)
	debug.SetGCPercent(100)
	debug.SetMemoryLimit(math.MaxInt64)

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MEMLIMIT_CHILD=1", "GOMEMLIMIT=64MiB", "GOGC=off")
	out, err := cmd.CombinedOutput()
	fmt.Printf("%s", out)
	if err != nil {
		fmt.Println(err)
	}
}
