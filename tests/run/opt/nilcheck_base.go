package main

import (
	"fmt"
	"unsafe"
)

// Nil checks of unsafe.Add cursors are tested on the base pointer (go-bce N3). A nil base
// with an offset must still panic as a nil dereference, as in gc, and a loop that does not
// run must not panic.

//go:noinline
func fill(p unsafe.Pointer, n int) {
	for i := 0; i < n; i++ {
		*(*byte)(unsafe.Add(p, i)) = byte(i)
	}
}

//go:noinline
func store(src []byte, kinds []uint8, starts []uint32) int {
	kc := unsafe.Pointer(unsafe.SliceData(kinds))
	tc := unsafe.Pointer(unsafe.SliceData(starts))
	k0 := kc
	sp := unsafe.Pointer(unsafe.SliceData(src))
	for i := 0; i < len(src); i += 6 {
		*(*uint8)(kc) = *(*byte)(unsafe.Add(sp, i))
		*(*uint32)(tc) = uint32(i)
		kc, tc = unsafe.Add(kc, 1), unsafe.Add(tc, 4)
	}
	return int(uintptr(kc) - uintptr(k0))
}

//go:noinline
func at(p unsafe.Pointer, off int) int64 {
	return *(*int64)(unsafe.Add(p, off))
}

func try(name string, f func()) {
	defer func() {
		fmt.Println(name+":", recover())
	}()
	f()
}

func main() {
	buf := make([]byte, 8)
	fill(unsafe.Pointer(&buf[0]), len(buf))
	fmt.Println(buf)
	src := []byte("package main; func f() {}")
	kinds := make([]uint8, len(src)/6+1)
	starts := make([]uint32, len(kinds))
	fmt.Println(store(src, kinds, starts), kinds, starts)

	try("nil cursor", func() { fill(nil, 3) })
	try("nil cursor, no iterations", func() { fill(nil, 0) })
	try("nil kinds", func() { store(src, nil, starts) })
	try("nil kinds, empty source", func() { fmt.Println(store(nil, nil, nil)) })
	try("nil base, offset 16", func() { fmt.Println(at(nil, 16)) })
	x := [3]int64{1, 2, 3}
	try("offset 16", func() { fmt.Println(at(unsafe.Pointer(&x), 16)) })
}
