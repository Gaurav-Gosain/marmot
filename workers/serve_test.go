package workers

import (
	"context"
	"io"
	"net/http"
	"net/textproto"
	"reflect"
	"testing"
)

// hdr is one request header as the host sends it: Workers gives the
// names in lower case.
type hdr struct{ k, v string }

// record encodes a request record the way worker.mjs does: method, URL,
// headers, then the streamed body length, or nothing when the body came
// whole.
func record(method, url string, hs []hdr, stream string) []byte {
	b := appendString(appendString(nil, method), url)
	b = appendUint32(b, uint32(len(hs)))
	for _, h := range hs {
		b = appendString(appendString(b, h.k), h.v)
	}
	if stream != "" {
		b = appendString(b, stream)
	}
	return b
}

func appendUint32(b []byte, n uint32) []byte {
	return append(b, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
}

func TestDecodeRequest(t *testing.T) {
	cases := []struct {
		method, url string
		hs          []hdr
		stream      string
		body        string
		// want
		host, uri, remote string
		length            int64
	}{
		{method: "GET", url: "https://example.com/a/b?x=1&y=%20", hs: []hdr{{"accept", "*/*"}, {"x-custom-thing", "v1"}, {"cf-connecting-ip", "192.0.2.1"}, {"x-custom-thing", "v2"}},
			host: "example.com", uri: "/a/b?x=1&y=%20", remote: "192.0.2.1"},
		{method: "POST", url: "https://example.com:8443/p%2Fq", hs: []hdr{{"content-type", "text/plain"}, {"x weird", "1"}, {"X-Mixed-Case", "2"}, {"x-ÿ", "3"}, {"", "4"}}, body: "hello",
			host: "example.com:8443", uri: "/p%2Fq", length: 5},
		{method: "GET", url: "https://example.com/?", host: "example.com", uri: "/?"},
		{method: "GET", url: "https://example.com/caf%C3%A9/x y", host: "example.com", uri: "/caf%C3%A9/x%20y"},
		{method: "PUT", url: "https://example.com/up", hs: []hdr{{"content-length", "123"}}, stream: "123", host: "example.com", uri: "/up", length: 123},
		{method: "PUT", url: "https://example.com/up", stream: "-1", host: "example.com", uri: "/up", length: -1},
	}
	for _, c := range cases {
		r, err := decodeRequest(context.Background(), 1, record(c.method, c.url, c.hs, c.stream), []byte(c.body))
		if err != nil {
			t.Fatalf("%s %s: %v", c.method, c.url, err)
		}
		// The reference: http.Header.Add of each header in order.
		want := http.Header{}
		for _, h := range c.hs {
			want.Add(h.k, h.v)
		}
		if !reflect.DeepEqual(r.Header, want) {
			t.Errorf("%s: header %v, want %v", c.url, r.Header, want)
		}
		if r.Method != c.method || r.URL.String() != c.url && c.url != "https://example.com/caf%C3%A9/x y" {
			t.Errorf("%s: method %q url %q", c.url, r.Method, r.URL)
		}
		if r.Host != c.host || r.RequestURI != c.uri || r.RemoteAddr != c.remote || r.ContentLength != c.length {
			t.Errorf("%s: host %q uri %q remote %q length %d, want %q %q %q %d", c.url, r.Host, r.RequestURI, r.RemoteAddr, r.ContentLength, c.host, c.uri, c.remote, c.length)
		}
		if r.Proto != "HTTP/1.1" || r.ProtoMajor != 1 || r.ProtoMinor != 1 {
			t.Errorf("%s: proto %q", c.url, r.Proto)
		}
		if c.stream != "" {
			if _, ok := r.Body.(*bodyReader); !ok {
				t.Errorf("%s: body %T, want a *bodyReader", c.url, r.Body)
			}
			continue
		}
		if c.body == "" && r.Body != http.NoBody {
			t.Errorf("%s: body %T, want http.NoBody", c.url, r.Body)
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != c.body {
			t.Errorf("%s: body %q, %v", c.url, got, err)
		}
		if err := r.Body.Close(); err != nil {
			t.Errorf("%s: close: %v", c.url, err)
		}
	}
}

// TestHeaderKey compares the header names of a decoded request with
// textproto.CanonicalMIMEHeaderKey.
func TestHeaderKey(t *testing.T) {
	keys := []string{"", "a", "-", "--", "a-", "-a", "a--b", "content-type", "x-forwarded-for", "www-authenticate",
		"sec-ch-ua-mobile", "x-1-2", "1x", "Content-Type", "CONTENT-TYPE", "x weird", "x_y", "x:y", "x-é", "ÿ", "x\ty", "cf-ray"}
	for _, k := range keys {
		h, _, err := decodeHeaders(record("", "", []hdr{{k, "v"}}, "")[8:], true)
		if err != nil {
			t.Fatal(err)
		}
		want := textproto.CanonicalMIMEHeaderKey(k)
		if len(h) != 1 || h[want] == nil {
			t.Errorf("key %q: header %v, want the name %q", k, h, want)
		}
	}
}

// serveOne runs serve for a request with the given record and body.
func serveOne(id int32, rec, body []byte) {
	readRequest = func(int32) ([]byte, []byte, error) { return rec, body, nil }
	serve(id)
}

func TestServeCancel(t *testing.T) {
	defer func(h http.Handler) { handler = h }(handler)
	started := make(chan context.Context)
	done := make(chan error)
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- r.Context()
		<-r.Context().Done()
		done <- r.Context().Err()
	})
	rec := record("GET", "https://example.com/", nil, "")
	go serveOne(7, rec, nil)
	ctx := <-started
	cancels.Lock()
	_, ok := cancels.m[7]
	cancels.Unlock()
	if !ok {
		t.Fatal("a running request has no entry in cancels")
	}
	cancelRequest(7)
	if err := <-done; err != context.Canceled {
		t.Fatalf("the context of a canceled request: %v", err)
	}
	waitNoCancel(t, 7)
	if ctx.Err() != context.Canceled {
		t.Fatal("context not canceled")
	}

	// A request that returns: its context ends, its entry goes, and a
	// later cancelRequest of its id does nothing.
	var got context.Context
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Context() })
	serveOne(8, rec, nil)
	if got == nil || got.Err() != context.Canceled {
		t.Fatalf("the context after the handler returned: %v", got)
	}
	waitNoCancel(t, 8)
	cancelRequest(8)

	// A streamed body reads with the request's context.
	var bctx context.Context
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { bctx = r.Body.(*bodyReader).ctx; got = r.Context() })
	serveOne(9, record("PUT", "https://example.com/", nil, "-1"), nil)
	if bctx == nil || bctx != got {
		t.Fatal("a streamed body does not read with the request's context")
	}
}

