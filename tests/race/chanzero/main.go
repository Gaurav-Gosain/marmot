// Command chanzero is the shape of gc's TestNoRaceElemSize0: goroutines
// write their own variable, then receive from a full buffered channel of
// zero-size elements. Each later send must see every earlier receive, so
// main's writes after its sends are not races. A report here means a
// receive's history was lost (all slots of such a channel share one sync
// object, so it must hold the whole history, as gc's).
//
// main refills the channel only after every goroutine has received (the
// channel is empty), so all receives come before all sends, every run: a
// release-acquire per operation keeps only the last receiver's history, and
// the detector then reports main's write of the other variables.
package main

import (
	"fmt"
	"runtime"
	"sync"
)

func round(n int) {
	vals := make([]int, n)
	c := make(chan struct{}, n)
	for range n {
		c <- struct{}{}
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			vals[i]++
			<-c
		}()
	}
	for len(c) != 0 {
		runtime.Gosched()
	}
	for range n {
		c <- struct{}{}
	}
	for i := range vals {
		vals[i]++
	}
	wg.Wait()
}

func main() {
	for n := 2; n <= 8; n++ {
		round(n)
	}
	fmt.Println("ok")
}
