// Package hostcall is the bridge between Go and the JavaScript host of a
// marmot wasm program (-target workers, -target web): host calls that wait
// for a promise, and the idle loop that gives control back to the host.
//
// A host call that waits returns an int32 handle at once. When its promise
// settles, the host keeps the result under the handle and calls the export
// marmot_host_complete(h). Await blocks the calling goroutine until then
// and reads the result with the marmot_host imports result_status,
// result_read and result_drop. Every export returns through RunIdle, so the
// host gets control back when no goroutine can run.
package hostcall

import "errors"

// ErrRefused is the error of Await for a negative handle: the host did not
// start the call.
var ErrRefused = errors.New("the host refused the call")

// The status of a settled host call.
const (
	StatusValue = 0 // the result bytes are the value
	StatusNone  = 1 // no value (for example, a key that is not found)
	StatusError = 2 // the result bytes are an error message
)
