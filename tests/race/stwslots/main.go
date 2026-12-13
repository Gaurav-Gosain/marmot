// Command stwslots starts goroutines in rounds of 1024, many more than TSan
// has slots (256), with GOGC=10, so the collector stops the world often
// while goroutines start, lock and allocate. Each start takes a slot, a
// start with no free slot resets them all, which locks every slot, and each
// lock and unlock enters TSan. Under -race, a stop signal that parked a
// thread inside a TSan call left it holding a TSan lock, and the threads
// that waited for that lock could not stop: no run of this program ended
// in 90 s, where it takes about 8 s.
package main

import (
	"fmt"
	"runtime/debug"
	"sync"
)

var sink []byte

func main() {
	debug.SetGCPercent(10)
	total := 0
	for round := 0; round < 64; round++ {
		var mu sync.Mutex
		var wg sync.WaitGroup
		n := 0
		for i := 0; i < 1024; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := make([]byte, 128)
				mu.Lock()
				n++
				sink = b
				mu.Unlock()
			}()
		}
		wg.Wait()
		total += n
	}
	fmt.Println("goroutines:", total)
}
