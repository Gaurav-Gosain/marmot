// time.Sleep, time.Since and time.Until. The bounds follow from what Sleep
// promises: each sleep lasts at least its duration, so a host stall can make
// the loop run fewer times but never more.
package main

import "time"

func main() {
	start := time.Now()
	time.Sleep(30 * time.Millisecond)
	e := time.Since(start)
	println(e >= 30*time.Millisecond, e < 2*time.Second)
	time.Sleep(0)
	time.Sleep(-5)
	loop := time.Now()
	deadline := loop.Add(40 * time.Millisecond)
	n := 0
	for time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		n++
	}
	println(n >= 1 && time.Duration(n)*5*time.Millisecond <= time.Since(loop), time.Until(deadline) <= 0)
	a, b := time.Now(), time.Now()
	println(!b.Before(a), b.Sub(a) >= 0)
	println(time.Now().Year() >= 2024, time.Now().Location() != nil)
}
