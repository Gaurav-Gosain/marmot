// The goroutine and thread creation profiles, as gc's: runtime.
// GoroutineProfile lists the calling goroutine and every other one with
// its stack, runtime/pprof's goroutine profile groups them by stack with
// their labels, and the thread creation profile has a record per thread.
package main

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"runtime/pprof"
	"strings"
)

//go:noinline
func parkedHere(ready chan<- struct{}, stop <-chan struct{}) {
	ready <- struct{}{}
	<-stop
}

//go:noinline
func labeledHere(ready chan<- struct{}, stop <-chan struct{}) {
	pprof.SetGoroutineLabels(pprof.WithLabels(context.Background(), pprof.Labels("role", "worker")))
	ready <- struct{}{}
	<-stop
}

func has(stk []uintptr, fn string) bool {
	frames := runtime.CallersFrames(stk)
	for {
		f, more := frames.Next()
		if f.Function == fn {
			return true
		}
		if !more {
			return false
		}
	}
}

func main() {
	ready, stop := make(chan struct{}), make(chan struct{})
	for range 10 {
		go parkedHere(ready, stop)
	}
	for range 3 {
		go labeledHere(ready, stop)
	}
	for range 13 {
		<-ready
	}

	n, ok := runtime.GoroutineProfile(nil)
	fmt.Println("too small a slice: ok", ok, "n at least 14", n >= 14)
	p := make([]runtime.StackRecord, n+10)
	n, ok = runtime.GoroutineProfile(p)
	parked, labeled, self := 0, 0, false
	for _, r := range p[:n] {
		if has(r.Stack(), "main.parkedHere") {
			parked++
		}
		if has(r.Stack(), "main.labeledHere") {
			labeled++
		}
		if has(r.Stack(), "main.main") {
			self = true
		}
	}
	fmt.Println("GoroutineProfile ok", ok, "parked", parked, "labeled", labeled, "caller listed", self)

	var buf bytes.Buffer
	pprof.Lookup("goroutine").WriteTo(&buf, 1)
	out := buf.String()
	fmt.Println("pprof: 10 @ parkedHere", strings.Contains(out, "\n10 @ ") && strings.Contains(out, "main.parkedHere"))
	fmt.Println("pprof: labels of labeledHere", strings.Contains(out, "# labels: {\"role\":\"worker\"}"))

	tn, ok := runtime.ThreadCreateProfile(nil)
	fmt.Println("threads: at least 1", tn >= 1, "ok with nil", ok)
	buf.Reset()
	pprof.Lookup("threadcreate").WriteTo(&buf, 1)
	fmt.Println("pprof threadcreate total:", strings.HasPrefix(buf.String(), "threadcreate profile: total "))
	close(stop)
}
