// A goroutine that calls runtime.GC in a loop must leave the rest of the
// program time to run, as in gc, where a cycle marks beside the program.
// marmot stops the world for a whole cycle and started the next forced
// cycle a few microseconds after the last one ended: 16 workers then got
// about 3% of the time, and one round of their work took 3000 to 60000
// cycles (pinned_lock_gc ran 4 to 88 s, go under 0.1 s). The test counts
// cycles per round, not time: gc needs 1 or 2, the bound is 200.
package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

var sink atomic.Pointer[[]byte]

func work(n int) {
	for i := 0; i < n; i++ {
		s := make([]byte, 256+i%512)
		sink.Store(&s)
	}
}

func main() {
	var stop atomic.Bool
	done := make(chan struct{})
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	gc0 := ms.NumGC
	go func() {
		for !stop.Load() {
			runtime.GC()
		}
		close(done)
	}()
	const rounds, width = 100, 16
	for r := 0; r < rounds; r++ {
		var wg sync.WaitGroup
		for w := 0; w < width; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				work(64)
			}()
		}
		wg.Wait()
	}
	stop.Store(true)
	<-done
	runtime.ReadMemStats(&ms)
	per := float64(ms.NumGC-gc0) / rounds
	fmt.Println("rounds:", rounds, "cycles per round under 200:", per < 200)
	if per >= 200 {
		fmt.Printf("cycles per round: %.0f\n", per)
	}
}
