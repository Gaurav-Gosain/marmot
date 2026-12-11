// Package mgo is the run time support of the .mgo lowering. A .mgo file is
// Go with the additions of marmot, and marmot gen lowers it to plain Go. The
// Go code that marmot gen writes calls the functions of this package. Go
// code can also call them directly.
//
// A go for statement runs the iterations of a loop at the same time:
//
//	go for i := range n {
//		y[i] = a*x[i] + y[i]
//	}
//
// marmot gen writes the loop as a call of ParallelFor, with a body that
// runs one range [lo, hi) of the iterations:
//
//	mgo.ParallelFor(int(n), func(lo, hi int) {
//		first, last := mgo.Bounds(n, lo, hi)
//		for i := first; i < last; i++ {
//			y[i] = a*x[i] + y[i]
//		}
//	})
//
// # Differences from Go
//
// The package is plain Go, and gc builds the lowered code. Under gc,
// ParallelFor runs the ranges on goroutines. marmot runs the body once over
// [0, n) as one parallel loop of its loop parallelizer. With -gpu, marmot
// runs the loop on the GPU when the loop qualifies.
package mgo

import (
	"runtime"
	"sync"
)

// Integer is the type set of the count of a go for over an integer.
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// ParallelFor runs a go for statement. It calls body on disjoint ranges
// [lo, hi) that cover [0, n), on up to GOMAXPROCS goroutines at the same
// time, and returns when every call has returned. body must give the same
// result for every split of [0, n): the iterations of a go for may run in
// any order and at the same time. When calls panic, ParallelFor panics
// with the first panic value after every call has returned.
//
// marmot compiles a call whose body is a function literal of the form the
// lowering writes to its loop parallelizer, and with -gpu to the GPU, when
// the loop qualifies.
func ParallelFor(n int, body func(lo, hi int)) {
	if n <= 0 {
		return
	}
	p := min(runtime.GOMAXPROCS(0), n)
	if p <= 1 {
		body(0, n)
		return
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		panicked bool
		value    any
	)
	run := func(lo, hi int) {
		defer func() {
			if r := recover(); r != nil {
				mu.Lock()
				if !panicked {
					panicked, value = true, r
				}
				mu.Unlock()
			}
		}()
		body(lo, hi)
	}
	q, r := n/p, n%p
	bound := func(k int) int { return k*q + min(k, r) }
	wg.Add(p - 1)
	for k := 1; k < p; k++ {
		go func() {
			defer wg.Done()
			run(bound(k), bound(k+1))
		}()
	}
	run(0, bound(1))
	wg.Wait()
	if panicked {
		panic(value)
	}
}

// Bounds converts the bounds of one call of a ParallelFor body to the type
// of the count of a go for over an integer, so that the loop variable has
// that type.
func Bounds[T Integer](n T, lo, hi int) (T, T) {
	return T(lo), T(hi)
}
