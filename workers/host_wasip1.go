//go:build marmot_workers

package workers

import (
	"context"
	"errors"
	"net/http"
	_ "unsafe" // go:linkname

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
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
// marmot_host_complete with it when the promise settles (internal/hostcall).

//go:wasmimport workers kv_get
func kvGet(binding, key string) int32

//go:wasmimport workers kv_put
func kvPut(binding, key string, p *byte, n int32, ttl int64) int32

//go:wasmimport workers kv_delete
func kvDelete(binding, key string) int32

//go:wasmimport workers fetch
func fetch(rec *byte, n int32, body *byte, bn int32) int32

//go:wasmexport marmot_workers_request
func exportRequest(id int32) int64 {
	go serve(id)
	return hostcall.RunIdle()
}

// await waits for the host call with handle h and returns its value
// (internal/hostcall: the host calls marmot_host_complete when the promise
// settles).
func await(ctx context.Context, h int32) ([]byte, error) {
	st, b, err := hostcall.Await(ctx, h)
	switch {
	case err == hostcall.ErrRefused:
		return nil, errors.New("workers: the host refused the call")
	case err != nil && ctx.Err() != nil:
		return nil, err // the context's error, for errors.Is
	case err != nil:
		return nil, errors.New("workers: " + err.Error())
	case st == hostcall.StatusValue:
		return b, nil
	case st == hostcall.StatusNone:
		return nil, ErrNotFound
	}
	return nil, errors.New("workers: " + string(b))
}

func logLine(s string) { hostLog(s) }
