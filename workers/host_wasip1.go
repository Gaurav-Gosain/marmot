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

// req_read asks for the next chunk of a streamed request body: a handle
// for await (no value at the end of the body), or -1.
//
//go:wasmimport workers req_read
func reqRead(id int32) int32

//go:wasmimport workers resp_start
func respStart(id, status int32, hdr *byte, n int32)

// resp_write with n 0 is the handler's Flush: the response streams.
//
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

// d1_query runs one statement (the record in workers/d1.go) in mode 0
// (rows) or 1 (changes); d1_batch runs a list of them in one D1 batch.

//go:wasmimport workers d1_query
func d1Query(binding string, rec *byte, n int32, mode int32) int32

//go:wasmimport workers d1_batch
func d1Batch(binding string, rec *byte, n int32) int32

//go:wasmimport workers fetch
func fetch(rec *byte, n int32, body *byte, bn int32) int32

// WebSockets (websocket.go). ws_listen claims a path (-1: taken);
// ws_accept waits for the next socket at a path; ws_recv waits until a
// socket has a message (status 0) or is closed (status 1); ws_peek copies
// the next message, ws_pop removes it. ws_send returns -1 on a closed
// socket.

//go:wasmimport workers ws_listen
func wsListen(path string) int32

//go:wasmimport workers ws_unlisten
func wsUnlisten(path string)

//go:wasmimport workers ws_accept
func wsAccept(path string) int32

//go:wasmimport workers ws_recv
func wsRecv(id int32) int32

//go:wasmimport workers ws_peek
func wsPeek(id int32, p *byte, n int32) int32

//go:wasmimport workers ws_pop
func wsPop(id int32)

//go:wasmimport workers ws_send
func wsSend(id int32, p *byte, n int32) int32

//go:wasmimport workers ws_close
func wsClose(id int32)

//go:wasmexport marmot_workers_request
func exportRequest(id int32) int64 {
	go serve(id)
	return hostcall.RunIdle()
}

// marmot_workers_scheduled runs a cron trigger: event id is a request
// with no body, and its record holds the cron and the time.
//
//go:wasmexport marmot_workers_scheduled
func exportScheduled(id int32) int64 {
	go runScheduled(id)
	return hostcall.RunIdle()
}

// marmot_workers_warm runs warm at startup, after main. It does not run
// the scheduler: the goroutines that main started wait for the first event,
// as they do without warm.
//
//go:wasmexport marmot_workers_warm
func exportWarm() { warm() }

// marmot_workers_cancel: the client of request id went away. Its
// context is cancelled; the handler sees ctx.Done.
//
//go:wasmexport marmot_workers_cancel
func exportCancel(id int32) int64 {
	cancelRequest(id)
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
