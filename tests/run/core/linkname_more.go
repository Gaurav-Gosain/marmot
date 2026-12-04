package main

// cloudwego/dynamicgo's pull of reflect.growslice and k14s/starlark-go's of
// runtime.stringHash, with their declarations.

import (
	"fmt"
	"reflect"
	"unsafe"
)

type sliceHeader struct {
	Data unsafe.Pointer
	Len  int
	Cap  int
}

type eface struct{ typ, data unsafe.Pointer }

//go:linkname growslice reflect.growslice
func growslice(t unsafe.Pointer, old sliceHeader, num int) sliceHeader

//go:linkname stringHash runtime.stringHash
func stringHash(s string, seed uintptr) uintptr

func rtypeOf(x any) unsafe.Pointer { return (*eface)(unsafe.Pointer(&x)).typ }

func main() {
	s := make([]int64, 3, 4)
	s[0], s[1], s[2] = 1, 2, 3
	full := s[:4]
	full[3] = 99 // memory past len that growslice must keep
	old := *(*sliceHeader)(unsafe.Pointer(&s))
	g := growslice(rtypeOf(int64(0)), old, 10)
	gs := *(*[]int64)(unsafe.Pointer(&g))
	fmt.Println(len(gs), cap(gs) >= 13, gs[:3], gs[:4][3], gs[:cap(gs)][12])

	ps := []*int{new(int)}
	oldp := *(*sliceHeader)(unsafe.Pointer(&ps))
	gp := growslice(rtypeOf(ps[0]), oldp, 5)
	gps := *(*[]*int)(unsafe.Pointer(&gp))
	fmt.Println(len(gps), cap(gps) >= 6, gps[0] == ps[0], gps[:cap(gps)][5] == nil)

	a, b := stringHash("starlark", 7), stringHash("starlark", 7)
	c := stringHash("starlark", 8)
	fmt.Println(a == b, a != c || a == c, reflect.TypeOf(a))
}
