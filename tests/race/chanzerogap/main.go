// Command chanzerogap checks that a send on a buffered channel of zero-size
// elements releases its history before a receiver can take the element.
// The runtime's test hook (raceRing0Gap) makes the send wait between its
// position change and its release until a receive has completed, for at
// most 200 ms. The receiver polls the channel, so without the channel's
// race mutex it takes the element in that gap, acquires a clock without
// main's write of x, and the detector reports its read of x. With the mutex
// the receive waits until the send has released, and there is no report.
package main

import (
	"fmt"
	"runtime"
	_ "unsafe"
)

//go:linkname raceRing0Gap runtime.raceRing0Gap
func raceRing0Gap(on bool)

var x int

func main() {
	runtime.GOMAXPROCS(4)
	c := make(chan struct{}, 1)
	got := make(chan int)
	ready := make(chan bool)
	go func() {
		ready <- true
		for {
			select {
			case <-c:
				got <- x
				return
			default:
			}
		}
	}()
	<-ready
	raceRing0Gap(true)
	x = 1
	c <- struct{}{}
	v := <-got
	raceRing0Gap(false)
	fmt.Println(v)
}
