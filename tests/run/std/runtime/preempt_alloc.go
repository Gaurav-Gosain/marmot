// With asynchronous preemption (MARMOT_ASYNCPREEMPT=1), a goroutine that
// allocates nearly all the time must not keep the only P: most preemption
// signals land inside the allocation fast path, where they are refused, and
// a refused request must stay pending until the next safe point (gc keeps
// gp.preempt the same way). Before, the request was dropped: at
// GOMAXPROCS=1 the spinners below did not run at all in 200 ms. About one
// child in five starved before. The child runs with the opt-in; gc preempts without it.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"time"
)

type node struct {
	next *node
	v    [8]int
}

var stop atomic.Bool

func churn(live *atomic.Int64) {
	var keep *node
	for i := 0; !stop.Load(); i++ {
		n := &node{next: keep}
		n.v[0] = i
		keep = n
		if i%1000 == 0 {
			k := 0
			for p := keep; p != nil; p = p.next {
				k++
			}
			live.Store(int64(k))
			keep = nil
		}
	}
}

func spin(id int, a, b []float64, want float64, rounds *atomic.Int64) {
	for !stop.Load() {
		s := 0.0
		for i := range a {
			s += a[i] * b[i]
		}
		x := uint64(id)
		for i := 0; i < 1000; i++ {
			x = x*6364136223846793005 + 1442695040888963407
		}
		if s == want && x != 0 {
			rounds.Add(1)
		}
	}
}

func child() {
	runtime.GOMAXPROCS(1)
	a := make([]float64, 1024)
	b := make([]float64, 1024)
	want := 0.0
	for i := range a {
		a[i] = float64(i%7) + 0.5
		b[i] = float64(i%5) - 1.25
		want += a[i] * b[i]
	}
	var live, rounds atomic.Int64
	for i := 0; i < 4; i++ {
		go spin(i, a, b, want, &rounds)
	}
	go churn(&live) // started last: it runs first when main sleeps
	start := time.Now()
	time.Sleep(200 * time.Millisecond)
	stop.Store(true)
	fmt.Printf("main back: %v\n", time.Since(start) < 5*time.Second)
	fmt.Printf("spinners ran: %v\n", rounds.Load() > 0)
}

func main() {
	if os.Getenv("PREEMPT_ALLOC_CHILD") == "1" {
		child()
		return
	}
	bad := 0
	for i := 0; i < 20; i++ {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "PREEMPT_ALLOC_CHILD=1", "MARMOT_ASYNCPREEMPT=1", "GOMAXPROCS=1")
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != "main back: true\nspinners ran: true\n" {
			bad++
			fmt.Printf("run %d: %v\n%s", i, err, out)
		}
	}
	fmt.Printf("runs where the spinners did not run: %d of 20\n", bad)
}
