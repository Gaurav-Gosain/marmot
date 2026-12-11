package workers_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"

	"github.com/Gaurav-Gosain/marmot/workers"
)

// A Worker registers its handlers and calls Serve. Outside a Worker, Serve
// returns an error, and the same handlers answer a request on the host, as
// in a test.
func Example() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello from Go: %s %s\n", r.Method, r.URL.Path)
	})
	if err := workers.Serve(mux); err != nil {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/hi", nil))
		fmt.Print(rec.Body.String())
	}
	// Output: hello from Go: GET /hi
}

// A counter in Workers KV. The Worker needs a KV namespace binding named
// COUNTS in wrangler.jsonc.
func ExampleKV() {
	kv := workers.KV("COUNTS")
	http.HandleFunc("/hits", func(w http.ResponseWriter, r *http.Request) {
		n := 0
		b, err := kv.Get(r.Context(), "hits")
		switch err {
		case nil:
			n, _ = strconv.Atoi(string(b))
		case workers.ErrNotFound:
		default:
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		n++
		if err := kv.Put(r.Context(), "hits", []byte(strconv.Itoa(n)), 0); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]int{"hits": n})
	})
	workers.Serve(nil)
}

// Env reads a variable or a secret of the Worker.
func ExampleEnv() {
	http.HandleFunc("/stage", func(w http.ResponseWriter, r *http.Request) {
		stage := workers.Env("STAGE")
		if stage == "" {
			stage = "dev"
		}
		fmt.Fprintln(w, "stage:", stage)
	})
	workers.Serve(nil)
}

// In a Worker, http.Get and every http.Client use the Worker's fetch. A
// handler can send a request to another service and pass its answer on.
func Example_fetch() {
	http.HandleFunc("/proxy", func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get("https://example.com/")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	})
	workers.Serve(nil)
}

// An echo server for WebSockets at /echo. Each connection is a net.Conn,
// so the code is the code of a TCP server.
func ExampleListen() {
	l, err := workers.Listen("/echo")
	if err != nil {
		fmt.Println(err)
		return
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				io.Copy(c, c)
			}(c)
		}
	}()
	workers.Serve(nil)
}
