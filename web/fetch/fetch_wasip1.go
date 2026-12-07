//go:build wasip1

package fetch

import (
	"net/http"
	"unsafe"
)

//go:wasmimport fetch start
func hostStart(req unsafe.Pointer, n int32) int32

//go:wasmimport fetch read
func hostRead(id int32, p unsafe.Pointer, n int32) int32

//go:wasmimport fetch close
func hostClose(id int32)

// page is the host of the page's terminal.
type page struct{}

func (page) start(req []byte) int32 {
	return hostStart(unsafe.Pointer(unsafe.SliceData(req)), int32(len(req)))
}

func (page) read(id int32, p []byte) int32 {
	return hostRead(id, unsafe.Pointer(unsafe.SliceData(p)), int32(len(p)))
}

func (page) close(id int32) { hostClose(id) }

// RoundTrip implements [http.RoundTripper] with the page's fetch.
func (Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return roundTrip(page{}, req)
}

func init() {
	http.DefaultTransport = Transport{}
}
