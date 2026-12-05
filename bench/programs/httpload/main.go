// httpload: std tier. An HTTP server and 64 clients in one process on the loopback interface,
// 500 requests per client over kept-alive connections: run time and peak RSS under a
// concurrent request load. The output (request count and response bytes) does not depend on
// the order of the requests.
package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
)

const (
	clients  = 64
	requests = 500 // per client
)

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/sum", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		body := make([]byte, 0, 1024)
		for i := range 64 {
			body = strconv.AppendInt(body, int64(n*i), 10)
			body = append(body, ' ')
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Write(body)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: clients}}
	url := "http://" + ln.Addr().String() + "/sum?n="
	var wg sync.WaitGroup
	sums := make([]int, clients)
	for c := range clients {
		wg.Go(func() {
			for i := range requests {
				resp, err := client.Get(url + strconv.Itoa(c*requests+i))
				if err != nil {
					panic(err)
				}
				b, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil {
					panic(err)
				}
				sums[c] += len(b)
			}
		})
	}
	wg.Wait()
	srv.Close()
	total := 0
	for _, s := range sums {
		total += s
	}
	fmt.Println("requests", clients*requests, "bytes", total)
}
