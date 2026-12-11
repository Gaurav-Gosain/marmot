// Package fetch sends the HTTP requests of a Go program through the fetch of
// the web page it runs in. Import it for its effect:
//
//	import _ "github.com/Gaurav-Gosain/marmot/web/fetch"
//
// In a program built for wasip1 and run by the terminal of marmot's play
// page, http.DefaultTransport then sends every request with the page's
// fetch, so http.Get, http.Post and an http.Client without a Transport work
// in the browser. A URL without a host is relative to the page, as with
// fetch: http.Get("/data.json") reads a file of the page's site. The
// browser's rules apply: a request to another site needs CORS headers from
// that site, and the browser decides the cookies, the cache and the
// redirects. A request that fails (no network, a blocked request, a server
// without CORS) returns an error that says so. Canceling the request's
// context cancels the fetch.
//
// A program that imports the package needs a host with its imports (module
// "fetch"): it runs in the page's terminal, and other wasip1 hosts refuse
// to start it. Built for any other system, the import changes nothing.
//
// # Differences from Go
//
// In Go's wasip1 port, net/http has no network, and http.Get returns an
// error. With this package, the same call fetches through the page. On the
// host, requests use the network as usual, so a program that imports the
// package runs its tests there.
package fetch

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Transport is an [http.RoundTripper] that sends requests with the page's
// fetch. The import sets http.DefaultTransport to a Transport; a program
// can also set it as the Transport of an http.Client.
type Transport struct{}

// host is the page's side of a fetch: start sends a request (encoded by
// encodeRequest) and returns its id, or a negative number when the page
// cannot fetch. read copies the bytes of the response that have arrived
// into p and returns their count: 0 at the end, -1 when no byte is there
// yet, -2 when the response broke off. The response is its head (see
// parseHead) and then its body. close ends the fetch and frees its id.
type host interface {
	start(req []byte) int32
	read(id int32, p []byte) int32
	close(id int32)
}

const (
	readPending = -1
	readBroken  = -2
	// the longest head of a response
	maxHead = 1 << 20
)

// encodeRequest writes the method, the URL, the headers and the body, each
// string and byte slice as a little-endian uint32 length and its bytes,
// and the headers as their count and then name, value pairs.
func encodeRequest(method, url string, h http.Header, body []byte) []byte {
	var b []byte
	str := func(s string) {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(s)))
		b = append(b, s...)
	}
	str(method)
	str(url)
	n := 0
	for _, vs := range h {
		n += len(vs)
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for k, vs := range h {
		for _, v := range vs {
			str(k)
			str(v)
		}
	}
	str(string(body))
	return b
}

// parseHead reads the head the page writes before the body: a line with the
// status code and text, then a line "name: value" for each header, then an
// empty line. The status code 0 means the fetch failed, and the body is
// then the reason.
func parseHead(head string) (code int, status string, h http.Header, err error) {
	lines := strings.Split(strings.TrimSuffix(head, "\r\n\r\n"), "\r\n")
	num, text, _ := strings.Cut(lines[0], " ")
	if code, err = strconv.Atoi(num); err != nil || code < 0 || code > 999 {
		return 0, "", nil, fmt.Errorf("fetch: the page sent a bad status line %q", lines[0])
	}
	h = http.Header{}
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			return 0, "", nil, fmt.Errorf("fetch: the page sent a bad header line %q", l)
		}
		h.Add(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	return code, strings.TrimSpace(num + " " + text), h, nil
}

// roundTrip sends req through h and returns the response once its head has
// arrived; the body streams as the page reads it.
func roundTrip(h host, req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	id := h.start(encodeRequest(method, req.URL.String(), req.Header, body))
	if id < 0 {
		return nil, errors.New("fetch: this page cannot fetch (it needs cross-origin isolation)")
	}
	s := &stream{h: h, id: id, ctx: req.Context()}
	var head []byte
	buf := make([]byte, 4096)
	for {
		end := bytes.Index(head, []byte("\r\n\r\n"))
		if end >= 0 {
			s.rest = head[end+4:]
			head = head[:end+4]
			break
		}
		if len(head) > maxHead {
			s.Close()
			return nil, errors.New("fetch: the head of the response is too long")
		}
		n, err := s.Read(buf)
		head = append(head, buf[:n]...)
		if err == io.EOF {
			return nil, errors.New("fetch: the page ended the response before its head")
		}
		if err != nil {
			return nil, err
		}
	}
	code, status, hdr, err := parseHead(string(head))
	if err != nil {
		s.Close()
		return nil, err
	}
	if code == 0 {
		why, err := io.ReadAll(s)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("fetch %s: %s", req.URL, why)
	}
	return &http.Response{
		Status:     status,
		StatusCode: code,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     hdr,
		// the browser may have decoded the body: its length is not Content-Length
		ContentLength: -1,
		Uncompressed:  true,
		Body:          s,
		Request:       req,
	}, nil
}

// stream is the body of a response: it reads what the page has received,
// and waits (sleeping, so the program's other goroutines run) while the
// page has nothing new.
type stream struct {
	h      host
	id     int32
	ctx    context.Context
	rest   []byte // bytes read with the head that belong to the body
	done   bool
	closed bool
}

func (s *stream) Read(p []byte) (int, error) {
	if len(s.rest) > 0 {
		n := copy(p, s.rest)
		s.rest = s.rest[n:]
		return n, nil
	}
	if s.done || s.closed {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	wait := time.Millisecond
	for {
		switch n := s.h.read(s.id, p); {
		case n > 0:
			return int(n), nil
		case n == 0:
			s.done = true
			s.Close()
			return 0, io.EOF
		case n == readBroken:
			s.done = true
			s.Close()
			return 0, fmt.Errorf("fetch: the response broke off: %w", io.ErrUnexpectedEOF)
		}
		select {
		case <-s.ctx.Done():
			s.Close()
			return 0, s.ctx.Err()
		default:
		}
		time.Sleep(wait)
		wait = min(2*wait, 16*time.Millisecond)
	}
}

// Close ends the fetch: the page stops reading the response.
func (s *stream) Close() error {
	if !s.closed {
		s.closed = true
		s.h.close(s.id)
	}
	return nil
}
