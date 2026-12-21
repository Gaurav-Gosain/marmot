// A value sent on an unbuffered channel stays alive while its sender is
// parked, even when the sender's frame no longer uses it. The send passes the
// address of a stack copy of the value, and the receiver copies from that
// address through the sender's sudog. With LLVM stack maps
// (MARMOT_STACKMAPS_LLVM=1) that copy is a stack object the frame scan scans
// only when a word it keeps points into it, and a sudog is no such word: the
// frame scan scans every stack object of a goroutine parked in a channel
// operation. Collections run while the senders are parked; then the receiver
// checks every value.
package main

import (
	"fmt"
	"runtime"
	"time"
)

type msg struct {
	p   *[256]int
	tag int
	pad [6]uintptr
}

var sink [][]byte

//go:noinline
func send(c chan msg, k int) {
	p := new([256]int)
	for i := range p {
		p[i] = i * k
	}
	c <- msg{p: p, tag: k}
}

func churn() {
	for i := 0; i < 64; i++ {
		sink = append(sink, make([]byte, 4096))
	}
	sink = sink[:0]
}

func main() {
	const senders = 4
	c := make(chan msg)
	for k := 1; k <= senders; k++ {
		go send(c, k)
	}
	time.Sleep(20 * time.Millisecond) // the senders park
	for i := 0; i < 3; i++ {
		runtime.GC()
		churn()
	}
	bad := 0
	for i := 0; i < senders; i++ {
		m := <-c
		for j, v := range m.p {
			if v != j*m.tag {
				bad++
				break
			}
		}
	}
	fmt.Println("values intact:", bad == 0)
}
