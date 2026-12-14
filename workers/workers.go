// Package workers runs Go on Cloudflare Workers with marmot.
//
// Build a program with marmot build -target workers. The program's main
// runs once when the Worker's isolate starts. It registers its handlers and
// calls Serve, which returns. Each request then runs on a goroutine of its
// own, as an *http.Request with an http.ResponseWriter. Requests that wait
// for the host (fetch, KV) interleave.
//
//	func main() {
//		http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
//			fmt.Fprintln(w, "hello from Go")
//		})
//		workers.Serve(nil)
//	}
//
// Build the program into a directory. marmot writes app.wasm, worker.mjs
// and wrangler.jsonc there. Run it locally with wrangler, and deploy it with
// wrangler:
//
//	marmot build -target workers -o worker ./cmd/api
//	cd worker && npx wrangler dev
//	npx wrangler deploy
//
// # Settings and limits
//
// Worker variables whose names start with MARMOT_, and GOGC and
// GOMEMLIMIT, go into the program's environment before main runs. Set them
// in wrangler.jsonc under vars.
//
//   - MARMOT_STACKSIZE is the goroutine stack size. The default for a
//     Worker is 256K. A program that stops with "stack overflow" needs a
//     larger value.
//   - MARMOT_MAX_BODY is the largest request body that the Worker reads
//     whole before the handler runs, default 1M. A larger body, or one
//     with no Content-Length, streams into r.Body one chunk at a time. No
//     body gets status 413: limit a body with http.MaxBytesReader.
//
// After a fatal error (a stack overflow, a crash in the runtime, os.Exit),
// the isolate does not run Go again. Each later request gets status 500
// with the error, and each WebSocket closes with code 1011. Cloudflare
// starts a new isolate for later traffic.
//
// # D1
//
// D1 returns a D1 binding with Exec, Query, QueryRow and Batch. For
// database/sql, import package workers/d1 and open the binding by name:
//
//	db, err := sql.Open("d1", "DB")
//
// D1 has no interactive transactions. Batch runs a list of statements as
// one atomic unit, and BeginTx returns ErrNoTx. Numbers travel as
// JavaScript numbers: an integer argument beyond 2^53 is an error, and an
// integer beyond 2^53 from D1 scans only into a float64.
//
// # Differences from Go
//
// gc has no Workers target. The package builds for every target. Outside a
// Worker, Serve and the KV methods return ErrNotWorker, and Env returns "".
// The handlers are plain net/http handlers, so the tests of a program run
// them on the host with net/http/httptest.
package workers

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
)

// ErrNotWorker is the error of the functions of this package outside a
// Worker.
var ErrNotWorker = errors.New("workers: the program does not run in a Worker (build it with marmot build -target workers)")

// ErrNotFound is the error of KV.Get for a key that has no value.
var ErrNotFound = errors.New("workers: key not found")

var handler http.Handler

// Serve sends every request of the Worker to h (nil: http.DefaultServeMux)
// and returns. http.Get, http.Client and every http.Transport use the
// Worker's fetch (marmot's net/http for -target workers).
func Serve(h http.Handler) error {
	if !inWorker {
		return ErrNotWorker
	}
	if h == nil {
		h = http.DefaultServeMux
	}
	handler = h
	return nil
}

// Env returns the value of the Worker's environment variable or secret
// name, or "".
func Env(name string) string {
	if !inWorker {
		return ""
	}
	b, err := hostBytes(func(p *byte, n int32) int32 { return envGet(name, p, n) })
	if err != nil {
		return ""
	}
	return string(b)
}

// A KVNamespace is a Workers KV binding.
type KVNamespace struct{ binding string }

// KV returns the KV namespace bound to the Worker as binding.
func KV(binding string) KVNamespace { return KVNamespace{binding} }

// Get returns the value of key, or ErrNotFound.
func (kv KVNamespace) Get(ctx context.Context, key string) ([]byte, error) {
	if !inWorker {
		return nil, ErrNotWorker
	}
	return await(ctx, kvGet(kv.binding, key))
}

// Put sets the value of key. ttl is the expiration in seconds (0: none).
func (kv KVNamespace) Put(ctx context.Context, key string, value []byte, ttl int64) error {
	if !inWorker {
		return ErrNotWorker
	}
	_, err := await(ctx, kvPut(kv.binding, key, bytesPtr(value), int32(len(value)), ttl))
	return err
}

