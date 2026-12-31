package main

import (
	"fmt"
	"hash/maphash"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The library hides an address from escape analysis where a call only reads
// it. A lookup in a sync.Map, or in a map with interface keys, allocates
// nothing, and a strings.Builder stays in the frame.

type key struct {
	a string
	b int
}

type box struct{ p *int }

var (
	name = "window 12"
	num  = 1 << 40
	seed = maphash.MakeSeed()
)

//go:noinline
func build(parts []string) string {
	var b strings.Builder
	b.Grow(64)
	for _, p := range parts {
		b.WriteString(p)
	}
	return b.String()
}

//go:noinline
func builders(n int) []string {
	var out []string
	for i := range n {
		var b strings.Builder
		fmt.Fprintf(&b, "%d-", i)
		b.WriteString(strings.Repeat("x", i))
		out = append(out, b.String())
	}
	return out
}

func main() {
	var m sync.Map
	m.Store(name, 1)
	m.Store(num, 2)
	m.Store(key{name, 7}, 3)
	m.Store(&num, 4)
	m.Store(box{&num}, 5)
	runtime.GC()
	for _, k := range []any{name, num, key{name, 7}, &num, box{&num}, "none"} {
		v, ok := m.Load(k)
		fmt.Println(v, ok)
	}
	any1 := map[any]int{name: 1, num: 2, &num: 3, box{&num}: 4, 1.5: 5}
	keys := []any{name, num, &num, box{&num}, 1.5, box{}}
	for _, k := range keys {
		fmt.Print(any1[k], " ")
	}
	fmt.Println()
	n := 0
	boxed := any(name)
	fmt.Println("sync.Map", testing.AllocsPerRun(100, func() {
		if _, ok := m.Load(boxed); ok {
			n++
		}
	}))
	fmt.Println("map[any]", testing.AllocsPerRun(100, func() {
		for _, k := range keys {
			n += any1[k]
		}
	}))
	parts := []string{"a", "b", "c"}
	fmt.Println("builder", testing.AllocsPerRun(100, func() { n += len(build(parts)) }))
	fmt.Println(build(parts), builders(4))
	fmt.Println(maphash.Comparable(seed, key{name, 7}) == maphash.Comparable(seed, key{name, 7}))

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 2000 {
				k := fmt.Sprint(g%2, "/", i%50)
				v, _ := m.LoadOrStore(k, k)
				if v != k {
					panic("another value")
				}
				if i%7 == 0 {
					m.CompareAndSwap(k, k, k)
				}
			}
		})
	}
	wg.Wait()
	runtime.GC()
	c := 0
	m.Range(func(k, v any) bool {
		if s, ok := k.(string); ok && s != name && v != any(s) {
			panic(s)
		}
		c++
		return true
	})
	fmt.Println("entries", c)
}
