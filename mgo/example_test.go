package mgo_test

import (
	"fmt"
	"sync"

	"github.com/Gaurav-Gosain/marmot/mgo"
)

// Each call of the body fills its own range of the slice, so the calls do
// not share an element.
func ExampleParallelFor() {
	squares := make([]int, 10)
	mgo.ParallelFor(len(squares), func(lo, hi int) {
		for i := lo; i < hi; i++ {
			squares[i] = i * i
		}
	})
	fmt.Println(squares)
	// Output: [0 1 4 9 16 25 36 49 64 81]
}

// A sum: each call adds up its range, and then adds its part to the total
// under a lock.
func ExampleParallelFor_sum() {
	var (
		mu    sync.Mutex
		total int
	)
	mgo.ParallelFor(1000, func(lo, hi int) {
		part := 0
		for i := lo; i < hi; i++ {
			part += i
		}
		mu.Lock()
		total += part
		mu.Unlock()
	})
	fmt.Println(total)
	// Output: 499500
}

// Bounds gives the loop variable the type of the count, here uint8.
func ExampleBounds() {
	var n uint8 = 200
	var mu sync.Mutex
	var seen int
	mgo.ParallelFor(int(n), func(lo, hi int) {
		first, last := mgo.Bounds(n, lo, hi)
		for i := first; i < last; i++ {
			mu.Lock()
			seen++
			mu.Unlock()
		}
	})
	first, last := mgo.Bounds(n, 0, int(n))
	fmt.Printf("%T %d %d %d\n", first, first, last, seen)
	// Output: uint8 0 200 200
}
