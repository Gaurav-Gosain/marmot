// A goroutine that computes without blocking, next to one that sleeps and
// one that waits on a channel. On wasm there is one thread; the order of the
// lines shows when the scheduler switches, and must be gc's.
package main

import (
	"fmt"
	"time"
)

//go:noinline
func work(n int) int {
	s := 0
	for i := range n {
		s += i * i % 7
	}
	return s
}

func main() {
	ch := make(chan int)
	done := make(chan bool)
	go func() {
		time.Sleep(time.Millisecond)
		fmt.Println("sleeper: woke")
		done <- true
	}()
	go func() {
		fmt.Println("receiver: got", <-ch)
		done <- true
	}()
	start := time.Now()
	s, rounds := 0, 0
	for time.Since(start) < 30*time.Millisecond {
		s += work(10000)
		rounds++
	}
	fmt.Println("spinner: done", s > 0, rounds > 0)
	ch <- 1
	<-done
	<-done
	fmt.Println("main: end")
}