func waitNoCancel(t *testing.T, id int32) {
	t.Helper()
	cancels.Lock()
	_, ok := cancels.m[id]
	cancels.Unlock()
	if ok {
		t.Fatalf("request %d still has an entry in cancels after serve", id)
	}
}

// serveAllocs is the number of allocations of serve with an empty
// handler and n request headers.
func serveAllocs(n int) float64 {
	hs := []hdr{{"accept", "*/*"}, {"user-agent", "test"}, {"cf-connecting-ip", "192.0.2.1"}, {"accept-encoding", "gzip"},
		{"x-request-a", "1"}, {"x-request-b", "2"}, {"cf-ray", "abc"}, {"accept-language", "en"}}[:n]
	rec := record("GET", "https://example.com/a?b=c", hs, "")
	readRequest = func(int32) ([]byte, []byte, error) { return rec, nil, nil }
	return testing.AllocsPerRun(200, func() { serve(3) })
}

func TestServeAllocs(t *testing.T) {
	defer func(h http.Handler) { handler = h }(handler)
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	a0, a8 := serveAllocs(0), serveAllocs(8)
	body := []byte("hello\n")
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Write(body)
	})
	aw := serveAllocs(0)
	t.Logf("serve: %.0f allocations with no request header, %.0f with 8; a handler that sets a header and writes: %.0f", a0, a8, aw)
	if a0 > maxServeAllocs || a8-a0 > max8HeaderAllocs || aw-a0 > maxWriteAllocs {
		t.Errorf("serve: %.0f allocations with no request header (at most %d), %.0f more with 8 (at most %d), %.0f more to set a header and write (at most %d)",
			a0, maxServeAllocs, a8-a0, max8HeaderAllocs, aw-a0, maxWriteAllocs)
	}
}

// The allocation bounds of TestServeAllocs (gc, on the host).
const (
	maxServeAllocs   = 7
	max8HeaderAllocs = 3
	maxWriteAllocs   = 3
)

func TestEncodeStart(t *testing.T) {
	h := http.Header{"Cache-Control": {"no-store"}, "Set-Cookie": {"a=1", "b=2"}}
	for _, ct := range []string{"", "text/html; charset=utf-8"} {
		b := encodeStart(appendString(nil, "x"), h, ct)
		if s, rest, err := readString(b); err != nil || s != "x" {
			t.Fatalf("prefix: %q %v", s, err)
		} else {
			got, rest, err := decodeHeaders(rest, false)
			if err != nil || len(rest) != 0 {
				t.Fatalf("decode: %v, %d bytes left", err, len(rest))
			}
			want := h.Clone()
			if ct != "" {
				want.Set("Content-Type", ct)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ct %q: %v, want %v", ct, got, want)
			}
		}
	}
	// The handler's map does not get the Content-Type (as in net/http).
	w := &responseWriter{id: 1}
	w.Write([]byte("<html>"))
	if w.h.Get("Content-Type") != "" {
		t.Errorf("Write set Content-Type %q in the handler's header", w.h.Get("Content-Type"))
	}
}

// TestWarm checks that warm decodes its request and calls no handler: not
// one of a ServeMux, and not a Handler of the program's own.
func TestWarm(t *testing.T) {
	old := handler
	defer func() { handler = old }()
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(http.ResponseWriter, *http.Request) { calls++ })
	mux.HandleFunc("/a/b", func(http.ResponseWriter, *http.Request) { calls++ })
	for _, h := range []http.Handler{mux, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }), nil} {
		handler = h
		if err := warm(); err != nil {
			t.Fatalf("warm: %v", err)
		}
	}
	if calls != 0 {
		t.Fatalf("warm called a handler %d times", calls)
	}
}
