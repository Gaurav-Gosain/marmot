package main

import (
	"fmt"
	"time"
)

// A timer that fired but whose value nobody received has not fired from the
// program's view (Go 1.23 synchronous timer channels): Stop and Reset drop the
// value and report true.
func main() {
	t := time.NewTimer(time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	fmt.Println("stop after expiry:", t.Stop())
	select {
	case <-t.C:
		fmt.Println("stale value")
	default:
		fmt.Println("no value")
	}

	t2 := time.NewTimer(time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	fmt.Println("reset after expiry:", t2.Reset(time.Hour))
	fmt.Println("stop after reset:", t2.Stop())

	fmt.Println("len and cap:", len(t.C), cap(t.C))
	tk := time.NewTicker(time.Hour)
	fmt.Println("ticker len and cap:", len(tk.C), cap(tk.C))
	tk.Stop()
}
