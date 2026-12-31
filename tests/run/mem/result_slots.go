package main

import (
	"errors"
	"fmt"
	"runtime"
	"testing"
)

// Results over 256 bytes, and copies of such values made in a loop, are in
// the caller's frame. Each program part keeps a value past the point where
// its slot could be used again.

type win struct {
	id   string
	next *win
	x    [40]int
}

func get(ws []win, i int) (win, bool) {
	if i >= len(ws) {
		return win{}, false
	}
	return ws[i], true
}

//go:noinline
func mk(i int) win {
	w := win{id: fmt.Sprint("w", i)}
	for j := range w.x {
		w.x[j] = i*100 + j
	}
	return w
}

//go:noinline
func pair(i int) (a win, n int, b win, err error) {
	if i < 0 {
		return a, n, b, errors.New("negative")
	}
	return mk(i), i, mk(i + 1), nil
}

//go:noinline
func swap(a, b win) (win, win) { return b, a }

//go:noinline
func deeper(n int) win {
	if n == 0 {
		return mk(0)
	}
	w := deeper(n - 1)
	w.x[n] += w.x[0] + n
	return w
}

//go:noinline
func saved(i int) (w win, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("saved: %v", r)
			w.x[1]++
		}
	}()
	w = mk(i)
	if i%2 == 1 {
		panic(i)
	}
	return w, nil
}

func gen[T any](x T) (r [40]T) {
	for i := range r {
		r[i] = x
	}
	return r
}

func (w win) with(i, v int) win {
	w.x[i] = v
	return w
}

func (w win) sum() (n int) {
	for _, x := range w.x {
		n += x
	}
	return n
}

//go:noinline
func last(n int) win {
	var prev win
	for i := range n {
		w := mk(i)
		if i%3 == 0 {
			prev = w
		}
	}
	return prev
}

//go:noinline
func phi(n int) (s int) {
	old := mk(100)
	for i := range n {
		w := mk(i)
		s += old.x[2] - w.x[2]
		old = w
	}
	return s
}

//go:noinline
func deferred() {
	for i := range 3 {
		w := mk(i)
		defer func() { fmt.Println("closure", w.id, w.x[5]) }()
		defer show("defer", w)
	}
}

func show(what string, w win) { fmt.Println(what, w.id, w.x[5]) }

//go:noinline
func gos() {
	c := make(chan win, 3)
	done := make(chan int)
	for i := range 3 {
		w := mk(i)
		c <- w
		go func() { done <- w.x[7] }()
		go func(w win) { done <- w.x[8] }(mk(i + 10))
	}
	n := 0
	for range 6 {
		n += <-done
	}
	fmt.Println("go", n, (<-c).id, (<-c).id, (<-c).id)
}

//go:noinline
func boxes() {
	var all []any
	m := map[int]win{}
	var ps []*win
	for i := range 3 {
		w := mk(i)
		all = append(all, w)
		m[i] = w
		ps = append(ps, &w)
	}
	runtime.GC()
	for i := range 3 {
		fmt.Println("box", all[i].(win).id, m[i].x[9], ps[i].id, ps[i].x[3])
	}
}

//go:noinline
func gets(ws []win) (n int) {
	for i := range ws {
		if w, ok := get(ws, i); ok {
			n += w.x[i%40]
		}
	}
	return n
}

//go:noinline
func keep(ws []win) *win {
	w, _ := get(ws, 1)
	return &w
}

var note = func() {}

//go:noinline
func kind(w win) string {
	note()
	return w.id
}

//go:noinline
func scan(ws []win) (n int) {
	for i := range ws {
		w := &ws[i]
		n += len(kind(*w))
		prev := ws[i]
		w.x[0]++
		if w.x[0] != prev.x[0] {
			n += prev.x[0]
		}
	}
	return n
}

//go:noinline
func copies(ws []win) {
	var old win
	var fs []func() string
	var all []any
	m := map[string]win{}
	for i := range ws {
		w := ws[i]
		ws[i].id = "gone"
		if i > 0 {
			fmt.Println("old", old.id, w.id)
		}
		old = w
		m[w.id] = w
		all = append(all, w)
		fs = append(fs, func() string { return w.id })
		defer show("late", ws[i])
		defer show("copy", w)
	}
	runtime.GC()
	for i, f := range fs {
		fmt.Println("kept", f(), all[i].(win).id, m[f()].x[1])
	}
	for _, w := range m {
		if w.x[1]%100 != 1 {
			fmt.Println("bad", w.id)
		}
	}
}

func main() {
	a, n, b, err := pair(4)
	fmt.Println(a.id, a.x[1], n, b.id, b.x[1], err)
	a, b = swap(a, b)
	fmt.Println(a.id, a.sum(), b.id, b.sum())
	a, b = swap(b, a)
	fmt.Println(a.id, a.sum(), b.id, b.sum())
	_, _, _, err = pair(-1)
	fmt.Println(err)
	d := deeper(5)
	fmt.Println(d.x[:7])
	for i := range 2 {
		w, err := saved(i)
		fmt.Println(w.id, w.x[:3], err)
	}
	fmt.Println(gen("x")[39], gen(7)[3], len(gen(win{id: "g"})[5].id))
	w := mk(1).with(2, 5).with(3, 6)
	w = w.with(4, w.x[2])
	fmt.Println(w.x[:6])
	fmt.Println(last(8).id, phi(4))
	deferred()
	gos()
	boxes()
	ws := []win{mk(0), mk(1), mk(2)}
	p := keep(ws)
	ws[1].id = "changed"
	runtime.GC()
	fmt.Println(p.id, p.sum())
	fmt.Println("allocs", testing.AllocsPerRun(100, func() { gets(ws) }), testing.AllocsPerRun(100, func() { scan(ws) }))
	copies([]win{mk(0), mk(1), mk(2)})
}
