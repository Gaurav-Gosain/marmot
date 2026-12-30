package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// A constructor's object with pointers that stays in the caller: no heap
// allocation, as in gc after inlining, and every value read from the object
// before it is dead keeps its value.

type iter[T ~string | ~[]byte] struct {
	split func(T) int
	data  T
	pos   int
	start int
}

func one[T ~string | ~[]byte](d T) int { return 1 }

var splitString = one[string]

func from(s string) *iter[string] { return &iter[string]{split: splitString, data: s} }

func (it *iter[T]) next() bool {
	if it.pos >= len(it.data) {
		return false
	}
	it.start = it.pos
	it.pos += it.split(it.data[it.pos:])
	return true
}

func (it *iter[T]) value() T { return it.data[it.start:it.pos] }

func (it *iter[T]) first() T {
	cp := *it
	cp.next()
	return cp.value()
}

//go:noinline
func first(s string) string { return from(s).first() }

//go:noinline
func loop(s string) (n int) {
	for it := from(s); it.next(); {
		n += len(it.value())
	}
	return n
}

//go:noinline
func nested(s string) (n int) {
	for a := from(s); a.next(); {
		for b := from(s); b.next(); {
			n += b.pos * a.pos
		}
	}
	return n
}

type box struct {
	name string
	big  [40]int
	next *box
}

func newBox(name string) *box {
	b := &box{name: name}
	for i := range b.big {
		b.big[i] = i
	}
	return b
}

//go:noinline
func collect(s string) string {
	runtime.GC()
	return strings.Repeat(s, 2)
}

//go:noinline
func readBefore(s string) (string, string, int) {
	b := newBox(s + "!")
	return b.name, collect(s), b.big[7]
}

//go:noinline
func readDead(s string) (string, string) {
	b := newBox(s + "?")
	n := b.name
	big := b.big
	c := collect(s)
	return n, c + fmt.Sprint(big[9])
}

//go:noinline
func list(n int) (sum int) {
	for i := range n {
		b := newBox(fmt.Sprint(i))
		b.next = &box{name: "tail"}
		sum += len(b.name) + len(b.next.name)
		collect("x")
	}
	return sum
}

//go:noinline
func recovers(s string) (r string) {
	defer func() {
		if e := recover(); e != nil {
			r += fmt.Sprint(e)
		}
	}()
	b := newBox(s)
	r = b.name
	collect(s)
	panic("stop")
}

type shade interface{ parts() (int, int) }
type rgb struct{ r, g uint8 }

func (c rgb) parts() (int, int) { return int(c.r), int(c.g) }

var shades [256]rgb

func lookup(i int) shade { return shades[i] }

//go:noinline
func boxed(i int) int {
	a, b := lookup(i).parts()
	return a*1000 + b
}

//go:noinline
func asserted(i int) (int, string) {
	c := lookup(i).(rgb)
	s := collect("y")
	return int(c.r), s
}

func main() {
	for i := range shades {
		shades[i] = rgb{uint8(i), uint8(255 - i)}
	}
	n := 0
	fmt.Println(testing.AllocsPerRun(100, func() { n += len(first("abc")) }))
	fmt.Println(testing.AllocsPerRun(100, func() { n += loop("abcd") }))
	fmt.Println(testing.AllocsPerRun(100, func() { n += nested("abcd") }))
	fmt.Println(testing.AllocsPerRun(100, func() { n += boxed(200) }))
	fmt.Println(boxed(3), boxed(250))
	fmt.Println(asserted(77))
	fmt.Println(first("abc"), loop("abcd"), nested("abcd"), n)
	fmt.Println(readBefore("go"))
	fmt.Println(readDead("go"))
	fmt.Println(list(12))
	fmt.Println(recovers("ok"))
}
