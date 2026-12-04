// A goroutine pinned by procPin (sync.Pool's pinSlow unlocks allPoolsMu
// while pinned) that waits on a runtime lock must not leave a stop of the
// world waiting forever. The holder of that lock (semacquire1 holds its sema
// root lock while it allocates a sudog) stopped at the safepoint of the
// allocation, the pinned waiter could not stop, and the collection waited
// for it (caller_fileline_rt hung in about one run of four with
// MARMOT_GC_CONC=1). Short-lived goroutines each take a new Pool's slow
// path, so allPoolsMu and its sema root are contended, and each new
// goroutine allocates its first sudog under the root lock, while
// collections run back to back. Meant also for conform -modes cards.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

var sink atomic.Pointer[[]byte]

func work(n int) {
	for i := 0; i < n; i++ {
		p := &sync.Pool{New: func() any { return new([64]byte) }}
		b := p.Get().(*[64]byte)
		b[0] = byte(i)
		p.Put(b)
		s := make([]byte, 256+i%512)
		sink.Store(&s)
	}
}

func main() {
	debug.SetGCPercent(5)
	var stop atomic.Bool
	var gcs atomic.Int32
	done := make(chan struct{})
	go func() {
		for !stop.Load() {
			runtime.GC()
			gcs.Add(1)
		}
		close(done)
	}()
	const rounds, width = 200, 16
	for r := 0; r < rounds; r++ {
		var wg sync.WaitGroup
		for w := 0; w < width; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				work(8)
			}()
		}
		wg.Wait()
	}
	stop.Store(true)
	<-done
	fmt.Println("rounds done:", rounds, "collections ran:", gcs.Load() > 0)
}
