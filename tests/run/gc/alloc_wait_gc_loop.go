package main

// Many goroutines allocate past their trigger while another goroutine
// collects in a loop (runtime.GC). An allocation that waits for a cycle
// returns once any cycle ends (gc.c gc_wait_mu), so the allocations make
// progress, and the heap stays near the live data: the cycles the loop runs
// stand for the ones the allocations skip. Before, a woken allocation lost
// gc_mu to the loop again and again and the program ran for minutes on a
// busy host (pinned_lock_gc). The heap cap (the largest HeapAlloc the
// loop sees before a collection) catches a heap that grows because the
// waiters skip their cycles. On wasm (one thread, no preemption) the loop
// lets the workers run because runtime.GC yields after its cycle, as gc's
// GC parks the caller.

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

const (
	workers = 32
	perGo   = 8 << 20 // bytes each worker allocates
	chunk   = 1 << 10
	ring    = 16 // live chunks per worker
	heapCap = 64 << 20
)

var sink atomic.Pointer[[]byte]

func work() {
	var live [ring][]byte
	for i := 0; i < perGo/chunk; i++ {
		b := make([]byte, chunk)
		b[0] = byte(i)
		live[i%ring] = b
	}
	sink.Store(&live[0])
}

func main() {
	var stop atomic.Bool
	var gcs atomic.Int32
	var peak uint64 // the largest HeapAlloc seen before a collection of the loop
	done := make(chan struct{})
	go func() {
		var m runtime.MemStats
		for !stop.Load() {
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapAlloc)
			runtime.GC()
			gcs.Add(1)
		}
		close(done)
	}()
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work()
		}()
	}
	wg.Wait()
	stop.Store(true)
	<-done
	fmt.Println("workers done:", workers)
	fmt.Println("collections ran:", gcs.Load() > 0)
	fmt.Println("heap under the cap:", peak < heapCap)
	if peak >= heapCap {
		fmt.Println("peak heap alloc:", peak)
	}
}
