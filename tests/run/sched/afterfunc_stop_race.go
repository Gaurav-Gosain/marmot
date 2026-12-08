package main

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
)

// AfterFunc: when Stop returns false the function has been started. Stop
// racing the expiry must never return false for a function that then
// never runs.
func main() {
	runtime.GOMAXPROCS(4)
	var ran, falses atomic.Int64
	end := time.Now().Add(1500 * time.Millisecond)
	for i := 0; time.Now().Before(end); i++ {
		d := time.Duration(20+i%40) * time.Microsecond
		t := time.AfterFunc(d, func() { ran.Add(1) })
		s := time.Now()
		for time.Since(s) < d {
		}
		if !t.Stop() {
			falses.Add(1)
		}
	}
	time.Sleep(300 * time.Millisecond)
	fmt.Println("lost callbacks:", falses.Load()-ran.Load())
}
