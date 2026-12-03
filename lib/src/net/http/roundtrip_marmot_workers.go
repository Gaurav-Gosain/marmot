// Copyright 2018 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build marmot_workers

package http

import (
	"errors"
	_ "unsafe" // for linkname
)

// In a Cloudflare Worker (marmot build -target workers) every Transport
// sends its requests through the Worker's fetch, as js/wasm sends them
// through the browser's Fetch API (roundtrip_js.go). The dialer, TLS and
// HTTP/2 client of the stock RoundTrip are then not linked.

//go:linkname badRoundTrip net/http.(*Transport).RoundTrip
func badRoundTrip(*Transport, *Request) (*Response, error)

// marmotWorkersFetch is the fetch of package workers, which sets it with
// marmotSetWorkersFetch when the program starts.
var marmotWorkersFetch func(*Request) (*Response, error)

// marmotSetWorkersFetch is called by package workers.
//
//go:linkname marmotSetWorkersFetch
func marmotSetWorkersFetch(f func(*Request) (*Response, error)) { marmotWorkersFetch = f }

// RoundTrip implements the [RoundTripper] interface with the Worker's fetch.
func (t *Transport) RoundTrip(req *Request) (*Response, error) {
	if t == nil {
		panic("transport is nil")
	}
	if marmotWorkersFetch == nil {
		return nil, errors.New("http: no fetch: package workers is not linked")
	}
	return marmotWorkersFetch(req)
}