// Delete removes key.
func (kv KVNamespace) Delete(ctx context.Context, key string) error {
	if !inWorker {
		return ErrNotWorker
	}
	_, err := await(ctx, kvDelete(kv.binding, key))
	return err
}

// Transport is an http.RoundTripper that sends requests with the Worker's
// fetch. The response body is read whole before RoundTrip returns.
type Transport struct{}

// RoundTrip implements http.RoundTripper.
func (Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !inWorker {
		return nil, ErrNotWorker
	}
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	rec := encodeRecord(req.Method, req.URL.String(), req.Header)
	res, err := await(req.Context(), fetch(bytesPtr(rec), int32(len(rec)), bytesPtr(body), int32(len(body))))
	if err != nil {
		return nil, err
	}
	// The result: status (u32), headers, then the body.
	if len(res) < 4 {
		return nil, errors.New("workers: short fetch result")
	}
	status := int(binary.LittleEndian.Uint32(res))
	h, rest, err := decodeHeaders(res[4:], false)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		Status:        http.StatusText(status),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(rest)),
		ContentLength: int64(len(rest)),
		Request:       req,
	}, nil
}

// ---- the request records the host and Go exchange ----
//
// A record is a list of strings, each a little-endian uint32 length and
// its bytes: a request is method, URL, then headers; headers are a count
// and name, value pairs.

func appendString(b []byte, s string) []byte {
	b = binary.LittleEndian.AppendUint32(b, uint32(len(s)))
	return append(b, s...)
}

