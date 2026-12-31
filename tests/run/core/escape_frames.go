// Values that escape analysis keeps in the frame (boxes, string sums, returned
// slices, keys hidden with abi.NoEscape), and the same shapes where the value
// outlives the frame or the iteration, so it must not be there.
package main

import (
	"cmp"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

type node struct {
	kind, a, b int
	kids       []int
}

type point struct {
	X, Y int
	Name string
}

type outer struct {
	point
	Z int
}

var (
	kept    []any
	keptStr []string
	shared  sync.Map
	word    = "window-1234567"
	long    = strings.Repeat("0123456789", 5)
	sum     int
)

//go:noinline
func clobber(n int) int {
	var buf [512]int
	for i := range buf {
		buf[i] = n ^ i
	}
	if n > 0 {
		return clobber(n-1) + buf[n]
	}
	return buf[7]
}

func scrub() {
	sum += clobber(6)
	runtime.GC()
}

//go:noinline
func join(a, b string) string { return a + "/" + b }

//go:noinline
func children(n *node) []int {
	switch n.kind {
	case 0:
		return n.kids
	case 1:
		return []int{n.a}
	case 2:
		return []int{n.a, n.b}
	}
	return nil
}

//go:noinline
func names(a, b string, swap bool) []string {
	if swap {
		return []string{b, a, "end"}
	}
	return []string{a, b}
}

//go:noinline
func keep(v any) { kept = append(kept, v) }

//go:noinline
func size(v any) int {
	switch v := v.(type) {
	case string:
		return len(v)
	case int:
		return v
	case point:
		return v.X + v.Y
	case fmt.Stringer:
		return len(v.String())
	}
	return -1
}

//go:noinline
func same(v any) any { return v }

//go:noinline
func countdown(n int, f func(int) bool) int {
	if n == 0 || !f(n) {
		return n
	}
	return countdown(n-1, f)
}

func sums() {
	prev, all := "", ""
	for i := range 4 {
		s := word[i:i+2] + "-" + word[i+2:i+5]
		if prev != "" {
			all += prev + "," + s + ";"
		}
		prev = s
		scrub()
	}
	fmt.Println(all)

	m := map[string]int{"a/b": 1, long + "/" + word: 2, "abcde": 3}
	a, b := "a", "b"
	fmt.Println(m[a+"/"+b], m[long+"/"+word], m[a+b+"c"+"d"+string(rune('a'+4))], m[a+b])

	fields := map[string]string{}
	for _, k := range []string{"x", "y", "z"} {
		fields[k+"."+word[:3]] = k + "=" + word[3:6]
		scrub()
	}
	fmt.Println(fields)

	for i := range 3 {
		t := join(word[i:i+1], "q")
		keptStr = append(keptStr, t+"!", ""+t)
	}
	f := func() string { return a + b + a }
	g := func(s string) func() string { u := s + "?" + s; return func() string { return u } }("k")
	scrub()
	fmt.Println(keptStr, f(), g())

	inner := a + "+" + b
	fmt.Println(inner+"|"+inner, len(inner+long), (a+(b+(a+(b+(a+b))))) == "ababab")
	raw := []byte("xyz")
	first := string(raw) + "." + a
	raw[0] = 'Q'
	fmt.Println(first, string(raw)+"."+a)
}

func slicesBack() {
	list := []*node{{0, 1, 2, []int{5, 6}}, {1, 3, 4, nil}, {2, 5, 6, nil}, {3, 7, 8, nil}}
	n := 0
	var before []int
	for _, x := range list {
		c := children(x)
		for i := range before {
			n = n*3 + before[i]
		}
		for _, v := range c {
			n = n*7 + v
		}
		before = c
		scrub()
	}
	fmt.Println(n, before == nil)

	x, y := children(list[2]), children(list[1])
	x[0]++
	x = append(x, 9)
	y = append(y, 10, 11)
	scrub()
	fmt.Println(x, y, children(list[2]))

	p, q := names(word, "b", false), names(word+"!", "c", true)
	scrub()
	fmt.Println(p, q, len(p), cap(p), len(q))
	keptStr = names("kept", word+"#", true)
	scrub()
	fmt.Println(keptStr)
}

func boxes() {
	var last any
	for i := range 3 {
		v := any(point{i, i * 2, word})
		if last != nil {
			fmt.Print(last.(point).X, " ", size(v), " ")
		}
		last = v
		scrub()
	}
	fmt.Println(last)

	for i := range 3 {
		keep(i * 1000)
		keep(point{i, i, "p"})
	}
	r := same(word + "r")
	s := same(same(point{1, 2, "s"}))
	scrub()
	fmt.Println(kept, r, s, size(word), size(700), size(point{3, 4, ""}))
}

func hidden() {
	for i := range 40 {
		shared.Store(word+fmt.Sprint(i), i)
		shared.LoadOrStore(point{i, i, word}, point{i, 0, "v"})
	}
	scrub()
	miss, ok := shared.Load(word)
	fmt.Println(miss, ok)
	n := 0
	for i := range 40 {
		v, _ := shared.Load(word + fmt.Sprint(i))
		w, _ := shared.Load(point{i, i, word})
		n += v.(int) + w.(point).X
	}
	shared.LoadAndDelete(word + "3")
	_, gone := shared.Load(word + "3")
	fmt.Println(n, gone)
}

// A function that starts a goroutine and defers calls returns a slice. Its
// copy for the caller's frame has thunks of its own.
func started(n int, done chan int) []point {
	out := []point{{n, 1, ""}}
	for i := range n {
		defer func(v int) { done <- v }(i)
	}
	if n > 2 {
		return append(out, point{n, 2, ""})
	}
	go tell(done, n)
	return out
}

func rescued(n int) (out []point) {
	defer func() {
		if recover() != nil {
			out = append(out, point{-n, 0, ""})
		}
	}()
	if n < 0 {
		panic("negative")
	}
	return []point{{n, n, ""}}
}

func launched(n int, done chan int) []point {
	out := []point{{n, 1, ""}}
	if n > 2 {
		return append(out, point{n, 2, ""})
	}
	go tell(done, n)
	return out
}

func tell(done chan int, n int) { done <- 10 * n }

func helpers() {
	done := make(chan int, 8)
	total := 0
	for n := range 5 {
		for _, p := range started(n, done) {
			total += p.X*10 + p.Y
		}
		for range n {
			total += <-done
		}
		if n <= 2 {
			total += <-done
		}
		for _, p := range rescued(n - 2) {
			total += p.X
		}
	}
	saved = append(started(2, done), rescued(4)...)
	total += <-done + <-done + <-done
	for _, p := range launched(1, done) {
		total += p.X + <-done
	}
	saved = append(saved, launched(2, done)...)
	saved = append(launched(3, done), saved...)
	total += <-done
	fmt.Println(total, rescued(-3), saved)
}

var saved []point

func recursion() {
	calls := 0
	fmt.Println(countdown(9, func(i int) bool { calls += i; return i > 4 }), calls)
	ps := make([]point, 300)
	for i := range ps {
		ps[i] = point{(i * 7919) % 300, i, ""}
	}
	slices.SortFunc(ps, func(a, b point) int { return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y)) })
	fmt.Println(ps[0], ps[1], ps[299], calls)
}

