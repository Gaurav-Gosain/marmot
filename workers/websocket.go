package workers

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"time"
)

// Listen returns a net.Listener for WebSockets. Accept returns, as a
// *WebSocketConn, each WebSocket that a client opens at path (for example
// "/ssh"). Requests to path that do not ask for a WebSocket go to the
// handler of Serve.
//
// When the Worker has a Durable Object binding named MARMOT_OBJECT (class
// MarmotObject, which worker.mjs exports), the WebSockets of path live in
// the object named path, so that one Go program instance serves them all.
func Listen(path string) (net.Listener, error) {
	if !inWorker {
		return nil, ErrNotWorker
	}
	if wsListen(path) < 0 {
		return nil, errors.New("workers: a listener for " + path + " exists")
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &wsListener{path: path, ctx: ctx, cancel: cancel}, nil
}

type wsListener struct {
	path   string
	ctx    context.Context
	cancel func()
}

// Accept waits for the next WebSocket at the listener's path.
func (l *wsListener) Accept() (net.Conn, error) {
	b, err := await(l.ctx, wsAccept(l.path))
	if err != nil {
		if l.ctx.Err() != nil {
			return nil, net.ErrClosed
		}
		return nil, err
	}
	// The record: the socket id (u32), then the client address.
	if len(b) < 4 {
		return nil, errRecord
	}
	id := int32(binary.LittleEndian.Uint32(b))
	remote, _, err := readString(b[4:])
	if err != nil {
		return nil, err
	}
	return newWebSocketConn(id, wsAddr(l.path), wsAddr(remote)), nil
}

func (l *wsListener) Close() error {
	l.cancel()
	wsUnlisten(l.path)
	return nil
}

func (l *wsListener) Addr() net.Addr { return wsAddr(l.path) }

// wsAddr is the address of a WebSocket: the path for the Worker's side,
// the client's IP address for the other.
type wsAddr string

func (a wsAddr) Network() string { return "websocket" }
func (a wsAddr) String() string  { return string(a) }

// A WebSocketConn is a net.Conn over a WebSocket. Read returns the bytes of
// the binary and text messages in order, as one stream: a Read can return
// part of a message or the end of one, never bytes of two. Write sends one
// binary message.
type WebSocketConn struct {
	id            int32
	local, remote net.Addr
	buf           []byte // the unread rest of the current message
	eof, closed   bool
	rdl, wdl      time.Time
	host          wsHost
}

// wsHost is the host side of a WebSocketConn (tests replace it).
type wsHost struct {
	// wait waits until the socket has a message or is closed (closed:
	// no message will come).
	wait func(ctx context.Context, id int32) (closed bool, err error)
	// take removes the next message and returns it.
	take  func(id int32) ([]byte, error)
	send  func(id int32, b []byte) error
	close func(id int32)
}

func newWebSocketConn(id int32, local, remote net.Addr) *WebSocketConn {
	return &WebSocketConn{id: id, local: local, remote: remote, host: workerWS}
}

var workerWS = wsHost{
	wait: func(ctx context.Context, id int32) (bool, error) {
		_, err := await(ctx, wsRecv(id))
		if err == ErrNotFound {
			return true, nil
		}
		return false, err
	},
	take: func(id int32) ([]byte, error) {
		b, err := hostBytes(func(p *byte, n int32) int32 { return wsPeek(id, p, n) })
		if err != nil {
			return nil, err
		}
		wsPop(id)
		return b, nil
	},
	send: func(id int32, b []byte) error {
		if wsSend(id, bytesPtr(b), int32(len(b))) < 0 {
			return net.ErrClosed
		}
		return nil
	},
	close: func(id int32) { wsClose(id) },
}

// Read reads from the messages of the WebSocket. At the client's close it
// returns io.EOF.
func (c *WebSocketConn) Read(p []byte) (int, error) {
	if c.closed {
		return 0, net.ErrClosed
	}
	if len(p) == 0 {
		return 0, nil
	}
	for len(c.buf) == 0 {
		if c.eof {
			return 0, io.EOF
		}
		ctx, cancel := deadlineContext(c.rdl)
		closed, err := c.host.wait(ctx, c.id)
		cancel()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return 0, os.ErrDeadlineExceeded
			}
			return 0, err
		}
		if closed {
			c.eof = true
			return 0, io.EOF
		}
		if c.buf, err = c.host.take(c.id); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

// Write sends p as one binary message.
func (c *WebSocketConn) Write(p []byte) (int, error) {
	if c.closed {
		return 0, net.ErrClosed
	}
	if !c.wdl.IsZero() && !time.Now().Before(c.wdl) {
		return 0, os.ErrDeadlineExceeded
	}
	if len(p) == 0 {
		return 0, nil
	}
	if err := c.host.send(c.id, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close closes the WebSocket.
func (c *WebSocketConn) Close() error {
	if c.closed {
		return net.ErrClosed
	}
	c.closed = true
	c.host.close(c.id)
	return nil
}

func (c *WebSocketConn) LocalAddr() net.Addr  { return c.local }
func (c *WebSocketConn) RemoteAddr() net.Addr { return c.remote }

func (c *WebSocketConn) SetDeadline(t time.Time) error {
	c.rdl, c.wdl = t, t
	return nil
}

func (c *WebSocketConn) SetReadDeadline(t time.Time) error  { c.rdl = t; return nil }
func (c *WebSocketConn) SetWriteDeadline(t time.Time) error { c.wdl = t; return nil }

func deadlineContext(t time.Time) (context.Context, context.CancelFunc) {
	if t.IsZero() {
		return context.Background(), func() {}
	}
	return context.WithDeadline(context.Background(), t)
}
