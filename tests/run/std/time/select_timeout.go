package main

import "time"

func slow(d time.Duration) <-chan string {
	c := make(chan string, 1)
	go func() {
		time.Sleep(d)
		c <- "done"
	}()
	return c
}

func main() {
	select {
	case r := <-slow(5 * time.Millisecond):
		println(r)
	case <-time.After(500 * time.Millisecond):
		println("timeout")
	}
	select {
	case r := <-slow(500 * time.Millisecond):
		println(r)
	case <-time.After(10 * time.Millisecond):
		println("timeout")
	}
	order := make(chan int, 3)
	// 100 ms apart: a stall of the host longer than the gap fires two
	// sleeps in one timer pass, and their goroutines need not run in
	// deadline order (the last one readied runs first, in gc too).
	for _, d := range []int{300, 100, 200} {
		go func() {
			time.Sleep(time.Duration(d) * time.Millisecond)
			order <- d
		}()
	}
	println(<-order, <-order, <-order)
}
