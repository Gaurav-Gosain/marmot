package main

import (
	"fmt"
	"iter"
	"runtime"
	"sync"
)

// iter.Pull of an empty sequence, many times on many threads: the
// coroutine's first switch must not ready its parent before it parks.
func main() {
	procs := 2 * runtime.NumCPU()
	runtime.GOMAXPROCS(procs)
	var wg sync.WaitGroup
	for w := 0; w < procs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20000; i++ {
				next, stop := iter.Pull(func(yield func(int) bool) {})
				if _, ok := next(); ok {
					panic("value from empty seq")
				}
				stop()
			}
		}()
	}
	wg.Wait()
	fmt.Println("ok")
}
