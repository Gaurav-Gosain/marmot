// The mutex profile records a contended sync.Mutex at the unlocker before
// the waiter runs, as gc's semrelease1 does: a waiter that reads the
// profile right after its Lock returns finds the event. Each of 200 rounds
// contends once and checks that the record count grew.
package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"
)

var mu sync.Mutex

func count() int64 {
	n, _ := runtime.MutexProfile(nil)
	for {
		p := make([]runtime.BlockProfileRecord, n+50)
		var ok bool
		n, ok = runtime.MutexProfile(p)
		if ok {
			var c int64
			for _, r := range p[:n] {
				c += r.Count
			}
			return c
		}
	}
}

//go:noinline
func hold(locked chan struct{}) {
	mu.Lock()
	close(locked)
	time.Sleep(time.Millisecond)
	mu.Unlock()
}

func main() {
	runtime.SetMutexProfileFraction(1)
	missed := 0
	for range 200 {
		before := count()
		locked := make(chan struct{})
		go hold(locked)
		<-locked
		mu.Lock()
		after := count()
		mu.Unlock()
		if after <= before {
			missed++
		}
	}
	fmt.Println("every contended unlock recorded before the waiter ran:", missed == 0)
	if missed != 0 {
		fmt.Println("missed", missed, "of 200")
	}
}
