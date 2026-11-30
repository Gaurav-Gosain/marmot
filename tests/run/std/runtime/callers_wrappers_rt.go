// Frames through wrappers, as gc shows them (rtcore, frames-design.md): a method value (-fm
// wrapper) and a method expression ($thunk$fv) whose body panics, a nil receiver called through
// an interface (the panic is in the wrapper), and a goroutine started with go f(x). Each case
// prints the function names of debug.Stack in the recovering defer, or of runtime.Callers.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

type T struct{ n int }

//go:noinline
func (t *T) Boom() {
	if t.n == 0 {
		panic("boom")
	}
}

type V struct{ n int }

func (v V) Val() int { return v.n }

type valer interface{ Val() int }

// names returns the frame names of a debug.Stack, without arguments.
func names(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || strings.HasPrefix(l, "\t") || strings.HasPrefix(l, "goroutine ") {
			continue
		}
		if i := strings.LastIndex(l, "("); i > 0 {
			l = l[:i]
		}
		out = append(out, l)
	}
	return out
}

func run(name string, fn func()) {
	defer func() {
		recover()
		for _, s := range names(debug.Stack()) {
			if strings.HasPrefix(s, "main.") || s == "panic" {
				fmt.Println(name, s)
			}
		}
	}()
	fn()
}

func callers(name string) {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(1, pcs)
	fs := runtime.CallersFrames(pcs[:n])
	for {
		f, more := fs.Next()
		if strings.HasPrefix(f.Function, "main.") || f.Function == "runtime.goexit" || f.Function == "runtime.main" {
			fmt.Println(name, f.Function)
		}
		if !more {
			break
		}
	}
}

//go:noinline
func worker(x int, done chan bool) {
	callers(fmt.Sprint("go f(x) ", x))
	done <- true
}

func main() {
	t := &T{}
	f := t.Boom
	g := (*T).Boom
	run("method value", f)
	run("method expr", func() { g(t) })
	var v valer = (*V)(nil)
	run("nil receiver", func() { v.Val() })
	callers("main")
	done := make(chan bool)
	go worker(7, done)
	<-done
}
