// Goroutines queued on a P that GOMAXPROCS retires still run.
//
// With GOMAXPROCS 4, two busy goroutines and main hold three Ps, and a
// fourth goroutine G holds the last. G starts eight goroutines, which wait
// in its P's local run queue (no P is idle to steal them), and enters a
// system call. main sees it and lowers GOMAXPROCS to 1 at once. The stop
// takes G's P from the system call, and that P (or the one it trades ids
// with) is retired with its queue. The queue must move to the global
// queue: no M steals from a retired P, so the eight never ran and the
// WaitGroup waited forever.
package main

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var sink atomic.Int64

//go:noinline
func spin() { sink.Add(1) }

func main() {
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		fmt.Println(err)
		return
	}
	buf := make([]byte, 1)
	for i := 0; i < 200; i++ {
		runtime.GOMAXPROCS(4)
		var stop, inSys atomic.Bool
		var busy atomic.Int32
		for range 2 {
			go func() {
				busy.Add(1)
				for !stop.Load() {
					spin()
				}
			}()
		}
		for busy.Load() < 2 {
			spin()
		}
		var wg sync.WaitGroup
		blocked := make(chan struct{})
		go func() {
			for k := 0; k < 8; k++ {
				wg.Add(1)
				go func() { wg.Done() }()
			}
			inSys.Store(true)
			syscall.Read(p[0], buf)
			close(blocked)
		}()
		for !inSys.Load() {
			spin()
		}
		runtime.GOMAXPROCS(1)
		stop.Store(true)
		syscall.Write(p[1], []byte{1})
		done := make(chan struct{})
		go func() {
			wg.Wait()
			<-blocked
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			fmt.Println("iteration", i, ": goroutines queued on a retired P did not run")
			os.Exit(1)
		}
	}
	fmt.Println("all queued goroutines ran: true")
}
