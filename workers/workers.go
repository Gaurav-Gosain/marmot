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
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"unsafe"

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

// readSpan is readString without the copy: the bytes stay in b.
func readSpan(b []byte) ([]byte, []byte, error) {
	if len(b) < 4 {
		return nil, nil, errRecord
	}
	n := binary.LittleEndian.Uint32(b)
	if uint32(len(b)-4) < n {
		return nil, nil, errRecord
	}
	return b[4 : 4+n], b[4+n:], nil
}

// alias is a string of the bytes of b, with no copy. b must not change
// afterwards: request records are written once, by the host, before Go
// reads them.
func alias(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

// decodeHeaders decodes a header list. With share, the values are
// substrings of b, which they keep alive (use it for records, not for a
// fetch result, whose body follows the headers). All values share one
// []string.
func decodeHeaders(b []byte, share bool) (http.Header, []byte, error) {
	if len(b) < 4 {
		return nil, nil, errRecord
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	if n > uint32(len(b)/8) {
		return nil, nil, errRecord // each name and value has a 4-byte length
	}
	h := make(http.Header, n)
	vals := make([]string, n)
	var names []byte // the canonical names that are not in commonNames
	for i := range vals {
		var kb, vb []byte
		var err error
		if kb, b, err = readSpan(b); err != nil {
			return nil, nil, err
		}
		if vb, b, err = readSpan(b); err != nil {
			return nil, nil, err
		}
		k := headerName(kb, &names, len(b))
		if share {
			vals[i] = alias(vb)
		} else {
			vals[i] = string(vb)
		}
		if vs, ok := h[k]; ok {
			h[k] = append(vs, vals[i])
		} else {
			h[k] = vals[i : i+1 : i+1]
		}
	}
	return h, b, nil
}

// headerName returns textproto.CanonicalMIMEHeaderKey of name b. A name
// in lower case (as Workers gives it) comes from commonNames, or is
// written into *names, which then holds the canonical names of a record
// (rest: the bytes left in the record, an upper bound of their size).
func headerName(b []byte, names *[]byte, rest int) string {
	if s, ok := commonNames[alias(b)]; ok {
		return s
	}
	for _, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return textproto.CanonicalMIMEHeaderKey(string(b))
		}
	}
	if cap(*names)-len(*names) < len(b) {
		*names = make([]byte, 0, len(b)+rest)
	}
	start := len(*names)
	up := true
	for _, c := range b {
		if up && 'a' <= c && c <= 'z' {
			c -= 'a' - 'A'
		}
		*names = append(*names, c)
		up = c == '-'
	}
	return alias((*names)[start:])
}

// commonNames maps the lower-case names of common request headers to
// their canonical form.
var commonNames = func() map[string]string {
	m := map[string]string{}
	for _, k := range []string{
		"accept", "accept-charset", "accept-encoding", "accept-language", "authorization",
		"cache-control", "cdn-loop", "cf-connecting-ip", "cf-ipcountry", "cf-ray", "cf-visitor",
		"cf-worker", "connection", "content-length", "content-type", "cookie", "host",
		"if-match", "if-modified-since", "if-none-match", "origin", "pragma", "priority", "range",
		"referer", "sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform", "sec-fetch-dest",
		"sec-fetch-mode", "sec-fetch-site", "sec-fetch-user", "sec-websocket-extensions",
		"sec-websocket-key", "sec-websocket-protocol", "sec-websocket-version", "true-client-ip",
		"upgrade", "upgrade-insecure-requests", "user-agent", "x-forwarded-for",
		"x-forwarded-proto", "x-real-ip",
	} {
		m[k] = textproto.CanonicalMIMEHeaderKey(k)
	}
	return m
}()

// decodeRequest builds the request of a record and its body, with
// context ctx. The method, URL and header values are substrings of rec.
func decodeRequest(ctx context.Context, id int32, rec, body []byte) (*http.Request, error) {
	mb, rest, err := readSpan(rec)
	if err != nil {
		return nil, err
	}
	ub, rest, err := readSpan(rest)
	if err != nil {
		return nil, err
	}
	h, rest, err := decodeHeaders(rest, true)
	if err != nil {
		return nil, err
	}
	// The record ends with the length of a streamed body ("-1": unknown),
	// or "" when the body came whole.
	var stream []byte
	if len(rest) > 0 {
		if stream, _, err = readSpan(rest); err != nil {
			return nil, err
		}
	}
	raw := alias(ub)
	r, err := http.NewRequestWithContext(ctx, alias(mb), raw, nil)
	if err != nil {
		return nil, err
	}
	r.Header = h
	r.Host = r.URL.Host
	r.RequestURI = requestURI(raw, r.URL)
	r.RemoteAddr = h.Get("Cf-Connecting-Ip")
	switch {
	case len(stream) > 0:
		r.ContentLength, err = strconv.ParseInt(alias(stream), 10, 64)
		if err != nil {
			r.ContentLength = -1
		}
		r.Body = &bodyReader{id: id, ctx: ctx}
	case len(body) == 0:
		r.Body = http.NoBody
	default:
		b := &wholeBody{}
		b.Reset(body)
		r.Body = b
		r.ContentLength = int64(len(body))
	}
	return r, nil
}

