// A Worker whose handlers end their responses in each way that decides
// how the host sends them: whole (one Response with a Content-Length) or
// as a stream (tests/wasm/workers/run.sh).
package main

import (
	"bytes"
	"fmt"
	"net/http"
	"time"

	"github.com/Gaurav-Gosain/marmot/workers"
)

func main() {
	h := func(path string, f func(w http.ResponseWriter)) {
		http.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { f(w) })
	}
	flush := func(w http.ResponseWriter) { w.(http.Flusher).Flush() }
	h("/whole", func(w http.ResponseWriter) { fmt.Fprintln(w, "hello") })
	h("/writes", func(w http.ResponseWriter) {
		w.Write([]byte("a"))
		w.Write([]byte("b"))
		w.Write([]byte("c\n"))
	})
	h("/big", func(w http.ResponseWriter) {
		chunk := bytes.Repeat([]byte("x"), 32<<10)
		for range 64 {
			w.Write(chunk)
		}
	})
	h("/status", func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintln(w, "made")
	})
	h("/length", func(w http.ResponseWriter) {
		w.Header().Set("Content-Length", "6")
		fmt.Fprintln(w, "hello")
	})
	h("/chunked", func(w http.ResponseWriter) {
		w.Header().Set("Transfer-Encoding", "chunked")
		fmt.Fprintln(w, "hello")
	})
	h("/flush", func(w http.ResponseWriter) {
		w.Write([]byte("a"))
		flush(w)
		fmt.Fprintln(w, "b")
	})
	h("/flush-only", flush)
	h("/sleep", func(w http.ResponseWriter) {
		w.Write([]byte("a"))
		time.Sleep(5 * time.Millisecond)
		fmt.Fprintln(w, "b")
	})
	h("/204", func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) })
	h("/304", func(w http.ResponseWriter) { w.WriteHeader(http.StatusNotModified) })
	h("/nothing", func(w http.ResponseWriter) {})
	workers.Serve(nil)
}
