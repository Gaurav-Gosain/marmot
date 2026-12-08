//go:debug default=go1.22

package main

import (
	"fmt"
	"time"
)

// Go 1.27 removed asynctimerchan: a program on go1.22 defaults gets the
// synchronous timer channels too. Stop and Reset of a fired timer whose
// value nobody received report true, and len and cap are 0.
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
