// Command stwslots starts many more goroutines than TSan has slots (256)
// while the collector stops the world often. Each goroutine start takes a
// slot, and a start with no free slot resets them all, which locks every
// slot. Under -race, a thread that a stop parked inside a TSan call kept its
// slot lock, and the threads that waited for that lock could not stop: the
// program hung (condbarrier, 2 of 40 runs).
package main

import (
	"fmt"
	"runtime/debug"
	"sync"
)

var sink [][]byte

func main() {
	debug.SetGCPercent(5)
	total := 0
	for round := 0; round < 8; round++ {
		var mu sync.Mutex
		var wg sync.WaitGroup
		ch := make(chan int, 64)
		n := 0
		for i := 0; i < 2048; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := make([]byte, 512)
				b[0] = byte(i)
				mu.Lock()
				n++
				if i%64 == 0 {
					sink = append(sink, b)
				}
				mu.Unlock()
				select {
				case ch <- i:
				default:
				}
			}()
		}
		wg.Wait()
		for len(ch) > 0 {
			<-ch
		}
		sink = nil
		total += n
	}
	fmt.Println("goroutines:", total)
}
