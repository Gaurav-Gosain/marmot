package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// A value escapes through the result of a call that carries it, not through
// the other results. A closure called in the function that makes it shows
// what it does with its arguments. A closure gets a copy of a variable that
// has more than one store when none runs after the closure is made.

type link struct{ url, params string }

var (
	keptLink  *link
	keptLinks []link
	hold      func(int) int
)

//go:noinline
func readLink(k int, seen []link) (*link, []link, bool) {
	if k == 0 {
		return &link{"a", "b"}, seen, true
	}
	l := link{"u", "p"}
	return &l, append(seen, l), true
}

//go:noinline
func scan(ks []int) (n int) {
	var buf [4]link
	links := buf[:0]
	for _, k := range ks {
		var ok bool
		keptLink, links, ok = readLink(k, links)
		if ok {
			n += len(links)
		}
	}
	return n
}

//go:noinline
func scanKeep(ks []int) {
	var buf [4]link
	links := buf[:0]
	for _, k := range ks {
		keptLink, links, _ = readLink(k, links)
	}
	keptLinks = links
}

type row struct{ cells, at int }

//go:noinline
func reflow(rows []row, width int, want bool) (remap func(int) int) {
	count := func(rs *[]row) (n int) {
		for i := range *rs {
			(*rs)[i].at = n
			n += (*rs)[i].cells/width + 1
		}
		return n
	}
	from := len(rows)
	for from > 0 && rows[from-1].cells > width {
		from--
	}
	src := rows[from:]
	total := count(&src)
	if total == 0 {
		from = 0
		src = rows
		total = count(&src)
	}
	if want {
		remap = func(abs int) int { return (abs-from)*100 + total }
	}
	return remap
}

//go:noinline
func resize(rows []row, notify func(func(int) int)) {
	var remap func(int) int
	base := 0
	if len(rows) > 2 {
		base = len(rows)
		remap = reflow(rows, 2, notify != nil)
	}
	if notify != nil {
		notify(func(n int) int { return remap(n - base) })
	}
}

//go:noinline
func twoReaders(n int) (func() int, func() int) {
	v := n
	if n > 3 {
		v = 3
	}
	return func() int { return v }, func() int { return v * 2 }
}

//go:noinline
func changed(n int) (func() int, func()) {
	v := n
	v++
	return func() int { return v }, func() { v += 10 }
}

//go:noinline
func loops(n int) (fs []func() int) {
	v := 0
	for i := range n {
		v += i
		fs = append(fs, func() int { return v })
	}
	return fs
}

//go:noinline
func loopVar(n int) (fs []func() int) {
	for i := range n {
		w := i
		if i%2 == 1 {
			w = -i
		}
		fs = append(fs, func() int { return w })
	}
	return fs
}

// width calls strings.SplitSeq, which returns what another function makes.
//
//go:noinline
func width(s string) (w int) {
	for l := range strings.SplitSeq(s, "\n") {
		if len(l) > w {
			w = len(l)
		}
	}
	return w
}

func main() {
	fmt.Println(width("a\nbcd\ne"))
	if n := testing.AllocsPerRun(100, func() { width("a\nbcd\ne") }); n > 5 {
		fmt.Println("width allocates", n)
	}
	ks := []int{1, 0, 1}
	fmt.Println(scan(ks), testing.AllocsPerRun(100, func() { scan(ks) }))
	scanKeep(ks)
	runtime.GC()
	fmt.Println(*keptLink, keptLinks)

	rows := []row{{1, 0}, {5, 0}, {7, 0}}
	fmt.Println(testing.AllocsPerRun(100, func() { reflow(rows, 2, false) }))
	fmt.Println(testing.AllocsPerRun(100, func() { resize(rows, nil) }))
	resize(rows, func(f func(int) int) { hold = f })
	runtime.GC()
	fmt.Println(hold(5), rows)

	a, b := twoReaders(5)
	get, add := changed(1)
	add()
	add()
	runtime.GC()
	fmt.Println(a(), b(), get())
	for _, f := range append(loops(4), loopVar(4)...) {
		fmt.Print(f(), " ")
	}
	fmt.Println()
}
