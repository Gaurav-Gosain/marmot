// Command usermap writes one map from two goroutines without a lock.
// The race detector must report it, and the program exits 66, as with gc.
// It keeps runtime map operations of the program annotated: only the
// runtime's own tables skip the annotations (weakmake).
package main

import (
	"sync"
)

func main() {
	m := map[int]int{1: 1}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		m[2] = 2
	}()
	go func() {
		defer wg.Done()
		m[3] = 3
	}()
	wg.Wait()
}
