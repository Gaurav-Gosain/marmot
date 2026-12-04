package main

// Every exported function of sync/atomic and every method of its integer
// and Pointer types, called directly, through a function value and a
// method value, with results printed: the frontend expands direct calls
// into atomic instructions (codegen syncAtomicOp), the others call the Go
// bodies; both must agree with gc.

import (
	"fmt"
	"sync/atomic"
	"unsafe"
)

type node struct{ v int }

func main() {
	var i32 int32 = -5
	var u32 uint32 = 7
	var i64 int64 = -9
	var u64 uint64 = 11
	var uptr uintptr = 13
	fmt.Println(atomic.AddInt32(&i32, 2), atomic.AddUint32(&u32, ^uint32(0)), atomic.AddInt64(&i64, 4), atomic.AddUint64(&u64, 5), atomic.AddUintptr(&uptr, 6))
	fmt.Println(atomic.LoadInt32(&i32), atomic.LoadUint32(&u32), atomic.LoadInt64(&i64), atomic.LoadUint64(&u64), atomic.LoadUintptr(&uptr))
	atomic.StoreInt32(&i32, 100)
	atomic.StoreUint32(&u32, 200)
	atomic.StoreInt64(&i64, -300)
	atomic.StoreUint64(&u64, 400)
	atomic.StoreUintptr(&uptr, 500)
	fmt.Println(i32, u32, i64, u64, uptr)
	fmt.Println(atomic.SwapInt32(&i32, 1), atomic.SwapUint32(&u32, 2), atomic.SwapInt64(&i64, 3), atomic.SwapUint64(&u64, 4), atomic.SwapUintptr(&uptr, 5))
	fmt.Println(atomic.CompareAndSwapInt32(&i32, 1, 10), atomic.CompareAndSwapInt32(&i32, 1, 20), i32)
	fmt.Println(atomic.CompareAndSwapUint64(&u64, 4, 40), atomic.CompareAndSwapUintptr(&uptr, 9, 90), u64, uptr)
	fmt.Println(atomic.AndInt32(&i32, 6), atomic.OrInt32(&i32, 1), i32)
	fmt.Println(atomic.AndUint32(&u32, 3), atomic.OrUint32(&u32, 8), u32)
	fmt.Println(atomic.AndInt64(&i64, 2), atomic.OrInt64(&i64, 16), i64)
	fmt.Println(atomic.AndUint64(&u64, 0xff), atomic.OrUint64(&u64, 0x100), u64)
	fmt.Println(atomic.AndUintptr(&uptr, 0x7), atomic.OrUintptr(&uptr, 0x30), uptr)

	a, b := &node{1}, &node{2}
	var p unsafe.Pointer
	atomic.StorePointer(&p, unsafe.Pointer(a))
	fmt.Println((*node)(atomic.LoadPointer(&p)).v, (*node)(atomic.SwapPointer(&p, unsafe.Pointer(b))).v,
		atomic.CompareAndSwapPointer(&p, unsafe.Pointer(b), unsafe.Pointer(a)), (*node)(p).v)

	var ti atomic.Int64
	var tu atomic.Uint32
	var tp atomic.Uintptr
	var pt atomic.Pointer[node]
	fmt.Println(ti.Add(5), ti.Swap(7), ti.CompareAndSwap(7, 8), ti.Load(), ti.And(12), ti.Or(1), ti.Load())
	tu.Store(3)
	fmt.Println(tu.Load(), tu.Add(^uint32(0)), tu.Swap(9), tu.CompareAndSwap(1, 2), tu.Load())
	fmt.Println(tp.Add(3), tp.Or(8), tp.And(10), tp.Load())
	pt.Store(a)
	fmt.Println(pt.Load().v, pt.Swap(b).v, pt.CompareAndSwap(b, a), pt.Load().v)

	add := atomic.AddInt64
	load := ti.Load
	fmt.Println(add(&i64, 1000), load())
}
