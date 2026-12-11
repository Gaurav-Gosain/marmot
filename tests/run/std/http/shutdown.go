// Server.Shutdown refuses new connections, waits for a request in flight
// and returns the context error when the request outlives the deadline.
// The test waits on state: it dials until the listener refuses, and the
// second handler blocks until Shutdown has returned.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

func main() {
	started := make(chan struct{})
	release := make(chan struct{})
	mux := http.NewServeMux()
	var calls atomic.Int32
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			fmt.Fprint(w, "served a request after Shutdown")
			return
		}
		close(started)
		<-release
		fmt.Fprint(w, "finished slow request")
	})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv := &http.Server{Handler: mux}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	res := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			res <- err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		res <- string(b)
	}()
	<-started
	shut := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shut <- srv.Shutdown(ctx)
	}()
	// Wait until Shutdown has closed the listener.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			break
		}
		c.Close()
		time.Sleep(time.Millisecond)
	}
	_, err := http.Get("http://" + ln.Addr().String() + "/slow")
	fmt.Println("new request refused:", err != nil)
	close(release)
	fmt.Println(<-res)
	fmt.Println("shutdown:", <-shut)
	select {
	case err = <-done:
		fmt.Println(errors.Is(err, http.ErrServerClosed))
	case <-time.After(10 * time.Second):
		fmt.Println("Serve did not return")
	}
	srv2 := &http.Server{}
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	inHandler := make(chan struct{})
	release2 := make(chan struct{})
	srv2.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(inHandler)
		<-release2
	})
	go srv2.Serve(ln2)
	go http.Get("http://" + ln2.Addr().String())
	<-inHandler // a request is in flight: Shutdown cannot finish within its deadline
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	fmt.Println(errors.Is(srv2.Shutdown(ctx), context.DeadlineExceeded))
	close(release2)
	srv2.Close()
}
