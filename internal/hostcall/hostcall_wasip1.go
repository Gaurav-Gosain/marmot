//go:build wasip1

package hostcall

import (
	"context"
	"errors"
	_ "unsafe" // go:linkname
)

// result_status: StatusValue, StatusNone or StatusError. result_read
// copies at most n bytes of the result and returns its length. result_drop
// forgets the handle.

//go:wasmimport marmot_host result_status
func resultStatus(h int32) int32

//go:wasmimport marmot_host result_read
func resultRead(h int32, p *byte, n int32) int32

//go:wasmimport marmot_host result_drop
func resultDrop(h int32)

// RunIdle returns when no goroutine can run, with the time to the next
// timer in nanoseconds (-1: none). Every export of a host program ends
// with it, so the host gets control back when Go waits for the host or a
// timer.
//
//go:linkname RunIdle rt_wasm_run_idle
func RunIdle() int64

//go:wasmexport marmot_host_complete
func exportComplete(h int32) int64 {
	if ch, ok := waiters[h]; ok {
		delete(waiters, h)
		close(ch)
	} else {
		resultDrop(h) // its waiter gave up (a canceled context)
	}
	return RunIdle()
}

// marmot_host_tick runs Go until it is idle: the host calls it when the
// time that an export returned has passed.
//
//go:wasmexport marmot_host_tick
func exportTick() int64 { return RunIdle() }

var waiters = map[int32]chan struct{}{}

// Await waits for the host call with handle h and returns its status and
// result bytes. A negative h is a call that the host refused (ErrRefused).
// When ctx is done first, Await returns ctx.Err() and the host's result is
// dropped when it arrives.
func Await(ctx context.Context, h int32) (int32, []byte, error) {
	if h < 0 {
		return 0, nil, ErrRefused
	}
	ch := make(chan struct{})
	waiters[h] = ch
	if ctx == nil {
		<-ch
	} else {
		select {
		case <-ch:
		case <-ctx.Done():
			delete(waiters, h)
			return 0, nil, ctx.Err()
		}
	}
	defer resultDrop(h)
	st := resultStatus(h)
	b, err := Bytes(func(p *byte, n int32) int32 { return resultRead(h, p, n) })
	if err != nil {
		return 0, nil, err
	}
	return st, b, nil
}

// Take returns the bytes of result h, which the host made without a
// promise (a string that a call returned, for example), and drops h. A
// zero h is no value (false).
func Take(h int32) ([]byte, bool) {
	if h == 0 {
		return nil, false
	}
	defer resultDrop(h)
	b, err := Bytes(func(p *byte, n int32) int32 { return resultRead(h, p, n) })
	return b, err == nil
}

// Bytes reads a value from the host: read(p, n) copies at most n bytes to
// p and returns the value's full length, or a negative number when there
// is no value.
//
// Bytes first asks for the length (n = 0), then reads into a buffer of
// that size: one allocation, and none for an empty value.
func Bytes(read func(p *byte, n int32) int32) ([]byte, error) {
	n := read(nil, 0)
	for {
		if n < 0 {
			return nil, errors.New("the host has no such value")
		}
		buf := make([]byte, n)
		if n == 0 {
			return buf, nil
		}
		m := read(&buf[0], n)
		if m == n {
			return buf, nil
		}
		n = m
	}
}
