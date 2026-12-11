// A select between a result and a time.After timeout, and sleeps of
// different lengths. The result of the first select has 10 s to arrive, the
// result of the second is held until that select is over, and the sleep
// values print sorted, since a host stall can wake two expired sleeps in
// either order (in gc too).
package main

import (
	"slices"
	"time"
)

// slow sends "done" after d, once release is closed.
func slow(d time.Duration, release <-chan struct{}) <-chan string {
	c := make(chan string, 1)
	go func() {
		time.Sleep(d)
		<-release
		c <- "done"
	}()
	return c
}

func main() {
	now := make(chan struct{})
	close(now)
	select {
	case r := <-slow(5*time.Millisecond, now):
		println(r)
	case <-time.After(10 * time.Second):
		println("timeout")
	}
	hold := make(chan struct{})
	select {
	case r := <-slow(500*time.Millisecond, hold):
		println(r)
	case <-time.After(10 * time.Millisecond):
		println("timeout")
	}
	close(hold)
	type wake struct {
		d     int
		early bool
	}
	order := make(chan wake, 3)
	for _, d := range []int{300, 100, 200} {
		go func() {
			start := time.Now()
			time.Sleep(time.Duration(d) * time.Millisecond)
			order <- wake{d, time.Since(start) < time.Duration(d)*time.Millisecond}
		}()
	}
	var ds []int
	for range 3 {
		w := <-order
		if w.early {
			println("sleep", w.d, "woke early")
		}
		ds = append(ds, w.d)
	}
	slices.Sort(ds)
	println(ds[0], ds[1], ds[2])
}
