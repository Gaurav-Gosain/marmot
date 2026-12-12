// Command exitrace has a data race and returns from main: TSan reports it
// and the program exits 66, as with gc.
package main

import "sync"

var x int

func main() {
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x++
		}()
	}
	wg.Wait()
}
