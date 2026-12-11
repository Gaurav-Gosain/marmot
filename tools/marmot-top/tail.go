package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/exp/trace"
)

// tailReader reads a file that another process is still writing: at the
// end of the file it waits for more bytes until done reports true.
type tailReader struct {
	f    *os.File
	done func() bool
	poll time.Duration
}

func (r *tailReader) Read(p []byte) (int, error) {
	for {
		n, err := r.f.Read(p)
		if n > 0 {
			return n, nil
		}
		if err != nil && err != io.EOF {
			return 0, err
		}
		if r.done() {
			// The writer may have written more just before it ended.
			if n, _ := r.f.Read(p); n > 0 {
				return n, nil
			}
			return 0, io.EOF
		}
		time.Sleep(r.poll)
	}
}

// follow reads the trace at path into st, one generation at a time, until
// the trace ends (done reports true at the end of the file) or fails. It
// waits for the file to appear.
func follow(path string, st *Store, done func() bool) {
	var f *os.File
	for {
		var err error
		f, err = os.Open(path)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || done() {
			st.End(err)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer f.Close()
	r, err := trace.NewReader(&tailReader{f: f, done: done, poll: 50 * time.Millisecond})
	if err != nil {
		st.End(err)
		return
	}
	for {
		ev, err := r.ReadEvent()
		if err == io.EOF {
			st.End(nil)
			return
		}
		if err != nil {
			st.End(err)
			return
		}
		st.Ingest(&ev)
	}
}
