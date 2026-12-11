package main

import (
	"bytes"
	"fmt"
	"runtime"
	"time"
)

// waitReason waits until a goroutine is parked with a wait reason that
// starts with reason, or 10 s pass.
func waitReason(buf []byte, reason string) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if bytes.Contains(buf[:runtime.Stack(buf, true)], []byte("["+reason)) {
			return
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// A select waiting on two buffered channels gets the one notification for
// a send on a, then also sees c ready and takes c. The element in a must
// still reach the other receiver waiting on a. The test polls runtime.Stack
// until each goroutine is parked before it sends, and gives the element 5 s
// to arrive.
func main() {
	runtime.GOMAXPROCS(1)
	lost := 0
	buf := make([]byte, 1<<16)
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
		waitReason(buf, "select")
		go func() {
			v, ok := <-a
			if !ok {
				v = -1
			}
			got <- v
		}()
		waitReason(buf, "chan receive")
		a <- 1
		c <- 2
		if <-which == "c" {
			select {
			case <-got:
			case <-time.After(5 * time.Second):
				lost++
			}
			close(a)
			continue
		}
		close(a)
		<-got
	}
	fmt.Println("lost wakeups:", lost)
}
