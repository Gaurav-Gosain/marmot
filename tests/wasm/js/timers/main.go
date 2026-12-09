//go:build js

// timers: sleeps, timers, tickers, goroutines and the clocks.
package main

import (
	"fmt"
	"sync"
	"syscall/js"
	"time"
)

func main() {
	t0 := time.Now()
	time.Sleep(20 * time.Millisecond)
	fmt.Println("sleep at least 20ms:", time.Since(t0) >= 20*time.Millisecond)

	<-time.After(5 * time.Millisecond)
	fmt.Println("after")

	tk := time.NewTicker(3 * time.Millisecond)
	n := 0
	for range tk.C {
		n++
		if n == 3 {
			break
		}
	}
	tk.Stop()
	fmt.Println("ticks", n)

	stopped := time.AfterFunc(time.Hour, func() { fmt.Println("must not run") }).Stop()
	fmt.Println("stopped", stopped)
	fired := make(chan bool)
	time.AfterFunc(time.Millisecond, func() { fired <- true })
	fmt.Println("afterfunc", <-fired)

	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i%5) * time.Millisecond)
			mu.Lock()
			total += i
			mu.Unlock()
		}()
	}
	wg.Wait()
	fmt.Println("goroutines", total)

	select {
	case <-make(chan int):
	case <-time.After(2 * time.Millisecond):
		fmt.Println("select timeout")
	}

	ms := js.Global().Get("Date").Call("now").Float()
	diff := float64(time.Now().UnixMilli()) - ms
	fmt.Println("wall clock matches Date.now:", diff > -1000 && diff < 1000)
	a := time.Now()
	b := time.Now()
	fmt.Println("monotonic", !b.Before(a))
}
