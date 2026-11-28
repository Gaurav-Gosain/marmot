// Constructor results in the caller's frame (MARMOT_CTORSLOT): a
// constructor that returns one fresh object (or nil) builds it in a slot of
// the caller when the caller keeps the result in its frame. Each case below
// must behave as with heap objects: separate objects per call, objects that
// outlive the caller stay on the heap, a collection while the constructor
// runs, panics and recover.
package main

import (
	"crypto/sha256"
	"fmt"
	"runtime"
)

type T struct {
	n    int
	p    *int
	self *T
	buf  [8]int
}

func (t *T) Write(b []byte) (int, error) { t.n += len(b); return len(b), nil }
func (t *T) get() int                    { return t.n }

type W interface {
	Write([]byte) (int, error)
}

func newT(n int) *T {
	runtime.GC() // a collection while the constructor runs, before the object exists
	t := &T{n: n}
	x := n * 2
	t.p = &x
	return t
}

func newW() W { return newT(1) }

func newMaybe(c bool) *T {
	if c {
		return nil
	}
	return &T{n: 7}
}

func newBranch(c bool) *T {
	if c {
		return &T{n: 1}
	}
	return &T{n: 2}
}

func newPanic(c bool) *T {
	t := &T{n: 3}
	if c {
		panic("ctor")
	}
	return t
}

func newEven(n int) *T {
	if n == 0 {
		return &T{}
	}
	return newOdd(n - 1)
}

func newOdd(n int) *T {
	if n == 0 {
		return &T{n: 1}
	}
	return newEven(n - 1)
}

var keep []*T

func two() int {
	a := newT(1) // two calls: two slots, not one
	b := newT(2)
	a.n += 10
	return a.n + b.n + *a.p + *b.p
}

func loop() int {
	var last *T
	s := 0
	for i := 0; i < 4; i++ {
		t := newT(i) // a result that lives across iterations
		if last != nil {
			s += last.n
		}
		last = t
	}
	return s + last.n
}

func escapes() *T {
	t := newT(5)
	keep = append(keep, t) // outlives the caller
	return t
}

func selfRef() int {
	t := newT(4)
	t.self = t
	return t.self.n
}

func finalized() int {
	t := newT(6)
	runtime.SetFinalizer(t, func(*T) {})
	return t.n
}

func methodValue() int {
	t := newT(8)
	f := t.get
	return f()
}

func goroutine() int {
	w := newW()
	done := make(chan bool)
	go func() { w.Write([]byte("abc")); done <- true }()
	<-done
	return w.(*T).n
}

func recovered() (r string) {
	defer func() { r = fmt.Sprint(recover()) }()
	t := newPanic(true)
	return fmt.Sprint(t.n)
}

func viaIface(data []byte) int {
	h := newW()
	h.Write(data)
	return h.(*T).n
}

func main() {
	fmt.Println(two(), loop(), escapes().n, len(keep), selfRef(), finalized(), methodValue())
	fmt.Println(goroutine(), recovered(), viaIface([]byte("hello")))
	fmt.Println(newMaybe(true) == nil, newMaybe(false).n, newBranch(true).n, newBranch(false).n)
	fmt.Println(newEven(5).n, newEven(4).n)
	runtime.GC()
	fmt.Println(*keep[0].p)
	fmt.Printf("%x\n", sha256.Sum256([]byte("abc")))
	fmt.Printf("%x\n", sha256.Sum224([]byte("abc")))
}