func encodeHeaders(b []byte, h http.Header) []byte {
	n := 0
	for _, vs := range h {
		n += len(vs)
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for k, vs := range h {
		for _, v := range vs {
			b = appendString(appendString(b, k), v)
		}
	}
	return b
}

func encodeRecord(method, url string, h http.Header) []byte {
	return encodeHeaders(appendString(appendString(nil, method), url), h)
}

var errRecord = errors.New("workers: malformed record from the host")

func readString(b []byte) (string, []byte, error) {
	if len(b) < 4 {
		return "", nil, errRecord
	}
	n := binary.LittleEndian.Uint32(b)
	if uint32(len(b)-4) < n {
		return "", nil, errRecord
	}
	return string(b[4 : 4+n]), b[4+n:], nil
}

func decodeHeaders(b []byte, alias bool) (http.Header, []byte, error) {
	if len(b) < 4 {
		return nil, nil, errRecord
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	h := http.Header{}
	for range n {
		var k, v string
		var err error
		if k, b, err = readString(b); err != nil {
			return nil, nil, err
		}
		if v, b, err = readString(b); err != nil {
			return nil, nil, err
		}
		h.Add(k, v)
	}
	return h, b, nil
}

// decodeRequest builds the request of a record and its body, with
// context ctx.
func decodeRequest(ctx context.Context, id int32, rec, body []byte) (*http.Request, error) {
	method, rest, err := readString(rec)
	if err != nil {
		return nil, err
	}
	url, rest, err := readString(rest)
	if err != nil {
		return nil, err
	}
	h, rest, err := decodeHeaders(rest, true)
	if err != nil {
		return nil, err
	}
	// The record ends with the length of a streamed body ("-1": unknown),
	// or "" when the body came whole.
	var stream string
	if len(rest) > 0 {
		if stream, _, err = readString(rest); err != nil {
			return nil, err
		}
	}
	r, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if stream != "" {
		r.Header = h
		r.Host = r.URL.Host
		r.RequestURI = r.URL.RequestURI()
		r.RemoteAddr = h.Get("Cf-Connecting-Ip")
		r.ContentLength, err = strconv.ParseInt(stream, 10, 64)
		if err != nil {
			r.ContentLength = -1
		}
		r.Body = &bodyReader{id: id}
		r = r.WithContext(ctx)
		r.Body.(*bodyReader).ctx = ctx
		return r, nil
	}
	r.Header = h
	r.Host = r.URL.Host
	r.RequestURI = r.URL.RequestURI()
	r.RemoteAddr = h.Get("Cf-Connecting-Ip")
	r.ContentLength = int64(len(body))
	if len(body) == 0 {
		r.Body = http.NoBody
	}
	return r.WithContext(ctx), nil
}

// bodyReader reads a streamed request body: each Read that finds no
// buffered bytes asks the host for the next chunk and waits for it. Only
// one chunk is held at a time.
type bodyReader struct {
	id  int32
	ctx context.Context
	buf []byte
	err error
}

func (b *bodyReader) Read(p []byte) (int, error) {
	for len(b.buf) == 0 {
		if b.err != nil {
			return 0, b.err
		}
		st, data, err := hostcall.Await(b.ctx, reqRead(b.id))
		switch {
		case err == hostcall.ErrRefused:
			b.err = errors.New("workers: the request body is no longer readable")
		case err != nil:
			return 0, err // the context's error; a later Read asks again
		case st == hostcall.StatusNone:
			b.err = io.EOF
		case st == hostcall.StatusValue:
			b.buf = data
		default:
			b.err = errors.New("workers: request body: " + string(data))
		}
	}
	n := copy(p, b.buf)
	b.buf = b.buf[n:]
	return n, nil
}

func (b *bodyReader) Close() error { return nil }

// responseWriter sends the response to the host: the status and headers at
// the first Write (or WriteHeader), then each Write as it comes.
type responseWriter struct {
	id      int32
	h       http.Header
	started bool
}

func (w *responseWriter) Header() http.Header { return w.h }

func (w *responseWriter) WriteHeader(status int) {
	if w.started {
		return
	}
	w.started = true
	if w.h.Get("Content-Type") == "" {
		w.h.Set("Content-Type", "text/plain; charset=utf-8")
	}
	rec := encodeHeaders(nil, w.h)
	respStart(w.id, int32(status), bytesPtr(rec), int32(len(rec)))
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.started {
		if w.h.Get("Content-Type") == "" {
			w.h.Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if len(b) > 0 {
		respWrite(w.id, bytesPtr(b), int32(len(b)))
	}
	return len(b), nil
}

// Flush implements http.Flusher: every Write already goes to the host.
func (w *responseWriter) Flush() {}

// serve runs the handler for request id.
func serve(id int32) {
	w := &responseWriter{id: id, h: http.Header{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancels.Lock()
	cancels.m[id] = cancel
	cancels.Unlock()
	defer func() {
		cancels.Lock()
		delete(cancels.m, id)
		cancels.Unlock()
		cancel()
	}()
	defer func() {
		if p := recover(); p != nil {
			if !w.started {
				w.h.Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, "internal server error\n")
			}
			printPanic(p)
		}
		respEnd(id)
	}()
	rec, body, err := readRequest(id)
	if err != nil {
		panic(err)
	}
	r, err := decodeRequest(ctx, id, rec, body)
	if err != nil {
		panic(err)
	}
	h := handler
	if h == nil {
		h = http.NotFoundHandler()
	}
	h.ServeHTTP(w, r)
}

// readRequest reads the record and the whole body of request id from the
// host. Tests replace it.
var readRequest = func(id int32) (rec, body []byte, err error) {
	rec, err = hostBytes(func(p *byte, n int32) int32 { return reqRecord(id, p, n) })
	if err != nil {
		return nil, nil, err
	}
	body, err = hostBytes(func(p *byte, n int32) int32 { return reqBody(id, p, n) })
	return rec, body, err
}

// cancels holds the cancel function of each request in Go, by id: the host
// cancels a request's context when its client goes away.
var cancels = struct {
	sync.Mutex
	m map[int32]context.CancelFunc
}{m: map[int32]context.CancelFunc{}}

// cancelRequest cancels the context of request id, if it still runs.
func cancelRequest(id int32) {
	cancels.Lock()
	c := cancels.m[id]
	cancels.Unlock()
	if c != nil {
		c()
	}
}

// hostBytes reads a byte string from the host: read(p, n) copies at most n
// bytes to p and returns the full length, or -1.
func hostBytes(read func(p *byte, n int32) int32) ([]byte, error) {
	b, err := hostcall.Bytes(read)
	if err != nil {
		return nil, errors.New("workers: " + err.Error())
	}
	return b, nil
}

func bytesPtr(b []byte) *byte {
	if len(b) == 0 {
		return nil
	}
	return &b[0]
}

func printPanic(p any) {
	logLine("workers: panic in a handler: " + panicText(p) + "\n")
}

// panicText is the text of a recovered panic value.
func panicText(p any) string {
	switch v := p.(type) {
	case error:
		return v.Error()
	case string:
		return v
	}
	return "(not a string or an error)"
}
