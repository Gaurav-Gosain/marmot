package fetch

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// fake is a page that answers each request with a script: a list of
// reads, each the bytes the page has by then ("" for a read that finds
// nothing yet), and then the end, or a break when broken is set.
type fake struct {
	script []string
	broken bool
	// what the program sent and did
	req    []byte
	closed bool
	reads  int
	never  bool // the response never comes (the request hangs)
	refuse bool // start fails
}

func (f *fake) start(req []byte) int32 {
	if f.refuse {
		return -1
	}
	f.req = append([]byte(nil), req...)
	return 7
}

func (f *fake) read(id int32, p []byte) int32 {
	if id != 7 {
		panic("wrong id")
	}
	f.reads++
	if f.never {
		return readPending
	}
	if len(f.script) == 0 {
		if f.broken {
			return readBroken
		}
		return 0
	}
	s := f.script[0]
	if s == "" {
		f.script = f.script[1:]
		return readPending
	}
	n := copy(p, s)
	if n == len(s) {
		f.script = f.script[1:]
	} else {
		f.script[0] = s[n:]
	}
	return int32(n)
}

func (f *fake) close(id int32) { f.closed = true }

func client(f *fake) *http.Client {
	return &http.Client{Transport: hostTransport{f}}
}

type hostTransport struct{ h host }

func (t hostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return roundTrip(t.h, req)
}

// decode reads back what encodeRequest wrote.
func decode(t *testing.T, b []byte) (method, url string, h http.Header, body string) {
	t.Helper()
	str := func() string {
		n := binary.LittleEndian.Uint32(b)
		s := string(b[4 : 4+n])
		b = b[4+n:]
		return s
	}
	method, url = str(), str()
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	h = http.Header{}
	for range n {
		k := str()
		h.Add(k, str())
	}
	body = str()
	if len(b) != 0 {
		t.Fatalf("%d bytes after the body", len(b))
	}
	return
}

func TestSuccess(t *testing.T) {
	f := &fake{script: []string{"", "200 OK\r\nContent-Type: application/json\r\n", "", "x-a: 1\r\n\r\n{\"a\":", "", "", "1}"}}
	req, _ := http.NewRequest("POST", "/data.json", strings.NewReader("hello"))
	req.Header.Set("Accept", "application/json")
	resp, err := client(f).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Status != "200 OK" || string(body) != `{"a":1}` {
		t.Fatalf("got %d %q %q", resp.StatusCode, resp.Status, body)
	}
	if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("X-A") != "1" {
		t.Fatalf("headers %v", resp.Header)
	}
	if !f.closed {
		t.Fatal("the fetch was not closed at the end of the body")
	}
	m, u, h, b := decode(t, f.req)
	if m != "POST" || u != "/data.json" || h.Get("Accept") != "application/json" || b != "hello" {
		t.Fatalf("sent %s %s %v %q", m, u, h, b)
	}
}

func TestHTTPError(t *testing.T) {
	f := &fake{script: []string{"404 Not Found\r\n\r\nno such file"}}
	resp, err := client(f).Get("/missing.json")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 404 || resp.Status != "404 Not Found" || string(body) != "no such file" {
		t.Fatalf("got %d %q %q", resp.StatusCode, resp.Status, body)
	}
}

func TestNetworkFailure(t *testing.T) {
	f := &fake{script: []string{"", "0 error\r\n\r\n", "Failed to fetch"}}
	_, err := client(f).Get("http://unreachable.invalid/")
	if err == nil || !strings.Contains(err.Error(), "Failed to fetch") || !strings.Contains(err.Error(), "unreachable.invalid") {
		t.Fatalf("err = %v", err)
	}
	if !f.closed {
		t.Fatal("the fetch was not closed")
	}
}

func TestBrokenBody(t *testing.T) {
	f := &fake{script: []string{"200 OK\r\n\r\npart"}, broken: true}
	resp, err := client(f).Get("/big")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if string(body) != "part" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("body %q, err %v", body, err)
	}
}

func TestCancel(t *testing.T) {
	f := &fake{never: true}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	req, _ := http.NewRequestWithContext(ctx, "GET", "/slow", nil)
	t0 := time.Now()
	_, err := client(f).Do(req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("the cancel took %v", d)
	}
	if !f.closed {
		t.Fatal("a canceled fetch was not closed")
	}
	if f.reads < 3 {
		t.Fatalf("%d reads: the transport did not wait", f.reads)
	}
}

func TestCancelBody(t *testing.T) {
	f := &fake{script: []string{"200 OK\r\n\r\nfirst"}}
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", "/stream", nil)
	resp, err := client(f).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if n, _ := resp.Body.Read(buf); string(buf[:n]) != "first" {
		t.Fatalf("read %q", buf[:n])
	}
	f.never = true
	cancel()
	if _, err := resp.Body.Read(buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if !f.closed {
		t.Fatal("not closed")
	}
}

func TestRefused(t *testing.T) {
	_, err := client(&fake{refuse: true}).Get("/x")
	if err == nil || !strings.Contains(err.Error(), "cross-origin isolation") {
		t.Fatalf("err = %v", err)
	}
}

func TestBadHead(t *testing.T) {
	for _, head := range []string{"abc\r\n\r\n", "200 OK\r\nno colon\r\n\r\n"} {
		f := &fake{script: []string{head}}
		if _, err := client(f).Get("/x"); err == nil || !strings.Contains(err.Error(), "bad") {
			t.Fatalf("%q: err = %v", head, err)
		}
		if !f.closed {
			t.Fatalf("%q: not closed", head)
		}
	}
}
