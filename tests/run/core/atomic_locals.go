package main

// Atomic operations on locals whose address goes only to sync/atomic. The
// locals can stay in the frame (MARMOT_IMPORT_NOESCAPE), at nonzero frame
// offsets, so each operation must address its own slot: the dev back end's
// x86-64 atomic store wrote the word at the stack pointer instead, and a
// plain read after atomic.StoreInt32 saw the old value. Each value is read
// back with a plain read and an atomic load.

import (
	"fmt"
	"sync/atomic"
)

func stores() {
	var a int64
	var b int32
	var c uint32
	var d uint64
	var e uintptr
	atomic.StoreInt64(&a, -7)
	atomic.StoreInt32(&b, 100)
	atomic.StoreUint32(&c, 200)
	atomic.StoreUint64(&d, 300)
	atomic.StoreUintptr(&e, 400)
	fmt.Println("store", a, b, c, d, e)
	fmt.Println("load", atomic.LoadInt64(&a), atomic.LoadInt32(&b), atomic.LoadUint32(&c), atomic.LoadUint64(&d), atomic.LoadUintptr(&e))
}

func adds() {
	var a int64 = 1
	var b int32 = 2
	var c uint32 = 3
	n := atomic.AddInt64(&a, 10) + int64(atomic.AddInt32(&b, 20)) + int64(atomic.AddUint32(&c, 30))
	fmt.Println("add", n, a, b, c)
}

func swaps() {
	var a int64 = 5
	var b int32 = 6
	oa := atomic.SwapInt64(&a, 50)
	ob := atomic.SwapInt32(&b, 60)
	fmt.Println("swap", oa, ob, a, b)
}

func cas() {
	var a int64 = 1
	var b uint32 = 2
	ok1 := atomic.CompareAndSwapInt64(&a, 1, 11)
	ok2 := atomic.CompareAndSwapUint32(&b, 9, 22)
	ok3 := atomic.CompareAndSwapUint32(&b, 2, 22)
	fmt.Println("cas", ok1, ok2, ok3, a, b)
}

func andor() {
	var a int32 = 0x0f
	var b uint64 = 0xf0
	oa := atomic.AndInt32(&a, 0x3c)
	ob := atomic.OrUint64(&b, 0x0f)
	fmt.Println("andor", oa, ob, a, b)
}

func types() {
	var a atomic.Int64
	var b atomic.Uint32
	var c atomic.Bool
	a.Store(-3)
	b.Store(4)
	c.Store(true)
	a.Add(10)
	b.CompareAndSwap(4, 40)
	fmt.Println("types", a.Load(), b.Load(), c.Load())
}

func main() {
	stores()
	adds()
	swaps()
	cas()
	andor()
	types()
}
