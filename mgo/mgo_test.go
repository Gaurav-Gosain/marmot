package mgo

import (
	"runtime"
	"sync/atomic"
	"testing"
)

// TestParallelForCover checks that the calls cover [0, n) once, for counts
// below, at and above GOMAXPROCS.
func TestParallelForCover(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	for _, n := range []int{-1, 0, 1, 3, 4, 5, 1000, 1001} {
		hits := make([]int32, max(n, 0))
		ParallelFor(n, func(lo, hi int) {
			for i := lo; i < hi; i++ {
				atomic.AddInt32(&hits[i], 1)
			}
		})
		for i, h := range hits {
			if h != 1 {
				t.Fatalf("n=%d: index %d ran %d times", n, i, h)
			}
		}
	}
}

// TestParallelForPanic checks that a panic in one call reaches the caller
// after the other calls have returned.
func TestParallelForPanic(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	var done atomic.Int32
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recovered %v, want boom", r)
			}
			if done.Load() != 3 {
				t.Fatalf("%d other calls returned before the panic reached the caller, want 3", done.Load())
			}
		}()
		ParallelFor(4, func(lo, hi int) {
			if lo == 2 {
				panic("boom")
			}
			done.Add(1)
		})
	}()
}

func TestBounds(t *testing.T) {
	a, b := Bounds(int8(100), 3, 7)
	if a != 3 || b != 7 {
		t.Fatalf("Bounds = %d, %d", a, b)
	}
}
