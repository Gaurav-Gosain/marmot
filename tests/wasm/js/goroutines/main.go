//go:build js

// goroutines: channels, select and a CPU-bound goroutine that must yield to
// others, all inside one go.run.
package main

import (
	"fmt"
	"runtime"
)

func main() {
	ch := make(chan int)
	res := make(chan int)
	for w := range 4 {
		go func() {
			s := 0
			for v := range ch {
				s += v * (w + 1) / (w + 1)
			}
			res <- s
		}()
	}
	for i := range 1000 {
		ch <- i
	}
	close(ch)
	sum := 0
	for range 4 {
		sum += <-res
	}
	fmt.Println("sum", sum)

	stop := make(chan bool)
	spun := make(chan int)
	go func() {
		n := 0
		for {
			select {
			case <-stop:
				spun <- n
				return
			default:
				n++
				runtime.Gosched()
			}
		}
	}()
	runtime.Gosched()
	close(stop)
	fmt.Println("spinner stopped", <-spun > 0)

	var big [][]byte
	for i := range 200 {
		big = append(big, make([]byte, 64<<10))
		big[i][0] = byte(i)
	}
	runtime.GC()
	fmt.Println("allocated", len(big), "blocks of 64 KiB")
}
