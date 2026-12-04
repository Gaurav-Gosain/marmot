package workers

import (
	"bytes"
	"context"
	"io"
	"testing"
)

// fakeWS is a host with a list of messages, then a close.
func fakeWS(msgs [][]byte, sent *[][]byte) wsHost {
	return wsHost{
		wait: func(ctx context.Context, id int32) (bool, error) { return len(msgs) == 0, nil },
		take: func(id int32) ([]byte, error) {
			m := msgs[0]
			msgs = msgs[1:]
			return m, nil
		},
		send: func(id int32, b []byte) error {
			*sent = append(*sent, bytes.Clone(b))
			return nil
		},
		close: func(id int32) {},
	}
}

// TestWebSocketConnSplits: Read gives one stream whatever the message
// sizes and the read sizes, including empty messages; a connection must not
// assume one message per Read (x/crypto/ssh reads packet headers first).
func TestWebSocketConnSplits(t *testing.T) {
	var want []byte
	var msgs [][]byte
	for i, n := range []int{1, 3, 0, 7, 1000, 2, 4096, 5, 0, 17} {
		m := make([]byte, n)
		for j := range m {
			m[j] = byte(i*31 + j)
		}
		msgs = append(msgs, m)
		want = append(want, m...)
	}
	for _, rs := range []int{1, 2, 3, 5, 16, 4, 64, 5000} {
		var sent [][]byte
		c := &WebSocketConn{host: fakeWS(append([][]byte(nil), msgs...), &sent)}
		var got []byte
		p := make([]byte, rs)
		for {
			n, err := c.Read(p)
			got = append(got, p[:n]...)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read size %d: %v", rs, err)
			}
		}
		if !bytes.Equal(got, want) {
			t.Errorf("read size %d: got %d bytes, want %d", rs, len(got), len(want))
		}
	}
}

// TestWebSocketConnWrite: each Write is one message; Close stops both ways.
func TestWebSocketConnWrite(t *testing.T) {
	var sent [][]byte
	c := &WebSocketConn{host: fakeWS(nil, &sent)}
	for _, s := range []string{"a", "", "bcd"} {
		if n, err := c.Write([]byte(s)); err != nil || n != len(s) {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if len(sent) != 2 || string(sent[0]) != "a" || string(sent[1]) != "bcd" {
		t.Errorf("sent %q", sent)
	}
	if n, err := c.Read(make([]byte, 4)); n != 0 || err != io.EOF {
		t.Errorf("Read at close = %d, %v, want io.EOF", n, err)
	}
	c.Close()
	if _, err := c.Write([]byte("x")); err == nil {
		t.Error("Write after Close: no error")
	}
}
