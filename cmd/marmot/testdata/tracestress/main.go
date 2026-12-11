// The program of TestTraceV2Stress: goroutines that block on channels, sleep,
// make blocking system calls and fight over a mutex, user tasks, regions and
// logs, allocation that runs GC cycles across generations (with concurrent
// GC, MARMOT_GC_CONC=1), ReadMemStats and GOMAXPROCS stops. Each pattern once
// broke the trace writer: a P stolen in a syscall and won back by its first M,
// a P brought back by GOMAXPROCS within a generation, GOMAXPROCS lowered by a
// goroutine on a P above the new count (its P takes another id) followed by
// a system call.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/trace"
	"sync"
	"syscall"
	"time"
)

func pingpong(n int) {
	a, b := make(chan int), make(chan int)
	go func() {
		for v := range a {
			b <- v + 1
		}
		close(b)
	}()
	for i := 0; i < n; i++ {
		a <- i
		<-b
	}
	close(a)
}

func main() {
	f, err := os.Create(os.Args[1])
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if err := trace.Start(f); err != nil {
		fmt.Println("trace.Start:", err)
		os.Exit(1)
	}
	ctx, task := trace.NewTask(context.Background(), "tv2main")
	trace.Log(ctx, "phase", "start")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cctx, ct := trace.NewTask(ctx, "pinger")
			defer ct.End()
			for k := 0; k < 3; k++ {
				trace.WithRegion(cctx, "pingpong", func() { pingpong(1000) })
				trace.Logf(cctx, "round", "goroutine %d round %d", i, k)
			}
		}(i)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				time.Sleep(time.Duration(1+i) * time.Millisecond)
			}
		}(i)
	}
	// A blocking system call that outlives sysmon's retake.
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 1)
		syscall.Read(p[0], buf)
	}()
	// Allocation: GC cycles, some of them across a generation switch.
	var sink [][]byte
	var smu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200000; j++ {
				b := make([]byte, 512+j%2048)
				if j%64 == 0 {
					smu.Lock()
					sink = append(sink, b)
					if len(sink) > 4096 {
						sink = sink[:0]
					}
					smu.Unlock()
				}
			}
		}()
	}
	var ms runtime.MemStats
	for i := 0; i < 5; i++ {
		runtime.ReadMemStats(&ms)
	}
	var mu sync.Mutex
	cnt := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20000; j++ {
				mu.Lock()
				cnt++
				mu.Unlock()
				if j%1000 == 0 {
					runtime.Gosched()
				}
			}
		}()
	}
	time.Sleep(150 * time.Millisecond)
	syscall.Write(p[1], []byte{1})
	runtime.GC()
	old := runtime.GOMAXPROCS(2)
	time.Sleep(20 * time.Millisecond)
	runtime.GOMAXPROCS(old + 1)
	// Lower GOMAXPROCS to 1 from whatever P the sleep woke main on, then
	// make a system call: its GoSyscallBegin carries the sequence number of
	// main's P under the P's new id.
	for i := 0; i < 40; i++ {
		runtime.GOMAXPROCS(4)
		var spin sync.WaitGroup
		for k := 0; k < 3; k++ {
			spin.Add(1)
			go func() {
				defer spin.Done()
				for t := time.Now(); time.Since(t) < time.Millisecond; {
				}
			}()
		}
		time.Sleep(200 * time.Microsecond)
		runtime.GOMAXPROCS(1)
		syscall.Write(p[1], []byte{2})
		spin.Wait()
	}
	runtime.GOMAXPROCS(old + 1)
	wg.Wait()
	trace.Log(ctx, "phase", "end")
	task.End()
	time.Sleep(200 * time.Millisecond) // idle generations
	trace.Stop()
	f.Close()
	fmt.Println("ok", cnt, ms.NumGC > 0)
}