func fields() {
	t := reflect.TypeOf(outer{})
	z, _ := t.FieldByName("Z")
	x, _ := t.FieldByName("X")
	_, none := t.FieldByName("Q")
	_, empty := reflect.TypeOf(point{}).FieldByName("")
	fmt.Println(z.Name, z.Index, x.Name, x.Index, none, empty, t.Field(1).Index)
	defer func() { fmt.Println(recover()) }()
	reflect.TypeOf(1).FieldByName("X")
}

func allocs(name string, f func()) {
	fmt.Println(name, testing.AllocsPerRun(100, f))
}

func main() {
	sums()
	slicesBack()
	boxes()
	hidden()
	recursion()
	helpers()
	fields()

	m := map[string]int{"a/b": 1}
	a, b := word[:1], word[1:2]
	nodes := []*node{{1, 3, 4, nil}, {2, 5, 6, nil}}
	pt := reflect.TypeOf(point{})
	allocs("map with a joined key", func() { sum += m[a+"/"+b] })
	allocs("sync.Map.Load", func() { v, _ := shared.Load(word); sum += size(v) })
	allocs("returned slice", func() {
		pick := func(n *node) []int {
			if n.kind == 1 {
				return []int{n.a}
			}
			return []int{n.a, n.b}
		}
		for _, x := range nodes {
			for _, v := range pick(x) {
				sum += v
			}
		}
	})
	allocs("returned strings", func() { sum += len(names(a, b, true)[1]) })
	allocs("FieldByName", func() { _, ok := pt.FieldByName("Y"); _ = ok })
	allocs("box", func() { sum += size(point{sum, 1, ""}) })
}
