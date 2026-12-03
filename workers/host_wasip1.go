//go:build marmot_workers

package workers

import (
	"context"
	"errors"
	"net/http"
	_ "unsafe" // go:linkname
)

const inWorker = true

// setFetch is marmot's net/http for -target workers: its Transport sends
// requests through the function set here.
//
//go:linkname setFetch net/http.marmotSetWorkersFetch
func setFetch(f func(*http.Request) (*http.Response, error))

func init() { setFetch(Transport{}.RoundTrip) }

// The host side is worker.mjs, which marmot build -target workers writes.

//go:wasmimport workers req_record
func reqRecord(id int32, p *byte, n int32) int32

//go:wasmimport workers req_body
func reqBody(id int32, p *byte, n int32) int32

//go:wasmimport workers resp_start
func respStart(id, status int32, hdr *byte, n int32)

//go:wasmimport workers resp_write
func respWrite(id int32, p *byte, n int32)

//go:wasmimport workers resp_end
func respEnd(id int32)

//go:wasmimport workers env_get
func envGet(name string, p *byte, n int32) int32

//go:wasmimport workers log
func hostLog(s string)

// Calls that wait for a JavaScript promise return a handle; the host calls
// marmot_workers_complete with it when the promise settles.

//go:wasmimport workers kv_get
func kvGet(binding, key string) int32

//go:wasmimport workers kv_put
func kvPut(binding, key string, p *byte, n int32, ttl int64) int32

//go:wasmimport workers kv_delete
func kvDelete(binding, key string) int32

//go:wasmimport workers fetch
func fetch(rec *byte, n int32, body *byte, bn int32) int32

// result_status: 0 a value, 1 none (KV: not found), 2 an error (the bytes
// are its message). result_read copies at most n bytes of the value and
// returns its length. result_drop forgets the handle.

//go:wasmimport workers result_status
func resultStatus(h int32) int32

//go:wasmimport workers result_read
func resultRead(h int32, p *byte, n int32) int32

//go:wasmimport workers result_drop
func resultDrop(h int32)

// runIdle returns when no goroutine can run, with the time to the next
// timer in nanoseconds (-1: none). Every export below ends with it, so
// the host gets control back when Go waits for the host or a timer.
//
//go:linkname runIdle rt_wasm_run_idle
func runIdle() int64

//go:wasmexport marmot_workers_request
func exportRequest(id int32) int64 {
	go serve(id)
	return runIdle()
}

//go:wasmexport marmot_workers_complete
func exportComplete(h int32) int64 {
	if ch, ok := waiters[h]; ok {
		delete(waiters, h)
		close(ch)
	} else {
		resultDrop(h) // its waiter gave up (a canceled context)
	}
	return runIdle()
}

//go:wasmexport marmot_workers_tick
func exportTick() int64 { return runIdle() }

var waiters = map[int32]chan struct{}{}

// await waits for the host call with handle h and returns its value.
func await(ctx context.Context, h int32) ([]byte, error) {
	if h < 0 {
		return nil, errors.New("workers: the host refused the call")
	}
	ch := make(chan struct{})
	waiters[h] = ch
	select {
	case <-ch:
	case <-ctx.Done():
		delete(waiters, h)
		return nil, ctx.Err()
	}
	defer resultDrop(h)
	st := resultStatus(h)
	b, err := hostBytes(func(p *byte, n int32) int32 { return resultRead(h, p, n) })
	if err != nil {
		return nil, err
	}
	switch st {
	case 0:
		return b, nil
	case 1:
		return nil, ErrNotFound
	}
	return nil, errors.New("workers: " + string(b))
}

func logLine(s string) { hostLog(s) }
