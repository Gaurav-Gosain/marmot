// Command usermapclone copies a map with maps.Clone while another goroutine
// writes it. maps.Clone is runtime code (maps_clone) that reads a map of
// the program.
// The race detector must report it, and the program exits 66, as with gc.
// It keeps runtime map operations of the program annotated: only the
// runtime's own tables skip the annotations (weakmake).
package main

import (
	"maps"
	"sync"
)

func main() {
	m := map[int]int{1: 1}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = maps.Clone(m)
	}()
	go func() {
		defer wg.Done()
		m[2] = 2
	}()
	wg.Wait()
}
