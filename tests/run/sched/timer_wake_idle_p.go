package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Two goroutines woken by timers with the same deadline must both run
// while Ps are idle: the second one waits for the first.
func main() {
	runtime.GOMAXPROCS(4)
	stuck := 0
	for round := 0; round < 5; round++ {
		var arrived atomic.Int32
		var wg sync.WaitGroup
		deadline := time.Now().Add(20 * time.Millisecond)
		giveup := time.Now().Add(2 * time.Second)
		var timedOut atomic.Bool
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Until(deadline))
				arrived.Add(1)
				for arrived.Load() < 2 {
					if time.Now().After(giveup) {
						timedOut.Store(true)
						return
					}
				}
			}()
		}
		wg.Wait()
		if timedOut.Load() {
			stuck++
		}
	}
	fmt.Println("stuck rounds:", stuck)
}
