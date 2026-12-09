// A reactor (-buildmode=c-shared) that the host calls back the way a
// browser calls js.FuncOf functions (host.mjs drives it). The marmot_host
// idle loop runs as in -target web: an export starts Go work and returns
// through hostcall.RunIdle.
package main

import (
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
)

// call asks the host to call the export of kind k back before it returns
// (a Go call into JavaScript that calls a js.Func).
//
//go:wasmimport host call
func call(k int32) int32

// drop releases host handle h (a js.Value's finalizer).
//
//go:wasmimport host drop
func drop(h int32)

// newHandle makes a host object (a Uint8Array for an output write).
//
//go:wasmimport host new_handle
func newHandle(n int32) int32

var result int32

// idle runs a callback from an idle Go, as a browser event does: the
// callback runs on the export's goroutine, then Go runs until idle. It
// waits for a worker, so it needs the scheduler, but not the host.
//
//go:wasmexport idle
func idle(x int32) int64 {
	c := make(chan int32)
	go func() { c <- x * 3 }()
	result = <-c
	return hostcall.RunIdle()
}

// idleSleep is a callback from idle that waits for a timer: gc holds
// JavaScript until it returns.
//
//go:wasmexport idle_sleep
func idleSleep() int64 {
	time.Sleep(20 * time.Millisecond)
	result = 7
	return hostcall.RunIdle()
}

// idleBlock is a callback from idle that waits for nothing: gc stops with
// "all goroutines are asleep - deadlock!".
//
//go:wasmexport idle_block
func idleBlock() int64 {
	result = <-never
	return hostcall.RunIdle()
}

//go:wasmexport result
func getResult() int32 { return result }

// outer calls into the host, which calls inner back before it returns.
// inner waits for a worker goroutine: a nested callback that blocks for a
// moment, which works because the worker runs at once.
//
//go:wasmexport outer
func outer(x int32) int64 {
	go func() { result = call(1) + x }()
	return hostcall.RunIdle()
}

var in, out = make(chan int32), make(chan int32)

func init() {
	go func() {
		for v := range in {
			out <- v + 100
		}
	}()
}

//go:wasmexport inner
func inner(x int32) int32 {
	in <- x
	return <-out
}

// outerSleep calls into the host, which calls napper back: a nested
// callback that waits for a timer. As in gc it holds the host until the
// timer fires, then returns.
//
//go:wasmexport outer_sleep
func outerSleep() int64 {
	go func() { result = call(3) }()
	return hostcall.RunIdle()
}

//go:wasmexport napper
func napper() int32 {
	time.Sleep(20 * time.Millisecond)
	return 5
}

// deep calls into the host, which calls nest(8) back; nest(n) calls into
// the host for nest(n-1), down to nest(0), which waits for the worker:
// eight nested calls at once, the innermost one switching goroutines.
//
//go:wasmexport deep
func deep() int64 {
	go func() { result = call(10 + 8) }()
	return hostcall.RunIdle()
}

//go:wasmexport nest
func nest(n int32) int32 {
	if n == 0 {
		return inner(7)
	}
	return call(10+n-1) + 1
}

// stuck calls into the host, which calls blocker back: a nested callback
// that waits for something only a later host call could deliver. The
// runtime must stop the program with gc's deadlock message, and must not
// return to the host through the nested call's frame.
//
//go:wasmexport stuck
func stuck() int64 {
	go func() { result = call(2) }()
	return hostcall.RunIdle()
}

var never = make(chan int32)

//go:wasmexport blocker
func blocker() int32 { return <-never }

// handle is a host object owned by Go, released by its finalizer, as
// syscall/js does for js.Value.
type handle struct{ h int32 }

func newValue(n int32) *handle {
	v := &handle{newHandle(n)}
	runtime.SetFinalizer(v, func(v *handle) { drop(v.h) })
	return v
}

var (
	sink *handle
	last []byte // keeps each frame's bytes on the heap, so collections run
)

// frame makes one host object per call, as tuios does for each output
// write, and drops it. Go allocates as a frame does, so collections run.
//
//go:wasmexport frame
func frame() int64 {
	go func() {
		buf := make([]byte, 4096)
		buf[0] = 1
		last = buf
		sink = newValue(int32(len(buf)))
		sink = nil
	}()
	return hostcall.RunIdle()
}

func main() {}
