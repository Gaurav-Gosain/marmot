// A wasip1 reactor (-buildmode=c-shared) with //go:wasmexport functions,
// driven by host.mjs. The same program built with gc gives the same
// output (run.sh compares them).
package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

var (
	counter int32
	req     = make(chan int32)
	reply   = make(chan int32)
	kept    [][]byte
)

func init() {
	fmt.Println("init: args", len(os.Args) > 0)
	// A goroutine from init: it runs while an exported call waits.
	go func() {
		for v := range req {
			reply <- v * 10
		}
	}()
}

func main() {
	fmt.Println("main must not run in a reactor")
}

var scratch [64]byte

// shouter is used only from the export iface: its method is called through
// an interface there and nowhere else, so a whole-program analysis that
// misses exports as roots drops it from the itab.
type shouter struct{ n int32 }

func (s *shouter) Shout(x int32) int32 { return x*100 + s.n }

type loud interface{ Shout(int32) int32 }

var sink loud

//go:wasmexport iface
func iface(x int32) int32 {
	sink = &shouter{n: 7}
	return sink.Shout(x)
}

//go:wasmexport scratch
func scratchPtr() unsafe.Pointer { return unsafe.Pointer(&scratch) }

//go:wasmexport add
func add(a, b int32) int32 { return a + b }

//go:wasmexport add64
func add64(a int64, b uint64) uint64 { return uint64(a) + b }

//go:wasmexport fmul
func fmul(a float32, b float64) float64 { return float64(a) * b }

//go:wasmexport inc
func inc() int32 {
	counter++
	return counter
}

//go:wasmexport not
func not(b bool) bool { return !b }

//go:wasmexport greet
func greet(s string, n uint32) int32 {
	fmt.Println(strings.Repeat(s, int(n)))
	return int32(len(s)) * int32(n)
}

//go:wasmexport bump
func bump(p *int32, by int32) uintptr {
	*p += by
	return uintptr(unsafe.Pointer(p))
}

//go:wasmexport roundtrip
func roundtrip(v int32) int32 {
	req <- v
	return <-reply
}

//go:wasmexport sleep
func sleep(ms int32) int32 {
	t := time.Now()
	time.Sleep(time.Duration(ms) * time.Millisecond)
	if time.Since(t) < time.Duration(ms)*time.Millisecond {
		return 0
	}
	return 1
}

//go:wasmexport spawn
func spawn(n int32) int32 {
	done := make(chan int32)
	for i := range n {
		go func() { done <- i * i }()
	}
	var sum int32
	for range n {
		sum += <-done
	}
	return sum
}

//go:wasmexport churn
func churn(rounds int32) int32 {
	// Allocates and collects inside a call; kept slices must survive.
	for i := range rounds {
		b := make([]byte, 64<<10)
		b[0] = byte(i)
		if i%8 == 0 {
			kept = append(kept, b)
		}
	}
	runtime.GC()
	var s int32
	for _, b := range kept {
		s += int32(b[0])
	}
	return s
}

//go:wasmimport host callback
func callback(x int32) int32

//go:wasmexport outer
func outer(x int32) int32 {
	keep := make([]int32, 1000)
	keep[999] = x
	r := callback(x) // the host calls inner from here
	return r + keep[999]
}

//go:wasmexport inner
func inner(x int32) int32 {
	s := make([]int32, 4096)
	for i := range s {
		s[i] = x
	}
	// A switch inside a call made from inside an import.
	req <- s[4095]
	return <-reply + 1
}

//go:wasmexport panics
func panics() {
	defer func() { fmt.Println("recovered:", recover()) }()
	var m map[string]int
	m["x"] = 1
}
