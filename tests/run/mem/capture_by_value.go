package main

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
)

// A closure gets a copy of a captured variable that does not change after the
// closure is made. The variable then needs no memory of its own: a function
// that returns before it makes the closure allocates nothing, as with gc.
// Variables that change are still shared.

type table struct {
	order []int
	rows  []int
	last  int
	desc  bool
}

//go:noinline
func (t *table) sorted() bool {
	if t.last == len(t.rows) {
		return false
	}
	t.last = len(t.rows)
	for i := range t.rows {
		t.order = append(t.order, i)
	}
	desc := t.desc
	slices.SortStableFunc(t.order, func(a, b int) int {
		if desc {
			return t.rows[b] - t.rows[a]
		}
		return t.rows[a] - t.rows[b]
	})
	return true
}

var hold func() int

//go:noinline
func rare(p *int, q int) int {
	if q == 0 {
		return *p
	}
	hold = func() int { return *p + q }
	return 0
}

//go:noinline
func counter() (func() int, func()) {
	n := 1
	return func() int { return n }, func() { n++ }
}

//go:noinline
func late() func() string {
	s := "before"
	f := func() string { return s }
	s = "after"
	return f
}

//go:noinline
func each(names []string) (fs []func() string) {
	for i, n := range names {
		big := [12]int{i}
		fs = append(fs, func() string { return fmt.Sprint(n, i, big[0]) })
	}
	return fs
}

//go:noinline
func recovered(s string) (r string) {
	defer func() {
		if e := recover(); e != nil {
			r = fmt.Sprint(s, e)
		}
	}()
	panic("!")
}

func main() {
	t := &table{rows: []int{3, 1, 2}, desc: true}
	fmt.Println(t.sorted(), t.order)
	fmt.Println(testing.AllocsPerRun(100, func() { t.sorted() }))
	x := 4
	fmt.Println(testing.AllocsPerRun(100, func() { x += rare(&x, 0) & 1 }))
	rare(&x, 5)
	runtime.GC()
	fmt.Println(hold() - x)
	get, add := counter()
	add()
	add()
	fmt.Println(get(), late()())
	fs := each([]string{"a", "b", "c"})
	runtime.GC()
	for _, f := range fs {
		fmt.Println(f())
	}
	fmt.Println(recovered("s"))
}
