// The mutex profile records a contended sync.Mutex at the unlocker before
// the waiter runs, as gc's semrelease1 does: a waiter that reads the
// profile right after its Lock returns finds the event. Each of 200 rounds
// contends once and checks that the record count grew.
//
// The holder unlocks only after main is parked in Lock. A fixed sleep
// let a loaded or frozen host run main's Lock after the unlock: the round
// had no contention and counted as a miss.
package main

import (
	"bytes"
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

// waiterParked reports whether a goroutine is parked in sync.Mutex.Lock.
func waiterParked(buf []byte) bool {
	n := runtime.Stack(buf, true)
	return bytes.Contains(buf[:n], []byte("[sync.Mutex.Lock"))
}

//go:noinline
func hold(locked chan struct{}) {
	mu.Lock()
	close(locked)
	buf := make([]byte, 1<<16)
	deadline := time.Now().Add(10 * time.Second)
	for !waiterParked(buf) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Microsecond)
	}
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
