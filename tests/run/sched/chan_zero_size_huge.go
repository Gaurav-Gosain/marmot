package main

import "fmt"

// A buffered channel of a zero-size element type with a huge capacity
// needs no buffer: its control block must not be sized by the capacity.
func main() {
	for _, n := range []int{1 << 61, 1 << 40, 1 << 31} {
		c := make(chan struct{}, n)
		c <- struct{}{}
		c <- struct{}{}
		<-c
		fmt.Println(len(c), cap(c))
	}
}