// requestURI returns u.RequestURI(): the part of raw (the URL that u was
// parsed from) from the path on, when it is the same string.
func requestURI(raw string, u *url.URL) string {
	i := strings.Index(raw, "://")
	if i < 0 || u.Opaque != "" {
		return u.RequestURI()
	}
	j := strings.IndexByte(raw[i+3:], '/')
	if j < 0 {
		return u.RequestURI()
	}
	t := raw[i+3+j:]
	p := u.EscapedPath()
	if p == "" || !strings.HasPrefix(t, p) {
		return u.RequestURI()
	}
	q := t[len(p):]
	if q == "" && u.RawQuery == "" && !u.ForceQuery || len(q) > 0 && q[0] == '?' && q[1:] == u.RawQuery && (u.ForceQuery || u.RawQuery != "") {
		return t
	}
	return u.RequestURI()
}

// wholeBody is a request body that came whole.
type wholeBody struct{ bytes.Reader }

func (*wholeBody) Close() error { return nil }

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
	h       http.Header // made at the first call of Header
	started bool
}

func (w *responseWriter) Header() http.Header {
	if w.h == nil {
		w.h = http.Header{}
	}
	return w.h
}

func (w *responseWriter) WriteHeader(status int) { w.start(status, "text/plain; charset=utf-8") }

// start sends the status and the headers, with Content-Type ct when the
// handler set none. As in net/http, ct goes only to the client: the
// handler's header map does not change.
func (w *responseWriter) start(status int, ct string) {
	if w.started {
		return
	}
	w.started = true
	if w.h.Get("Content-Type") != "" {
		ct = ""
	}
	hdrBuf.Lock()
	b := encodeStart(hdrBuf.b[:0], w.h, ct)
	// The host copies the headers during the call.
	respStart(w.id, int32(status), bytesPtr(b), int32(len(b)))
	hdrBuf.b = b[:0]
	hdrBuf.Unlock()
}

// encodeStart appends the header list of h to b, with Content-Type ct
// added when ct is not "".
func encodeStart(b []byte, h http.Header, ct string) []byte {
	start := len(b)
	b = encodeHeaders(b, h)
	if ct != "" {
		b = appendString(appendString(b, "Content-Type"), ct)
		binary.LittleEndian.PutUint32(b[start:], binary.LittleEndian.Uint32(b[start:])+1)
	}
	return b
}

// hdrBuf holds the encoded response headers while respStart runs.
var hdrBuf struct {
	sync.Mutex
	b []byte
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.started {
		ct := ""
		if w.h.Get("Content-Type") == "" {
			ct = http.DetectContentType(b)
		}
		w.start(http.StatusOK, ct)
	}
	if len(b) > 0 {
		respWrite(w.id, bytesPtr(b), int32(len(b)))
	}
	return len(b), nil
}

// Flush implements http.Flusher. It sends the status and the headers if
// they have not gone yet. The response then streams: the host does not
// wait for the handler's end to send it whole with a Content-Length.
func (w *responseWriter) Flush() {
	w.WriteHeader(http.StatusOK)
	respWrite(w.id, nil, 0)
}

// serve runs the handler for request id.
func serve(id int32) {
	w := &responseWriter{id: id}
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
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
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

// warm runs, on a made-up request, the code that each request runs around
// its handler: decoding the record into an *http.Request, the ServeMux
// lookup, and encoding the response headers. The host compiles each wasm
// function at its first call, so this moves that cost from the first
// request (which has a small CPU limit) to startup. warm calls no handler
// and no host function, and starts no goroutine.
func warm() error {
	h := http.Header{"Accept": {"*/*"}, "User-Agent": {"marmot"}}
	rec := appendString(appendString(nil, "GET"), "https://warm.invalid/a/b?c=d")
	rec = appendString(encodeHeaders(rec, h), "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := decodeRequest(ctx, 0, rec, nil)
	if err != nil {
		return err
	}
	if m, ok := handler.(*http.ServeMux); ok {
		m.Handler(r)
	}
	w := &responseWriter{id: 0}
	w.Header().Set("Cache-Control", "no-store")
	encodeStart(nil, w.Header(), http.DetectContentType([]byte("warm")))
	return nil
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
