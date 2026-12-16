// Values stored into variables that closures capture (MARMOT_ESC_CAPTURE):
// a callee that captures its func parameter in a local closure and only
// calls it lets the caller keep its closure, and the variables the closure
// captures, in the frame. Closures that leave (returned, kept, run by go)
// and values a closure keeps must still be heap allocated. Each shape runs
// with a GC in the middle, so a frame address left in the heap shows.
package main

import (
	"fmt"
	"runtime"
)

type set struct{ lo, hi uint64 }

func (s *set) insert(i uint) bool {
	if i < 64 {
		old := s.lo
		s.lo |= 1 << i
		return old != s.lo
	}
	old := s.hi
	s.hi |= 1 << (i - 64)
	return old != s.hi
}

var kept func([]byte) bool
var keptVal func([]byte) bool
var keptAddr *func([]byte) bool

// encoding/json's marshalEmbeddedFallbackAll: insert is captured by a local
// closure that the function only calls.
//
//go:noinline
func viaLocal(names []string, insert func([]byte) bool) int {
	n := 0
	add := func(name string) {
		if insert != nil && insert([]byte(name)) {
			n++
		}
	}
	for _, s := range names {
		add(s)
		runtime.GC()
	}
	return n
}

//go:noinline
func nested(insert func([]byte) bool) bool {
	outer := func() bool {
		inner := func() bool { return insert([]byte("nested")) }
		return inner()
	}
	return outer()
}

//go:noinline
func deferred(insert func([]byte) bool) (ok bool) {
	defer func() { ok = insert([]byte("deferred")) }()
	return false
}

//go:noinline
func rewrites(insert func([]byte) bool) (int, bool) {
	calls := 0
	g := func() bool {
		calls++
		r := insert([]byte("x"))
		insert = func([]byte) bool { return false }
		return r
	}
	a := g()
	b := g()
	return calls, a && !b
}

//go:noinline
func returned(insert func([]byte) bool) func() bool {
	return func() bool { return insert([]byte("returned")) }
}

//go:noinline
func keep(insert func([]byte) bool) {
	kept = func(b []byte) bool { return insert(b) }
}

//go:noinline
func keepValue(insert func([]byte) bool) int {
	g := func() int {
		keptVal = insert
		return 1
	}
	return g()
}

//go:noinline
func keepAddr(insert func([]byte) bool) int {
	g := func() int {
		keptAddr = &insert
		return 1
	}
	return g()
}

//go:noinline
func goes(insert func([]byte) bool, done chan bool) {
	go func() { done <- insert([]byte("go")) }()
}

// structs is makeStructArshaler's shape: a set on the frame, captured by a
// closure made on one branch only.
//
//go:noinline
func structs(names []string, dup bool) (int, uint64) {
	var seen set
	var insert func([]byte) bool
	if dup {
		insert = func(name []byte) bool { return seen.insert(uint(len(name))) }
	}
	n := viaLocal(names, insert)
	return n, seen.lo
}

func main() {
	names := []string{"a", "bb", "ccc", "bb", "dddd", "a"}
	for _, dup := range []bool{true, false} {
		n, lo := structs(names, dup)
		fmt.Println("structs", dup, n, lo)
	}
	var s set
	ins := func(b []byte) bool { return s.insert(uint(len(b))) }
	fmt.Println("nested", nested(ins), s.lo)
	fmt.Println("deferred", deferred(ins), s.lo)
	c, ok := rewrites(ins)
	fmt.Println("rewrites", c, ok)

	// Closures that outlive the call: each captures a fresh frame of its
	// caller, which must still hold the right value after a GC.
	var fs []func() bool
	for i := 0; i < 4; i++ {
		var t set
		t.insert(uint(i))
		fs = append(fs, returned(func(b []byte) bool { return t.insert(uint(len(b) + 10)) }))
	}
	runtime.GC()
	for _, f := range fs {
		fmt.Print(f(), " ")
	}
	fmt.Println()

	var k set
	keep(func(b []byte) bool { return k.insert(uint(len(b))) })
	keepValue(func(b []byte) bool { return k.insert(uint(len(b) + 1)) })
	keepAddr(func(b []byte) bool { return k.insert(uint(len(b) + 2)) })
	runtime.GC()
	fmt.Println("kept", kept([]byte("abc")), keptVal([]byte("abc")), (*keptAddr)([]byte("abc")), k.lo)

	done := make(chan bool)
	var g set
	goes(func(b []byte) bool { return g.insert(uint(len(b))) }, done)
	fmt.Println("go", <-done, g.lo)

	// Many goroutines run the json shape at once. Each call collects once
	// per name, so 200 calls each still overlap many collections (2000 took
	// about 10 s, half the conform run timeout, and timed out under load).
	res := make(chan int)
	for w := 0; w < 8; w++ {
		go func(w int) {
			total := 0
			for i := 0; i < 200; i++ {
				n, _ := structs(names[:1+(i+w)%len(names)], true)
				total += n
			}
			res <- total
		}(w)
	}
	sum := 0
	for w := 0; w < 8; w++ {
		sum += <-res
	}
	fmt.Println("stress", sum)
}
