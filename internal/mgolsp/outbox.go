package mgolsp

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// outbox writes messages to a peer in order, from its own goroutine. The
// proxy queues a message under its lock and never blocks on a peer there:
// a gopls that writes to the proxy before it reads on would stall on the
// proxy's lock while the proxy stalls on its write to gopls.
type outbox struct {
	mu     sync.Mutex
	cond   *sync.Cond
	q      [][]byte // frames to write
	busy   bool     // run is writing frames it took from q
	closed bool
	err    error // the first write error; later writes return it
	w      io.Writer
}

func newOutbox(w io.Writer, errc chan<- error) *outbox {
	o := &outbox{w: w}
	o.cond = sync.NewCond(&o.mu)
	go o.run(errc)
	return o
}

// Write queues m as JSON in one frame.
func (o *outbox) Write(m any) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f := fmt.Appendf(nil, "Content-Length: %d\r\n\r\n", len(body))
	f = append(f, body...)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err != nil {
		return o.err
	}
	o.q = append(o.q, f)
	o.cond.Broadcast()
	return nil
}

func (o *outbox) run(errc chan<- error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for {
		for len(o.q) == 0 && !o.closed {
			o.cond.Wait()
		}
		if len(o.q) == 0 {
			return
		}
		q := o.q
		o.q, o.busy = nil, true
		o.mu.Unlock()
		var err error
		for _, f := range q {
			if _, err = o.w.Write(f); err != nil {
				break
			}
		}
		o.mu.Lock()
		o.busy = false
		if err != nil {
			// A write EOF is a failure, unlike the EOF of a reader.
			o.err, o.q = fmt.Errorf("mgolsp: write: %w", err), nil
			errc <- o.err
			o.cond.Broadcast()
			return
		}
		o.cond.Broadcast()
	}
}

// flush waits until every queued frame is written, or a write fails.
func (o *outbox) flush() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for (len(o.q) > 0 || o.busy) && o.err == nil {
		o.cond.Wait()
	}
	return o.err
}

// close ends run once the queue is written.
func (o *outbox) close() {
	o.mu.Lock()
	o.closed = true
	o.cond.Broadcast()
	o.mu.Unlock()
}
