// GOMAXPROCS=1: two goroutines wake each other through unbuffered channels
// forever, so one of them is always in runnext. The sleeping main, a timer
// and a ticker must still run: runnext may not keep the run queue waiting
// (the timer goroutine waited there forever, and testify's EventuallyWithT
// tests hung at GOMAXPROCS=1). Prints three lines.
package main

import (
	"fmt"
	"runtime"
	"time"
)

func main() {
	runtime.GOMAXPROCS(1)
	a, b := make(chan int), make(chan int)
	go func() {
		for v := range a {
			b <- v + 1
		}
	}()
	go func() {
		a <- 0
		for v := range b {
			a <- v + 1
		}
	}()
	fired := make(chan bool, 1)
	time.AfterFunc(10*time.Millisecond, func() { fired <- true })
	tk := time.NewTicker(5 * time.Millisecond)
	<-tk.C
	tk.Stop()
	fmt.Println("ticker ticked")
	fmt.Println("timer fired:", <-fired)
	time.Sleep(20 * time.Millisecond)
	fmt.Println("main woke")
}
