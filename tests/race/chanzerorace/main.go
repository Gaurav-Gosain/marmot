// Command chanzerorace writes x in two goroutines that a channel of
// zero-size elements does not order: the second writes x before it
// receives. The race detector must report it, and the program exits 66,
// as with gc. It checks that a zero-size channel orders no more than gc's.
package main

import "sync"

var x int

func main() {
	c := make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		x = 1
		c <- struct{}{}
	}()
	go func() {
		defer wg.Done()
		x = 2
		<-c
	}()
	wg.Wait()
}
