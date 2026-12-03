// A Worker with a KV counter, a fetch to an upstream, and a JSON
// answer. Bindings (wrangler.jsonc): a KV namespace COUNTS, the variables
// STAGE and UPSTREAM.
package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/marmot/workers"
)

func main() {
	kv := workers.KV("COUNTS")
	http.HandleFunc("/hits", func(w http.ResponseWriter, r *http.Request) {
		n := 0
		if b, err := kv.Get(r.Context(), "hits"); err == nil {
			n, _ = strconv.Atoi(string(b))
		} else if err != workers.ErrNotFound {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		n++
		if err := kv.Put(r.Context(), "hits", []byte(strconv.Itoa(n)), 0); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"hits": n, "stage": workers.Env("STAGE")})
	})
	http.HandleFunc("/fetch", func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(workers.Env("UPSTREAM"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": resp.StatusCode, "bytes": len(body), "type": resp.Header.Get("Content-Type")})
	})
	http.HandleFunc("/sleep", func(w http.ResponseWriter, r *http.Request) {
		ms, _ := strconv.Atoi(r.URL.Query().Get("ms"))
		t := time.Now()
		time.Sleep(time.Duration(ms) * time.Millisecond)
		json.NewEncoder(w).Encode(map[string]any{"slept": time.Since(t) >= time.Duration(ms)*time.Millisecond})
	})
	http.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Len", strconv.Itoa(len(b)))
		w.WriteHeader(http.StatusCreated)
		w.Write(b)
	})
	http.HandleFunc("/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	workers.Serve(nil)
}
