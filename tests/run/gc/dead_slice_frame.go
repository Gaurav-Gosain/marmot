// A large slice that is dead after a loop must be freed by the next
// collection, even while the frame that held it is still running and calls
// an allocation. A frame scanned word by word (no stack map) keeps the dead
// slice through its stale stack slot. Two shapes: a local slice, and a
// struct whose methods take its address (bench program generic). Counts,
// not timings: the heap in use after runtime.GC must fall by the slice's
// size.
package main

import (
	"fmt"
	"runtime"
)

const n = 4 << 20 // 32 MiB of int

type stack struct{ items []int }

func (s *stack) push(v int) { s.items = append(s.items, v) }
func (s *stack) pop() int {
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v
}

var sink []*[16]byte

func inuse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

//go:noinline
func local() bool {
	xs := make([]int, n)
	for i := range xs {
		xs[i] = i
	}
	sum := 0
	for _, x := range xs {
		sum += x
	}
	sink = sink[:0]
	for i := 0; i < 1000; i++ { // allocation calls in this frame
		sink = append(sink, new([16]byte))
	}
	return sum > 0 && inuse() < n*8/2
}

//go:noinline
func methods() bool {
	var s stack
	for i := 0; i < n; i++ {
		s.push(i)
	}
	sum := 0
	for i := 0; i < n; i++ {
		sum += s.pop()
	}
	sink = sink[:0]
	for i := 0; i < 1000; i++ {
		sink = append(sink, new([16]byte))
	}
	return sum > 0 && inuse() < n*8/2
}

func main() {
	fmt.Println("local freed:", local())
	fmt.Println("methods freed:", methods())
}
