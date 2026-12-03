// The block and mutex profiles, as gc's: runtime.SetBlockProfileRate(1)
// records every blocking event of a channel receive and send (unbuffered
// and buffered), a select, sync.Mutex, sync.WaitGroup and sync.Cond, at the
// stack of the blocked call; runtime.SetMutexProfileFraction(1) records a
// contended sync.Mutex at the stack of the Unlock that ended the wait. Each
// case blocks for about 20 ms, so its record must show at least 10 ms. The
// profiles also go through runtime/pprof.
package main

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"time"
)

const wait = 20 * time.Millisecond

//go:noinline
func blockChanRecv() {
	c := make(chan int)
	go func() { time.Sleep(wait); c <- 1 }()
	<-c
}

//go:noinline
func blockChanSend() {
	c := make(chan int)
	go func() { time.Sleep(wait); <-c }()
	c <- 1
}

//go:noinline
func blockBufferedRecv() {
	c := make(chan int, 4)
	go func() { time.Sleep(wait); c <- 1 }()
	<-c
}

//go:noinline
func blockSelect() {
	c1, c2 := make(chan int), make(chan int)
	go func() { time.Sleep(wait); c2 <- 1 }()
	select {
	case <-c1:
	case <-c2:
	}
}

//go:noinline
func blockMutex() {
	var mu sync.Mutex
	mu.Lock()
	go func() { time.Sleep(wait); mu.Unlock() }()
	mu.Lock()
}

//go:noinline
func blockWaitGroup() {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { time.Sleep(wait); wg.Done() }()
	wg.Wait()
}

//go:noinline
func blockCond() {
	var mu sync.Mutex
	c := sync.NewCond(&mu)
	done := false
	go func() {
		time.Sleep(wait)
		mu.Lock()
		done = true
		mu.Unlock()
		c.Signal()
	}()
	mu.Lock()
	for !done {
		c.Wait()
	}
	mu.Unlock()
}

var mu sync.Mutex

//go:noinline
func holdAndUnlock(locked chan struct{}) {
	mu.Lock()
	close(locked)
	time.Sleep(wait)
	mu.Unlock()
}

//go:noinline
func contendMutex() {
	locked := make(chan struct{})
	go holdAndUnlock(locked)
	<-locked
	time.Sleep(2 * time.Millisecond) // let the holder sleep first
	mu.Lock()
	mu.Unlock()
}

func records(get func([]runtime.BlockProfileRecord) (int, bool)) []runtime.BlockProfileRecord {
	n, _ := get(nil)
	for {
		p := make([]runtime.BlockProfileRecord, n+50)
		var ok bool
		n, ok = get(p)
		if ok {
			return p[:n]
		}
	}
}

// find reports whether a record has fn among its frames and how long it shows.
func find(recs []runtime.BlockProfileRecord, fn string) (bool, time.Duration) {
	found, longest := false, time.Duration(0)
	for _, r := range recs {
		frames := runtime.CallersFrames(r.Stack())
		for {
			f, more := frames.Next()
			if f.Function == fn {
				found = true
				if d := time.Duration(r.Cycles); d > longest {
					longest = d
				}
			}
			if !more {
				break
			}
		}
	}
	return found, longest
}

func main() {
	runtime.SetBlockProfileRate(1)
	cases := []struct {
		name string
		f    func()
	}{
		{"main.blockChanRecv", blockChanRecv},
		{"main.blockChanSend", blockChanSend},
		{"main.blockBufferedRecv", blockBufferedRecv},
		{"main.blockSelect", blockSelect},
		{"main.blockMutex", blockMutex},
		{"main.blockWaitGroup", blockWaitGroup},
		{"main.blockCond", blockCond},
	}
	for _, c := range cases {
		c.f()
	}
	recs := records(runtime.BlockProfile)
	for _, c := range cases {
		found, d := find(recs, c.name)
		fmt.Printf("block %s: recorded %v, at least 10 ms %v\n", c.name, found, d >= 10*time.Millisecond)
	}
	var buf bytes.Buffer
	pprof.Lookup("block").WriteTo(&buf, 1)
	fmt.Println("pprof block names blockChanRecv:", strings.Contains(buf.String(), "main.blockChanRecv"))

	runtime.SetBlockProfileRate(0)
	before := len(records(runtime.BlockProfile))
	blockChanRecv()
	blockWaitGroup()
	fmt.Println("rate 0 adds no records:", len(records(runtime.BlockProfile)) == before)

	fmt.Println("mutex fraction before:", runtime.SetMutexProfileFraction(1))
	fmt.Println("mutex fraction read:", runtime.SetMutexProfileFraction(-1))
	contendMutex()
	found, d := find(records(runtime.MutexProfile), "main.holdAndUnlock")
	fmt.Printf("mutex main.holdAndUnlock: recorded %v, at least 10 ms %v\n", found, d >= 10*time.Millisecond)
	buf.Reset()
	pprof.Lookup("mutex").WriteTo(&buf, 1)
	fmt.Println("pprof mutex names holdAndUnlock:", strings.Contains(buf.String(), "main.holdAndUnlock"))
	fmt.Println("mutex fraction after:", runtime.SetMutexProfileFraction(0))
}
