// Coroutines for iter.Pull, built on goroutines that hand control back and
// forth with park and ready. Compiled only by marmot.

package runtime

import (
	"internal/abi"
	"unsafe"
)

// coro is a coroutine: at any time exactly one of the two sides runs.
type coro struct {
	lock    mutex
	f       func(*coro)
	other   *g // the parked side, resumed by the next coroswitch
	started bool
	done    bool
	// next is the side a switching goroutine readies once it is off its
	// stack (coroReadyCommit). Only the running side writes it.
	next *g
	// The first switch starts the coroutine's goroutine before the starter
	// has parked, and the coroutine may want to ready the starter before
	// that. state (coroParked, coroPending) hands that first ready to
	// whichever of the two comes second (coroReady, coroStartCommit):
	// rt_ready of a goroutine still running is fatal.
	starter *g
	state   uint32
}

const (
	coroParked  = 1 // the starter has parked
	coroPending = 2 // the coroutine wants the starter readied
)

// coroFlag sets bit in c.state and returns the state before.
func coroFlag(c *coro, bit uint32) uint32 {
	for {
		old := atomicLoad32(&c.state)
		if atomicCas32(&c.state, old, old|bit) {
			return old
		}
	}
}

// coroReady readies next, the other side of c. The first ready of the
// starter waits for its park when it has not parked yet.
func coroReady(c *coro, next *g) {
	if next == c.starter && atomicLoad32(&c.state) != coroParked|coroPending {
		if coroFlag(c, coroPending)&coroParked == 0 {
			return // coroStartCommit readies it
		}
	}
	rt_ready(next.handle)
}

// coroStartCommit runs once the starter has parked on its first switch.
func coroStartCommit(p unsafe.Pointer) {
	c := (*coro)(p)
	if coroFlag(c, coroParked)&coroPending != 0 {
		rt_ready(c.starter.handle)
	}
}

// newcoro and coroswitch are pulled by package iter with
// //go:linknamestd (symbols runtime.newcoro, runtime.coroswitch); the
// iter_ variants also cover a plain iter.newcoro symbol.
func newcoro(f func(*coro)) *coro {
	// The gc runtime creates the coroutine's goroutine here; marmot
	// starts it on the first switch, and counts it as a goroutine
	// meanwhile (NumGoroutine).
	atomicXadd32(&corosUnstarted, 1)
	return &coro{f: f}
}

// corosUnstarted counts coroutines made by newcoro whose goroutine has not
// started yet.
var corosUnstarted uint32

//go:linkname iter_newcoro iter.newcoro
func iter_newcoro(f func(*coro)) *coro { return newcoro(f) }

//go:linkname iter_coroswitch iter.coroswitch
func iter_coroswitch(c *coro) { coroswitch(c) }

// coroReadyCommit readies the other side of the coro p after the switching
// goroutine is off its stack, so the two never run at once.
func coroReadyCommit(p unsafe.Pointer) {
	c := (*coro)(p)
	next := c.next
	c.next = nil
	if next != nil {
		coroReady(c, next)
	}
}

func coroswitch(c *coro) {
	gp := getg()
	lock(&c.lock)
	if c.done {
		unlock(&c.lock)
		panic(plainError("coroswitch on exited coro"))
	}
	if !c.started {
		c.started = true
		c.other = gp
		c.starter = gp
		unlock(&c.lock)
		atomicXadd32(&corosUnstarted, -1)
		rt_go(lazyPC(&corostartPC, corostartCode), unsafe.Pointer(c))
		rt_park(lazyPC(&coroStartCommitPC, coroStartCommitCode), unsafe.Pointer(c))
		return
	}
	next := c.other
	c.other = gp
	c.next = next
	unlock(&c.lock)
	rt_park(lazyPC(&coroReadyCommitPC, coroReadyCommitCode), unsafe.Pointer(c))
}

// corostart runs the coroutine body on its own goroutine. When the body
// returns, or calls runtime.Goexit (which runs deferred calls before the
// goroutine ends), control goes back to the side that switched to it
// last.
func corostart(p unsafe.Pointer) {
	c := (*coro)(p)
	defer coroexit(c)
	c.f(c)
}

// coroexit marks c done and readies the goroutine waiting for it.
func coroexit(c *coro) {
	lock(&c.lock)
	c.done = true
	next := c.other
	c.other = nil
	unlock(&c.lock)
	if next != nil {
		coroReady(c, next)
	}
}

func corostartCode() unsafe.Pointer {
	return cfuncPC(abi.FuncPCABI0(corostart))
}

func coroReadyCommitCode() unsafe.Pointer {
	return cfuncPC(abi.FuncPCABI0(coroReadyCommit))
}

func coroStartCommitCode() unsafe.Pointer {
	return cfuncPC(abi.FuncPCABI0(coroStartCommit))
}
