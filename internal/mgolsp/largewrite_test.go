package mgolsp

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/golsp"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestLargeLoweringNoStall opens a .mgo file whose lowered output is
// larger than a pipe holds, against a gopls that writes large diagnostics
// before it reads on. The proxy must not hold its lock while it writes to
// a peer: else gopls blocks on its writes to the proxy, the proxy blocks
// on its write to gopls, and the editor gets nothing.
func TestLargeLoweringNoStall(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	var src strings.Builder
	src.WriteString("package m\n\n")
	for i := range 4000 {
		fmt.Fprintf(&src, "func f%d() int { return %d }\n", i, i)
	}
	path := filepath.Join(dir, "a.mgo")
	os.WriteFile(path, []byte(src.String()), 0o644)
	out := mgo.OutputName(path)

	none := func(string, []mgo.File) mgo.Arity {
		return func([]mgo.Site) (map[mgo.Site]mgo.Result, error) { return nil, nil }
	}
	cr, cw := io.Pipe() // client to proxy
	pr, pw := io.Pipe() // proxy to client
	sr, sw := io.Pipe() // proxy to server
	or, ow := io.Pipe() // server to proxy
	var peers sync.WaitGroup
	stop := make(chan struct{})
	t.Cleanup(func() {
		close(stop)
		for _, end := range []io.Closer{cr, cw, pr, pw, sr, sw, or, ow} {
			end.Close()
		}
		peers.Wait()
	})
	peers.Go(func() { Serve(Config{TypePass: none}, cr, pw, sw, or) })
	cgot := make(chan message, 100)
	peers.Go(func() {
		r := newReader(pr)
		for {
			m, err := r.read()
			if err != nil {
				return
			}
			select {
			case cgot <- m:
			case <-stop:
				return
			}
		}
	})
	sgot := make(chan message, 100)
	peers.Go(func() {
		// Wait until the proxy writes, then write large diagnostics
		// before reading on, as gopls does when it is busy.
		one := make([]byte, 1)
		if _, err := io.ReadFull(sr, one); err != nil {
			return
		}
		srv := golsp.NewFrameWriter(ow)
		big := strings.Repeat("x", 100<<10)
		for range 3 {
			if srv.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
				"uri": pathURI(out), "diagnostics": []any{map[string]any{"range": rng{}, "severity": 2, "message": big}}}}) != nil {
				return
			}
		}
		r := newReader(io.MultiReader(bytes.NewReader(one), sr))
		for {
			m, err := r.read()
			if err != nil {
				return
			}
			select {
			case sgot <- m:
			case <-stop:
				return
			}
		}
	})
	golsp.NewFrameWriter(cw).Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path), "languageId": "go", "version": 1, "text": src.String()}}})

	deadline := time.After(10 * time.Second)
	for got := false; !got; {
		select {
		case m := <-sgot:
			if m.method() == "textDocument/didOpen" {
				v := get[struct{ TextDocument struct{ Text string } }](t, m["params"])
				if len(v.TextDocument.Text) < 64<<10 {
					t.Fatalf("the lowered output is %d bytes, want more than a pipe holds", len(v.TextDocument.Text))
				}
				got = true
			}
		case <-deadline:
			t.Fatal("gopls did not get the lowered output: the proxy stalled")
		}
	}
	for {
		select {
		case m := <-cgot:
			if m.method() == "textDocument/publishDiagnostics" && strings.Contains(string(m["params"]), "a.mgo") {
				return
			}
		case <-deadline:
			t.Fatal("the editor got no diagnostics for a.mgo: the proxy stalled")
		}
	}
}
