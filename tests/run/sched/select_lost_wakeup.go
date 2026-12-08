package main

import (
	"fmt"
	"runtime"
	"time"
)

// A select waiting on two buffered channels gets the one notification for
// a send on a, then also sees c ready and takes c. The element in a must
// still reach the other receiver waiting on a.
func main() {
	runtime.GOMAXPROCS(1)
	lost := 0
	for i := 0; i < 20; i++ {
		a, c := make(chan int, 1), make(chan int, 1)
		which, got := make(chan string, 1), make(chan int, 1)
		go func() {
			select {
			case <-a:
				which <- "a"
			case <-c:
				which <- "c"
			}
		}()
		time.Sleep(2 * time.Millisecond)
		go func() {
			v, ok := <-a
			if !ok {
				v = -1
			}
			got <- v
		}()
		time.Sleep(2 * time.Millisecond)
		a <- 1
		c <- 2
		w := <-which
		time.Sleep(10 * time.Millisecond)
		if w == "c" && len(a) == 1 && len(got) == 0 {
			lost++
		}
		close(a)
		<-got
	}
	fmt.Println("lost wakeups:", lost)
}
