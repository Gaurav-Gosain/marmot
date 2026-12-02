// A program that sleeps under CPU profiling uses almost no CPU. pprof's
// profile writer reads the runtime's sample buffer in a loop and relies on
// the read to wait for samples, as gc's does; marmot's returned at once,
// and the writer spun on a CPU for the whole profile.
package main

import (
	"fmt"
	"io"
	"runtime/pprof"
	"syscall"
	"time"
)

func cpuTime() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func main() {
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		fmt.Println("start:", err)
		return
	}
	before := cpuTime()
	time.Sleep(time.Second)
	used := cpuTime() - before
	pprof.StopCPUProfile()
	if used < 300*time.Millisecond {
		fmt.Println("idle under profiling: ok")
	} else {
		fmt.Println("idle under profiling used", used)
	}
}
