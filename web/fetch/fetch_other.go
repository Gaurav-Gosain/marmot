//go:build !wasip1

package fetch

import "net/http"

// stock is the transport of a native program: a copy of the default, so a
// program that sets http.DefaultTransport to a Transport still reaches it.
var stock = http.DefaultTransport.(*http.Transport).Clone()

// RoundTrip implements [http.RoundTripper]: outside the page it is the
// stock transport.
func (Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return stock.RoundTrip(req)
}
