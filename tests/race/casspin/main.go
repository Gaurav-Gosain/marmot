// Command casspin runs a spin lock on atomic.Int32.CompareAndSwap from
// several goroutines and counts the entries under the lock. Under -race a
// failed swap must not count as done: the runtime's TSan glue once read the
// value again after a failed swap and reported success when that later read
// saw the old value (the holder had released the lock in between), so two
// goroutines held the lock and the count came out short.
package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

func main() {
	const workers, rounds = 8, 20000
	runtime.GOMAXPROCS(4)
	var lock atomic.Int32
	var held atomic.Int32
	count, overlap := 0, 0
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range rounds {
				for !lock.CompareAndSwap(0, 1) {
					runtime.Gosched()
				}
				if held.Add(1) != 1 {
					overlap++
				}
				count++
				held.Add(-1)
				lock.Store(0)
			}
		}()
	}
	wg.Wait()
	fmt.Println("count:", count == workers*rounds, "overlap:", overlap)
}
