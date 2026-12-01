// Tickers and timers reset and stopped from other goroutines while they
// fire, with periods short enough that a reset often finds its timer due or
// in the fire queue (testify's EventuallyWithT under load). The timer heap
// once held a timer twice there and faulted. Prints one line. Every loop that
// does not block yields now and then: the test must not need preemption, or
// the spinning goroutines hold all Ps and main never wakes from its Sleep.
package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	runtime.GOMAXPROCS(4)
	var fired atomic.Int64
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 16; i++ {
		tk := time.NewTicker(time.Microsecond)
		tm := time.AfterFunc(time.Microsecond, func() { fired.Add(1) })
		wg.Add(3)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					tk.Stop()
					return
				case <-tk.C:
					fired.Add(1)
				}
			}
		}()
		go func(i int) {
			defer wg.Done()
			for k := 0; ; k++ {
				select {
				case <-stop:
					return
				default:
				}
				tk.Reset(time.Duration(1+k%3) * time.Microsecond)
				if k%7 == 0 {
					runtime.Gosched()
				}
			}
		}(i)
		go func() {
			defer wg.Done()
			for k := 0; ; k++ {
				select {
				case <-stop:
					tm.Stop()
					return
				default:
				}
				if k%2 == 0 {
					tm.Reset(time.Duration(k%5) * time.Microsecond)
				} else {
					tm.Stop()
				}
				if k%7 == 3 {
					runtime.Gosched()
				}
			}
		}()
	}
	time.Sleep(2 * time.Second)
	close(stop)
	wg.Wait()
	fmt.Println("timers ok:", fired.Load() > 0)
}
