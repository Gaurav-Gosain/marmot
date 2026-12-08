package main

import (
	"fmt"
	"math"
	"sync/atomic"
	"time"
)

// time.Sleep with a duration near the int64 limit must sleep (practically)
// forever, not return at once because its deadline wrapped negative.
func main() {
	var woke atomic.Int32
	for _, d := range []time.Duration{math.MaxInt64, math.MaxInt64 - 1, 1 << 62, time.Duration(math.MaxInt64 / 2)} {
		go func() {
			time.Sleep(d)
			woke.Add(1)
		}()
	}
	time.Sleep(100 * time.Millisecond)
	fmt.Println("woke:", woke.Load())
}
