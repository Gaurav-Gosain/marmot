package mgolsp

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/marmot/internal/golsp"
)

func TestServeWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		toClient     bool
		err          error
	}{
		{"server", "initialize", false, io.ErrClosedPipe},
		{"client", "workspace/configuration", true, io.ErrClosedPipe},
		{"exit", "exit", false, io.EOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cr, cw := io.Pipe()
				defer cw.Close()
				sr, sw := io.Pipe()
				defer sw.Close()
				r, broken := io.Pipe()
				r.CloseWithError(tc.err)
				in, client, server := cw, io.Discard, io.Writer(broken)
				if tc.toClient {
					in, client, server = sw, broken, io.Discard
				}
				done := make(chan error, 1)
				go func() { done <- Serve(Config{}, cr, client, server, sr) }()
				m := map[string]any{"jsonrpc": "2.0", "method": tc.method}
				if tc.method != "exit" {
					m["id"] = 1
				}
				if err := golsp.NewFrameWriter(in).Write(m); err != nil {
					t.Fatal(err)
				}
				// Keep both inputs open. No further request will observe the error.
				synctest.Wait()
				select {
				case err := <-done:
					if !errors.Is(err, tc.err) {
						t.Fatalf("Serve returned %v, want write error %v", err, tc.err)
					}
				default:
					t.Fatal("Serve still waits for input after a failed write")
				}
			})
		})
	}
}
